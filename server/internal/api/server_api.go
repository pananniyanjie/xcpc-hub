package api

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"xcpc-hub/server/internal/adapter"
	"xcpc-hub/server/internal/bus"
	"xcpc-hub/server/internal/cds"
	"xcpc-hub/server/internal/config"
	"xcpc-hub/server/internal/control"
	"xcpc-hub/server/internal/domain/award"
	"xcpc-hub/server/internal/domain/logistics"
	"xcpc-hub/server/internal/domain/proctor"
	"xcpc-hub/server/internal/domain/room"
	"xcpc-hub/server/internal/media"
	"xcpc-hub/server/internal/ntp"
	"xcpc-hub/server/internal/p2p"
	"xcpc-hub/server/internal/presws"
	"xcpc-hub/server/internal/scan"
	"xcpc-hub/server/internal/storage"
)

type Server struct {
	routes    routeRegistry
	Cfg       *config.Config
	Store     *storage.Store
	Bus       *bus.EventBus
	NTP       *ntp.Service
	Signer    *scan.Signer
	CtrlHub   *control.Hub
	CDS       *cds.Engine
	PresHub   *presws.Hub
	MediaGW   *media.Gateway
	P2PMgr    *p2p.Manager
	Adapter   *adapter.Runner
	RoomSvc   *room.Service
	LogiSvc   *logistics.Service
	Proctor   *proctor.Service
	AwardSvc  *award.Service
	StartedAt time.Time
}

func resolveControlDisconnectGrace() time.Duration {
	if raw := strings.TrimSpace(os.Getenv("XCPC_WS_DISCONNECT_GRACE_SEC")); raw != "" {
		if sec, err := strconv.Atoi(raw); err == nil && sec >= 0 {
			return time.Duration(sec) * time.Second
		}
	}
	return 18 * time.Second
}

func NewServer(cfg *config.Config, store *storage.Store) (*Server, error) {
	evBus := bus.NewEventBus()
	ntpSvc := ntp.NewService(cfg.NTPAddr, cfg.UpstreamNTPServers, cfg.NTPSyncIntervalSec)
	signer := scan.NewSigner(cfg.ScanSecret, ntpSvc.Now)
	ctrlHub := control.NewHub(store, evBus)
	ctrlHub.SetDisconnectGrace(resolveControlDisconnectGrace())
	cdsEng := cds.NewEngine(store, evBus)
	presHub := presws.NewHub(cdsEng)
	mediaGW, err := media.NewGateway(store, cdsEng, cfg.DataDir)
	if err != nil {
		return nil, err
	}
	manifestSignKey := strings.TrimSpace(os.Getenv("XCPC_MANIFEST_SIGN_KEY"))
	if manifestSignKey == "" {
		manifestSignKey = "xcpc-p2p-manifest-secret-2026"
	}
	p2pMgr, err := p2p.NewManager(store, cfg.DataDir, cfg.ChunkSizeBytes, cfg.MaxSeedersPerSubnet, manifestSignKey)
	if err != nil {
		return nil, err
	}
	adpRunner := adapter.NewRunner(cdsEng)
	roomSvc := room.NewService(store, cdsEng, ctrlHub, signer)
	logiSvc := logistics.NewService(store, evBus, cdsEng, ctrlHub, signer, cfg.DataDir)
	procSvc := proctor.NewService(store, evBus, cdsEng, ctrlHub, cfg.SuperPasswordSecret, ntpSvc.Now)
	awdSvc := award.NewService(store, cdsEng, signer, cfg.DataDir)

	srv := &Server{
		Cfg:       cfg,
		Store:     store,
		Bus:       evBus,
		NTP:       ntpSvc,
		Signer:    signer,
		CtrlHub:   ctrlHub,
		CDS:       cdsEng,
		PresHub:   presHub,
		MediaGW:   mediaGW,
		P2PMgr:    p2pMgr,
		Adapter:   adpRunner,
		RoomSvc:   roomSvc,
		LogiSvc:   logiSvc,
		Proctor:   procSvc,
		AwardSvc:  awdSvc,
		StartedAt: time.Now(),
	}
	adpRunner.SetTeamMapLoader(srv.loadTeamMap)
	go srv.autostartUpstreams()
	procSvc.OnAlertCreated = func(cid, tid, scode, devID, sev, title string) {
		if tid != "" || devID != "" {
			srv.TriggerEventRecording(cid, tid, scode, devID, "alert_"+strings.ToLower(sev), title)
		}
	}
	procSvc.OnAlertHit = srv.onAlertHit
	srv.dedupeProblems()
	srv.backfillWorkerBindings()
	return srv, nil
}

func (s *Server) RegisterAllRoutes(mux *http.ServeMux) {
	// 1. Standard CLICS 2023-06 + Presentation WS + Media HLS Gateway
	s.CDS.RegisterRoutes(mux)
	s.PresHub.RegisterRoutes(mux)
	s.MediaGW.LiveBuffer = func(w http.ResponseWriter, r *http.Request, cid, teamID, rest, viewer string) bool {
		return s.serveTeamLive(w, r, cid, teamID, rest, viewer, 0)
	}
	s.MediaGW.RegisterRoutes(mux)
	rm := recordingMux{mux: mux, reg: &s.routes}

	// 2. Unified Device Control Plane WSS + Unified Console/Mobile Realtime WSS
	rm.HandleFunc("GET /api/v1/control/ws", s.CtrlHub.ServeWS)
	rm.HandleFunc("GET /api/v1/console/ws", s.handleConsoleRealtimeWS)

	// 3. OpenAPI 3.1 Documentation & Interactive API Center
	rm.HandleFunc("GET /api/openapi.json", s.handleOpenAPISpec)
	rm.HandleFunc("GET /api/docs", s.handleOpenAPIDocsUI)

	// 4. Time, Health & Auth (Multi-Role RBAC + Accounts + Roles)
	rm.HandleFunc("GET /api/v1/time", s.handleTimeSync)
	rm.HandleFunc("GET /api/v1/system/db-status", s.requirePermission("system.view", s.handleSystemDBStatus))
	rm.HandleFunc("GET /api/v1/auth/demo-status", s.handleDemoStatus)
	rm.HandleFunc("POST /api/v1/auth/login", s.handleLogin)
	rm.HandleFunc("POST /api/v1/auth/qr-login", s.handleQRLogin)
	rm.HandleFunc("POST /api/v1/auth/qr-session", s.handleCreateQRSession)
	rm.HandleFunc("GET /api/v1/auth/qr-session/{sid}", s.handlePollQRSession)
	rm.HandleFunc("POST /api/v1/auth/qr-session/{sid}/scan", s.handleScanQRSession)
	rm.HandleFunc("GET /api/v1/me", s.handleGetMe)
	rm.HandleFunc("PUT /api/v1/me/preferences", s.handleUpdateMyPreferences)
	rm.HandleFunc("GET /api/v1/permissions", s.requirePermission("account.view", s.handleListPermissions))
	rm.HandleFunc("GET /api/v1/roles", s.requirePermission("account.view", s.handleListRoles))
	rm.HandleFunc("POST /api/v1/roles", s.requirePermission("account.edit", s.handleUpsertRole))
	rm.HandleFunc("PUT /api/v1/roles/{rid}", s.requirePermission("account.edit", s.handleUpsertRole))
	rm.HandleFunc("DELETE /api/v1/roles/{rid}", s.requirePermission("account.edit", s.handleDeleteRole))
	rm.HandleFunc("GET /api/v1/accounts", s.requirePermission("account.view", s.handleListAccounts))
	rm.HandleFunc("POST /api/v1/accounts", s.requirePermission("account.edit", s.handleSaveAccount))
	rm.HandleFunc("PUT /api/v1/accounts/{uid}", s.requirePermission("account.edit", s.handleSaveAccount))
	rm.HandleFunc("DELETE /api/v1/accounts/{uid}", s.requirePermission("account.edit", s.handleDeleteAccount))
	rm.HandleFunc("POST /api/v1/accounts/batch-volunteers", s.requirePermission("account.edit", s.handleBatchIssueVolunteers))
	rm.HandleFunc("POST /api/v1/accounts/batch-volunteers/pdf", s.requirePermission("account.edit", s.handleRenderVolunteerCardsPDF))
	rm.HandleFunc("GET /api/v1/accounts/{uid}/tokens", s.requirePermission("account.view", s.handleListUserAPITokens))
	rm.HandleFunc("POST /api/v1/accounts/{uid}/tokens", s.requirePermission("account.edit", s.handleCreateUserAPIToken))
	rm.HandleFunc("DELETE /api/v1/accounts/{uid}/tokens/{tid}", s.requirePermission("account.edit", s.handleRevokeUserAPIToken))
	rm.HandleFunc("GET /api/v1/oauth/zjyycoj/authorize", s.handleZJYYOAuthAuthorize)
	rm.HandleFunc("GET /api/v1/oauth/zjyycoj/callback", s.handleZJYYOAuthCallback)

	// 5. Contest Lifecycle, Config, Replay & Adapter Control
	rm.HandleFunc("GET /api/v1/contests", s.handleListContestsAdmin)
	rm.HandleFunc("POST /api/v1/contests", s.requirePermission("contest.create", s.handleUpsertContest))
	rm.HandleFunc("GET /api/v1/contests/{cid}", s.requirePermission("contest.view", s.handleGetContest))
	rm.HandleFunc("PUT /api/v1/contests/{cid}", s.requirePermission("contest.edit", s.handleUpdateContestConfig))
	rm.HandleFunc("POST /api/v1/contests/{cid}/adapter/start", s.requirePermission("contest.edit", s.handleStartAdapter))
	rm.HandleFunc("POST /api/v1/contests/{cid}/adapter/replay", s.requirePermission("contest.edit", s.handleStartReplay))
	rm.HandleFunc("GET /api/v1/contests/{cid}/upstream", s.requirePermission("contest.view", s.handleUpstreamState))
	rm.HandleFunc("PUT /api/v1/contests/{cid}/upstream", s.requirePermission("contest.edit", s.handleSaveUpstream))
	rm.HandleFunc("POST /api/v1/contests/{cid}/upstream/test", s.requirePermission("contest.edit", s.handleTestUpstream))
	rm.HandleFunc("POST /api/v1/contests/{cid}/upstream/timing", s.requirePermission("contest.edit", s.handleUpstreamTiming))
	rm.HandleFunc("POST /api/v1/contests/{cid}/upstream/stop", s.requirePermission("contest.edit", s.handleStopUpstream))
	rm.HandleFunc("POST /api/v1/contests/{cid}/upstream/replay", s.requirePermission("contest.edit", s.handleReplayUpload))
	rm.HandleFunc("POST /api/v1/contests/{cid}/upstream/teams/auto-match", s.requirePermission("contest.edit", s.handleAutoMatchTeams))
	rm.HandleFunc("PUT /api/v1/contests/{cid}/upstream/teams/{tid}", s.requirePermission("contest.edit", s.handleSetTeamMap))
	rm.HandleFunc("POST /api/v1/contests/{cid}/inherit", s.requirePermission("team.import", s.handleInheritContest))
	rm.HandleFunc("GET /api/v1/contests/{cid}/client-bootstrap", s.handleClientBootstrapConfig)
	rm.HandleFunc("GET /api/v1/contests/{cid}/client-admin-pin", s.requireAnyPermission([]string{"balloon.view", "print.view", "contest.edit"}, s.handleClientAdminPin))

	// 6. Registration, Teams, Organizations & Coach View
	rm.HandleFunc("GET /api/v1/contests/{cid}/teams", s.requirePermission("team.view", s.handleListContestTeams))
	rm.HandleFunc("POST /api/v1/contests/{cid}/teams", s.requirePermission("team.edit", s.handleSaveSingleTeam))
	rm.HandleFunc("POST /api/v1/contests/{cid}/teams/batch", s.requirePermission("team.import", s.handleBatchRegisterTeams))
	rm.HandleFunc("POST /api/v1/contests/{cid}/teams/import-csv", s.requirePermission("team.import", s.handleImportTeamsCSV))
	rm.HandleFunc("GET /api/v1/contests/{cid}/teams/upstream-mapping", s.requirePermission("team.view", s.handleExportUpstreamMapping))
	rm.HandleFunc("POST /api/v1/contests/{cid}/register", s.handlePublicSelfRegister)
	rm.HandleFunc("GET /api/v1/views/coach/{cid}/{orgId}", s.requirePermission("coach.view", s.handleCoachViewData))

	// 7. Vector Floorplan Rooms, Seats, Locate, Hot-Swap & Materials PDF (A4 Stickers / Passwords / Roster / Signin)
	rm.HandleFunc("GET /api/v1/rooms", s.handleListRooms) // 处理函数内要求登录并按机房范围过滤
	rm.HandleFunc("POST /api/v1/rooms/vector-batch", s.requirePermission("room.edit", s.handleGenerateVectorRoom))
	rm.HandleFunc("GET /api/v1/rooms/{rid}/vector", s.requirePermission("room.view", s.handleGetRoomVector))
	rm.HandleFunc("PUT /api/v1/rooms/{rid}/vector", s.requirePermission("room.edit", s.handleSaveRoomVector))
	rm.HandleFunc("PUT /api/v1/rooms/{rid}/enabled", s.requirePermission("room.edit", s.handleSetRoomEnabled))
	rm.HandleFunc("GET /api/v1/rooms/{rid}/bindings", s.requireAnyPermission([]string{"room.view", "device.view"}, s.handleExportRoomBindings))
	rm.HandleFunc("POST /api/v1/rooms/{rid}/bindings", s.requireAnyPermission([]string{"room.edit", "device.manage"}, s.handleImportRoomBindings))
	rm.HandleFunc("POST /api/v1/rooms/{rid}/images", s.requirePermission("room.edit", s.handleUploadRoomImage))
	rm.HandleFunc("DELETE /api/v1/rooms/{rid}", s.requirePermission("room.edit", s.handleDeleteRoom))
	rm.HandleFunc("GET /api/v1/contests/{cid}/seats", s.requireAnyPermission([]string{"room.view", "seat.assign", "seat.swap", "ticket.view", "proctor.wall"}, s.handleListContestSeats))
	rm.HandleFunc("POST /api/v1/contests/{cid}/seats/auto-assign", s.requirePermission("seat.assign", s.handleAutoAssignSeats))
	rm.HandleFunc("POST /api/v1/contests/{cid}/seats/hot-swap", s.requirePermission("seat.swap", s.handleHotSwapSeat))
	rm.HandleFunc("POST /api/v1/contests/{cid}/seats/rebind", s.requirePermission("seat.swap", s.handleSeatRebind))
	rm.HandleFunc("GET /api/v1/contests/{cid}/seats/locate", s.handleLocateSeat)
	rm.HandleFunc("GET /api/v1/contests/{cid}/portal", s.handlePublicPortal)
	rm.HandleFunc("GET /assets/", s.handleServeAssets)
	rm.HandleFunc("POST /api/v1/contests/{cid}/assets", s.requireAnyPermission([]string{"contest.edit", "team.edit"}, s.handleUploadContestAsset))
	rm.HandleFunc("GET /api/v1/contests/{cid}/setup-stats", s.requirePermission("contest.edit", s.handleContestSetupStats))
	rm.HandleFunc("GET /api/v1/contests/{cid}/rooms/{rid}/map", s.handlePublicRoomMap)
	rm.HandleFunc("GET /api/v1/contests/{cid}/materials/{kind}", s.requirePermission("team.view", s.handleRenderMaterialsPDF))
	// 可自定义打印模板：座位贴纸（物料）与代码打印封面
	rm.HandleFunc("GET /api/v1/contests/{cid}/print-templates/{kind}", s.requireAnyPermission([]string{"team.view", "print.manage", "balloon.manage"}, s.handleGetPrintTemplate))
	rm.HandleFunc("PUT /api/v1/contests/{cid}/print-templates/{kind}", s.requireAnyPermission([]string{"team.edit", "print.manage", "balloon.manage"}, s.handleSavePrintTemplate))
	rm.HandleFunc("DELETE /api/v1/contests/{cid}/print-templates/{kind}", s.requireAnyPermission([]string{"team.edit", "print.manage", "balloon.manage"}, s.handleResetPrintTemplate))
	rm.HandleFunc("POST /api/v1/contests/{cid}/print-templates/{kind}/preview", s.requireAnyPermission([]string{"team.view", "print.manage", "balloon.manage"}, s.handlePreviewPrintTemplate))
	rm.HandleFunc("GET /api/v1/contests/{cid}/registration/seats", s.handleListRegistrationSeats)
	rm.HandleFunc("POST /api/v1/contests/{cid}/registration/claim", s.handleClaimRegistrationSeat)

	// 8. Balloon Receipt System (Signoff Modes, Start/Pause, Reprint, Template Editor) & Code Print System
	rm.HandleFunc("GET /api/v1/contests/{cid}/balloons", s.requireAnyPermission([]string{"balloon.view", "balloon.deliver"}, s.handleListBalloons))
	rm.HandleFunc("POST /api/v1/contests/{cid}/balloons/pause", s.requirePermission("balloon.manage", s.handlePauseBalloonPrint))
	rm.HandleFunc("POST /api/v1/balloons/{id}/printed", s.requireAnyPermission([]string{"balloon.view", "balloon.deliver", "balloon.manage"}, s.handleMarkBalloonPrinted))
	rm.HandleFunc("POST /api/v1/balloons/{id}/delivered", s.requirePermission("balloon.deliver", s.handleMarkBalloonDelivered))
	rm.HandleFunc("POST /api/v1/balloons/{id}/reprint", s.requireAnyPermission([]string{"balloon.deliver", "balloon.manage"}, s.handleReprintBalloon))
	rm.HandleFunc("POST /api/v1/balloons/{id}/claim", s.requirePermission("balloon.deliver", s.handleClaimBalloon))
	rm.HandleFunc("POST /api/v1/balloons/{id}/assign", s.requirePermission("balloon.manage", s.handleAssignBalloon))
	rm.HandleFunc("POST /api/v1/balloons/{id}/fail", s.requirePermission("balloon.deliver", s.handleBalloonFail))
	rm.HandleFunc("GET /api/v1/balloons/{id}/receipt", s.requireAnyPermission([]string{"balloon.view", "balloon.deliver", "balloon.manage"}, s.handleBalloonReceipt))
	rm.HandleFunc("GET /api/v1/balloons/{id}/locate", s.requireAnyPermission([]string{"balloon.deliver", "balloon.view"}, s.handleBalloonLocate))
	rm.HandleFunc("POST /api/v1/balloons/{id}/undeliver", s.requireAnyPermission([]string{"balloon.deliver", "balloon.manage"}, s.handleUndeliverBalloon))
	rm.HandleFunc("GET /api/v1/contests/{cid}/balloons/board", s.requirePermission("balloon.view", s.handleBalloonBoard))
	rm.HandleFunc("GET /api/v1/contests/{cid}/balloons/riders", s.requirePermission("balloon.manage", s.handleBalloonRiders))
	rm.HandleFunc("PUT /api/v1/contests/{cid}/balloons/settings", s.requirePermission("balloon.manage", s.handleSaveBalloonSettings))
	rm.HandleFunc("GET /api/v1/contests/{cid}/balloons.csv", s.requirePermission("balloon.view", s.handleExportBalloonsCSV))
	rm.HandleFunc("GET /api/v1/contests/{cid}/receipt-template", s.handleGetReceiptTemplate)
	rm.HandleFunc("PUT /api/v1/contests/{cid}/receipt-template", s.requirePermission("balloon.manage", s.handleSaveReceiptTemplate))
	rm.HandleFunc("POST /api/v1/contests/{cid}/prints", s.handleSubmitCodePrint)
	rm.HandleFunc("GET /api/v1/contests/{cid}/device-status", s.handleExamDeviceStatus)
	rm.HandleFunc("GET /api/v1/contests/{cid}/prints", s.requireAnyPermission([]string{"print.view", "print.manage"}, s.handleListCodePrints))
	rm.HandleFunc("GET /api/v1/prints/{id}/pdf", s.handleGetPrintPDF)
	rm.HandleFunc("GET /api/v1/contests/{cid}/prints/board", s.requirePermission("print.view", s.handlePrintBoard))
	rm.HandleFunc("POST /api/v1/contests/{cid}/prints/{id}/reprint", s.requirePermission("print.manage", s.handleReprintCode))
	rm.HandleFunc("POST /api/v1/contests/{cid}/prints/{id}/cancel", s.requirePermission("print.manage", s.handleCancelCodePrint))
	rm.HandleFunc("PUT /api/v1/contests/{cid}/print-config", s.requirePermission("print.manage", s.handleSavePrintConfig))

	// 9. Photography — Seat-Indexed Upload, Freeze Top-Seed Shot Checklist & Ceremony Visual Mode
	rm.HandleFunc("GET /api/v1/contests/{cid}/photos/checklist", s.handlePhotoChecklist)
	rm.HandleFunc("POST /api/v1/contests/{cid}/photos", s.requirePermission("photo.upload", s.handleUploadTeamPhoto))
	rm.HandleFunc("PUT /api/v1/contests/{cid}/visual-mode", s.requirePermission("screen.control", s.handleSetResolverVisualMode))

	// 10. Proctor View, 7-Stage Checkin, Super-Password Self-Learning, Anti-Cheat, Helpdesk & Broadcast
	rm.HandleFunc("POST /api/v1/contests/{cid}/checkin/advance", s.handleAdvanceCheckin)
	rm.HandleFunc("POST /api/v1/proctor/verify-super-pass", s.handleVerifySuperPass)
	rm.HandleFunc("GET /api/v1/proctor/maintenance-pin-meta", s.handleGetMaintenancePinMeta)
	rm.HandleFunc("GET /api/v1/system/maintenance-pin", s.requireAnyPermission([]string{"system.view", "distribution.manage", "policy.edit", "contest.edit", "balloon.view", "print.view"}, s.handleGetGlobalMaintenancePin))
	rm.HandleFunc("PUT /api/v1/system/maintenance-pin", s.requireAnyPermission([]string{"distribution.manage", "policy.edit", "contest.edit"}, s.handleSetGlobalMaintenancePin))
	rm.HandleFunc("GET /api/v1/contests/{cid}/learning/samples", s.requirePermission("policy.view", s.handleListLearningSamples))
	rm.HandleFunc("POST /api/v1/contests/{cid}/learning/samples", s.handleIngestLearningSamples)
	rm.HandleFunc("POST /api/v1/contests/{cid}/learning/tag", s.requirePermission("policy.edit", s.handleTagLearningSamplesP2))
	rm.HandleFunc("POST /api/v1/contests/{cid}/learning/control", s.requirePermission("policy.edit", s.handleControlSelfLearning))
	rm.HandleFunc("GET /api/v1/contests/{cid}/policy/overview", s.requirePermission("policy.view", s.handlePolicyOverview))
	rm.HandleFunc("GET /api/v1/contests/{cid}/policy/export", s.requirePermission("policy.view", s.handleExportExamPolicy))
	rm.HandleFunc("POST /api/v1/contests/{cid}/policy/import", s.requirePermission("policy.edit", s.handleImportExamPolicy))
	rm.HandleFunc("GET /api/v1/contests/{cid}/policy/history", s.requirePermission("policy.view", s.handlePolicyHistory))
	rm.HandleFunc("GET /api/v1/contests/{cid}/policy/rules", s.requirePermission("policy.view", s.handleListPolicyRules))
	rm.HandleFunc("POST /api/v1/contests/{cid}/policy/rules", s.requirePermission("policy.edit", s.handleSavePolicyRule))
	rm.HandleFunc("PUT /api/v1/contests/{cid}/policy/rules/{rid}", s.requirePermission("policy.edit", s.handleSavePolicyRule))
	rm.HandleFunc("DELETE /api/v1/contests/{cid}/policy/rules/{rid}", s.requirePermission("policy.edit", s.handleDeletePolicyRule))
	rm.HandleFunc("DELETE /api/v1/contests/{cid}/network-policy", s.requirePermission("policy.edit", s.handleDeleteRoomNetworkPolicy))
	rm.HandleFunc("GET /api/v1/contests/{cid}/proctor/alerts", s.requirePermission("alert.view", s.handleListAlerts))
	rm.HandleFunc("POST /api/v1/contests/{cid}/proctor/offline-flush", s.handleFlushOfflineAlerts)
	rm.HandleFunc("GET /api/v1/contests/{cid}/network-policy", s.requireAnyPermission([]string{"policy.view", "policy.edit"}, s.handleGetNetworkPolicy))
	rm.HandleFunc("PUT /api/v1/contests/{cid}/network-policy", s.requirePermission("policy.edit", s.handleSaveNetworkPolicyP2))
	rm.HandleFunc("GET /api/v1/contests/{cid}/network-policy/presets", s.requireAnyPermission([]string{"policy.view", "policy.edit"}, s.handleListNetworkPresets))
	rm.HandleFunc("POST /api/v1/contests/{cid}/network-policy/presets", s.requirePermission("policy.edit", s.handleSaveNetworkPreset))
	rm.HandleFunc("PUT /api/v1/contests/{cid}/network-policy/presets/{pid}", s.requirePermission("policy.edit", s.handleSaveNetworkPreset))
	rm.HandleFunc("DELETE /api/v1/contests/{cid}/network-policy/presets/{pid}", s.requirePermission("policy.edit", s.handleDeleteNetworkPreset))
	rm.HandleFunc("POST /api/v1/contests/{cid}/network-policy/presets/{pid}/apply", s.requirePermission("policy.edit", s.handleApplyNetworkPreset))
	rm.HandleFunc("POST /api/v1/contests/{cid}/helpdesk", s.handleCreateTicket)
	rm.HandleFunc("GET /api/v1/contests/{cid}/helpdesk", s.requirePermission("ticket.view", s.handleListTickets))
	rm.HandleFunc("POST /api/v1/contests/{cid}/helpdesk/{id}/resolve", s.requirePermission("ticket.handle", s.handleResolveTicket))
	rm.HandleFunc("POST /api/v1/contests/{cid}/broadcasts", s.requireAnyPermission([]string{"broadcast.send.room", "broadcast.send.all"}, s.handleCreateBroadcastV2))
	rm.HandleFunc("GET /api/v1/contests/{cid}/broadcasts", s.handleListBroadcastsV2)

	// 11. Device List & QR/Barcode Scan-to-Act Loop (commands: section 13 /devices/commands)
	rm.HandleFunc("GET /api/v1/devices", s.requirePermission("device.view", s.handleListDevices))
	rm.HandleFunc("GET /api/v1/contests/{cid}/devices/board", s.requirePermission("device.view", s.handleDeviceBoard))
	rm.HandleFunc("GET /api/v1/contests/{cid}/devices.csv", s.requirePermission("device.view", s.handleExportDevicesCSV))
	rm.HandleFunc("GET /api/v1/contests/{cid}/devices/{id}", s.requirePermission("device.view", s.handleDeviceDetail))
	rm.HandleFunc("POST /api/v1/staff/scan/resolve", s.requireAnyPermission([]string{"balloon.deliver", "proctor.wall", "seat.swap", "photo.upload"}, s.handleScanResolve))
	rm.HandleFunc("POST /api/v1/staff/scan/action", s.requireAnyPermission([]string{"balloon.deliver", "proctor.wall", "seat.swap"}, s.handleScanAction))

	// 12. Awards, Ceremony Slides, Certificates, Command Center BigScreen, Downloads & P2P CAS, Excel Export
	rm.HandleFunc("POST /api/v1/contests/{cid}/awards/compute", s.requirePermission("award.edit", s.handleComputeAwards))
	rm.HandleFunc("PUT /api/v1/contests/{cid}/awards", s.requirePermission("award.edit", s.handleSaveManualAwards))
	rm.HandleFunc("GET /api/v1/contests/{cid}/awards/state", s.requirePermission("award.view", s.handleAwardState))
	rm.HandleFunc("POST /api/v1/contests/{cid}/awards/preview", s.requirePermission("award.view", s.handleAwardPreview))
	rm.HandleFunc("PUT /api/v1/contests/{cid}/awards/draft", s.requirePermission("award.edit", s.handleAwardDraft))
	rm.HandleFunc("POST /api/v1/contests/{cid}/awards/publish", s.requirePermission("award.edit", s.handleAwardPublish))
	rm.HandleFunc("POST /api/v1/contests/{cid}/awards/revoke", s.requirePermission("award.edit", s.handleAwardRevoke))
	rm.HandleFunc("GET /api/v1/contests/{cid}/awards/history", s.requirePermission("award.view", s.handleAwardHistory))
	rm.HandleFunc("GET /api/v1/contests/{cid}/award-pools", s.requirePermission("award.view", s.handleAwardPools))
	rm.HandleFunc("POST /api/v1/contests/{cid}/award-pools", s.requirePermission("award.edit", s.handleAwardPools))
	rm.HandleFunc("GET /api/v1/contests/{cid}/ceremony/slides", s.requirePermission("screen.control", s.handleGetCeremonySlides))
	rm.HandleFunc("GET /api/v1/contests/{cid}/certificates", s.requirePermission("award.view", s.handleCertList))
	rm.HandleFunc("GET /api/v1/contests/{cid}/certificates/overview", s.requirePermission("award.view", s.handleCertOverview))
	rm.HandleFunc("PUT /api/v1/contests/{cid}/certificates/config", s.requirePermission("cert.issue", s.handleSaveCertConfig))
	rm.HandleFunc("GET /api/v1/contests/{cid}/certificates/preview.pdf", s.requirePermission("award.view", s.handleCertPreview))
	rm.HandleFunc("GET /api/v1/contests/{cid}/certificates/zip", s.requirePermission("award.view", s.handleCertZip))
	rm.HandleFunc("GET /api/v1/contests/{cid}/certificates/{code}/pdf", s.requirePermission("award.view", s.handleCertPDF))
	rm.HandleFunc("POST /api/v1/contests/{cid}/certificates/issue", s.requirePermission("cert.issue", s.handleIssueCertificatesP3))
	rm.HandleFunc("POST /api/v1/contests/{cid}/certificates/{code}/revoke", s.requirePermission("cert.issue", s.handleRevokeCertificateP3))
	rm.HandleFunc("GET /api/v1/verify/certificate/{code}", s.handleVerifyCertificate)
	rm.HandleFunc("GET /api/v1/downloads/catalog", s.handleDownloadsCatalog)
	rm.HandleFunc("GET /api/v1/downloads/bundle/{appId}", s.handleDownloadBundleZip)
	rm.HandleFunc("POST /api/v1/downloads/bundle/{appId}", s.handleDownloadBundleZip)
	rm.HandleFunc("GET /api/v1/p2p/manifests/{appId}", s.handleGetP2PManifest)
	rm.HandleFunc("POST /api/v1/p2p/peers/announce", s.handleP2PAnnounce)
	rm.HandleFunc("GET /api/v1/distribution", s.requirePermission("distribution.manage", s.handleDistributionState))
	rm.HandleFunc("POST /api/v1/distribution/{appId}/releases", s.requirePermission("distribution.manage", s.handlePublishRelease))
	rm.HandleFunc("POST /api/v1/distribution/{appId}/releases/{version}/promote", s.requirePermission("distribution.manage", s.handlePromoteRelease))
	rm.HandleFunc("GET /api/v1/p2p/chunks/{sha256}", s.handleDownloadP2PChunk)
	rm.HandleFunc("GET /api/v1/contests/{cid}/export/{resource}", s.requirePermission("export.data", s.handleExportData))
	rm.HandleFunc("POST /api/v1/export/xlsx", s.handleRenderXLSX)
	rm.HandleFunc("GET /api/v1/contests/{cid}/export-summary", s.requirePermission("export.data", s.handleExportSummary))

	// 13. v2.1 Redesign Console Core, Video Relay, Schools/Groups/Media/Archives & Screen Pairing
	rm.HandleFunc("GET /api/v1/contests/{cid}/overview", s.requirePermission("overview.view", s.handleContestOverview))
	rm.HandleFunc("GET /api/v1/contests/{cid}/readiness", s.requirePermission("contest.view", s.handleContestReadiness))
	rm.HandleFunc("POST /api/v1/contests/{cid}/readiness/command-check", s.requireAnyPermission(deviceCommandPermissions, s.handleReadinessCommandCheck))
	rm.HandleFunc("POST /api/v1/contests/{cid}/stage/next", s.requirePermission("schedule.control", s.handleAdvanceNextStage))
	rm.HandleFunc("POST /api/v1/contests/{cid}/stage/pause", s.requirePermission("schedule.emergency", s.handlePauseOrResumeContest(true)))
	rm.HandleFunc("POST /api/v1/contests/{cid}/stage/resume", s.requirePermission("schedule.emergency", s.handlePauseOrResumeContest(false)))
	rm.HandleFunc("POST /api/v1/contests/{cid}/stage/extend", s.requirePermission("schedule.control", s.handleExtendContest))
	rm.HandleFunc("POST /api/v1/contests/{cid}/stage/registration", s.requirePermission("schedule.control", s.handleToggleSeatRegistration))
	rm.HandleFunc("GET /api/v1/contests/{cid}/schedule/logs", s.requirePermission("schedule.view", s.handleListScheduleLogs))
	rm.HandleFunc("GET /api/v1/contests/{cid}/schedule/board", s.requirePermission("schedule.view", s.handleScheduleBoard))
	rm.HandleFunc("PUT /api/v1/contests/{cid}/schedule/mode", s.requirePermission("schedule.control", s.handleSetControlMode))

	rm.HandleFunc("GET /api/v1/contests/{cid}/rooms/{rid}/seat-states", s.requirePermission("proctor.wall", s.handleRoomSeatStates))
	rm.HandleFunc("GET /api/v1/contests/{cid}/seat-states", s.requirePermission("proctor.wall", s.handleScopedSeatStates))
	rm.HandleFunc("POST /api/v1/contests/{cid}/proctor/alerts/{id}/triage", s.requirePermission("alert.triage", s.handleAlertTriage))
	rm.HandleFunc("POST /api/v1/contests/{cid}/proctor/alerts/{id}/verdict", s.requirePermission("alert.verdict", s.handleAlertVerdict))
	rm.HandleFunc("POST /api/v1/contests/{cid}/proctor/alerts/{id}/revoke", s.requirePermission("contest.edit", s.handleAlertRevokeVerdict))
	rm.HandleFunc("GET /api/v1/contests/{cid}/proctor/alerts/board", s.requirePermission("alert.view", s.handleListAlertsV2))
	rm.HandleFunc("GET /api/v1/contests/{cid}/proctor/alerts.csv", s.requirePermission("alert.view", s.handleExportAlertsCSV))
	rm.HandleFunc("POST /api/v1/contests/{cid}/proctor/alerts/{id}/remind", s.requirePermission("alert.triage", s.handleAlertRemind))
	rm.HandleFunc("POST /api/v1/contests/{cid}/proctor/alerts/{id}/undo", s.requirePermission("alert.triage", s.handleAlertUndoTriage))

	rm.HandleFunc("GET /api/v1/contests/{cid}/teams/{tid}/dossier", s.requirePermission("dossier.view", s.handleTeamDossier))
	rm.HandleFunc("GET /api/v1/contests/{cid}/teams/{tid}/timeline", s.requirePermission("dossier.view", s.handleTeamTimeline))
	rm.HandleFunc("POST /api/v1/contests/{cid}/teams/{tid}/notes", s.requirePermission("alert.triage", s.handleAddTeamNote))
	rm.HandleFunc("GET /api/v1/contests/{cid}/teams/{tid}/dossier.pdf", s.requirePermission("dossier.view", s.handleExportTeamDossierPDF))

	rm.HandleFunc("POST /api/v1/devices/commands", s.requireAnyPermission(deviceCommandPermissions, s.handleBatchDeviceCommands))
	rm.HandleFunc("GET /api/v1/devices/commands", s.requirePermission("device.view", s.handleListDeviceCommands))
	rm.HandleFunc("POST /api/v1/devices/{id}/credential/reset", s.requirePermission("device.command.danger", s.handleResetDeviceCredential))
	rm.HandleFunc("GET /api/v1/devices/commands/{id}/receipts", s.requirePermission("device.view", s.handleGetCommandReceipts))
	rm.HandleFunc("GET /api/v1/devices/commands/{id}/screenshots/{clientId}", s.requirePermission("device.view", s.handleGetCommandScreenshot))
	rm.HandleFunc("POST /api/v1/media/screenshot/{cid}/{clientId}", s.handleUploadScreenshot)
	rm.HandleFunc("POST /api/v1/devices/commands/{id}/retry", s.requireAnyPermission(deviceCommandPermissions, s.handleRetryCommandFailed))

	rm.HandleFunc("POST /api/v1/contests/{cid}/helpdesk/{id}/accept", s.requirePermission("ticket.handle", s.handleAcceptTicket))
	rm.HandleFunc("POST /api/v1/contests/{cid}/helpdesk/{id}/release", s.requirePermission("ticket.handle", s.handleReleaseTicket))
	rm.HandleFunc("POST /api/v1/contests/{cid}/helpdesk/{id}/transfer", s.requirePermission("ticket.handle", s.handleTransferTicket))
	rm.HandleFunc("POST /api/v1/contests/{cid}/helpdesk/{id}/cancel", s.handleCancelTicketByStudent)
	rm.HandleFunc("GET /api/v1/contests/{cid}/helpdesk/{id}/messages", s.handleTicketMessages)
	rm.HandleFunc("POST /api/v1/contests/{cid}/helpdesk/{id}/messages", s.handleTicketMessages)
	rm.HandleFunc("GET /api/v1/contests/{cid}/helpdesk/board", s.requirePermission("ticket.view", s.handleTicketBoard))
	rm.HandleFunc("GET /api/v1/contests/{cid}/helpdesk/{id}/assignees", s.requirePermission("ticket.handle", s.handleTicketAssignees))
	rm.HandleFunc("POST /api/v1/contests/{cid}/helpdesk/{id}/complete", s.requirePermission("ticket.handle", s.handleCompleteTicket))

	rm.HandleFunc("POST /api/v1/contests/{cid}/broadcasts/{id}/ack", s.handleBroadcastAckV2)
	rm.HandleFunc("GET /api/v1/contests/{cid}/broadcasts/{id}/receipts", s.requirePermission("contest.view", s.handleBroadcastReceiptsV2))

	rm.HandleFunc("POST /api/v1/media/push/{cid}/{clientId}/{file}", s.handlePushVideoSegment)
	rm.HandleFunc("POST /api/v1/media/backfill/{cid}/{clientId}/{recId}/{file}", s.handleBackfillVideoSegment)
	rm.HandleFunc("GET /api/v1/contests/{cid}/live/{seatId}", s.handleGetLiveStreamInfo)
	rm.HandleFunc("GET /api/v1/media/watch/{sig}/{rest...}", s.handleWatchSignedMedia)
	rm.HandleFunc("GET /api/v1/contests/{cid}/teams/{tid}/recordings", s.requirePermission("dossier.video", s.handleListTeamRecordings))
	rm.HandleFunc("POST /api/v1/contests/{cid}/teams/{tid}/recordings/manual", s.requirePermission("alert.triage", s.handleManualRecordingStart))
	rm.HandleFunc("POST /api/v1/contests/{cid}/teams/{tid}/recordings/{rid}", s.requirePermission("alert.triage", s.handleExtendOrStopRecording))
	rm.HandleFunc("GET /api/v1/contests/{cid}/teams/{tid}/recordings/{rid}/export", s.requirePermission("dossier.video", s.handleExportRecording))
	rm.HandleFunc("DELETE /api/v1/contests/{cid}/teams/{tid}/recordings/{rid}", s.requirePermission("contest.edit", s.handleDeleteRecording))

	rm.HandleFunc("GET /api/v1/institutions", s.requirePermission("team.view", s.handleInstitutions))
	rm.HandleFunc("POST /api/v1/institutions", s.requirePermission("team.edit", s.handleInstitutions))
	rm.HandleFunc("GET /api/v1/contests/{cid}/orgs", s.requirePermission("team.view", s.handleContestOrgs))
	rm.HandleFunc("POST /api/v1/contests/{cid}/orgs", s.requirePermission("team.edit", s.handleContestOrgs))
	rm.HandleFunc("POST /api/v1/contests/{cid}/orgs/import-library", s.requirePermission("team.edit", s.handleImportOrgsFromLibrary))
	rm.HandleFunc("DELETE /api/v1/contests/{cid}/orgs/{oid}", s.requirePermission("team.edit", s.handleDeleteOrg))
	rm.HandleFunc("POST /api/v1/contests/{cid}/orgs/merge", s.requirePermission("team.edit", s.handleMergeOrgs))
	rm.HandleFunc("POST /api/v1/contests/{cid}/orgs/batch-logos", s.requirePermission("team.edit", s.handleBatchOrgLogos))

	rm.HandleFunc("GET /api/v1/contests/{cid}/group-dimensions", s.requirePermission("contest.view", s.handleGroupDimensions))
	rm.HandleFunc("POST /api/v1/contests/{cid}/group-dimensions", s.requirePermission("contest.edit", s.handleGroupDimensions))
	rm.HandleFunc("DELETE /api/v1/contests/{cid}/group-dimensions", s.requirePermission("contest.edit", s.handleGroupDimensions))
	rm.HandleFunc("GET /api/v1/contests/{cid}/team-scopes", s.requirePermission("contest.view", s.handleTeamScopes))
	rm.HandleFunc("POST /api/v1/contests/{cid}/team-scopes", s.requirePermission("contest.edit", s.handleTeamScopes))
	rm.HandleFunc("DELETE /api/v1/contests/{cid}/team-scopes/{sid}", s.requirePermission("contest.edit", s.handleDeleteTeamScope))
	rm.HandleFunc("PUT /api/v1/contests/{cid}/teams/batch-groups", s.requirePermission("team.edit", s.handleBatchTeamGroups))

	rm.HandleFunc("POST /api/v1/contests/{cid}/teams/import/preview", s.requirePermission("team.import", s.handleTeamsImportPreviewOrCommit(false)))
	rm.HandleFunc("POST /api/v1/contests/{cid}/teams/import/commit", s.requirePermission("team.import", s.handleTeamsImportPreviewOrCommit(true)))
	rm.HandleFunc("POST /api/v1/contests/{cid}/teams/import/parse", s.requirePermission("team.import", s.handleTeamsImportParse))
	rm.HandleFunc("GET /api/v1/contests/{cid}/teams/import/template", s.requirePermission("team.import", s.handleTeamsImportTemplate))
	rm.HandleFunc("POST /api/v1/contests/{cid}/teams/copy-from", s.requirePermission("team.import", s.handleCopyTeamsFrom))
	rm.HandleFunc("DELETE /api/v1/contests/{cid}/teams/{tid}", s.requirePermission("team.edit", s.handleDeleteTeam))
	rm.HandleFunc("POST /api/v1/contests/{cid}/teams/batch-action", s.requireAnyPermission([]string{"team.edit", "seat.assign"}, s.handleBatchTeamAction))
	rm.HandleFunc("POST /api/v1/contests/{cid}/teams/approve", s.requirePermission("team.approve", s.handleApproveOrRejectTeams))
	rm.HandleFunc("POST /api/v1/contests/{cid}/seats/plan", s.requirePermission("seat.assign", s.handleSeatingPlanPreview))
	rm.HandleFunc("POST /api/v1/contests/{cid}/seats/plan/{pid}/apply", s.requirePermission("seat.assign", s.handleSeatingPlanApply))
	rm.HandleFunc("POST /api/v1/contests/{cid}/seats/sync-spares", s.requirePermission("seat.assign", s.handleSyncSpareSeats))
	rm.HandleFunc("GET /api/v1/contests/{cid}/seats/unassigned", s.requireAnyPermission([]string{"room.view", "seat.assign", "seat.swap"}, s.handleListUnassignedTeams))
	rm.HandleFunc("POST /api/v1/contests/{cid}/seats/manual", s.requireAnyPermission([]string{"seat.assign", "seat.swap"}, s.handleManualSeatAction))
	rm.HandleFunc("POST /api/v1/contests/{cid}/seats/undo", s.requirePermission("seat.assign", s.handleSeatingUndo))
	rm.HandleFunc("GET /api/v1/contests/{cid}/seats/undo", s.requirePermission("seat.assign", s.handleSeatingUndoState))
	rm.HandleFunc("GET /api/v1/contests/{cid}/materials-status", s.requirePermission("team.view", s.handleMaterialsStatus))
	rm.HandleFunc("POST /api/v1/contests/{cid}/materials-status", s.requirePermission("team.view", s.handleMaterialsStatus))

	rm.HandleFunc("GET /api/v1/contests/{cid}/media/photos", s.requirePermission("photo.upload", s.handleMediaPhotos))
	rm.HandleFunc("PUT /api/v1/contests/{cid}/media/photos/{pid}", s.requirePermission("photo.review", s.handleUpdateMediaPhoto))
	rm.HandleFunc("GET /api/v1/contests/{cid}/media/team-coverage", s.requireAnyPermission([]string{"photo.upload", "photo.review", "team.view"}, s.handleMediaTeamCoverage))
	rm.HandleFunc("GET /api/v1/contests/{cid}/media/photo-live", s.requireAnyPermission([]string{"photo.upload", "photo.review", "archive.publish"}, s.handlePhotoLiveConfig))
	rm.HandleFunc("PUT /api/v1/contests/{cid}/media/photo-live", s.requireAnyPermission([]string{"photo.review", "archive.publish"}, s.handlePhotoLiveConfig))
	rm.HandleFunc("POST /api/v1/contests/{cid}/media/photos/live", s.requireAnyPermission([]string{"photo.review", "archive.publish"}, s.handlePhotoLiveBatch))
	rm.HandleFunc("GET /api/v1/contests/{cid}/photo-live", s.handlePublicPhotoLive)
	rm.HandleFunc("GET /api/v1/contests/{cid}/media/albums", s.requirePermission("photo.review", s.handleMediaAlbums))
	rm.HandleFunc("POST /api/v1/contests/{cid}/media/albums", s.requirePermission("photo.review", s.handleMediaAlbums))
	rm.HandleFunc("GET /api/v1/contests/{cid}/archive", s.requirePermission("contest.view", s.handleContestArchiveConfig))
	rm.HandleFunc("PUT /api/v1/contests/{cid}/archive", s.requirePermission("archive.publish", s.handleContestArchiveConfig))
	rm.HandleFunc("GET /api/v1/public/archive/{slug}", s.handlePublicArchiveP3)
	rm.HandleFunc("GET /api/v1/contests/{cid}/archive/preview", s.requirePermission("contest.view", s.handleArchivePreview))
	rm.HandleFunc("POST /api/v1/contests/{cid}/media/upload", s.requirePermission("photo.upload", s.handleMediaUpload))
	rm.HandleFunc("GET /api/v1/contests/{cid}/media/award-photos", s.requirePermission("photo.upload", s.handleAwardPhotos))
	rm.HandleFunc("GET /api/v1/contests/{cid}/media/counts", s.requirePermission("photo.upload", s.handleMediaCounts))
	rm.HandleFunc("POST /api/v1/contests/{cid}/media/requests", s.requirePermission("photo.review", s.handlePhotoRequest))
	rm.HandleFunc("DELETE /api/v1/contests/{cid}/media/photos/{pid}", s.requirePermission("photo.review", s.handleDeleteMediaPhoto))
	rm.HandleFunc("DELETE /api/v1/contests/{cid}/media/albums/{aid}", s.requirePermission("photo.review", s.handleDeleteAlbum))
	rm.HandleFunc("POST /api/v1/public/archive/{slug}/takedown", s.handleSubmitTakedownRequest)
	rm.HandleFunc("GET /api/v1/contests/{cid}/archive/takedowns", s.requirePermission("archive.publish", s.handleManageTakedownRequests))
	rm.HandleFunc("POST /api/v1/contests/{cid}/archive/takedowns", s.requirePermission("archive.publish", s.handleManageTakedownRequests))

	rm.HandleFunc("GET /api/v1/contests/{cid}/screen/venue", s.handleVenueScreen)
	rm.HandleFunc("GET /api/v1/contests/{cid}/screen/balloon-map", s.handleVenueBalloonMap)
	rm.HandleFunc("GET /api/v1/contests/{cid}/screen/resolver", s.handleScreenResolver)
	rm.HandleFunc("GET /api/v1/contests/{cid}/screen/ceremony", s.handleScreenCeremony)
	rm.HandleFunc("GET /api/v1/contests/{cid}/ceremony/state", s.requirePermission("screen.control", s.handleCeremonyState))
	rm.HandleFunc("POST /api/v1/contests/{cid}/ceremony/resolver", s.requirePermission("screen.control", s.handleCeremonyResolver))
	rm.HandleFunc("POST /api/v1/contests/{cid}/ceremony/awards", s.requirePermission("screen.control", s.handleCeremonyAwards))
	rm.HandleFunc("PUT /api/v1/contests/{cid}/ceremony/effects", s.requirePermission("screen.control", s.handleCeremonyEffects))
	rm.HandleFunc("POST /api/v1/contests/{cid}/ceremony/message", s.requirePermission("screen.control", s.handleCeremonyMessage))
	rm.HandleFunc("GET /api/v1/contests/{cid}/screen/command", s.screenOrPermission([]string{"overview.view", "proctor.wall", "screen.control"}, s.handleCommandScreen))
	rm.HandleFunc("POST /api/v1/screens/register", s.handleRegisterUnpairedScreen)
	rm.HandleFunc("GET /api/v1/screens/poll/{id}", s.handlePollScreenState)
	rm.HandleFunc("POST /api/v1/screens/{id}/self-unpair", s.handleScreenSelfUnpair)
	rm.HandleFunc("POST /api/v1/screens/pair", s.requirePermission("screen.control", s.handlePairScreenByCode))
	rm.HandleFunc("GET /api/v1/contests/{cid}/screens", s.requirePermission("screen.control", s.handleListPairedScreens))
	rm.HandleFunc("PUT /api/v1/screens/{id}/scene", s.requirePermission("screen.control", s.handleSetScreenScene))
	rm.HandleFunc("DELETE /api/v1/screens/{id}", s.requirePermission("screen.control", s.handleUnpairScreen))
	rm.HandleFunc("GET /api/v1/contests/{cid}/screen-control", s.requirePermission("screen.control", s.handleScreenControl))
	rm.HandleFunc("GET /api/v1/contests/{cid}/screen/sources", s.requirePermission("screen.control", s.handleVenueSources))
	rm.HandleFunc("POST /api/v1/contests/{cid}/screen-groups", s.requirePermission("screen.control", s.handleSaveScreenGroup))
	rm.HandleFunc("PUT /api/v1/contests/{cid}/screen-groups/{gid}", s.requirePermission("screen.control", s.handleSaveScreenGroup))
	rm.HandleFunc("DELETE /api/v1/contests/{cid}/screen-groups/{gid}", s.requirePermission("screen.control", s.handleDeleteScreenGroup))
	rm.HandleFunc("POST /api/v1/contests/{cid}/screen-groups/action", s.requirePermission("screen.control", s.handleScreenGroupAction))
	rm.HandleFunc("PUT /api/v1/contests/{cid}/screen-emergency", s.requirePermission("screen.control", s.handleScreenEmergency))
	rm.HandleFunc("PUT /api/v1/contests/{cid}/screens/{id}", s.requirePermission("screen.control", s.handleUpdateScreen))
	rm.HandleFunc("POST /api/v1/contests/{cid}/screen-assets", s.requirePermission("screen.control", s.handleUploadScreenAsset))
	rm.HandleFunc("PUT /api/v1/contests/{cid}/screen-assets/{aid}", s.requirePermission("screen.control", s.handleUpdateScreenAsset))
	rm.HandleFunc("DELETE /api/v1/contests/{cid}/screen-assets/{aid}", s.requirePermission("screen.control", s.handleDeleteScreenAsset))

	rm.HandleFunc("GET /api/v1/contests/{cid}/integrations/accounts", s.requirePermission("integration.manage", s.handleIntegrationAccounts))
	rm.HandleFunc("POST /api/v1/contests/{cid}/integrations/accounts", s.requirePermission("integration.manage", s.handleIntegrationAccounts))
	rm.HandleFunc("DELETE /api/v1/contests/{cid}/integrations/accounts", s.requirePermission("integration.manage", s.handleIntegrationAccounts))
	rm.HandleFunc("GET /api/v1/contests/{cid}/integrations/overview", s.requirePermission("integration.manage", s.handleIntegrationOverview))
	rm.HandleFunc("PUT /api/v1/contests/{cid}/integrations/accounts/{aid}", s.requirePermission("integration.manage", s.handleUpdateToolAccount))
	rm.HandleFunc("POST /api/v1/contests/{cid}/integrations/accounts/{aid}/reset", s.requirePermission("integration.manage", s.handleResetToolAccount))
	rm.HandleFunc("GET /api/v1/contests/{cid}/integrations/logs", s.requirePermission("integration.manage", s.handleIntegrationLogs))
	rm.HandleFunc("POST /api/v1/contests/{cid}/integrations/presentation", s.requirePermission("integration.manage", s.handlePresentationPush))
	rm.HandleFunc("GET /api/v1/contests/{cid}/integrations/commentary-pack", s.requirePermission("integration.manage", s.handleCommentaryPack))
	rm.HandleFunc("GET /api/v1/contests/{cid}/integrations/resolver-check", s.requirePermission("integration.manage", s.handleResolverReadinessCheck))

	rm.HandleFunc("GET /api/v1/audit", s.requirePermission("audit.view", s.handleListAuditV2))
	rm.HandleFunc("GET /api/v1/system/overview", s.requirePermission("system.view", s.handleSystemOverview))
}

func (s *Server) WithCORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type, X-Machine-FP")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) requireStaff(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		_, role := s.CDS.ResolveCaller(r)
		if !cds.IsPrivilegedRole(role) {
			respondJSON(w, http.StatusUnauthorized, map[string]string{"error": "需要授权工作人员 Token 或管理员凭据"})
			return
		}
		next(w, r)
	}
}

func (s *Server) handleTimeSync(w http.ResponseWriter, _ *http.Request) {
	now := s.NTP.Now()
	respondJSON(w, http.StatusOK, map[string]interface{}{
		"server_time_ms":  now.UnixMilli(),
		"server_time_iso": now.Format(time.RFC3339Nano),
		"ntp_status":      s.NTP.Status(),
	})
}

func (s *Server) handleSystemDBStatus(w http.ResponseWriter, _ *http.Request) {
	respondJSON(w, http.StatusOK, s.Store.HealthStatus())
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Username string `json:"username"`
		Password string `json:"password"`
		AppID    string `json:"app_id"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	if d := loginLockedFor(req.Username); d > 0 {
		respondLoginLocked(w, d)
		return
	}
	var id, role, cid, orgID, teamID, roomsRaw, tok, dname string
	err := s.Store.DB.QueryRow(`
		SELECT id, role, contest_id, org_id, team_id, room_scopes, api_token, display_name
		FROM portal_users WHERE username = ? AND password_hash = ?
	`, req.Username, storage.HashPassword(req.Password)).Scan(&id, &role, &cid, &orgID, &teamID, &roomsRaw, &tok, &dname)
	if err != nil {
		// If worker app_id is requested, NEVER allow team-table fallback!
		if req.AppID != "" {
			if spec, ok := GetWorkerAppSpec(req.AppID); ok && spec.RequiresWorkerAuth {
				respondLoginFailed(w, req.Username, "工作机账号或密码错误")
				return
			}
		}
		// Also check team portal credentials directly in teams table
		var tContest, tID, tName, tOrg string
		err2 := s.Store.DB.QueryRow(`
			SELECT contest_id, id, name, org_id FROM teams
			WHERE (oj_username = ? OR id = ?) AND (team_portal_pass = ? OR oj_password = ?) AND ? != ''
		`, req.Username, req.Username, req.Password, req.Password, req.Password).Scan(&tContest, &tID, &tName, &tOrg)
		if err2 != nil {
			respondLoginFailed(w, req.Username, "账号或密码不正确")
			return
		}
		loginSucceeded(req.Username)
		respondJSON(w, http.StatusOK, map[string]interface{}{
			"username":     req.Username,
			"role":         "team",
			"contest_id":   tContest,
			"team_id":      tID,
			"org_id":       tOrg,
			"display_name": tName,
			"token":        "tok_public_default_2026",
		})
		return
	}
	if req.AppID != "" && !RoleAllowedForWorkerApp(role, req.AppID) {
		respondJSON(w, http.StatusForbidden, map[string]string{"error": fmt.Sprintf("当前账号角色 (%s) 无权启动工作机 %s", role, req.AppID)})
		return
	}
	loginSucceeded(req.Username)
	var scopes []string
	_ = json.Unmarshal([]byte(roomsRaw), &scopes)
	_, _ = s.Store.DB.Exec(`UPDATE portal_users SET last_login_at = ? WHERE id = ?`, time.Now().Format(time.RFC3339), id)
	subj := s.Store.ResolveSubject(req.Username, cid)
	defaultHome := "/console"
	var roleCodes, roleNames, perms []string
	if subj != nil {
		defaultHome = subj.DefaultHome
		roleCodes = subj.RoleCodes
		roleNames = subj.RoleNames
		perms = subj.Permissions
		if len(subj.RoomScopes) > 0 {
			scopes = subj.RoomScopes
		}
	}
	respondJSON(w, http.StatusOK, map[string]interface{}{
		"id":           id,
		"username":     req.Username,
		"role":         role,
		"role_codes":   roleCodes,
		"role_names":   roleNames,
		"permissions":  perms,
		"default_home": defaultHome,
		"contest_id":   cid,
		"org_id":       orgID,
		"team_id":      teamID,
		"room_scopes":  scopes,
		"display_name": dname,
		"token":        tok,
	})
}

func (s *Server) handleListContestsAdmin(w http.ResponseWriter, _ *http.Request) {
	out, err := s.listContests("")
	if err != nil {
		respondJSON(w, http.StatusInternalServerError, map[string]string{"error": "读取赛事失败"})
		return
	}
	respondJSON(w, http.StatusOK, out)
}

// listContests returns contest rows for the console; onlyID filters to a single contest.
func (s *Server) listContests(onlyID string) ([]map[string]interface{}, error) {
	rows, err := s.Store.DB.Query(`
		SELECT id, short_code, name, mode, exam_mode, upstream_type, start_time, duration_sec, freeze_duration_sec,
		       penalty_minutes, exam_stage, COALESCE(control_mode, 'AUTO'), balloon_signoff_mode, balloon_print_paused,
		       resolver_visual_mode, banner_url, statement_pdf_url, COALESCE(locale_template, '{}'),
		       COALESCE(participation_mode, 'team'), COALESCE(team_size_min, 1), COALESCE(team_size_max, 3),
		       COALESCE(affiliation_level, 'school'), COALESCE(contest_type, 'provincial'), COALESCE(organizer, ''),
		       COALESCE(location, ''), COALESCE(logo_url, ''), COALESCE(rule_type, 'ICPC'),
		       COALESCE(ce_penalty, 0), COALESCE(star_in_rank, 1), COALESCE(coach_view_all_org, 0),
		       COALESCE(coach_live_enabled, 0), COALESCE(coach_live_period, 'running'), COALESCE(coach_live_delay_sec, 60),
		       COALESCE(notice_markdown, ''), COALESCE(notice_read_sec, 15),
		       (SELECT COUNT(*) FROM teams t WHERE t.contest_id = contests.id)
		FROM contests WHERE (? = '' OR id = ?) ORDER BY created_at DESC
	`, onlyID, onlyID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []map[string]interface{}{}
	for rows.Next() {
		var id, sc, name, mode, emode, utype, st, stage, cmode, smode, vmode, banner, stmt, localeRaw string
		var pmode, affLevel, ctype, organizer, loc, logoURL, rtype, clPeriod, noticeMD string
		var dur, frz, pen, bpaused, tmin, tmax, cep, starRank, coachAll, coachLive, clDelay, noticeSec, teamCnt int
		if rows.Scan(&id, &sc, &name, &mode, &emode, &utype, &st, &dur, &frz, &pen, &stage, &cmode, &smode, &bpaused,
			&vmode, &banner, &stmt, &localeRaw, &pmode, &tmin, &tmax, &affLevel, &ctype, &organizer, &loc, &logoURL, &rtype,
			&cep, &starRank, &coachAll, &coachLive, &clPeriod, &clDelay, &noticeMD, &noticeSec, &teamCnt) == nil {
			out = append(out, map[string]interface{}{
				"id": id, "short_code": sc, "name": name, "mode": mode, "exam_mode": emode,
				"upstream_type": utype, "start_time": st, "duration_sec": dur, "freeze_duration_sec": frz,
				"penalty_minutes": pen, "exam_stage": stage, "control_mode": NormalizeControlMode(cmode),
				"balloon_signoff_mode": smode, "balloon_print_paused": bpaused == 1,
				"resolver_visual_mode": vmode, "banner_url": banner, "statement_pdf_url": stmt,
				"client_ui_config":   parseClientUIConfig(localeRaw),
				"org_display":        parseOrgDisplay(localeRaw),
				"participation_mode": pmode, "team_size_min": tmin, "team_size_max": tmax,
				"affiliation_level": affLevel, "contest_type": ctype, "organizer": organizer,
				"location": loc, "logo_url": logoURL, "rule_type": rtype,
				"ce_penalty": cep == 1, "star_in_rank": starRank == 1,
				"coach_view_all_org": coachAll == 1, "coach_live_enabled": coachLive == 1,
				"coach_live_period": clPeriod, "coach_live_delay_sec": clDelay,
				"notice_markdown": noticeMD, "notice_read_sec": noticeSec,
				"team_count": teamCnt,
			})
		}
	}
	return out, nil
}

func (s *Server) handleUpsertContest(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID                 string `json:"id"`
		ShortCode          string `json:"short_code"`
		Name               string `json:"name"`
		Mode               string `json:"mode"`
		ContestType        string `json:"contest_type"`
		Organizer          string `json:"organizer"`
		Location           string `json:"location"`
		ParticipationMode  string `json:"participation_mode"`
		TeamSizeMin        int    `json:"team_size_min"`
		TeamSizeMax        int    `json:"team_size_max"`
		AffiliationLevel   string `json:"affiliation_level"`
		RuleType           string `json:"rule_type"`
		ExamMode           string `json:"exam_mode"`
		UpstreamType       string `json:"upstream_type"`
		StartTime          string `json:"start_time"`
		DurationSec        int    `json:"duration_sec"`
		FreezeDurationSec  int    `json:"freeze_duration_sec"`
		PenaltyMinutes     int    `json:"penalty_minutes"`
		BalloonSignoffMode string `json:"balloon_signoff_mode"`
		ControlMode        string `json:"control_mode"`
		ProblemCount       int    `json:"problem_count"`
		CopyFromContestID  string `json:"copy_from_contest_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.ID == "" || req.Name == "" {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "请填写赛事简称与名称"})
		return
	}
	if req.ParticipationMode == "" {
		if req.ContestType == "freshman" {
			req.ParticipationMode = "individual"
		} else {
			req.ParticipationMode = "team"
		}
	}
	if req.ParticipationMode == "individual" {
		req.TeamSizeMin = 1
		req.TeamSizeMax = 1
	} else {
		if req.TeamSizeMin <= 0 {
			req.TeamSizeMin = 1
		}
		if req.TeamSizeMax <= 0 {
			req.TeamSizeMax = 3
		}
	}
	if req.AffiliationLevel == "" {
		if req.ContestType == "school" || req.ContestType == "freshman" || req.Mode == "school" {
			req.AffiliationLevel = "department_class"
		} else {
			req.AffiliationLevel = "school"
		}
	}
	if req.ContestType == "" {
		req.ContestType = "provincial"
	}
	if req.RuleType == "" {
		req.RuleType = "ICPC"
	}
	if req.Mode == "" {
		req.Mode = "multi_school"
	}
	if req.ExamMode == "" {
		req.ExamMode = "offline_ide"
	}
	if req.UpstreamType == "" {
		req.UpstreamType = "zjyycoj"
	}
	if req.DurationSec <= 0 {
		req.DurationSec = 14400
	}
	if req.FreezeDurationSec < 0 {
		req.FreezeDurationSec = 3600
	}
	if req.PenaltyMinutes <= 0 {
		req.PenaltyMinutes = 20
	}
	if req.BalloonSignoffMode == "" {
		req.BalloonSignoffMode = "MANUAL_SIGN"
	}
	if req.StartTime == "" {
		req.StartTime = s.NTP.Now().Add(30 * time.Minute).Format("2006-01-02T15:04:05.000+08:00")
	}

	shortCode := strings.TrimSpace(req.ShortCode)
	if shortCode == "" {
		shortCode = req.ID
		if len(shortCode) > 12 {
			shortCode = shortCode[len(shortCode)-12:]
		}
	}
	ctrlMode := NormalizeControlMode(req.ControlMode)
	_, err := s.Store.DB.Exec(`
		INSERT INTO contests (id, short_code, name, formal_name, mode, contest_type, organizer, location, participation_mode, team_size_min, team_size_max, affiliation_level, rule_type, exam_mode, upstream_type, start_time, duration_sec, freeze_duration_sec, penalty_minutes, balloon_signoff_mode, control_mode, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			name=excluded.name, mode=excluded.mode, contest_type=excluded.contest_type,
			organizer=excluded.organizer, location=excluded.location,
			exam_mode=excluded.exam_mode, upstream_type=excluded.upstream_type, start_time=excluded.start_time,
			duration_sec=excluded.duration_sec, freeze_duration_sec=excluded.freeze_duration_sec,
			penalty_minutes=excluded.penalty_minutes, balloon_signoff_mode=excluded.balloon_signoff_mode,
			control_mode=excluded.control_mode
	`, req.ID, shortCode, req.Name, req.Name, req.Mode, req.ContestType, req.Organizer, req.Location,
		req.ParticipationMode, req.TeamSizeMin, req.TeamSizeMax, req.AffiliationLevel, req.RuleType,
		req.ExamMode, req.UpstreamType, req.StartTime, req.DurationSec, req.FreezeDurationSec,
		req.PenaltyMinutes, req.BalloonSignoffMode, ctrlMode, time.Now().Format(time.RFC3339))
	if err != nil {
		respondJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}

	if from := strings.TrimSpace(req.CopyFromContestID); from != "" && from != req.ID {
		if err := s.copyContestConfig(from, req.ID, req.ProblemCount <= 0); err != nil {
			respondJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
	}
	for i := 0; i < req.ProblemCount && i < len(cds.DefaultBalloonPalette); i++ {
		pal := cds.DefaultBalloonPalette[i]
		pid := fmt.Sprintf("prob_%s", pal.Label)
		_, _ = s.Store.DB.Exec(`
			INSERT OR IGNORE INTO problems (id, contest_id, label, name, ordinal, rgb, color_name)
			VALUES (?, ?, ?, ?, ?, ?, ?)
		`, pid, req.ID, pal.Label, "Problem "+pal.Label, i, pal.RGB, pal.Name)
	}
	respondJSON(w, http.StatusOK, map[string]string{"id": req.ID, "status": "saved"})
}

func parseClientUIConfig(localeRaw string) map[string]interface{} {
	out := map[string]interface{}{
		"show_avatar":          true,
		"show_qr":              true,
		"show_contestant_info": true,
		"enable_overview":      false,
		"enable_statements":    false,
		"enable_print":         true,
		"enable_helpdesk":      true,
		"default_home_url":     "",
		"theme":                "light",
	}
	var parsed map[string]interface{}
	if err := json.Unmarshal([]byte(localeRaw), &parsed); err == nil {
		if ui, ok := parsed["client_ui_config"].(map[string]interface{}); ok {
			for k, v := range ui {
				out[k] = v
			}
		}
	}
	return out
}

func (s *Server) handleUpdateContestConfig(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	var patch map[string]interface{}
	if err := json.NewDecoder(r.Body).Decode(&patch); err != nil {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "请求格式不正确"})
		return
	}
	if _, ok := patch["exam_stage"]; ok {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "赛程阶段请通过赛程控制推进，不能在赛事设置中直接修改"})
		return
	}
	if v, ok := patch["control_mode"].(string); ok && v != "" {
		if subj := s.resolveRequestSubject(r); subj == nil || !subj.HasPerm("schedule.control") {
			respondJSON(w, http.StatusForbidden, map[string]string{"error": "修改运行方式需要“推进赛程”权限", "permission": "schedule.control"})
			return
		}
	}
	var exists int
	if err := s.Store.DB.QueryRow(`SELECT COUNT(*) FROM contests WHERE id = ?`, cid).Scan(&exists); err != nil || exists == 0 {
		respondJSON(w, http.StatusNotFound, map[string]string{"error": "赛事不存在"})
		return
	}
	// 先做全部校验，避免部分字段已写入后才报错
	if v, ok := patch["participation_mode"].(string); ok {
		var curMode string
		var teamCnt int
		_ = s.Store.DB.QueryRow(`SELECT COALESCE(participation_mode,'team') FROM contests WHERE id=?`, cid).Scan(&curMode)
		_ = s.Store.DB.QueryRow(`SELECT COUNT(*) FROM teams WHERE contest_id=?`, cid).Scan(&teamCnt)
		if v != curMode && teamCnt > 0 {
			respondJSON(w, http.StatusBadRequest, map[string]string{"error": fmt.Sprintf("已有 %d 条参赛数据。如需更改参赛形式，请先清空参赛数据", teamCnt)})
			return
		}
	}
	if rc, ok := patch["registration_config"].(map[string]interface{}); ok {
		sa, _ := rc["start_at"].(string)
		ea, _ := rc["end_at"].(string)
		if a, okA := ParseContestTime(sa); okA {
			if b, okB := ParseContestTime(ea); okB && !b.After(a) {
				respondJSON(w, http.StatusBadRequest, map[string]string{"error": "报名截止时间必须晚于开始时间"})
				return
			}
		}
	}
	hasTestDataCount := false
	if problems, ok := patch["problems"].([]interface{}); ok {
		for _, raw := range problems {
			problem, _ := raw.(map[string]interface{})
			if problem["test_data_count"] == nil {
				continue
			}
			if _, ok := cds.ParseProblemTestDataCount(problem["test_data_count"]); !ok {
				respondJSON(w, http.StatusBadRequest, map[string]string{"error": "测试用例数必须是非负整数"})
				return
			}
			hasTestDataCount = true
		}
	}
	var startTime, durationSec, freezeSec, penaltyMinutes interface{}
	if v, ok := patch["start_time"].(string); ok && v != "" {
		startTime = v
	}
	if v, ok := patch["duration_sec"].(float64); ok && v > 0 {
		durationSec = int(v)
	}
	if v, ok := patch["freeze_duration_sec"].(float64); ok && v >= 0 {
		freezeSec = int(v)
	}
	if v, ok := patch["penalty_minutes"].(float64); ok && v >= 0 {
		penaltyMinutes = int(v)
	}
	timingUpdated := startTime != nil || durationSec != nil || freezeSec != nil || penaltyMinutes != nil
	if timingUpdated {
		if _, err := s.Store.DB.Exec(`UPDATE contests SET
			start_time = COALESCE(?, start_time), duration_sec = COALESCE(?, duration_sec),
			freeze_duration_sec = COALESCE(?, freeze_duration_sec), penalty_minutes = COALESCE(?, penalty_minutes)
			WHERE id = ?`, startTime, durationSec, freezeSec, penaltyMinutes, cid); err != nil {
			respondJSON(w, http.StatusInternalServerError, map[string]string{"error": "保存赛事时间失败"})
			return
		}
	}
	if v, ok := patch["name"].(string); ok && v != "" {
		_, _ = s.Store.DB.Exec(`UPDATE contests SET name=?, formal_name=? WHERE id=?`, v, v, cid)
	}
	if v, ok := patch["short_code"].(string); ok && v != "" {
		_, _ = s.Store.DB.Exec(`UPDATE contests SET short_code=? WHERE id=?`, v, cid)
	}
	if v, ok := patch["contest_type"].(string); ok {
		_, _ = s.Store.DB.Exec(`UPDATE contests SET contest_type=? WHERE id=?`, v, cid)
	}
	if v, ok := patch["organizer"].(string); ok {
		_, _ = s.Store.DB.Exec(`UPDATE contests SET organizer=? WHERE id=?`, v, cid)
	}
	if v, ok := patch["location"].(string); ok {
		_, _ = s.Store.DB.Exec(`UPDATE contests SET location=? WHERE id=?`, v, cid)
	}
	if v, ok := patch["logo_url"].(string); ok {
		_, _ = s.Store.DB.Exec(`UPDATE contests SET logo_url=? WHERE id=?`, v, cid)
	}
	if v, ok := patch["rule_type"].(string); ok {
		_, _ = s.Store.DB.Exec(`UPDATE contests SET rule_type=? WHERE id=?`, v, cid)
	}
	if v, ok := patch["ce_penalty"].(bool); ok {
		_, _ = s.Store.DB.Exec(`UPDATE contests SET ce_penalty=? WHERE id=?`, boolInt(v), cid)
	}
	if v, ok := patch["star_in_rank"].(bool); ok {
		_, _ = s.Store.DB.Exec(`UPDATE contests SET star_in_rank=? WHERE id=?`, boolInt(v), cid)
	}
	if v, ok := patch["control_mode"].(string); ok && v != "" {
		s.applyControlMode(cid, v, s.actorName(r))
	}
	// Participation mode lock check (13 §2.2, F-MD-05)
	if v, ok := patch["participation_mode"].(string); ok {
		var curMode string
		var teamCnt int
		_ = s.Store.DB.QueryRow(`SELECT COALESCE(participation_mode,'team') FROM contests WHERE id=?`, cid).Scan(&curMode)
		_ = s.Store.DB.QueryRow(`SELECT COUNT(*) FROM teams WHERE contest_id=?`, cid).Scan(&teamCnt)
		if v != curMode && teamCnt > 0 {
			respondJSON(w, http.StatusBadRequest, map[string]string{"error": fmt.Sprintf("已有 %d 条参赛数据。如需更改参赛形式，请先清空参赛数据", teamCnt)})
			return
		}
		_, _ = s.Store.DB.Exec(`UPDATE contests SET participation_mode=? WHERE id=?`, v, cid)
		if v == "individual" {
			_, _ = s.Store.DB.Exec(`UPDATE contests SET team_size_min=1, team_size_max=1 WHERE id=?`, cid)
		}
	}
	if v, ok := patch["team_size_min"].(float64); ok {
		_, _ = s.Store.DB.Exec(`UPDATE contests SET team_size_min=? WHERE id=?`, int(v), cid)
	}
	if v, ok := patch["team_size_max"].(float64); ok {
		_, _ = s.Store.DB.Exec(`UPDATE contests SET team_size_max=? WHERE id=?`, int(v), cid)
	}
	if v, ok := patch["coach_view_all_org"].(bool); ok {
		_, _ = s.Store.DB.Exec(`UPDATE contests SET coach_view_all_org=? WHERE id=?`, boolInt(v), cid)
	}
	if v, ok := patch["coach_live_enabled"].(bool); ok {
		_, _ = s.Store.DB.Exec(`UPDATE contests SET coach_live_enabled=? WHERE id=?`, boolInt(v), cid)
	}
	if v, ok := patch["coach_live_period"].(string); ok {
		_, _ = s.Store.DB.Exec(`UPDATE contests SET coach_live_period=? WHERE id=?`, v, cid)
	}
	if v, ok := patch["coach_live_delay_sec"].(float64); ok {
		_, _ = s.Store.DB.Exec(`UPDATE contests SET coach_live_delay_sec=? WHERE id=?`, int(v), cid)
	}
	if v, ok := patch["notice_read_sec"].(float64); ok {
		_, _ = s.Store.DB.Exec(`UPDATE contests SET notice_read_sec=? WHERE id=?`, int(v), cid)
	}
	if v, ok := patch["client_admin_pin"].(string); ok && strings.TrimSpace(v) != "" {
		if _, _, err := s.setGlobalMaintenancePin(v, s.actorName(r)); err != nil {
			respondJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
	}
	if probs, ok := patch["problems"].([]interface{}); ok {
		if err := s.replaceContestProblems(cid, probs); err != nil {
			respondJSON(w, http.StatusInternalServerError, map[string]string{"error": "保存题目失败"})
			return
		}
		if hasTestDataCount {
			if err := s.CDS.EnsureEventFeedMetadata(cid); err != nil {
				respondJSON(w, http.StatusInternalServerError, map[string]string{"error": "题目已保存，更新事件流失败"})
				return
			}
		}
	}
	if v, ok := patch["balloon_signoff_mode"].(string); ok {
		_, _ = s.Store.DB.Exec(`UPDATE contests SET balloon_signoff_mode=? WHERE id=?`, v, cid)
	}
	if rc, ok := patch["registration_config"].(map[string]interface{}); ok {
		cfg := registrationConfig{PublicOpen: true}
		if v, ok := rc["public_open"].(bool); ok {
			cfg.PublicOpen = v
		}
		cfg.StartAt, _ = rc["start_at"].(string)
		cfg.EndAt, _ = rc["end_at"].(string)
		cfg.RequireReview, _ = rc["require_review"].(bool)
		if a, okA := ParseContestTime(cfg.StartAt); okA {
			if b, okB := ParseContestTime(cfg.EndAt); okB && !b.After(a) {
				respondJSON(w, http.StatusBadRequest, map[string]string{"error": "报名截止时间必须晚于开始时间"})
				return
			}
		}
		raw, _ := json.Marshal(cfg)
		_, _ = s.Store.DB.Exec(`UPDATE contests SET registration_config=? WHERE id=?`, string(raw), cid)
	}
	if v, ok := patch["notice_markdown"].(string); ok {
		_, _ = s.Store.DB.Exec(`UPDATE contests SET notice_markdown=? WHERE id=?`, v, cid)
	}
	if v, ok := patch["banner_url"].(string); ok {
		_, _ = s.Store.DB.Exec(`UPDATE contests SET banner_url=? WHERE id=?`, v, cid)
	}
	if v, ok := patch["statement_pdf_url"].(string); ok {
		_, _ = s.Store.DB.Exec(`UPDATE contests SET statement_pdf_url=? WHERE id=?`, v, cid)
		s.CtrlHub.DispatchCommand(cid, control.Scope{Type: "CONTEST", Target: cid}, "UPDATE_STATEMENT_PDF", map[string]string{"statement_pdf_url": v}, "config_api")
	}
	if od, ok := patch["org_display"].(map[string]interface{}); ok {
		cfg := map[string]string{"board_name": "display", "screen_lang": "zh"}
		if v, _ := od["board_name"].(string); v == "full" || v == "display" || v == "short" {
			cfg["board_name"] = v
		}
		if v, _ := od["screen_lang"].(string); v == "zh" || v == "en" || v == "both" {
			cfg["screen_lang"] = v
		}
		var raw string
		_ = s.Store.DB.QueryRow(`SELECT COALESCE(locale_template, '{}') FROM contests WHERE id=?`, cid).Scan(&raw)
		doc := map[string]interface{}{}
		_ = json.Unmarshal([]byte(raw), &doc)
		doc["org_display"] = cfg
		merged, _ := json.Marshal(doc)
		_, _ = s.Store.DB.Exec(`UPDATE contests SET locale_template=? WHERE id=?`, string(merged), cid)
	}
	if uiCfg, ok := patch["client_ui_config"].(map[string]interface{}); ok {
		var raw string
		_ = s.Store.DB.QueryRow(`SELECT COALESCE(locale_template, '{}') FROM contests WHERE id=?`, cid).Scan(&raw)
		doc := map[string]interface{}{}
		_ = json.Unmarshal([]byte(raw), &doc)
		// 按键合并：赛事设置页与考试端策略页各自只提交自己负责的开关
		full := parseClientUIConfig(raw)
		for k, v := range uiCfg {
			full[k] = v
		}
		doc["client_ui_config"] = full
		merged, _ := json.Marshal(doc)
		_, _ = s.Store.DB.Exec(`UPDATE contests SET locale_template=? WHERE id=?`, string(merged), cid)
		s.CtrlHub.DispatchCommand(cid, control.Scope{Type: "CONTEST", Target: cid}, "UPDATE_CLIENT_UI_CONFIG", full, s.actorName(r))
		s.recordPolicyHistory(r, cid, "", "ui", 0, "修改考试端界面设置", full)
	}
	if timingUpdated {
		s.Bus.PublishSystem(bus.SystemEvent{ContestID: cid, Topic: "screen", Payload: map[string]string{"event": "contest_timing_updated"}})
	}
	respondJSON(w, http.StatusOK, map[string]string{"contest_id": cid, "status": "updated"})
}

func (s *Server) replaceContestProblems(cid string, problems []interface{}) error {
	tx, err := s.Store.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	rows, err := tx.Query(`SELECT id FROM problems WHERE contest_id = ?`, cid)
	if err != nil {
		return err
	}
	defer rows.Close()
	removed := make(map[string]bool)
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return err
		}
		removed[id] = true
	}
	if err := rows.Err(); err != nil {
		return err
	}

	for ordinal, raw := range problems {
		problem, ok := raw.(map[string]interface{})
		if !ok {
			continue
		}
		label := fmt.Sprint(problem["label"])
		id := fmt.Sprint(problem["id"])
		if id == "" || id == "<nil>" {
			id = "prob_" + label
		}
		var count interface{}
		if value, ok := cds.ParseProblemTestDataCount(problem["test_data_count"]); ok {
			count = value
		}
		if _, err := tx.Exec(`
			INSERT INTO problems (id, contest_id, label, name, ordinal, rgb, color_name, test_data_count)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT(contest_id, id) DO UPDATE SET label=excluded.label, name=excluded.name,
				ordinal=excluded.ordinal, rgb=excluded.rgb, color_name=excluded.color_name,
				test_data_count=COALESCE(excluded.test_data_count, problems.test_data_count)
		`, id, cid, label, fmt.Sprint(problem["name"]), ordinal, fmt.Sprint(problem["rgb"]), fmt.Sprint(problem["color_name"]), count); err != nil {
			return err
		}
		delete(removed, id)
	}
	for id := range removed {
		if _, err := tx.Exec(`DELETE FROM problems WHERE contest_id=? AND id=?`, cid, id); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Server) handleStartAdapter(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	var req struct {
		UpstreamType string `json:"upstream_type"` // zjyycoj | domjudge
		BaseURL      string `json:"base_url"`
		Username     string `json:"username"`
		Password     string `json:"password"`
		IntervalMs   int    `json:"interval_ms"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	if req.IntervalMs <= 0 {
		req.IntervalMs = 2000
	}
	s.Adapter.StartCLICSOrZJYYCOJ(cid, req.UpstreamType, req.BaseURL, req.Username, req.Password, time.Duration(req.IntervalMs)*time.Millisecond)
	respondJSON(w, http.StatusOK, map[string]string{"status": "adapter_started", "contest_id": cid})
}

func (s *Server) handleStartReplay(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	var req struct {
		FilePath string  `json:"file_path"`
		Speed    float64 `json:"speed"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	if req.FilePath == "" {
		req.FilePath = "../event-feed.ndjson"
	}
	cnt, err := s.Adapter.ReplayNDJSONFile(cid, req.FilePath, req.Speed)
	if err != nil {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	respondJSON(w, http.StatusOK, map[string]interface{}{"status": "replay_started", "instant_ingested": cnt})
}

func (s *Server) handleInheritContest(w http.ResponseWriter, r *http.Request) {
	toCID := r.PathValue("cid")
	var req struct {
		FromContestID string `json:"from_contest_id"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	cnt, err := s.RoomSvc.InheritFromContest(req.FromContestID, toCID)
	if err != nil {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	respondJSON(w, http.StatusOK, map[string]interface{}{"inherited_seats": cnt})
}

// handleClientBootstrapConfig delivers the offline-first locally-persisted bundle to Exam/Screen/Printer clients!
// Exam clients save this signed payload to local disk so even if central server crashes mid-contest, students finish seamlessly!
func (s *Server) handleClientBootstrapConfig(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	q := r.URL.Query()
	clientID := q.Get("client_id")
	seatID := q.Get("seat_id")
	machineFP := q.Get("machine_fp")
	mac := strings.ToLower(strings.TrimSpace(q.Get("mac")))
	ip := strings.TrimSpace(q.Get("ip"))
	subnet := q.Get("subnet")

	identityWarning := ""
	if clientID != "" && (machineFP != "" || mac != "") {
		var rec IdentityResolution
		rec, seatID = s.resolveLabIdentity(cid, clientID, machineFP, mac, ip, subnet, seatID)
		identityWarning = rec.Warning
	}

	if seatID == "" && clientID != "" {
		_ = s.Store.DB.QueryRow(`SELECT seat_id FROM devices WHERE client_id=?`, clientID).Scan(&seatID)
	}

	var cName, eMode, stTime, stage, ctrlMode, banner, stmt, notice, verifyRaw, localeRaw, pMode, adminPin, printCfgRaw string
	var durSec, frzSec, noticeReadSec int
	err := s.Store.DB.QueryRow(`
		SELECT name, exam_mode, start_time, duration_sec, freeze_duration_sec, exam_stage, COALESCE(control_mode, 'AUTO'),
		       banner_url, statement_pdf_url, notice_markdown, verify_fields, COALESCE(locale_template, '{}'),
		       COALESCE(participation_mode, 'team'), COALESCE(client_admin_pin, '888888'),
		       COALESCE(print_config, '{"max_team_pages":20,"max_single_pages":10,"cover_page":true}'), COALESCE(notice_read_sec, 15)
		FROM contests WHERE id=?
	`, cid).Scan(&cName, &eMode, &stTime, &durSec, &frzSec, &stage, &ctrlMode, &banner, &stmt, &notice, &verifyRaw, &localeRaw, &pMode, &adminPin, &printCfgRaw, &noticeReadSec)
	if err != nil {
		respondJSON(w, http.StatusNotFound, map[string]string{"error": "contest not found"})
		return
	}
	ctrlMode = NormalizeControlMode(ctrlMode)

	var seatInfo map[string]interface{}
	var roomID string
	if seatID != "" {
		var scode, rname, tid, tname, oname, cls, cstage, ojUser, avatarURL, examNo, studentNo, contestantName string
		var isGirl int
		err := s.Store.DB.QueryRow(`
			SELECT st.seat_code, st.room_id, r.name, COALESCE(t.id, ''), COALESCE(t.name, ''),
			       COALESCE(o.name, ''), COALESCE(t.class_name, ''), COALESCE(t.checkin_stage, 'PRE_LOCKED'),
			       COALESCE(t.oj_username, ''), COALESCE(t.avatar_url, ''),
			       COALESCE(NULLIF(t.icpc_id, ''), (SELECT p.student_no FROM persons p WHERE p.contest_id = t.contest_id AND p.team_id = t.id AND p.student_no != '' LIMIT 1), t.id, ''),
			       COALESCE((SELECT GROUP_CONCAT(p.student_no, ' / ') FROM persons p WHERE p.contest_id = t.contest_id AND p.team_id = t.id AND p.student_no != ''), ''),
			       COALESCE((SELECT GROUP_CONCAT(p.name, ' / ') FROM persons p WHERE p.contest_id = t.contest_id AND p.team_id = t.id AND p.name != ''), ''),
			       COALESCE(t.is_girl_team, 0)
			FROM seats st
			JOIN rooms r ON r.id = st.room_id
			LEFT JOIN seat_assignments sa ON sa.contest_id = ? AND sa.seat_id = st.id
			LEFT JOIN teams t ON t.contest_id = sa.contest_id AND t.id = sa.team_id
			LEFT JOIN organizations o ON o.contest_id = t.contest_id AND o.id = t.org_id
			WHERE st.id = ?
		`, cid, seatID).Scan(&scode, &roomID, &rname, &tid, &tname, &oname, &cls, &cstage, &ojUser, &avatarURL, &examNo, &studentNo, &contestantName, &isGirl)
		if err == nil {
			gender := ""
			if isGirl == 1 {
				gender = "女"
			}
			seatInfo = map[string]interface{}{
				"seat_id":         seatID,
				"seat_code":       scode,
				"room_id":         roomID,
				"room_name":       rname,
				"team_id":         tid,
				"team_name":       tname,
				"exam_no":         examNo,
				"student_no":      studentNo,
				"contestant_name": contestantName,
				"gender":          gender,
				"organization":    oname,
				"class_name":      cls,
				"checkin_stage":   cstage,
				"oj_username":     ojUser,
				"avatar_url":      avatarURL,
			}
		}
	}

	devQR := ""
	if clientID != "" {
		devQR = s.Signer.Generate(scan.TypeDevice, cid, clientID)
	}

	var regSeats interface{}
	if stage == "SEAT_REGISTRATION" {
		if snap, serr := s.RoomSvc.ListRegistrationSeats(cid, ""); serr == nil {
			regSeats = snap
		}
	}

	seatCheckinStage := ""
	if seatInfo != nil {
		if cs, ok := seatInfo["checkin_stage"].(string); ok {
			seatCheckinStage = cs
		}
	}
	// 机房级延时（含机房暂停补回的时间）计入该机房考试机的比赛时长
	if roomID != "" {
		durSec += s.roomExtraSeconds(cid, roomID)
	}
	parsedStart, _ := ParseContestTime(stTime)
	effectiveStage := InferClientEffectiveStage(ctrlMode, stage, seatCheckinStage, s.NTP.Now(), parsedStart, durSec)

	// 设备凭据（B-04）：首次拉取时签发一次，之后不再返回
	deviceToken := ""
	if clientID != "" {
		if s.deviceTokenValid(r, clientID) {
			s.CtrlHub.TouchClientActivity(clientID)
		} else {
			deviceToken = s.issueDeviceToken(clientID, cid)
		}
	}
	globalPin, _ := s.getGlobalMaintenancePin(cid)
	if globalPin != "" {
		adminPin = globalPin
	}
	respondJSON(w, http.StatusOK, map[string]interface{}{
		"device_token":                 deviceToken,
		"offline_continuity_invariant": true, // Instructs client: NEVER lock or kick active student on server disconnect!
		"server_time_ms":               s.NTP.Now().UnixMilli(),
		"ntp_udp_addr":                 s.NTP.Status().ListenUDPAddr,
		"effective_stage":              effectiveStage,
		"contest": map[string]interface{}{
			"id": cid, "name": cName, "exam_mode": eMode, "start_time": stTime,
			"duration_sec": durSec, "freeze_duration_sec": frzSec, "exam_stage": stage,
			"control_mode": ctrlMode, "participation_mode": pMode, "notice_read_sec": noticeReadSec,
			"banner_url": banner, "statement_pdf_url": stmt, "notice_markdown": notice,
			"verify_fields": json.RawMessage(verifyRaw),
			"print_config":  json.RawMessage(printCfgRaw),
		},
		"client_admin_pin":       adminPin,
		"maintenance_pin_sha256": HashMaintenancePin(adminPin),
		"seat_binding":           seatInfo,
		"identity_warning":       identityWarning,
		"device_screen_qr":       devQR,
		"security_policy":        s.Proctor.GetRoomPolicyBundle(cid, roomID),
		"network_policy":         s.Proctor.GetNetworkPolicy(cid, roomID),
		"client_ui_config":       parseClientUIConfig(localeRaw),
		"registration_seats":     regSeats,
	})
}

func (s *Server) handleBatchRegisterTeams(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	var req struct {
		Teams []struct {
			ID         string   `json:"id"`
			Name       string   `json:"name"`
			OrgName    string   `json:"organization_name"`
			DeptName   string   `json:"department_name"`
			ClassName  string   `json:"class_name"`
			CoachName  string   `json:"coach_name"`
			IsStar     bool     `json:"is_star"`
			IsGirl     bool     `json:"is_girl_team"`
			IsFreshman bool     `json:"is_freshman"`
			Members    []string `json:"members"`
			StudentNos []string `json:"student_nos"`
		} `json:"teams"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}

	created := 0
	for idx, tm := range req.Teams {
		tid := tm.ID
		if tid == "" {
			tid = fmt.Sprintf("T%03d", idx+1)
		}
		orgID := s.resolveOrgID(cid, tm.OrgName)
		b := make([]byte, 4)
		_, _ = rand.Read(b)
		pass := strings.ToUpper(hex.EncodeToString(b))
		ojUser := fmt.Sprintf("team_%s_%s", cid[maxInt(0, len(cid)-3):], tid)
		icpcID := fmt.Sprintf("XCPC-%s-%s", cid[maxInt(0, len(cid)-4):], tid)

		groups := []string{"participants"}
		if tm.IsStar {
			groups = []string{"observers"}
		} else if tm.IsGirl {
			groups = append(groups, "girls")
		}
		gJSON, _ := json.Marshal(groups)

		_, err := s.Store.DB.Exec(`
			INSERT INTO teams (id, contest_id, icpc_id, org_id, name, department_name, class_name, coach_name, group_ids, is_star, is_girl_team, is_freshman, hidden, oj_username, oj_password, team_portal_pass)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT(contest_id, id) DO UPDATE SET
				name=excluded.name, org_id=excluded.org_id, department_name=excluded.department_name,
				class_name=excluded.class_name, coach_name=excluded.coach_name, is_star=excluded.is_star, is_girl_team=excluded.is_girl_team,
				is_freshman=excluded.is_freshman, hidden=excluded.hidden
		`, tid, cid, icpcID, orgID, tm.Name, tm.DeptName, tm.ClassName, tm.CoachName, string(gJSON),
			boolInt(tm.IsStar), boolInt(tm.IsGirl), boolInt(tm.IsFreshman), boolInt(tm.IsStar), ojUser, pass, pass)
		if err == nil {
			created++
			// 编辑时以提交的名单为准，先清掉旧队员（兼容导入产生的不同 ID 前缀）
			if tm.Members != nil {
				_, _ = s.Store.DB.Exec(`DELETE FROM persons WHERE contest_id = ? AND team_id = ? AND role = 'contestant'`, cid, tid)
			}
			for mIdx, mName := range tm.Members {
				sno := ""
				if mIdx < len(tm.StudentNos) {
					sno = tm.StudentNos[mIdx]
				}
				pid := fmt.Sprintf("per_%s_%d", tid, mIdx+1)
				_, _ = s.Store.DB.Exec(`
					INSERT OR REPLACE INTO persons (id, contest_id, team_id, student_no, name, role)
					VALUES (?, ?, ?, ?, ?, 'contestant')
				`, pid, cid, tid, sno, mName)
			}
		}
	}
	respondJSON(w, http.StatusOK, map[string]interface{}{"imported": created})
}

func (s *Server) handlePublicSelfRegister(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	var req struct {
		TeamName   string   `json:"team_name"`
		OrgName    string   `json:"organization_name"`
		ClassName  string   `json:"class_name"`
		CoachName  string   `json:"coach_name"`
		IsGirl     bool     `json:"is_girl_team"`
		Members    []string `json:"members"`
		StudentNos []string `json:"student_nos"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.TeamName == "" {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "请填写名称"})
		return
	}
	var pmode, regStage string
	var minSz, maxSz int
	_ = s.Store.DB.QueryRow(`SELECT COALESCE(participation_mode,'team'), COALESCE(team_size_min,1), COALESCE(team_size_max,3), COALESCE(exam_stage,'') FROM contests WHERE id = ?`, cid).Scan(&pmode, &minSz, &maxSz, &regStage)
	if open, why := s.registrationState(cid, regStage); !open {
		respondJSON(w, http.StatusConflict, map[string]string{"error": why})
		return
	}
	if pmode == "individual" && len(req.Members) > 1 {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "个人赛仅允许填报 1 名参赛选手"})
		return
	}
	if pmode == "team" && maxSz > 0 && len(req.Members) > maxSz {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": fmt.Sprintf("队员人数不能超过 %d 人", maxSz)})
		return
	}
	b := make([]byte, 3)
	_, _ = rand.Read(b)
	tid := "reg_" + hex.EncodeToString(b)
	orgID := ""
	if req.OrgName != "" {
		orgID = "org_" + req.OrgName
		_, _ = s.Store.DB.Exec(`INSERT OR IGNORE INTO organizations (id, contest_id, icpc_id, name, formal_name) VALUES (?, ?, ?, ?, ?)`,
			orgID, cid, orgID, req.OrgName, req.OrgName)
	}
	pbuf := make([]byte, 4)
	_, _ = rand.Read(pbuf)
	pass := strings.ToUpper(hex.EncodeToString(pbuf))
	ojUser := "u_" + tid
	_, err := s.Store.DB.Exec(`
		INSERT INTO teams (id, contest_id, icpc_id, org_id, name, class_name, coach_name, is_girl_team, oj_username, oj_password, team_portal_pass)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, tid, cid, tid, orgID, req.TeamName, req.ClassName, req.CoachName, boolInt(req.IsGirl), ojUser, pass, pass)
	if err != nil {
		respondJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	for i, m := range req.Members {
		sno := ""
		if i < len(req.StudentNos) {
			sno = req.StudentNos[i]
		}
		_, _ = s.Store.DB.Exec(`INSERT INTO persons (id, contest_id, team_id, student_no, name, role) VALUES (?, ?, ?, ?, ?, 'contestant')`,
			fmt.Sprintf("p_%s_%d", tid, i+1), cid, tid, sno, m)
	}
	pendingReview := s.loadRegistrationConfig(cid).RequireReview
	if pendingReview {
		_, _ = s.Store.DB.Exec(`UPDATE teams SET registration_status = 'pending' WHERE contest_id = ? AND id = ?`, cid, tid)
	}
	respondJSON(w, http.StatusOK, map[string]interface{}{
		"pending_review": pendingReview,
		"team_id":        tid,
		"username":       ojUser,
		"portal_pass":    pass,
		"badge_qr_code":  s.Signer.Generate(scan.TypeTeamBadge, cid, tid),
	})
}

func (s *Server) handleCoachViewData(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	orgID := r.PathValue("orgId")
	if orgID == "mine" {
		orgID = "" // 按当前账号的指导队伍 / 院校范围
	}
	subj := s.resolveRequestSubject(r)
	if subj == nil {
		respondJSON(w, http.StatusUnauthorized, map[string]string{"error": "需要登录教练或管理账号"})
		return
	}
	isAdminOrDirector := subj.HasWildcard || subj.HasPerm("contest.edit")
	if !isAdminOrDirector && !subj.HasPerm("coach.view") {
		respondJSON(w, http.StatusForbidden, map[string]string{"error": "没有教练视图权限"})
		return
	}
	if !isAdminOrDirector && (orgID == "all" || (orgID != "" && len(subj.OrgScopes) > 0 && !subj.AllowsOrg(orgID))) {
		respondJSON(w, http.StatusForbidden, map[string]string{"error": "无权查看其他院校队伍"})
		return
	}

	var viewAllOrg, liveEnabled, liveDelaySec int
	var livePeriod, examStage string
	_ = s.Store.DB.QueryRow(`
		SELECT COALESCE(coach_view_all_org,0), COALESCE(coach_live_enabled,0),
		       COALESCE(coach_live_period,'running'), COALESCE(coach_live_delay_sec,60), COALESCE(exam_stage,'PRE_LOCKED')
		FROM contests WHERE id = ?
	`, cid).Scan(&viewAllOrg, &liveEnabled, &livePeriod, &liveDelaySec, &examStage)

	isFrozen := s.CDS.IsContestFrozenForPublic(cid)
	sb, _ := s.CDS.ComputeScoreboard(cid, !isFrozen)
	rankByTeam := map[string]cds.ScoreboardRow{}
	if rows, ok := sb["rows"].([]cds.ScoreboardRow); ok {
		for _, row := range rows {
			rankByTeam[row.TeamID] = row
		}
	}

	periodOpen := isCoachPeriodOpen(livePeriod, examStage, isFrozen)
	targetOrg := orgID
	if targetOrg == "" && len(subj.OrgScopes) > 0 {
		targetOrg = subj.OrgScopes[0]
	}

	rows, _ := s.Store.DB.Query(`
		SELECT t.id, t.name, t.org_id, COALESCE(st.room_id,''), COALESCE(t.coach_user_id,''), t.checkin_stage, COALESCE(st.seat_code, ''), COALESCE(r.name, ''), t.photo_url
		FROM teams t
		LEFT JOIN seat_assignments sa ON sa.contest_id=t.contest_id AND sa.team_id=t.id
		LEFT JOIN seats st ON st.id=sa.seat_id
		LEFT JOIN rooms r ON r.id=st.room_id
		WHERE t.contest_id=?
		ORDER BY t.id ASC
	`, cid)
	defer func() {
		if rows != nil {
			rows.Close()
		}
	}()
	var teams []map[string]interface{}
	for rows != nil && rows.Next() {
		var id, name, tOrg, roomID, coachUID, cstage, scode, rname, photo string
		if rows.Scan(&id, &name, &tOrg, &roomID, &coachUID, &cstage, &scode, &rname, &photo) != nil {
			continue
		}
		isGuided := subj.GuidesTeam("coach.view", cid, roomID, tOrg, id, coachUID)
		sameOrg := subj.ViewsCoachOrg(cid, roomID, tOrg, id)
		if orgID != "" && orgID != "all" && tOrg != orgID {
			continue
		}
		if !subj.AllowsTarget("contest.edit", cid, roomID, tOrg, id) && !isGuided && !(viewAllOrg == 1 && sameOrg) {
			continue
		}
		sr := rankByTeam[id]
		// Security 07 §8.1 & 12 §3.3: NEVER return direct desktop stream URL; coach live is gated by switch + period + guided ownership
		canWatch := liveEnabled == 1 && periodOpen && subj.GuidesTeam("coach.live", cid, roomID, tOrg, id, coachUID)
		teams = append(teams, map[string]interface{}{
			"team_id":        id,
			"team_name":      name,
			"org_id":         tOrg,
			"is_guided":      isGuided,
			"checkin_stage":  cstage,
			"room_name":      rname,
			"seat_code":      scode,
			"photo_url":      photo,
			"rank":           sr.Rank,
			"is_frozen":      isFrozen,
			"score":          sr.Score,
			"live_enabled":   liveEnabled == 1,
			"live_open":      canWatch,
			"live_period":    livePeriod,
			"live_delay_sec": liveDelaySec,
		})
	}
	// 队员姓名与院校名（原型 mobile.html ⑨ 卡片副标题）
	if len(teams) > 0 {
		byID := map[string]map[string]interface{}{}
		for _, t := range teams {
			t["members"] = []string{}
			t["org_name"] = ""
			byID[t["team_id"].(string)] = t
		}
		if pRows, err := s.Store.DB.Query(`SELECT team_id, name FROM persons WHERE contest_id = ? AND role = 'contestant' ORDER BY id`, cid); err == nil {
			for pRows.Next() {
				var tid, pname string
				if pRows.Scan(&tid, &pname) == nil {
					if t := byID[tid]; t != nil {
						t["members"] = append(t["members"].([]string), pname)
					}
				}
			}
			pRows.Close()
		}
		if oRows, err := s.Store.DB.Query(`SELECT id, name FROM organizations WHERE contest_id = ?`, cid); err == nil {
			orgNames := map[string]string{}
			for oRows.Next() {
				var oid, oname string
				if oRows.Scan(&oid, &oname) == nil {
					orgNames[oid] = oname
				}
			}
			oRows.Close()
			for _, t := range teams {
				t["org_name"] = orgNames[t["org_id"].(string)]
			}
		}
	}
	respondJSON(w, http.StatusOK, map[string]interface{}{
		"contest_id":         cid,
		"org_id":             targetOrg,
		"is_frozen":          isFrozen,
		"coach_live_enabled": liveEnabled == 1,
		"coach_live_open":    periodOpen,
		"coach_live_period":  livePeriod,
		"coach_live_delay":   liveDelaySec,
		"teams":              teams,
	})
}

func isCoachPeriodOpen(period, examStage string, isFrozen bool) bool {
	switch period {
	case "all":
		return examStage != "ENDED_LOCKED" && examStage != "THAWED"
	case "before_freeze":
		return examStage == "RUNNING" && !isFrozen
	default: // "running"
		return examStage == "RUNNING" || examStage == "FROZEN"
	}
}

func (s *Server) handleListRooms(w http.ResponseWriter, r *http.Request) {
	subj := s.resolveRequestSubject(r)
	if subj == nil {
		respondJSON(w, http.StatusUnauthorized, map[string]string{"error": "请先登录"})
		return
	}
	cid := strings.TrimSpace(r.URL.Query().Get("contest_id"))
	rows, _ := s.Store.DB.Query(`SELECT id, building_id, name, floor_z, width_px, height_px, rows_hint, cols_hint, vector_elements, print_paused, COALESCE(enabled, 1) FROM rooms ORDER BY id`)
	defer func() {
		if rows != nil {
			rows.Close()
		}
	}()
	out := []map[string]interface{}{}
	for rows != nil && rows.Next() {
		var id, bid, name, vec string
		var fz, wp, hp, rh, ch, pp, en int
		if rows.Scan(&id, &bid, &name, &fz, &wp, &hp, &rh, &ch, &vec, &pp, &en) == nil && subj.AllowsRoom(id) {
			item := map[string]interface{}{
				"id": id, "building_id": bid, "name": name, "floor_z": fz,
				"width_px": wp, "height_px": hp, "rows_hint": rh, "cols_hint": ch,
				"vector_elements": json.RawMessage(vec), "print_paused": pp == 1,
				"enabled": en == 1,
			}
			out = append(out, item)
		}
	}
	if rows != nil {
		rows.Close()
	}
	// 结果集关闭后再统计各机房数量，避免同时占用两个连接
	for _, item := range out {
		for k, v := range s.roomCounts(item["id"].(string), cid) {
			item[k] = v
		}
	}
	respondJSON(w, http.StatusOK, out)
}

func (s *Server) handleGenerateVectorRoom(w http.ResponseWriter, r *http.Request) {
	var spec room.BatchSeatSpec
	if err := json.NewDecoder(r.Body).Decode(&spec); err != nil {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "机房信息无效，请重新填写"})
		return
	}
	if !s.authorizeRoomVector(w, r, "room.edit", spec.RoomID) {
		return
	}
	cnt, err := s.RoomSvc.GenerateVectorRoomGrid(spec)
	if err != nil {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	respondJSON(w, http.StatusOK, map[string]interface{}{"room_id": spec.RoomID, "seats_generated": cnt})
}

func (s *Server) handleListContestSeats(w http.ResponseWriter, r *http.Request) {
	subj := s.resolveRequestSubject(r)
	cid := r.PathValue("cid")
	roomFilter := r.URL.Query().Get("room_id")
	q := `
		SELECT st.id, st.room_id, r.name, COALESCE(r.enabled, 1), st.seat_code, st.row_idx, st.col_idx, st.pos_x, st.pos_y, st.bound_ip, st.status,
		       COALESCE(sa.team_id, ''), COALESCE(t.name, ''), COALESCE(o.name, ''), COALESCE(t.checkin_stage, ''),
		       COALESCE(d.client_id, ''), COALESCE(d.status, 'offline')
		FROM seats st
		JOIN rooms r ON r.id = st.room_id
		LEFT JOIN seat_assignments sa ON sa.contest_id = ? AND sa.seat_id = st.id
		LEFT JOIN teams t ON t.contest_id = sa.contest_id AND t.id = sa.team_id
		LEFT JOIN organizations o ON o.contest_id = t.contest_id AND o.id = t.org_id
		LEFT JOIN devices d ON d.seat_id = st.id
	`
	args := []interface{}{cid}
	if roomFilter != "" {
		q += ` WHERE st.room_id = ?`
		args = append(args, roomFilter)
	} else if r.URL.Query().Get("include_disabled_rooms") != "1" {
		q += ` WHERE COALESCE(r.enabled, 1) = 1`
	}
	q += ` ORDER BY st.room_id, st.seat_code`

	rows, _ := s.Store.DB.Query(q, args...)
	defer func() {
		if rows != nil {
			rows.Close()
		}
	}()
	out := []map[string]interface{}{}
	for rows != nil && rows.Next() {
		var sid, rid, rname, scode, bip, stStatus, tid, tname, oname, cstage, devID, devStatus string
		var rEnabled, rIdx, cIdx int
		var px, py float64
		if rows.Scan(&sid, &rid, &rname, &rEnabled, &scode, &rIdx, &cIdx, &px, &py, &bip, &stStatus, &tid, &tname, &oname, &cstage, &devID, &devStatus) == nil && (subj == nil || subj.AllowsRoom(rid)) {
			out = append(out, map[string]interface{}{
				"seat_id": sid, "room_id": rid, "room_name": rname, "room_enabled": rEnabled == 1, "seat_code": scode,
				"row_idx": rIdx, "col_idx": cIdx, "pos_x": px, "pos_y": py,
				"bound_ip": bip, "status": stStatus, "team_id": tid, "team_name": tname,
				"organization": oname, "checkin_stage": cstage, "device_id": devID, "device_status": devStatus,
			})
		}
	}
	respondJSON(w, http.StatusOK, out)
}

func (s *Server) handleAutoAssignSeats(w http.ResponseWriter, r *http.Request) {
	cnt, err := s.RoomSvc.AntiCheatAutoAssign(r.PathValue("cid"))
	if err != nil {
		respondJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	respondJSON(w, http.StatusOK, map[string]int{"assigned": cnt})
}

func (s *Server) handleHotSwapSeat(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	var req struct {
		TeamID      string `json:"team_id"`
		NewSeatID   string `json:"new_seat_id"`
		NewDeviceID string `json:"new_device_id"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	if err := s.RoomSvc.HotSwapSeat(cid, req.TeamID, req.NewSeatID, req.NewDeviceID); err != nil {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	respondJSON(w, http.StatusOK, map[string]string{"status": "hot_swapped"})
}

func (s *Server) handleLocateSeat(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if !locateQueryOK(q) {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "请至少输入 2 个字"})
		return
	}
	cid := r.PathValue("cid")
	list, err := s.RoomSvc.LocateByQuery(cid, q)
	if err != nil {
		respondJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	// 附带队员姓名（门户寻座结果卡片展示）
	for _, item := range list {
		members := []string{}
		if tid, _ := item["team_id"].(string); tid != "" {
			if rows, err := s.Store.DB.Query(`SELECT name FROM persons WHERE contest_id = ? AND team_id = ? AND role = 'contestant' ORDER BY id`, cid, tid); err == nil {
				for rows.Next() {
					var n string
					if rows.Scan(&n) == nil {
						members = append(members, n)
					}
				}
				rows.Close()
			}
		}
		item["members"] = members
	}
	if list == nil {
		list = []map[string]interface{}{}
	}
	respondJSON(w, http.StatusOK, list)
}

func (s *Server) handleRenderMaterialsPDF(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	kind := r.PathValue("kind") // stickers | passwords | signin | roster
	cols, _ := strconv.Atoi(r.URL.Query().Get("cols"))
	rows, _ := strconv.Atoi(r.URL.Query().Get("rows"))
	split := func(v string) []string {
		out := []string{}
		for _, x := range strings.Split(v, ",") {
			if x = strings.TrimSpace(x); x != "" {
				out = append(out, x)
			}
		}
		return out
	}
	if cols > 6 || rows > 12 {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "行列数过大（最多 6 列 × 12 行）"})
		return
	}
	pdfBytes, err := s.RoomSvc.RenderMaterialsPDF(cid, kind, room.StickerGridSpec{Cols: cols, Rows: rows, RoomIDs: split(r.URL.Query().Get("room_ids")), OrgIDs: split(r.URL.Query().Get("org_ids"))})
	if err != nil {
		respondJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	w.Header().Set("Content-Type", "application/pdf")
	if r.URL.Query().Get("inline") == "1" {
		w.Header().Set("Content-Disposition", fmt.Sprintf(`inline; filename="%s_%s.pdf"`, cid, kind))
	} else {
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s_%s.pdf"`, cid, kind))
	}
	_, _ = w.Write(pdfBytes)
}

func (s *Server) handleListBalloons(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	roomID := r.URL.Query().Get("room_id")
	// 先读完任务编号并关闭结果集，再逐个取详情（详情查询需要连接，结果集未关闭时会同时占用两个连接）
	subj := s.resolveRequestSubject(r)
	var ids []string
	if rows, err := s.Store.DB.Query(`SELECT id FROM balloon_tasks WHERE contest_id=? AND (?='' OR room_id=?) ORDER BY created_at DESC`, cid, roomID, roomID); err == nil {
		for rows.Next() {
			var id string
			if rows.Scan(&id) == nil {
				ids = append(ids, id)
			}
		}
		rows.Close()
	}
	out := []map[string]interface{}{}
	for _, id := range ids {
		{
			if det := s.LogiSvc.GetBalloonTaskDetail(id); det != nil {
				// 只返回本人机房范围内的任务（派送员领取范围外的任务会被拒绝，不应出现在列表里）
				if rid, _ := det["room_id"].(string); subj != nil && rid != "" && !subj.AllowsRoom(rid) {
					continue
				}
				out = append(out, det)
			}
		}
	}
	respondJSON(w, http.StatusOK, out)
}

func (s *Server) handlePauseBalloonPrint(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	var req struct {
		RoomID string `json:"room_id"`
		Paused bool   `json:"paused"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	flushed, err := s.LogiSvc.SetBalloonPrintPaused(cid, req.RoomID, req.Paused)
	if err != nil {
		respondJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	respondJSON(w, http.StatusOK, map[string]interface{}{"paused": req.Paused, "resumed_flushed": flushed})
}

func (s *Server) handleMarkBalloonPrinted(w http.ResponseWriter, r *http.Request) {
	if err := s.LogiSvc.MarkBalloonPrinted(r.PathValue("id")); err != nil {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	respondJSON(w, http.StatusOK, s.LogiSvc.GetBalloonTaskDetail(r.PathValue("id")))
}

func (s *Server) handleMarkBalloonDelivered(w http.ResponseWriter, r *http.Request) {
	id, cid, status, _, _, ok := s.loadBalloon(w, r)
	if !ok {
		return
	}
	if status == "DELIVERED" {
		respondJSON(w, http.StatusConflict, map[string]string{"error": "该气球已送达"})
		return
	}
	// Security 12 §3.3: derive rider identity from authenticated session, never trust client-supplied rider_id
	subj := s.resolveRequestSubject(r)
	riderName := "staff"
	if subj != nil {
		if subj.DisplayName != "" {
			riderName = subj.DisplayName
		} else {
			riderName = subj.Username
		}
	}
	if err := s.LogiSvc.MarkBalloonDelivered(id, riderName); err != nil {
		respondJSON(w, http.StatusConflict, map[string]string{"error": err.Error()})
		return
	}
	s.auditFromReq(r, cid, "确认气球送达", "balloon", id, "派送人: "+riderName, "low")
	respondJSON(w, http.StatusOK, s.LogiSvc.GetBalloonTaskDetail(id))
}

func (s *Server) handleReprintBalloon(w http.ResponseWriter, r *http.Request) {
	id, _, _, _, _, ok := s.loadBalloon(w, r)
	if !ok {
		return
	}
	det, err := s.LogiSvc.ReprintBalloonTicket(id)
	if err != nil {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	respondJSON(w, http.StatusOK, det)
}

func (s *Server) handleGetReceiptTemplate(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_, _ = w.Write(s.LogiSvc.GetReceiptTemplate(r.PathValue("cid")))
}

func (s *Server) handleSaveReceiptTemplate(w http.ResponseWriter, r *http.Request) {
	raw, _ := io.ReadAll(r.Body)
	var meta struct {
		PaperWidthMM int `json:"paper_width_mm"`
	}
	_ = json.Unmarshal(raw, &meta)
	if meta.PaperWidthMM <= 0 {
		meta.PaperWidthMM = 58
	}
	if err := s.LogiSvc.SaveReceiptTemplate(r.PathValue("cid"), meta.PaperWidthMM, raw); err != nil {
		respondJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	respondJSON(w, http.StatusOK, map[string]string{"status": "template_saved_and_pushed"})
}

func (s *Server) handleSubmitCodePrint(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	var req struct {
		TeamID     string `json:"team_id"`
		ClientID   string `json:"client_id"`
		Filename   string `json:"filename"`
		Language   string `json:"language"`
		SourceCode string `json:"source_code"`
	}
	_ = json.NewDecoder(io.LimitReader(r.Body, 2<<20)).Decode(&req)
	// 身份（L-02）：考试机凭设备凭据只能提交本机机位上的队伍；队伍账号只能提交本队；工作人员需 print.manage
	switch {
	case req.ClientID != "":
		if !s.deviceInContest(r, req.ClientID, cid) {
			respondJSON(w, http.StatusUnauthorized, map[string]string{"error": "设备凭据无效，请重启考试端"})
			return
		}
		team, _, _ := s.deviceSeatTeam(cid, req.ClientID)
		if team == "" {
			respondJSON(w, http.StatusForbidden, map[string]string{"error": "本机尚未绑定机位，不能提交打印"})
			return
		}
		if req.TeamID != "" && req.TeamID != team {
			respondJSON(w, http.StatusForbidden, map[string]string{"error": "只能为本机机位上的选手提交打印"})
			return
		}
		req.TeamID = team
	default:
		if subj := s.resolveRequestSubject(r); subj != nil && subj.HasPerm("print.manage") {
			break
		}
		user, role := s.CDS.ResolveCaller(r)
		if role != "team" {
			respondJSON(w, http.StatusUnauthorized, map[string]string{"error": "需要考试机凭据、队伍账号或代码打印管理权限"})
			return
		}
		var owned string
		_ = s.Store.DB.QueryRow(`SELECT COALESCE(team_id,'') FROM portal_users WHERE username=?`, user).Scan(&owned)
		if owned == "" || (req.TeamID != "" && req.TeamID != owned) {
			respondJSON(w, http.StatusForbidden, map[string]string{"error": "只能提交本队的打印"})
			return
		}
		req.TeamID = owned
	}
	res, err := s.LogiSvc.SubmitCodePrint(cid, req.TeamID, req.Filename, req.Language, req.SourceCode)
	if err != nil {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	respondJSON(w, http.StatusOK, res)
}

func (s *Server) handleListCodePrints(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	user, role := s.CDS.ResolveCaller(r)
	if user == "anonymous" && role == "public" {
		respondJSON(w, http.StatusUnauthorized, map[string]string{"error": "需要登录对应队伍或工作人员账号"})
		return
	}

	// Optional room scope filter for room-scoped staff（在打开结果集之前查询，避免同时占用两个连接）
	var allowedRooms map[string]bool
	if cds.IsPrivilegedRole(role) {
		var scopesRaw string
		_ = s.Store.DB.QueryRow(`SELECT COALESCE(room_scopes,'[]') FROM portal_users WHERE username=?`, user).Scan(&scopesRaw)
		var rs []string
		_ = json.Unmarshal([]byte(scopesRaw), &rs)
		if len(rs) > 0 {
			allowedRooms = make(map[string]bool, len(rs))
			for _, rm := range rs {
				allowedRooms[rm] = true
			}
		}
	}

	var (
		rows *sql.Rows
		err  error
	)
	if cds.IsPrivilegedRole(role) {
		rows, err = s.Store.DB.Query(`
			SELECT id, team_id, room_id, room_name, seat_code, filename, language, page_count, status, reprint_count, scan_code, created_at
			FROM print_jobs WHERE contest_id=? ORDER BY created_at DESC
		`, cid)
	} else if role == "team" {
		var ownedTeam string
		_ = s.Store.DB.QueryRow(`SELECT COALESCE(team_id,'') FROM portal_users WHERE username=?`, user).Scan(&ownedTeam)
		if ownedTeam == "" {
			respondJSON(w, http.StatusForbidden, map[string]string{"error": "当前账号未绑定参赛队伍"})
			return
		}
		rows, err = s.Store.DB.Query(`
			SELECT id, team_id, room_id, room_name, seat_code, filename, language, page_count, status, reprint_count, scan_code, created_at
			FROM print_jobs WHERE contest_id=? AND team_id=? ORDER BY created_at DESC
		`, cid, ownedTeam)
	} else {
		respondJSON(w, http.StatusForbidden, map[string]string{"error": "无权查看代码打印任务列表"})
		return
	}
	if err != nil {
		respondJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	defer rows.Close()

	out := []map[string]interface{}{}
	for rows.Next() {
		var id, tid, rid, rname, scode, fn, lang, st, sc, cat string
		var pc, rc int
		if rows.Scan(&id, &tid, &rid, &rname, &scode, &fn, &lang, &pc, &st, &rc, &sc, &cat) == nil {
			if len(allowedRooms) > 0 && !allowedRooms["*"] && rid != "" && !allowedRooms[rid] {
				continue
			}
			out = append(out, map[string]interface{}{
				"id": id, "team_id": tid, "room_id": rid, "room_name": rname, "seat_code": scode,
				"filename": fn, "language": lang, "page_count": pc, "status": st,
				"reprint_count": rc, "scan_code": sc, "pdf_url": "/api/v1/prints/" + id + "/pdf", "created_at": cat,
			})
		}
	}
	respondJSON(w, http.StatusOK, out)
}

func (s *Server) handleGetPrintPDF(w http.ResponseWriter, r *http.Request) {
	user, role := s.CDS.ResolveCaller(r)
	if user == "anonymous" && role == "public" {
		respondJSON(w, http.StatusUnauthorized, map[string]string{"error": "下载代码打印 PDF 需要身份认证"})
		return
	}

	var pdfPath, jobContest, jobTeam, jobRoom string
	err := s.Store.DB.QueryRow(`SELECT pdf_path, contest_id, team_id, COALESCE(room_id,'') FROM print_jobs WHERE id=?`, r.PathValue("id")).
		Scan(&pdfPath, &jobContest, &jobTeam, &jobRoom)
	if err != nil || pdfPath == "" {
		http.NotFound(w, r)
		return
	}

	if cds.IsPrivilegedRole(role) {
		var scopesRaw string
		_ = s.Store.DB.QueryRow(`SELECT COALESCE(room_scopes,'[]') FROM portal_users WHERE username=?`, user).Scan(&scopesRaw)
		var rs []string
		_ = json.Unmarshal([]byte(scopesRaw), &rs)
		if len(rs) > 0 && jobRoom != "" {
			okRoom := false
			for _, rm := range rs {
				if rm == "*" || rm == jobRoom {
					okRoom = true
					break
				}
			}
			if !okRoom {
				respondJSON(w, http.StatusForbidden, map[string]string{"error": "无权下载其他机房的代码打印文件"})
				return
			}
		}
	} else if role == "team" {
		var ownedTeam, ownedContest string
		_ = s.Store.DB.QueryRow(`SELECT COALESCE(team_id,''), COALESCE(contest_id,'') FROM portal_users WHERE username=?`, user).Scan(&ownedTeam, &ownedContest)
		if ownedTeam != jobTeam || (ownedContest != "" && ownedContest != jobContest) {
			respondJSON(w, http.StatusForbidden, map[string]string{"error": "无权下载其他队伍的参赛源代码 PDF"})
			return
		}
	} else {
		respondJSON(w, http.StatusForbidden, map[string]string{"error": "无权下载参赛源代码 PDF"})
		return
	}

	http.ServeFile(w, r, pdfPath)
}

// Photography Center (/photo): uses internal unfrozen rank only for authorized staff; public callers strictly obey freeze rules.
func (s *Server) handlePhotoChecklist(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	_, role := s.CDS.ResolveCaller(r)
	sb, _ := s.CDS.ComputeScoreboard(cid, cds.IsPrivilegedRole(role))
	rankMap := map[string]int{}
	solvedMap := map[string]int{}
	if rows, ok := sb["rows"].([]cds.ScoreboardRow); ok {
		for _, r := range rows {
			rankMap[r.TeamID] = r.Rank
			if sc, ok := r.Score["num_solved"].(int); ok {
				solvedMap[r.TeamID] = sc
			}
		}
	}

	// 后台“通知摄影 / 退回重拍”生成的拍摄请求：手机端置顶并显示原因
	requests := map[string]string{}
	if rq, err := s.Store.DB.Query(`SELECT team_id, reason FROM photo_requests WHERE contest_id = ? AND done = 0 ORDER BY created_at`, cid); err == nil {
		for rq.Next() {
			var tid, reason string
			if rq.Scan(&tid, &reason) == nil {
				requests[tid] = reason
			}
		}
		rq.Close()
	}

	// 统计每支队伍的有效照片数量与最新照片（避免仅上传候选图但未设为主图时显示为“未拍”）
	photoCntMap := map[string]int{}
	latestPhotoMap := map[string]string{}
	if pr, err := s.Store.DB.Query(`
		SELECT team_id, photo_url, is_primary FROM team_photos
		WHERE contest_id = ? AND team_id != '' AND COALESCE(status,'approved') != 'rejected'
		ORDER BY is_primary DESC, created_at DESC`, cid); err == nil {
		for pr.Next() {
			var tid, purl string
			var prim int
			if pr.Scan(&tid, &purl, &prim) == nil {
				photoCntMap[tid]++
				if latestPhotoMap[tid] == "" {
					latestPhotoMap[tid] = purl
				}
			}
		}
		pr.Close()
	}

	membersMap := map[string][]string{}
	if cds.IsPrivilegedRole(role) {
		if mr, err := s.Store.DB.Query(`SELECT team_id, name FROM persons WHERE contest_id = ? AND role = 'contestant' ORDER BY id`, cid); err == nil {
			for mr.Next() {
				var tid, nm string
				if mr.Scan(&tid, &nm) == nil && nm != "" {
					membersMap[tid] = append(membersMap[tid], nm)
				}
			}
			mr.Close()
		}
	}

	rows, _ := s.Store.DB.Query(`
		SELECT t.id, t.name, COALESCE(o.name, ''), t.avatar_url, t.photo_url,
		       COALESCE(st.seat_code, ''), COALESCE(r.id, ''), COALESCE(r.name, ''), COALESCE(st.pos_x, 0), COALESCE(st.pos_y, 0)
		FROM teams t
		LEFT JOIN organizations o ON o.contest_id=t.contest_id AND o.id=t.org_id
		LEFT JOIN seat_assignments sa ON sa.contest_id=t.contest_id AND sa.team_id=t.id
		LEFT JOIN seats st ON st.id=sa.seat_id
		LEFT JOIN rooms r ON r.id=st.room_id
		WHERE t.contest_id=? AND COALESCE(t.hidden,0)=0
	`, cid)
	defer func() {
		if rows != nil {
			rows.Close()
		}
	}()
	out := []map[string]interface{}{}
	for rows != nil && rows.Next() {
		var tid, tname, oname, avatar, photo, scode, rid, rname string
		var px, py float64
		if rows.Scan(&tid, &tname, &oname, &avatar, &photo, &scode, &rid, &rname, &px, &py) == nil {
			reason, requested := requests[tid]
			pcnt := photoCntMap[tid]
			dispPhoto := photo
			if dispPhoto == "" {
				dispPhoto = latestPhotoMap[tid]
			}
			if dispPhoto != "" && pcnt == 0 {
				pcnt = 1
			}
			mems := membersMap[tid]
			if mems == nil {
				mems = []string{}
			}
			out = append(out, map[string]interface{}{
				"requested":      requested,
				"request_reason": reason,
				"team_id":        tid,
				"team_name":      tname,
				"organization":   oname,
				"members":        mems,
				"unfrozen_rank":  rankMap[tid],
				"solved_count":   solvedMap[tid],
				"seat_code":      scode,
				"room_id":        rid,
				"room_name":      rname,
				"pos_x":          px,
				"pos_y":          py,
				"avatar_url":     avatar,
				"photo_url":      dispPhoto,
				"photo_count":    pcnt,
				"has_photo":      dispPhoto != "" || pcnt > 0,
			})
		}
	}
	respondJSON(w, http.StatusOK, out)
}

func (s *Server) handleUploadTeamPhoto(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	if err := r.ParseMultipartForm(16 << 20); err == nil && r.MultipartForm != nil {
		teamID := r.FormValue("team_id")
		seatCode := r.FormValue("seat_code")
		tag := r.FormValue("tag")
		photographer := r.FormValue("photographer")
		file, header, err := r.FormFile("photo")
		if err != nil {
			respondJSON(w, http.StatusBadRequest, map[string]string{"error": "missing photo file"})
			return
		}
		defer file.Close()
		imgBytes, _ := io.ReadAll(file)
		ext := filepath.Ext(header.Filename)
		res, err := s.LogiSvc.SaveTeamSitePhoto(cid, teamID, seatCode, tag, photographer, imgBytes, ext)
		if err != nil {
			respondJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		_, _ = s.Store.DB.Exec(`UPDATE photo_requests SET done = 1 WHERE contest_id = ? AND team_id = ? AND done = 0`, cid, teamID)
		respondJSON(w, http.StatusOK, res)
		return
	}

	// JSON base64 fallback for mobile camera / SPA upload
	var req struct {
		TeamID       string `json:"team_id"`
		SeatCode     string `json:"seat_code"`
		Tag          string `json:"tag"`
		Photographer string `json:"photographer"`
		ImageBase64  []byte `json:"image_bytes"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	res, err := s.LogiSvc.SaveTeamSitePhoto(cid, req.TeamID, req.SeatCode, req.Tag, req.Photographer, req.ImageBase64, ".jpg")
	if err != nil {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	_, _ = s.Store.DB.Exec(`UPDATE photo_requests SET done = 1 WHERE contest_id = ? AND team_id = ? AND done = 0`, cid, req.TeamID)
	respondJSON(w, http.StatusOK, res)
}

func (s *Server) handleSetResolverVisualMode(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	var req struct {
		VisualMode string `json:"resolver_visual_mode"` // ORG_LOGO | TEAM_AVATAR | SITE_PHOTO | BADGE_AND_PHOTO
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	switch req.VisualMode {
	case "ORG_LOGO", "TEAM_AVATAR", "SITE_PHOTO", "BADGE_AND_PHOTO":
	default:
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "展示方式无效"})
		return
	}
	_, _ = s.Store.DB.Exec(`UPDATE contests SET resolver_visual_mode=? WHERE id=?`, req.VisualMode, cid)
	s.saveCerState(cid, s.loadCerState(cid))
	s.CtrlHub.DispatchCommand(cid, control.Scope{Type: "TYPE", Target: "screen"}, "SET_VISUAL_MODE", req, "ceremony")
	respondJSON(w, http.StatusOK, map[string]string{"resolver_visual_mode": req.VisualMode})
}

func (s *Server) handleAdvanceCheckin(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	var req struct {
		TeamID          string            `json:"team_id"`
		TargetStage     string            `json:"target_stage"`
		VerifyInputs    map[string]string `json:"verify_inputs"`
		ProctorOverride bool              `json:"proctor_override"`
		Reason          string            `json:"reason"`
		ClientID        string            `json:"client_id"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	subj := s.resolveRequestSubject(r)
	if req.ProctorOverride {
		if subj == nil || !subj.HasPerm("proctor.checkin") {
			respondJSON(w, http.StatusForbidden, map[string]string{"error": "需要监考检录放行权限"})
			return
		}
		if strings.TrimSpace(req.Reason) == "" {
			respondJSON(w, http.StatusBadRequest, map[string]string{"error": "人工放行必须填写原因"})
			return
		}
		_, _ = s.Store.DB.Exec(`UPDATE teams SET relogin_locked = 0 WHERE contest_id = ? AND id = ?`, cid, req.TeamID)
		s.auditFromReq(r, cid, "检录人工放行", "team", req.TeamID, fmt.Sprintf("目标阶段: %s · 原因: %s", req.TargetStage, req.Reason), "medium")
	} else if subj == nil {
		// Exam machine self-checkin: require either verify_inputs, X-Machine-FP, or registered client_id
		if req.ClientID == "" || !s.deviceInContest(r, req.ClientID, cid) {
			respondJSON(w, http.StatusUnauthorized, map[string]string{"error": "需要有效的考试机凭据或监考授权"})
			return
		}
		var seatTeam string
		_ = s.Store.DB.QueryRow(`SELECT COALESCE(sa.team_id,'') FROM devices d JOIN seat_assignments sa ON sa.seat_id = d.seat_id AND sa.contest_id = ? WHERE d.client_id = ?`, cid, req.ClientID).Scan(&seatTeam)
		if seatTeam != req.TeamID {
			respondJSON(w, http.StatusForbidden, map[string]string{"error": "只能推进本机机位上的队伍"})
			return
		}
	}
	st, err := s.Proctor.AdvanceCheckinStage(cid, req.TeamID, req.TargetStage, req.VerifyInputs)
	if err != nil {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	// In AUTO mode, if a late student completes login after start_time (and before end_time),
	// immediately promote COUNTDOWN_LOCKED -> RUNNING so they can start coding right away!
	if st == "COUNTDOWN_LOCKED" {
		var cmode, stRaw string
		var durSec int
		if s.Store.DB.QueryRow(`SELECT COALESCE(control_mode, 'AUTO'), start_time, duration_sec FROM contests WHERE id=?`, cid).Scan(&cmode, &stRaw, &durSec) == nil {
			if NormalizeControlMode(cmode) == ControlModeAuto {
				if startT, ok := ParseContestTime(stRaw); ok {
					now := s.NTP.Now()
					if durSec <= 0 {
						durSec = 14400
					}
					if !now.Before(startT) && now.Before(startT.Add(time.Duration(durSec)*time.Second)) {
						st = "RUNNING"
						_, _ = s.Store.DB.Exec(`UPDATE teams SET checkin_stage='RUNNING' WHERE contest_id=? AND id=?`, cid, req.TeamID)
					}
				}
			}
		}
	}
	respondJSON(w, http.StatusOK, map[string]string{"checkin_stage": st})
}

func (s *Server) handleVerifySuperPass(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Password  string `json:"password"`
		ClientID  string `json:"client_id"`
		ContestID string `json:"contest_id"`
		ScreenID  string `json:"screen_id"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	subj := s.resolveRequestSubject(r)
	machineFP := strings.TrimSpace(r.Header.Get("X-Machine-FP"))
	screenTok := strings.TrimSpace(r.Header.Get("X-Screen-Token"))
	if subj == nil && machineFP == "" && strings.TrimSpace(req.ClientID) == "" && strings.TrimSpace(req.ScreenID) == "" && screenTok == "" {
		respondJSON(w, http.StatusUnauthorized, map[string]string{"error": "仅允许已注册终端设备或工作人员验证维护密码"})
		return
	}
	ok, pinHash := s.verifyMaintenancePinInput(req.Password, req.ContestID)
	if !ok {
		respondJSON(w, http.StatusUnauthorized, map[string]string{"error": "维护密码有误（可在控制中心“客户端分发”或“系统状态”中查看和统一修改）"})
		return
	}
	targetID := strings.TrimSpace(req.ClientID)
	if targetID == "" {
		targetID = strings.TrimSpace(req.ScreenID)
	}
	s.auditFromReq(r, strings.TrimSpace(req.ContestID), "验证全局维护密码", "device", targetID, "通过维护密码核验", "low")
	respondJSON(w, http.StatusOK, map[string]interface{}{
		"verified":              true,
		"self_learning_enabled": true,
		"pin_sha256":            pinHash,
	})
}

func (s *Server) handleListLearningSamples(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	rows, _ := s.Store.DB.Query(`
		SELECT id, room_id, category, fingerprint, display_value, signer_or_parent, sha256, hit_count, device_count, tag_status, last_seen_at
		FROM learning_samples WHERE contest_id=? ORDER BY hit_count DESC, last_seen_at DESC
	`, cid)
	defer func() {
		if rows != nil {
			rows.Close()
		}
	}()
	out := []map[string]interface{}{}
	for rows != nil && rows.Next() {
		var id, rid, cat, fp, dv, sp, sha, ts, lsa string
		var hc, dc int
		if rows.Scan(&id, &rid, &cat, &fp, &dv, &sp, &sha, &hc, &dc, &ts, &lsa) == nil {
			out = append(out, map[string]interface{}{
				"id": id, "room_id": rid, "category": cat, "fingerprint": fp, "display_value": dv,
				"signer_or_parent": sp, "sha256": sha, "hit_count": hc, "device_count": dc, "tag_status": ts, "last_seen_at": lsa,
			})
		}
	}
	respondJSON(w, http.StatusOK, out)
}

func (s *Server) handleIngestLearningSamples(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	var req struct {
		RoomID   string                 `json:"room_id"`
		ClientID string                 `json:"client_id"`
		Items    []proctor.LearningItem `json:"items"`
	}
	_ = json.NewDecoder(io.LimitReader(r.Body, 8<<20)).Decode(&req)
	// 学习样本只接受本赛事考试机（设备凭据）或有策略管理权限的工作人员（L-02）
	if req.ClientID != "" {
		if !s.deviceInContest(r, req.ClientID, cid) {
			respondJSON(w, http.StatusUnauthorized, map[string]string{"error": "设备凭据无效"})
			return
		}
		var room string
		_ = s.Store.DB.QueryRow(`SELECT COALESCE(room_id,'') FROM devices WHERE client_id=?`, req.ClientID).Scan(&room)
		if room != "" {
			req.RoomID = room
		}
	} else if subj := s.resolveRequestSubject(r); subj == nil || !subj.HasPerm("policy.edit") {
		respondJSON(w, http.StatusUnauthorized, map[string]string{"error": "需要考试机凭据或考试策略权限"})
		return
	}
	merged, err := s.Proctor.IngestLearningBatch(cid, req.RoomID, req.Items)
	if err != nil {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	respondJSON(w, http.StatusOK, map[string]int{"merged": merged})
}

func (s *Server) handleTagLearningSamples(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	var req struct {
		RoomID    string   `json:"room_id"`
		SampleIDs []string `json:"sample_ids"`
		Action    string   `json:"action"` // IGNORE | WATCH | BLOCK
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	cnt, err := s.Proctor.TagLearningSamples(cid, req.RoomID, req.SampleIDs, req.Action)
	if err != nil {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	respondJSON(w, http.StatusOK, map[string]interface{}{"tagged": cnt, "action": req.Action})
}

func (s *Server) handleListAlerts(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	roomID := r.URL.Query().Get("room_id")
	rows, _ := s.Store.DB.Query(`
		SELECT id, room_id, seat_code, team_id, device_id, severity, alert_type, title, detail_json, screenshot_url, video_offset_sec, hit_count, status, created_at
		FROM proctor_alerts WHERE contest_id=? AND (?='' OR room_id=?) ORDER BY created_at DESC LIMIT 200
	`, cid, roomID, roomID)
	defer func() {
		if rows != nil {
			rows.Close()
		}
	}()
	out := []map[string]interface{}{}
	for rows != nil && rows.Next() {
		var id, rid, scode, tid, did, sev, atype, title, det, surl, st, cat string
		var voff, hc int
		if rows.Scan(&id, &rid, &scode, &tid, &did, &sev, &atype, &title, &det, &surl, &voff, &hc, &st, &cat) == nil {
			out = append(out, map[string]interface{}{
				"id": id, "room_id": rid, "seat_code": scode, "team_id": tid, "device_id": did,
				"severity": sev, "alert_type": atype, "title": title, "detail": json.RawMessage(det),
				"screenshot_url": surl, "video_offset_sec": voff, "hit_count": hc, "status": st,
				"hls_stream_url": fmt.Sprintf("/stream/%s/teams/%s/desktop/live.m3u8", cid, tid),
				"created_at":     cat,
			})
		}
	}
	respondJSON(w, http.StatusOK, out)
}

func (s *Server) handleCreateTicket(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	var req struct {
		RoomID   string `json:"room_id"`
		SeatCode string `json:"seat_code"`
		TeamID   string `json:"team_id"`
		DeviceID string `json:"device_id"`
		Category string `json:"category"`
		Message  string `json:"message"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	id, err := s.Proctor.CreateHelpdeskTicket(cid, req.RoomID, req.SeatCode, req.TeamID, req.DeviceID, req.Category, req.Message)
	if err != nil {
		respondJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	respondJSON(w, http.StatusOK, map[string]string{"ticket_id": id, "status": "OPEN"})
}

func (s *Server) handleListTickets(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	roomID := r.URL.Query().Get("room_id")
	subj := s.resolveRequestSubject(r) // 打开结果集之前解析身份，避免同时占用两个连接
	rows, _ := s.Store.DB.Query(`
		SELECT id, room_id, seat_code, team_id, category, message, status, assignee, created_at
		FROM floor_tickets WHERE contest_id=? AND (?='' OR room_id=?) ORDER BY created_at DESC
	`, cid, roomID, roomID)
	defer func() {
		if rows != nil {
			rows.Close()
		}
	}()
	out := []map[string]interface{}{}
	for rows != nil && rows.Next() {
		var id, rid, scode, tid, cat, msg, st, asg, ctime string
		if rows.Scan(&id, &rid, &scode, &tid, &cat, &msg, &st, &asg, &ctime) == nil {
			if subj != nil && rid != "" && !subj.AllowsRoom(rid) {
				continue
			}
			out = append(out, map[string]interface{}{
				"id": id, "room_id": rid, "seat_code": scode, "team_id": tid,
				"category": cat, "message": msg, "status": st, "assignee": asg, "created_at": ctime,
			})
		}
	}
	respondJSON(w, http.StatusOK, out)
}

func (s *Server) handleResolveTicket(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	user, _ := s.CDS.ResolveCaller(r)
	var roomID string
	if err := s.Store.DB.QueryRow(`SELECT room_id FROM floor_tickets WHERE id = ?`, id).Scan(&roomID); err != nil {
		respondJSON(w, http.StatusNotFound, map[string]string{"error": "工单不存在"})
		return
	}
	if subj := s.resolveRequestSubject(r); subj != nil && roomID != "" && !subj.AllowsRoom(roomID) {
		respondJSON(w, http.StatusForbidden, map[string]string{"error": "你没有该机房的访问权限"})
		return
	}
	_, _ = s.Store.DB.Exec(`UPDATE floor_tickets SET status='RESOLVED', assignee=?, resolved_at=? WHERE id=?`,
		user, time.Now().Format(time.RFC3339), id)
	respondJSON(w, http.StatusOK, map[string]string{"id": id, "status": "RESOLVED"})
}

func (s *Server) handleListDevices(w http.ResponseWriter, _ *http.Request) {
	rows, _ := s.Store.DB.Query(`
		SELECT d.client_id, d.client_type, d.name, d.ip_addr, d.room_id, d.seat_id, COALESCE(st.seat_code, ''),
		       d.contest_id, d.version, d.hls_stream_url, d.status, d.telemetry_json, d.last_seen_at
		FROM devices d LEFT JOIN seats st ON st.id = d.seat_id
		ORDER BY d.client_type, d.room_id, d.client_id
	`)
	defer func() {
		if rows != nil {
			rows.Close()
		}
	}()
	out := []map[string]interface{}{}
	for rows != nil && rows.Next() {
		var cid, ctype, name, ip, rid, sid, scode, contID, ver, hls, st, tele, lsa string
		if rows.Scan(&cid, &ctype, &name, &ip, &rid, &sid, &scode, &contID, &ver, &hls, &st, &tele, &lsa) == nil {
			out = append(out, map[string]interface{}{
				"client_id": cid, "client_type": ctype, "name": name, "ip_addr": ip,
				"room_id": rid, "seat_id": sid, "seat_code": scode, "contest_id": contID,
				"version": ver, "hls_stream_url": hls, "status": st,
				"telemetry": json.RawMessage(tele), "last_seen_at": lsa,
			})
		}
	}
	respondJSON(w, http.StatusOK, map[string]interface{}{
		"devices":              out,
		"presentation_clients": s.PresHub.ListDisplayClients(),
	})
}

func (s *Server) handleScanResolve(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Code string `json:"code"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	parsed, err := s.Signer.Verify(req.Code)
	if err != nil {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}

	var entity interface{}
	var actions []string
	var destination interface{}

	lookupDestination := func(cid, seatCodeOrTeamID string) interface{} {
		if seatCodeOrTeamID == "" {
			return nil
		}
		locs, _ := s.RoomSvc.LocateByQuery(cid, seatCodeOrTeamID)
		if len(locs) > 0 {
			return locs[0]
		}
		return nil
	}

	switch parsed.Type {
	case scan.TypeBalloon:
		det := s.LogiSvc.GetBalloonTaskDetail(parsed.EntityID)
		entity = det
		actions = []string{"mark_delivered", "reprint_balloon"}
		if det != nil {
			sc, _ := det["seat_code"].(string)
			destination = lookupDestination(parsed.ContestID, sc)
		}
	case scan.TypePrint:
		var tid, scode, fn, st string
		_ = s.Store.DB.QueryRow(`SELECT team_id, seat_code, filename, status FROM print_jobs WHERE id=?`, parsed.EntityID).
			Scan(&tid, &scode, &fn, &st)
		entity = map[string]string{"id": parsed.EntityID, "team_id": tid, "seat_code": scode, "filename": fn, "status": st}
		actions = []string{"mark_print_delivered", "reprint_code"}
		destination = lookupDestination(parsed.ContestID, scode)
	case scan.TypeSeat:
		var scode, rid string
		_ = s.Store.DB.QueryRow(`SELECT seat_code, room_id FROM seats WHERE id=?`, parsed.EntityID).Scan(&scode, &rid)
		entity = map[string]string{"seat_id": parsed.EntityID, "seat_code": scode, "room_id": rid}
		actions = []string{"hot_swap_here", "approve_checkin", "reset_checkin"}
		destination = lookupDestination(parsed.ContestID, scode)
	case scan.TypeDevice:
		var sid, rid, ip string
		_ = s.Store.DB.QueryRow(`SELECT seat_id, room_id, ip_addr FROM devices WHERE client_id=?`, parsed.EntityID).Scan(&sid, &rid, &ip)
		entity = map[string]string{"client_id": parsed.EntityID, "seat_id": sid, "room_id": rid, "ip_addr": ip}
		actions = []string{"bind_seat", "hot_swap_here", "unlock_relogin", "approve_checkin"}
	case scan.TypeTeamBadge:
		var tname, cls string
		_ = s.Store.DB.QueryRow(`SELECT name, class_name FROM teams WHERE contest_id=? AND id=?`, parsed.ContestID, parsed.EntityID).Scan(&tname, &cls)
		entity = map[string]string{"team_id": parsed.EntityID, "team_name": tname, "class_name": cls}
		actions = []string{"approve_checkin", "update_team_info"}
		destination = lookupDestination(parsed.ContestID, parsed.EntityID)
	case scan.TypeAwardCert:
		var cit, tname, oname string
		_ = s.Store.DB.QueryRow(`SELECT citation, team_name, org_name FROM certificates WHERE code=?`, parsed.EntityID).Scan(&cit, &tname, &oname)
		entity = map[string]string{"code": parsed.EntityID, "citation": cit, "team_name": tname, "org_name": oname}
		actions = []string{"verify_authentic"}
	}

	respondJSON(w, http.StatusOK, map[string]interface{}{
		"parsed":                 parsed,
		"entity":                 entity,
		"destination_navigation": destination,
		"available_actions":      actions,
	})
}

func (s *Server) handleScanAction(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Code   string            `json:"code"`
		Action string            `json:"action"`
		Params map[string]string `json:"params"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	parsed, err := s.Signer.Verify(req.Code)
	if err != nil {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}

	switch req.Action {
	case "mark_delivered":
		_ = s.LogiSvc.MarkBalloonDelivered(parsed.EntityID, req.Params["rider_id"])
	case "reprint_balloon":
		_, _ = s.LogiSvc.ReprintBalloonTicket(parsed.EntityID)
	case "mark_print_delivered":
		_, _ = s.Store.DB.Exec(`UPDATE print_jobs SET status='DELIVERED', delivered_at=? WHERE id=?`, time.Now().Format(time.RFC3339), parsed.EntityID)
	case "reprint_code":
		_, _ = s.LogiSvc.ReprintCodeJob(parsed.EntityID)
	case "bind_seat":
		seatID := req.Params["seat_id"]
		var rid string
		_ = s.Store.DB.QueryRow(`SELECT room_id FROM seats WHERE id=?`, seatID).Scan(&rid)
		_, _ = s.Store.DB.Exec(`UPDATE devices SET seat_id=?, room_id=?, contest_id=? WHERE client_id=?`,
			seatID, rid, parsed.ContestID, parsed.EntityID)
		_, _ = s.Store.DB.Exec(`UPDATE seat_assignments SET device_id=? WHERE contest_id=? AND seat_id=?`,
			parsed.EntityID, parsed.ContestID, seatID)
		s.CtrlHub.DispatchCommand(parsed.ContestID, control.Scope{Type: "CLIENT", Target: parsed.EntityID},
			"RELOAD_BOOTSTRAP", map[string]string{"seat_id": seatID}, "scan_bind")
	case "hot_swap_here":
		teamID := req.Params["team_id"]
		newSeatID := req.Params["seat_id"]
		devID := ""
		if parsed.Type == scan.TypeDevice {
			devID = parsed.EntityID
		} else if parsed.Type == scan.TypeSeat && newSeatID == "" {
			newSeatID = parsed.EntityID
		}
		if err := s.RoomSvc.HotSwapSeat(parsed.ContestID, teamID, newSeatID, devID); err != nil {
			respondJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
	case "unlock_relogin", "approve_checkin":
		tid := req.Params["team_id"]
		if parsed.Type == scan.TypeTeamBadge {
			tid = parsed.EntityID
		}
		now := s.NTP.Now().Format(time.RFC3339Nano)
		_, err := s.Store.DB.Exec(`
			UPDATE teams SET
			    checked_in_at = CASE
			        WHEN checkin_stage IN ('COUNTDOWN_LOCKED', 'RUNNING') THEN COALESCE(NULLIF(checked_in_at, ''), ?)
			        ELSE ?
			    END,
			    relogin_locked = 0,
			    checkin_stage = 'COUNTDOWN_LOCKED'
			WHERE contest_id=? AND id=?
		`, now, now, parsed.ContestID, tid)
		if err != nil {
			respondJSON(w, http.StatusInternalServerError, map[string]string{"error": "未能更新检录状态"})
			return
		}
	case "update_team_info":
		if name := req.Params["team_name"]; name != "" {
			_, _ = s.Store.DB.Exec(`UPDATE teams SET name=? WHERE contest_id=? AND id=?`, name, parsed.ContestID, parsed.EntityID)
		}
	}
	respondJSON(w, http.StatusOK, map[string]string{"status": "executed", "action": req.Action})
}

func (s *Server) handleComputeAwards(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	spec := award.DefaultRuleSpec()
	_ = json.NewDecoder(r.Body).Decode(&spec)
	res, err := s.AwardSvc.ComputeAndPersistAwards(cid, spec)
	if err != nil {
		respondJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	respondJSON(w, http.StatusOK, res)
}

func (s *Server) handleSaveManualAwards(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	var req struct {
		Awards []award.ManualAwardItem `json:"awards"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	res, err := s.AwardSvc.SaveManualAwards(cid, req.Awards)
	if err != nil {
		respondJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	respondJSON(w, http.StatusOK, res)
}

func (s *Server) handleListRegistrationSeats(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	roomFilter := r.URL.Query().Get("room_id")
	snap, err := s.RoomSvc.ListRegistrationSeats(cid, roomFilter)
	if err != nil {
		respondJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	respondJSON(w, http.StatusOK, snap)
}

func (s *Server) handleClaimRegistrationSeat(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	_, role := s.CDS.ResolveCaller(r)
	var req struct {
		SeatID     string `json:"seat_id"`
		ClientID   string `json:"client_id"`
		DeviceID   string `json:"device_id"`
		MachineFP  string `json:"machine_fp"`
		MAC        string `json:"mac"`
		MACAddr    string `json:"mac_addr"`
		IP         string `json:"ip"`
		IPAddr     string `json:"ip_addr"`
		Subnet     string `json:"subnet"`
		SubnetCIDR string `json:"subnet_cidr"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	if req.ClientID == "" {
		req.ClientID = req.DeviceID
	}
	if req.MAC == "" {
		req.MAC = req.MACAddr
	}
	if req.IP == "" {
		req.IP = req.IPAddr
	}
	if req.Subnet == "" {
		req.Subnet = req.SubnetCIDR
	}
	if req.IP == "" {
		req.IP = hostOnly(r.RemoteAddr)
	}
	res, err := s.RoomSvc.ClaimSeatInRegistration(cid, req.SeatID, req.ClientID, req.MachineFP, req.MAC, req.IP, req.Subnet, cds.IsPrivilegedRole(role))
	if err != nil {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	respondJSON(w, http.StatusOK, res)
}

func (s *Server) handleGetNetworkPolicy(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	roomID := r.URL.Query().Get("room_id")
	respondJSON(w, http.StatusOK, s.Proctor.GetNetworkPolicy(cid, roomID))
}

func (s *Server) handleSaveNetworkPolicy(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	user, _ := s.CDS.ResolveCaller(r)
	var req proctor.NetworkPolicy
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	saved, delivered, err := s.Proctor.SaveAndBroadcastNetworkPolicy(cid, req.RoomID, req, user)
	if err != nil {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	respondJSON(w, http.StatusOK, map[string]interface{}{
		"policy":            saved,
		"delivered_devices": delivered,
	})
}

func (s *Server) handleFlushOfflineAlerts(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	var req struct {
		ClientID string                     `json:"client_id"`
		RoomID   string                     `json:"room_id"`
		SeatCode string                     `json:"seat_code"`
		TeamID   string                     `json:"team_id"`
		Items    []proctor.OfflineEventItem `json:"items"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 4<<20)).Decode(&req); err != nil {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	// 只接受本赛事考试机凭设备凭据补传；机房、机位、队伍以服务器记录为准，不信任请求体（L-02）
	if req.ClientID == "" || !s.deviceInContest(r, req.ClientID, cid) {
		respondJSON(w, http.StatusUnauthorized, map[string]string{"error": "设备凭据无效"})
		return
	}
	s.CtrlHub.TouchClientActivity(req.ClientID)
	if len(req.Items) > 500 {
		req.Items = req.Items[:500]
	}
	if team, room, seat := s.deviceSeatTeam(cid, req.ClientID); team != "" {
		req.TeamID, req.RoomID, req.SeatCode = team, room, seat
	} else {
		var room string
		_ = s.Store.DB.QueryRow(`SELECT COALESCE(room_id,'') FROM devices WHERE client_id=?`, req.ClientID).Scan(&room)
		req.TeamID, req.RoomID, req.SeatCode = "", room, ""
	}
	accepted, err := s.Proctor.IngestOfflineAlertBatch(cid, req.ClientID, req.RoomID, req.SeatCode, req.TeamID, req.Items)
	if err != nil {
		respondJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	respondJSON(w, http.StatusOK, map[string]int{"accepted": accepted, "received": len(req.Items)})
}

func (s *Server) handleGetCeremonySlides(w http.ResponseWriter, r *http.Request) {
	perSlide, _ := strconv.Atoi(r.URL.Query().Get("per_slide"))
	res, err := s.AwardSvc.BuildCeremonySlides(r.PathValue("cid"), perSlide)
	if err != nil {
		respondJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	respondJSON(w, http.StatusOK, res)
}

func (s *Server) handleIssueCertificates(w http.ResponseWriter, r *http.Request) {
	cnt, err := s.AwardSvc.IssueCertificates(r.PathValue("cid"))
	if err != nil {
		respondJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	respondJSON(w, http.StatusOK, map[string]int{"issued": cnt})
}

func (s *Server) handleVerifyCertificate(w http.ResponseWriter, r *http.Request) {
	code := r.PathValue("code")
	var cid, cit, tname, oname, members, coach, st, rrsn, iat string
	err := s.Store.DB.QueryRow(`
		SELECT contest_id, citation, team_name, org_name, members_text, coach_name, COALESCE(status,'valid'), COALESCE(revoke_reason,''), issued_at
		FROM certificates WHERE code=? OR scan_code=?
	`, code, code).Scan(&cid, &cit, &tname, &oname, &members, &coach, &st, &rrsn, &iat)
	if err != nil {
		respondJSON(w, http.StatusNotFound, map[string]interface{}{"authentic": false, "error": "未查询到对应获奖证书"})
		return
	}
	_, _ = s.Store.DB.Exec(`UPDATE certificates SET verify_count = COALESCE(verify_count,0) + 1 WHERE code = ? OR scan_code = ?`, code, code)
	respondJSON(w, http.StatusOK, map[string]interface{}{
		"authentic":     st != "revoked",
		"status":        st,
		"revoke_reason": rrsn,
		"code":          code,
		"contest_id":    cid,
		"citation":      cit,
		"team_name":     tname,
		"organization":  oname,
		"members":       members,
		"coach_name":    coach,
		"issued_at":     iat,
	})
}

// handleCommandCenterThreeDomains feeds the rotating Command Center BigScreen (竞赛口 / 系统口 / 监考口)!
// Unprivileged callers strictly receive public freeze-compliant standings and AC counts.
func (s *Server) handleDownloadsCatalog(w http.ResponseWriter, _ *http.Request) {
	published, _ := s.P2PMgr.ListLatestPackages()
	catalog := []map[string]interface{}{
		{"app_id": "launcher", "name": "统一轻量启动器 (P2P 母盘部署端)", "role": "全场客户机通用底座 (~2MB)", "desc": "装机唯一预置程序，启动自动 NTP 校时并通过同机房同网段 LAN P2P 拉取客户端与热更新", "cmd_flag": "--role exam-client", "requires_worker_auth": false, "allowed_roles": []string{}},
		{"app_id": "exam-client", "name": "考试客户端 (Electron + Windows 深度管控)", "role": "参赛选手机位", "desc": "7阶段锁屏签到、全屏机位登记、屏幕二维码热换座、超级密码自学习、离线完赛保护与网络白名单", "cmd_flag": "--role exam-client", "requires_worker_auth": false, "allowed_roles": []string{}},
		{"app_id": "screen-client", "name": "大屏客户端 (4K Kiosk & 官方 Presentation)", "role": "赛场主屏 / 机房副屏", "desc": "免地址栏全屏态势大屏、赛前座位分布图、一血炫光弹窗、颁奖典礼展示页及官方 Presentation 中文预配包", "cmd_flag": "--role screen-client", "requires_worker_auth": true, "allowed_roles": []string{"admin", "staff", "presAdmin", "presentation"}},
		{"app_id": "balloon-client", "name": "气球小票客户端 (Python ESC/POS GUI)", "role": "各机房分球点", "desc": "支持 9100/Win32Raw/USB/串口热敏机、58/80mm 实时仿真预览、可编辑模板、语音播报、启停与重打", "cmd_flag": "--role balloon-client", "requires_worker_auth": true, "allowed_roles": []string{"admin", "staff", "balloon"}},
		{"app_id": "print-client", "name": "代码打印客户端 (激光机分机房路由端)", "role": "各机房代码打印站", "desc": "自动拉取带大字机位封面与 PRT 二维码的代码 PDF 输出至对应激光打印机", "cmd_flag": "--role print-client", "requires_worker_auth": true, "allowed_roles": []string{"admin", "staff", "balloon"}},
		{"app_id": "command-client", "name": "指挥中心客户端 (总控驾驶舱 & 三口轮播大屏)", "role": "赛事总控室 / 导演组", "desc": "全设备超级远控中心、竞赛口/系统口/监考口三视角轮播监控大屏", "cmd_flag": "--role command-client", "requires_worker_auth": true, "allowed_roles": []string{"admin", "staff", "presAdmin", "proctor"}},
		{"app_id": "live-client", "name": "直播客户端套件 (ICPC Live v3 + OBS + Resolver)", "role": "赛事直播导播台 / 闭幕式滚榜", "desc": "预置本地增强型 CDS 地址与微软雅黑字体的 ICPC Live v3 透明图层模板与官方 Resolver 滚榜套件", "cmd_flag": "--role live-client", "requires_worker_auth": true, "allowed_roles": []string{"admin", "staff", "presAdmin", "presentation"}},
	}
	respondJSON(w, http.StatusOK, map[string]interface{}{
		"catalog":            catalog,
		"published_packages": published,
		"p2p_metrics":        s.P2PMgr.Stats(),
	})
}

func (s *Server) handleP2PAnnounce(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ClientID   string   `json:"client_id"`
		SubnetCIDR string   `json:"subnet_cidr"`
		RoomID     string   `json:"room_id"`
		PeerURL    string   `json:"peer_url"`
		Chunks     []string `json:"chunks"`
		WantChunk  string   `json:"want_chunk"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	if len(req.Chunks) > 0 || req.PeerURL != "" {
		s.P2PMgr.AnnouncePeer(req.ClientID, req.SubnetCIDR, req.RoomID, req.PeerURL, req.Chunks)
	}
	var peers []string
	if req.WantChunk != "" {
		peers = s.P2PMgr.QueryPeersForChunk(req.ClientID, req.SubnetCIDR, req.RoomID, req.WantChunk)
	}
	respondJSON(w, http.StatusOK, map[string]interface{}{"lan_peers": peers})
}

func (s *Server) handleDownloadP2PChunk(w http.ResponseWriter, r *http.Request) {
	sha := r.PathValue("sha256")
	clientID := r.URL.Query().Get("client_id")
	subnet := r.URL.Query().Get("subnet")
	roomID := r.URL.Query().Get("room_id")

	// If same-subnet/room LAN peers already hold this chunk, advise peer list header or redirect!
	peers := s.P2PMgr.QueryPeersForChunk(clientID, subnet, roomID, sha)
	if len(peers) > 0 && r.URL.Query().Get("force_origin") != "1" {
		w.Header().Set("X-LAN-Peers", strings.Join(peers, ","))
		http.Redirect(w, r, peers[0], http.StatusTemporaryRedirect)
		return
	}

	subnetKey := subnet
	if subnetKey == "" {
		subnetKey = roomID
	}
	if !s.P2PMgr.AcquireSeederSlot(subnetKey) {
		w.Header().Set("Retry-After", "2")
		respondJSON(w, http.StatusTooManyRequests, map[string]interface{}{
			"error":     "seeder_throttled_wait_for_lan_peer",
			"lan_peers": peers,
		})
		return
	}
	defer s.P2PMgr.ReleaseSeederSlot(subnetKey)

	p := s.P2PMgr.ChunkFilePath(sha)
	if _, err := os.Stat(p); err != nil {
		http.NotFound(w, r)
		return
	}
	if fi, err := os.Stat(p); err == nil {
		s.P2PMgr.RecordServed(fi.Size())
	}
	http.ServeFile(w, r, p)
}

func (s *Server) handleOpenAPISpec(w http.ResponseWriter, _ *http.Request) {
	respondJSON(w, http.StatusOK, s.buildOpenAPISpec())
}

func (s *Server) handleOpenAPIDocsUI(w http.ResponseWriter, _ *http.Request) {
	html := `<!doctype html><html><head><meta charset="utf-8"/><title>XCPC-Hub API 中心</title>
<style>body{font-family:system-ui,-apple-system,sans-serif;background:#0f172a;color:#f8fafc;margin:0;padding:24px}
.box{max-width:1100px;margin:0 auto;background:#1e293b;border:1px solid #334155;border-radius:12px;padding:20px}
input,select,textarea{background:#0f172a;color:#f8fafc;border:1px solid #475569;border-radius:6px;padding:8px;width:100%;box-sizing:border-box}
button{background:#2563eb;color:#fff;border:0;border-radius:6px;padding:8px 16px;cursor:pointer;font-weight:600}
.ep{padding:10px;border-bottom:1px solid #334155;display:flex;justify-content:space-between;align-items:center;font-size:13px}
code{color:#38bdf8}</style></head><body>
<div class="box"><h2>XCPC-Hub 开放 API 调试与配置中心 (OpenAPI 3.1)</h2>
<p style="color:#94a3b8;font-size:13px">授权工作人员填入 Bearer Token 即可直接调试并调整全系统配置。规范 JSON: <a href="/api/openapi.json" style="color:#38bdf8">/api/openapi.json</a></p>
<div style="display:grid;grid-template-columns:1fr 2fr;gap:16px;margin-top:16px">
<div id="list">加载中...</div>
<div>
  <label style="font-size:12px">Staff Bearer Token</label><input id="tok" type="password" placeholder="请输入授权工作人员 Bearer Token" style="margin-bottom:8px"/>
  <div style="display:flex;gap:8px;margin-bottom:8px"><select id="m" style="width:110px"><option>GET</option><option>POST</option><option>PUT</option></select><input id="u" value="/api/v1/time"/></div>
  <textarea id="b" rows="5" placeholder='{"key":"value"}'></textarea>
  <div style="margin-top:8px"><button onclick="send()">发送 API 请求</button></div>
  <pre id="out" style="background:#020617;padding:12px;border-radius:8px;overflow:auto;max-height:360px;font-size:12px"></pre>
</div></div></div>
<script>
fetch('/api/openapi.json').then(r=>r.json()).then(d=>{
  const el=document.getElementById('list'); el.innerHTML='';
  Object.entries(d.paths).forEach(([p,ops])=>{
    Object.entries(ops).forEach(([m,info])=>{
      const div=document.createElement('div'); div.className='ep';
      div.innerHTML='<div><b>'+m.toUpperCase()+'</b> <code>'+p+'</code><div style="color:#94a3b8;font-size:12px">'+info.summary+'</div></div>';
      div.style.cursor='pointer';
      div.onclick=()=>{document.getElementById('m').value=m.toUpperCase();document.getElementById('u').value=p.replace('{cid}','demo2026');};
      el.appendChild(div);
    });
  });
});
async function send(){
  const m=document.getElementById('m').value, u=document.getElementById('u').value, b=document.getElementById('b').value, t=document.getElementById('tok').value;
  const opts={method:m, headers:{'Authorization':'Bearer '+t,'Content-Type':'application/json'}};
  if(m!=='GET' && b.trim()) opts.body=b;
  const r=await fetch(u,opts); const txt=await r.text();
  document.getElementById('out').textContent='HTTP '+r.status+'\n'+txt;
}
</script></body></html>`
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write([]byte(html))
}

func respondJSON(w http.ResponseWriter, status int, v interface{}) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
