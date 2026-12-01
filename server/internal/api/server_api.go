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
	"xcpc-hub/server/internal/export"
	"xcpc-hub/server/internal/media"
	"xcpc-hub/server/internal/ntp"
	"xcpc-hub/server/internal/p2p"
	"xcpc-hub/server/internal/presws"
	"xcpc-hub/server/internal/scan"
	"xcpc-hub/server/internal/storage"
)

type Server struct {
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

func NewServer(cfg *config.Config, store *storage.Store) (*Server, error) {
	evBus := bus.NewEventBus()
	ntpSvc := ntp.NewService(cfg.NTPAddr, cfg.UpstreamNTPServers, cfg.NTPSyncIntervalSec)
	signer := scan.NewSigner(cfg.ScanSecret, ntpSvc.Now)
	ctrlHub := control.NewHub(store, evBus)
	cdsEng := cds.NewEngine(store, evBus)
	presHub := presws.NewHub(cdsEng)
	mediaGW, err := media.NewGateway(store, cdsEng, cfg.DataDir)
	if err != nil {
		return nil, err
	}
	p2pMgr, err := p2p.NewManager(store, cfg.DataDir, cfg.ChunkSizeBytes, cfg.MaxSeedersPerSubnet, cfg.TokenSecret)
	if err != nil {
		return nil, err
	}
	adpRunner := adapter.NewRunner(cdsEng)
	roomSvc := room.NewService(store, cdsEng, ctrlHub, signer)
	logiSvc := logistics.NewService(store, evBus, cdsEng, ctrlHub, signer, cfg.DataDir)
	procSvc := proctor.NewService(store, evBus, cdsEng, ctrlHub, cfg.SuperPasswordSecret)
	awdSvc := award.NewService(store, cdsEng, signer, cfg.DataDir)

	return &Server{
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
	}, nil
}

func (s *Server) RegisterAllRoutes(mux *http.ServeMux) {
	// 1. Standard CLICS 2023-06 + Presentation WS + Media HLS Gateway
	s.CDS.RegisterRoutes(mux)
	s.PresHub.RegisterRoutes(mux)
	s.MediaGW.RegisterRoutes(mux)

	// 2. Unified Device Control Plane WSS
	mux.HandleFunc("GET /api/v1/control/ws", s.CtrlHub.ServeWS)

	// 3. OpenAPI 3.1 Documentation & Interactive API Center
	mux.HandleFunc("GET /api/openapi.json", s.handleOpenAPISpec)
	mux.HandleFunc("GET /api/docs", s.handleOpenAPIDocsUI)

	// 4. Time, Health & Auth (Admin / Team / Coach / Proctor / Photographer)
	mux.HandleFunc("GET /api/v1/time", s.handleTimeSync)
	mux.HandleFunc("GET /api/v1/system/db-status", s.requireScopedStaff("admin", s.handleSystemDBStatus))
	mux.HandleFunc("POST /api/v1/auth/login", s.handleLogin)
	mux.HandleFunc("POST /api/v1/auth/users", s.requireScopedStaff("admin", s.handleUpsertPortalUser))
	mux.HandleFunc("GET /api/v1/auth/users", s.requireScopedStaff("admin", s.handleListPortalUsers))
	mux.HandleFunc("GET /api/v1/oauth/zjyycoj/authorize", s.handleZJYYOAuthAuthorize)
	mux.HandleFunc("GET /api/v1/oauth/zjyycoj/callback", s.handleZJYYOAuthCallback)

	// 5. Contest Lifecycle, Config, Replay & Adapter Control
	mux.HandleFunc("GET /api/v1/contests", s.handleListContestsAdmin)
	mux.HandleFunc("POST /api/v1/contests", s.requireScopedStaff("contests", s.handleUpsertContest))
	mux.HandleFunc("PUT /api/v1/contests/{cid}/config", s.requireScopedStaff("contests", s.handleUpdateContestConfig))
	mux.HandleFunc("POST /api/v1/contests/{cid}/stage", s.requireScopedStaff("contests", s.handleSetContestStage))
	mux.HandleFunc("POST /api/v1/contests/{cid}/adapter/start", s.requireScopedStaff("contests", s.handleStartAdapter))
	mux.HandleFunc("POST /api/v1/contests/{cid}/adapter/replay", s.requireScopedStaff("contests", s.handleStartReplay))
	mux.HandleFunc("POST /api/v1/contests/{cid}/inherit", s.requireScopedStaff("contests", s.handleInheritContest))
	mux.HandleFunc("GET /api/v1/contests/{cid}/client-bootstrap", s.handleClientBootstrapConfig)

	// 6. Registration, Teams, Organizations & Role Views (/team, /coach)
	mux.HandleFunc("POST /api/v1/contests/{cid}/teams/batch", s.requireScopedStaff("registration", s.handleBatchRegisterTeams))
	mux.HandleFunc("POST /api/v1/contests/{cid}/teams/import-csv", s.requireScopedStaff("registration", s.handleImportTeamsCSV))
	mux.HandleFunc("GET /api/v1/contests/{cid}/teams/upstream-mapping", s.requireScopedStaff("registration", s.handleExportUpstreamMapping))
	mux.HandleFunc("POST /api/v1/contests/{cid}/register", s.handlePublicSelfRegister)
	mux.HandleFunc("GET /api/v1/views/team/{cid}/{tid}", s.handleTeamViewData)
	mux.HandleFunc("GET /api/v1/views/coach/{cid}/{orgId}", s.handleCoachViewData)

	// 7. Vector Floorplan Rooms, Seats, Locate, Hot-Swap & Materials PDF (A4 Stickers / Passwords / Roster / Signin)
	mux.HandleFunc("GET /api/v1/rooms", s.handleListRooms)
	mux.HandleFunc("POST /api/v1/rooms/vector-batch", s.requireScopedStaff("rooms", s.handleGenerateVectorRoom))
	mux.HandleFunc("PUT /api/v1/rooms/{rid}/vector", s.requireScopedStaff("rooms", s.handleSaveRoomVector))
	mux.HandleFunc("GET /api/v1/contests/{cid}/seats", s.handleListContestSeats)
	mux.HandleFunc("POST /api/v1/contests/{cid}/seats/auto-assign", s.requireScopedStaff("rooms", s.handleAutoAssignSeats))
	mux.HandleFunc("POST /api/v1/contests/{cid}/seats/hot-swap", s.requireScopedStaff("rooms", s.handleHotSwapSeat))
	mux.HandleFunc("GET /api/v1/contests/{cid}/seats/locate", s.handleLocateSeat)
	mux.HandleFunc("GET /api/v1/contests/{cid}/materials/{kind}", s.requireScopedStaff("rooms", s.handleRenderMaterialsPDF))
	mux.HandleFunc("GET /api/v1/contests/{cid}/registration/seats", s.handleListRegistrationSeats)
	mux.HandleFunc("POST /api/v1/contests/{cid}/registration/claim", s.handleClaimRegistrationSeat)

	// 8. Balloon Receipt System (Signoff Modes, Start/Pause, Reprint, Template Editor) & Code Print System
	mux.HandleFunc("GET /api/v1/contests/{cid}/balloons", s.handleListBalloons)
	mux.HandleFunc("POST /api/v1/contests/{cid}/balloons/pause", s.requireScopedStaff("balloons", s.handlePauseBalloonPrint))
	mux.HandleFunc("POST /api/v1/balloons/{id}/printed", s.handleMarkBalloonPrinted)
	mux.HandleFunc("POST /api/v1/balloons/{id}/delivered", s.handleMarkBalloonDelivered)
	mux.HandleFunc("POST /api/v1/balloons/{id}/reprint", s.requireScopedStaff("balloons", s.handleReprintBalloon))
	mux.HandleFunc("GET /api/v1/contests/{cid}/receipt-template", s.handleGetReceiptTemplate)
	mux.HandleFunc("PUT /api/v1/contests/{cid}/receipt-template", s.requireScopedStaff("balloons", s.handleSaveReceiptTemplate))
	mux.HandleFunc("POST /api/v1/contests/{cid}/prints", s.handleSubmitCodePrint)
	mux.HandleFunc("GET /api/v1/contests/{cid}/prints", s.handleListCodePrints)
	mux.HandleFunc("GET /api/v1/prints/{id}/pdf", s.handleGetPrintPDF)

	// 9. Photography Center (/photo) — Seat-Indexed Upload, Freeze Top-Seed Shot Checklist & Visual Mode Switch
	mux.HandleFunc("GET /api/v1/contests/{cid}/photos/checklist", s.handlePhotoChecklist)
	mux.HandleFunc("POST /api/v1/contests/{cid}/photos", s.requireScopedStaff("photos", s.handleUploadTeamPhoto))
	mux.HandleFunc("PUT /api/v1/contests/{cid}/visual-mode", s.requireScopedStaff("photos", s.handleSetResolverVisualMode))

	// 10. Proctor View, 7-Stage Checkin, Super-Password Self-Learning, Anti-Cheat, Helpdesk & Broadcast
	mux.HandleFunc("POST /api/v1/contests/{cid}/checkin/advance", s.handleAdvanceCheckin)
	mux.HandleFunc("POST /api/v1/proctor/verify-super-pass", s.handleVerifySuperPass)
	mux.HandleFunc("GET /api/v1/contests/{cid}/learning/samples", s.requireScopedStaff("proctor", s.handleListLearningSamples))
	mux.HandleFunc("POST /api/v1/contests/{cid}/learning/samples", s.handleIngestLearningSamples)
	mux.HandleFunc("POST /api/v1/contests/{cid}/learning/tag", s.requireScopedStaff("proctor", s.handleTagLearningSamples))
	mux.HandleFunc("GET /api/v1/contests/{cid}/proctor/alerts", s.requireScopedStaff("proctor", s.handleListAlerts))
	mux.HandleFunc("POST /api/v1/contests/{cid}/proctor/alerts/{id}/status", s.requireScopedStaff("proctor", s.handleUpdateAlertStatus))
	mux.HandleFunc("POST /api/v1/contests/{cid}/proctor/offline-flush", s.handleFlushOfflineAlerts)
	mux.HandleFunc("GET /api/v1/contests/{cid}/network-policy", s.handleGetNetworkPolicy)
	mux.HandleFunc("PUT /api/v1/contests/{cid}/network-policy", s.requireScopedStaff("proctor", s.handleSaveNetworkPolicy))
	mux.HandleFunc("POST /api/v1/contests/{cid}/helpdesk", s.handleCreateTicket)
	mux.HandleFunc("GET /api/v1/contests/{cid}/helpdesk", s.requireScopedStaff("proctor", s.handleListTickets))
	mux.HandleFunc("POST /api/v1/contests/{cid}/helpdesk/{id}/resolve", s.requireScopedStaff("proctor", s.handleResolveTicket))
	mux.HandleFunc("POST /api/v1/contests/{cid}/broadcasts", s.requireScopedStaff("broadcasts", s.handleCreateBroadcast))
	mux.HandleFunc("GET /api/v1/contests/{cid}/broadcasts", s.handleListBroadcasts)

	// 11. Unified Device Remote Control Center & QR/Barcode Scan-to-Act Loop
	mux.HandleFunc("GET /api/v1/devices", s.requireScopedStaff("devices", s.handleListDevices))
	mux.HandleFunc("POST /api/v1/devices/command", s.requireScopedStaff("devices", s.handleDispatchDeviceCommand))
	mux.HandleFunc("GET /api/v1/scan/dev-qr/{clientId}", s.handleGenerateDeviceScreenQR)
	mux.HandleFunc("POST /api/v1/staff/scan/resolve", s.requireScopedStaff("scan", s.handleScanResolve))
	mux.HandleFunc("POST /api/v1/staff/scan/action", s.requireScopedStaff("scan", s.handleScanAction))

	// 12. Awards, Ceremony Slides, Certificates, Command Center 3-Domain BigScreen, Downloads & P2P CAS, Excel Export
	mux.HandleFunc("POST /api/v1/contests/{cid}/awards/compute", s.requireScopedStaff("awards", s.handleComputeAwards))
	mux.HandleFunc("PUT /api/v1/contests/{cid}/awards", s.requireScopedStaff("awards", s.handleSaveManualAwards))
	mux.HandleFunc("GET /api/v1/contests/{cid}/ceremony/slides", s.handleGetCeremonySlides)
	mux.HandleFunc("POST /api/v1/contests/{cid}/certificates/issue", s.requireScopedStaff("awards", s.handleIssueCertificates))
	mux.HandleFunc("GET /api/v1/verify/certificate/{code}", s.handleVerifyCertificate)
	mux.HandleFunc("GET /api/v1/command-center/{cid}", s.handleCommandCenterThreeDomains)
	mux.HandleFunc("GET /api/v1/downloads/catalog", s.handleDownloadsCatalog)
	mux.HandleFunc("GET /api/v1/p2p/manifests/{appId}", s.handleGetP2PManifest)
	mux.HandleFunc("POST /api/v1/p2p/peers/announce", s.handleP2PAnnounce)
	mux.HandleFunc("GET /api/v1/p2p/chunks/{sha256}", s.handleDownloadP2PChunk)
	mux.HandleFunc("GET /api/v1/contests/{cid}/export/{resource}", s.requireScopedStaff("export", s.handleExportExcel))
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
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	var id, role, cid, orgID, teamID, roomsRaw, tok, dname string
	err := s.Store.DB.QueryRow(`
		SELECT id, role, contest_id, org_id, team_id, room_scopes, api_token, display_name
		FROM portal_users WHERE username = ? AND password_hash = ?
	`, req.Username, storage.HashPassword(req.Password)).Scan(&id, &role, &cid, &orgID, &teamID, &roomsRaw, &tok, &dname)
	if err != nil {
		// Also check team portal credentials directly in teams table
		var tContest, tID, tName, tOrg string
		err2 := s.Store.DB.QueryRow(`
			SELECT contest_id, id, name, org_id FROM teams
			WHERE (oj_username = ? OR id = ?) AND (team_portal_pass = ? OR oj_password = ?) AND ? != ''
		`, req.Username, req.Username, req.Password, req.Password, req.Password).Scan(&tContest, &tID, &tName, &tOrg)
		if err2 != nil {
			respondJSON(w, http.StatusUnauthorized, map[string]string{"error": "账号或密码错误"})
			return
		}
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
	var scopes []string
	_ = json.Unmarshal([]byte(roomsRaw), &scopes)
	respondJSON(w, http.StatusOK, map[string]interface{}{
		"id":           id,
		"username":     req.Username,
		"role":         role,
		"contest_id":   cid,
		"org_id":       orgID,
		"team_id":      teamID,
		"room_scopes":  scopes,
		"display_name": dname,
		"token":        tok,
	})
}

func (s *Server) handleUpsertPortalUser(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Username    string   `json:"username"`
		Password    string   `json:"password"`
		Role        string   `json:"role"` // admin | staff | proctor | coach | team | balloon
		ContestID   string   `json:"contest_id"`
		OrgID       string   `json:"org_id"`
		TeamID      string   `json:"team_id"`
		RoomScopes  []string `json:"room_scopes"`
		DisplayName string   `json:"display_name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Username == "" || req.Role == "" {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "username & role required"})
		return
	}
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	tok := "tok_" + hex.EncodeToString(b)
	uid := "usr_" + req.Username
	scopesJSON, _ := json.Marshal(req.RoomScopes)
	_, err := s.Store.DB.Exec(`
		INSERT INTO portal_users (id, username, password_hash, role, contest_id, org_id, team_id, room_scopes, api_token, display_name, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(username) DO UPDATE SET
			password_hash=CASE WHEN ? != '' THEN excluded.password_hash ELSE portal_users.password_hash END,
			role=excluded.role, contest_id=excluded.contest_id, org_id=excluded.org_id,
			team_id=excluded.team_id, room_scopes=excluded.room_scopes, display_name=excluded.display_name
	`, uid, req.Username, storage.HashPassword(req.Password), req.Role, req.ContestID, req.OrgID, req.TeamID, string(scopesJSON), tok, req.DisplayName, time.Now().Format(time.RFC3339), req.Password)
	if err != nil {
		respondJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	respondJSON(w, http.StatusOK, map[string]string{"username": req.Username, "role": req.Role, "api_token": tok})
}

func (s *Server) handleListPortalUsers(w http.ResponseWriter, _ *http.Request) {
	rows, _ := s.Store.DB.Query(`SELECT id, username, role, contest_id, org_id, team_id, room_scopes, api_token, display_name FROM portal_users ORDER BY created_at DESC`)
	defer func() {
		if rows != nil {
			rows.Close()
		}
	}()
	var list []map[string]interface{}
	for rows != nil && rows.Next() {
		var id, u, rl, cid, oid, tid, rraw, tok, dn string
		if rows.Scan(&id, &u, &rl, &cid, &oid, &tid, &rraw, &tok, &dn) == nil {
			list = append(list, map[string]interface{}{
				"id": id, "username": u, "role": rl, "contest_id": cid, "org_id": oid, "team_id": tid,
				"room_scopes": json.RawMessage(rraw), "api_token": tok, "display_name": dn,
			})
		}
	}
	respondJSON(w, http.StatusOK, list)
}

func (s *Server) handleListContestsAdmin(w http.ResponseWriter, _ *http.Request) {
	rows, err := s.Store.DB.Query(`
		SELECT id, short_code, name, mode, exam_mode, upstream_type, start_time, duration_sec, freeze_duration_sec,
		       penalty_minutes, exam_stage, balloon_signoff_mode, balloon_print_paused, resolver_visual_mode, banner_url, statement_pdf_url
		FROM contests ORDER BY created_at DESC
	`)
	if err != nil {
		respondJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	defer rows.Close()
	out := []map[string]interface{}{}
	for rows.Next() {
		var id, sc, name, mode, emode, utype, st, stage, smode, vmode, banner, stmt string
		var dur, frz, pen, bpaused int
		if rows.Scan(&id, &sc, &name, &mode, &emode, &utype, &st, &dur, &frz, &pen, &stage, &smode, &bpaused, &vmode, &banner, &stmt) == nil {
			out = append(out, map[string]interface{}{
				"id": id, "short_code": sc, "name": name, "mode": mode, "exam_mode": emode,
				"upstream_type": utype, "start_time": st, "duration_sec": dur, "freeze_duration_sec": frz,
				"penalty_minutes": pen, "exam_stage": stage, "balloon_signoff_mode": smode,
				"balloon_print_paused": bpaused == 1, "resolver_visual_mode": vmode,
				"banner_url": banner, "statement_pdf_url": stmt,
			})
		}
	}
	respondJSON(w, http.StatusOK, out)
}

func (s *Server) handleUpsertContest(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID                 string `json:"id"`
		Name               string `json:"name"`
		Mode               string `json:"mode"`
		ExamMode           string `json:"exam_mode"`
		UpstreamType       string `json:"upstream_type"`
		StartTime          string `json:"start_time"`
		DurationSec        int    `json:"duration_sec"`
		FreezeDurationSec  int    `json:"freeze_duration_sec"`
		PenaltyMinutes     int    `json:"penalty_minutes"`
		BalloonSignoffMode string `json:"balloon_signoff_mode"`
		ProblemCount       int    `json:"problem_count"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.ID == "" || req.Name == "" {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "id and name required"})
		return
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

	shortCode := req.ID
	if len(shortCode) > 6 {
		shortCode = shortCode[len(shortCode)-6:]
	}
	_, err := s.Store.DB.Exec(`
		INSERT INTO contests (id, short_code, name, formal_name, mode, exam_mode, upstream_type, start_time, duration_sec, freeze_duration_sec, penalty_minutes, balloon_signoff_mode, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			name=excluded.name, mode=excluded.mode, exam_mode=excluded.exam_mode,
			upstream_type=excluded.upstream_type, start_time=excluded.start_time,
			duration_sec=excluded.duration_sec, freeze_duration_sec=excluded.freeze_duration_sec,
			penalty_minutes=excluded.penalty_minutes, balloon_signoff_mode=excluded.balloon_signoff_mode
	`, req.ID, shortCode, req.Name, req.Name, req.Mode, req.ExamMode, req.UpstreamType, req.StartTime,
		req.DurationSec, req.FreezeDurationSec, req.PenaltyMinutes, req.BalloonSignoffMode, time.Now().Format(time.RFC3339))
	if err != nil {
		respondJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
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

func (s *Server) handleUpdateContestConfig(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	var patch map[string]interface{}
	if err := json.NewDecoder(r.Body).Decode(&patch); err != nil {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	if v, ok := patch["balloon_signoff_mode"].(string); ok {
		_, _ = s.Store.DB.Exec(`UPDATE contests SET balloon_signoff_mode=? WHERE id=?`, v, cid)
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
	respondJSON(w, http.StatusOK, map[string]string{"contest_id": cid, "status": "updated"})
}

func (s *Server) handleSetContestStage(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	var req struct {
		Stage   string `json:"stage"`    // PRE_LOCKED | COUNTDOWN_LOCKED | RUNNING | PAUSED_LOCKED | ENDED_LOCKED | FROZEN | THAWED
		RoomID  string `json:"room_id"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	now := s.NTP.Now().Format("2006-01-02T15:04:05.000+08:00")

	switch req.Stage {
	case "RUNNING":
		_, _ = s.Store.DB.Exec(`UPDATE contests SET exam_stage='RUNNING', started_at=COALESCE(started_at, ?) WHERE id=?`, now, cid)
	case "FROZEN":
		_, _ = s.Store.DB.Exec(`UPDATE contests SET frozen_at=? WHERE id=?`, now, cid)
	case "THAWED":
		_, _ = s.Store.DB.Exec(`UPDATE contests SET thawed_at=?, finalized_at=? WHERE id=?`, now, now, cid)
		s.CDS.ThawFrozenJudgements(cid)
	case "ENDED_LOCKED":
		_, _ = s.Store.DB.Exec(`UPDATE contests SET exam_stage='ENDED_LOCKED', ended_at=? WHERE id=?`, now, cid)
	default:
		_, _ = s.Store.DB.Exec(`UPDATE contests SET exam_stage=? WHERE id=?`, req.Stage, cid)
	}

	if st, err := s.CDS.GetContestState(cid); err == nil {
		_, _ = s.CDS.AppendEvent(cid, "state", nil, st, false)
	}

	scope := control.Scope{Type: "CONTEST", Target: cid}
	if req.RoomID != "" {
		scope = control.Scope{Type: "ROOM", Target: req.RoomID}
	}
	cmdID, delivered := s.CtrlHub.DispatchCommand(cid, scope, "SET_EXAM_STAGE", map[string]string{
		"contest_id": cid, "stage": req.Stage, "server_time": now,
	}, "director")
	if req.Stage == "SEAT_REGISTRATION" {
		if snap, err := s.RoomSvc.ListRegistrationSeats(cid, req.RoomID); err == nil {
			s.CtrlHub.DispatchCommand(cid, scope, "REGISTRATION_SEATS_UPDATED", snap, "director")
		}
	}

	respondJSON(w, http.StatusOK, map[string]interface{}{"stage": req.Stage, "command_id": cmdID, "delivered_devices": delivered})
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

	var cName, eMode, stTime, stage, banner, stmt, notice, verifyRaw string
	var durSec, frzSec int
	err := s.Store.DB.QueryRow(`
		SELECT name, exam_mode, start_time, duration_sec, freeze_duration_sec, exam_stage, banner_url, statement_pdf_url, notice_markdown, verify_fields
		FROM contests WHERE id=?
	`, cid).Scan(&cName, &eMode, &stTime, &durSec, &frzSec, &stage, &banner, &stmt, &notice, &verifyRaw)
	if err != nil {
		respondJSON(w, http.StatusNotFound, map[string]string{"error": "contest not found"})
		return
	}

	var seatInfo map[string]interface{}
	var roomID string
	if seatID != "" {
		var scode, rname, tid, tname, oname, cls, cstage, ojUser string
		err := s.Store.DB.QueryRow(`
			SELECT st.seat_code, st.room_id, r.name, COALESCE(t.id, ''), COALESCE(t.name, ''),
			       COALESCE(o.name, ''), COALESCE(t.class_name, ''), COALESCE(t.checkin_stage, 'PRE_LOCKED'), COALESCE(t.oj_username, '')
			FROM seats st
			JOIN rooms r ON r.id = st.room_id
			LEFT JOIN seat_assignments sa ON sa.contest_id = ? AND sa.seat_id = st.id
			LEFT JOIN teams t ON t.contest_id = sa.contest_id AND t.id = sa.team_id
			LEFT JOIN organizations o ON o.contest_id = t.contest_id AND o.id = t.org_id
			WHERE st.id = ?
		`, cid, seatID).Scan(&scode, &roomID, &rname, &tid, &tname, &oname, &cls, &cstage, &ojUser)
		if err == nil {
			seatInfo = map[string]interface{}{
				"seat_id":       seatID,
				"seat_code":     scode,
				"room_id":       roomID,
				"room_name":     rname,
				"team_id":       tid,
				"team_name":     tname,
				"organization":  oname,
				"class_name":    cls,
				"checkin_stage": cstage,
				"oj_username":   ojUser,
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

	respondJSON(w, http.StatusOK, map[string]interface{}{
		"offline_continuity_invariant": true, // Instructs client: NEVER lock or kick active student on server disconnect!
		"server_time_ms":               s.NTP.Now().UnixMilli(),
		"ntp_udp_addr":                 s.NTP.Status().ListenUDPAddr,
		"contest": map[string]interface{}{
			"id": cid, "name": cName, "exam_mode": eMode, "start_time": stTime,
			"duration_sec": durSec, "freeze_duration_sec": frzSec, "exam_stage": stage,
			"banner_url": banner, "statement_pdf_url": stmt, "notice_markdown": notice,
			"verify_fields": json.RawMessage(verifyRaw),
		},
		"seat_binding":       seatInfo,
		"identity_warning":   identityWarning,
		"device_screen_qr":   devQR,
		"security_policy":    s.Proctor.GetRoomPolicyBundle(cid, roomID),
		"network_policy":     s.Proctor.GetNetworkPolicy(cid, roomID),
		"registration_seats": regSeats,
	})
}

func (s *Server) handleBatchRegisterTeams(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	var req struct {
		Teams []struct {
			ID          string   `json:"id"`
			Name        string   `json:"name"`
			OrgName     string   `json:"organization_name"`
			DeptName    string   `json:"department_name"`
			ClassName   string   `json:"class_name"`
			CoachName   string   `json:"coach_name"`
			IsStar      bool     `json:"is_star"`
			IsGirl      bool     `json:"is_girl_team"`
			IsFreshman  bool     `json:"is_freshman"`
			Members     []string `json:"members"`
			StudentNos  []string `json:"student_nos"`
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
		orgID := ""
		if tm.OrgName != "" {
			orgID = "org_" + tm.OrgName
			_, _ = s.Store.DB.Exec(`INSERT OR IGNORE INTO organizations (id, contest_id, icpc_id, name, formal_name) VALUES (?, ?, ?, ?, ?)`,
				orgID, cid, orgID, tm.OrgName, tm.OrgName)
		}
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
				class_name=excluded.class_name, coach_name=excluded.coach_name, is_star=excluded.is_star, is_girl_team=excluded.is_girl_team
		`, tid, cid, icpcID, orgID, tm.Name, tm.DeptName, tm.ClassName, tm.CoachName, string(gJSON),
			boolInt(tm.IsStar), boolInt(tm.IsGirl), boolInt(tm.IsFreshman), boolInt(tm.IsStar), ojUser, pass, pass)
		if err == nil {
			created++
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
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "team_name required"})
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
	respondJSON(w, http.StatusOK, map[string]interface{}{
		"team_id":       tid,
		"username":      ojUser,
		"portal_pass":   pass,
		"badge_qr_code": s.Signer.Generate(scan.TypeTeamBadge, cid, tid),
	})
}

func (s *Server) handleTeamViewData(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	tid := r.PathValue("tid")
	loc, _ := s.RoomSvc.LocateByQuery(cid, tid)
	var bcasts []map[string]string
	bRows, _ := s.Store.DB.Query(`SELECT title, content, level, created_at FROM broadcasts WHERE contest_id=? ORDER BY created_at DESC LIMIT 20`, cid)
	if bRows != nil {
		for bRows.Next() {
			var t, c, l, at string
			if bRows.Scan(&t, &c, &l, &at) == nil {
				bcasts = append(bcasts, map[string]string{"title": t, "content": c, "level": l, "created_at": at})
			}
		}
		bRows.Close()
	}
	var certs []map[string]string
	cRows, _ := s.Store.DB.Query(`SELECT code, citation, scan_code FROM certificates WHERE contest_id=? AND team_id=?`, cid, tid)
	if cRows != nil {
		for cRows.Next() {
			var code, cit, sc string
			if cRows.Scan(&code, &cit, &sc) == nil {
				certs = append(certs, map[string]string{"code": code, "citation": cit, "scan_code": sc})
			}
		}
		cRows.Close()
	}
	respondJSON(w, http.StatusOK, map[string]interface{}{
		"seat_location": loc,
		"broadcasts":    bcasts,
		"certificates":  certs,
	})
}

func (s *Server) handleCoachViewData(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	orgID := r.PathValue("orgId")
	sb, _ := s.CDS.ComputeScoreboard(cid, false)
	rankByTeam := map[string]cds.ScoreboardRow{}
	if rows, ok := sb["rows"].([]cds.ScoreboardRow); ok {
		for _, row := range rows {
			rankByTeam[row.TeamID] = row
		}
	}

	rows, _ := s.Store.DB.Query(`
		SELECT t.id, t.name, t.checkin_stage, COALESCE(st.seat_code, ''), COALESCE(r.name, ''), t.photo_url
		FROM teams t
		LEFT JOIN seat_assignments sa ON sa.contest_id=t.contest_id AND sa.team_id=t.id
		LEFT JOIN seats st ON st.id=sa.seat_id
		LEFT JOIN rooms r ON r.id=st.room_id
		WHERE t.contest_id=? AND (t.org_id=? OR ?='all')
	`, cid, orgID, orgID)
	defer func() {
		if rows != nil {
			rows.Close()
		}
	}()
	var teams []map[string]interface{}
	for rows != nil && rows.Next() {
		var id, name, cstage, scode, rname, photo string
		if rows.Scan(&id, &name, &cstage, &scode, &rname, &photo) == nil {
			sr := rankByTeam[id]
			teams = append(teams, map[string]interface{}{
				"team_id":       id,
				"team_name":     name,
				"checkin_stage": cstage,
				"room_name":     rname,
				"seat_code":     scode,
				"photo_url":     photo,
				"rank":          sr.Rank,
				"score":         sr.Score,
				"desktop_hls":   fmt.Sprintf("/stream/%s/teams/%s/desktop/live.m3u8", cid, id),
			})
		}
	}
	respondJSON(w, http.StatusOK, map[string]interface{}{"contest_id": cid, "org_id": orgID, "teams": teams})
}

func (s *Server) handleListRooms(w http.ResponseWriter, _ *http.Request) {
	rows, _ := s.Store.DB.Query(`SELECT id, building_id, name, floor_z, width_px, height_px, rows_hint, cols_hint, vector_elements, print_paused FROM rooms ORDER BY id`)
	defer func() {
		if rows != nil {
			rows.Close()
		}
	}()
	out := []map[string]interface{}{}
	for rows != nil && rows.Next() {
		var id, bid, name, vec string
		var fz, wp, hp, rh, ch, pp int
		if rows.Scan(&id, &bid, &name, &fz, &wp, &hp, &rh, &ch, &vec, &pp) == nil {
			out = append(out, map[string]interface{}{
				"id": id, "building_id": bid, "name": name, "floor_z": fz,
				"width_px": wp, "height_px": hp, "rows_hint": rh, "cols_hint": ch,
				"vector_elements": json.RawMessage(vec), "print_paused": pp == 1,
			})
		}
	}
	respondJSON(w, http.StatusOK, out)
}

func (s *Server) handleGenerateVectorRoom(w http.ResponseWriter, r *http.Request) {
	var spec room.BatchSeatSpec
	if err := json.NewDecoder(r.Body).Decode(&spec); err != nil {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	cnt, err := s.RoomSvc.GenerateVectorRoomGrid(spec)
	if err != nil {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	respondJSON(w, http.StatusOK, map[string]interface{}{"room_id": spec.RoomID, "seats_generated": cnt})
}

func (s *Server) handleSaveRoomVector(w http.ResponseWriter, r *http.Request) {
	rid := r.PathValue("rid")
	var req struct {
		VectorElements json.RawMessage `json:"vector_elements"`
		Seats          []struct {
			ID       string  `json:"id"`
			SeatCode string  `json:"seat_code"`
			PosX     float64 `json:"pos_x"`
			PosY     float64 `json:"pos_y"`
			Status   string  `json:"status"`
		} `json:"seats"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	if len(req.VectorElements) > 0 {
		_, _ = s.Store.DB.Exec(`UPDATE rooms SET vector_elements=? WHERE id=?`, string(req.VectorElements), rid)
	}
	for _, st := range req.Seats {
		_, _ = s.Store.DB.Exec(`UPDATE seats SET seat_code=?, pos_x=?, pos_y=?, status=? WHERE id=?`,
			st.SeatCode, st.PosX, st.PosY, st.Status, st.ID)
	}
	respondJSON(w, http.StatusOK, map[string]string{"status": "saved"})
}

func (s *Server) handleListContestSeats(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	roomFilter := r.URL.Query().Get("room_id")
	q := `
		SELECT st.id, st.room_id, r.name, st.seat_code, st.row_idx, st.col_idx, st.pos_x, st.pos_y, st.bound_ip, st.status,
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
		var rIdx, cIdx int
		var px, py float64
		if rows.Scan(&sid, &rid, &rname, &scode, &rIdx, &cIdx, &px, &py, &bip, &stStatus, &tid, &tname, &oname, &cstage, &devID, &devStatus) == nil {
			out = append(out, map[string]interface{}{
				"seat_id": sid, "room_id": rid, "room_name": rname, "seat_code": scode,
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
	list, err := s.RoomSvc.LocateByQuery(r.PathValue("cid"), r.URL.Query().Get("q"))
	if err != nil {
		respondJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	respondJSON(w, http.StatusOK, list)
}

func (s *Server) handleRenderMaterialsPDF(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	kind := r.PathValue("kind") // stickers | passwords | signin | roster
	cols, _ := strconv.Atoi(r.URL.Query().Get("cols"))
	rows, _ := strconv.Atoi(r.URL.Query().Get("rows"))
	pdfBytes, err := s.RoomSvc.RenderMaterialsPDF(cid, kind, room.StickerGridSpec{Cols: cols, Rows: rows})
	if err != nil {
		respondJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s_%s.pdf"`, cid, kind))
	_, _ = w.Write(pdfBytes)
}

func (s *Server) handleListBalloons(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	roomID := r.URL.Query().Get("room_id")
	rows, _ := s.Store.DB.Query(`SELECT id FROM balloon_tasks WHERE contest_id=? AND (?='' OR room_id=?) ORDER BY created_at DESC`, cid, roomID, roomID)
	defer func() {
		if rows != nil {
			rows.Close()
		}
	}()
	out := []map[string]interface{}{}
	for rows != nil && rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			if det := s.LogiSvc.GetBalloonTaskDetail(id); det != nil {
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
	var req struct {
		RiderID string `json:"rider_id"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	if err := s.LogiSvc.MarkBalloonDelivered(r.PathValue("id"), req.RiderID); err != nil {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	respondJSON(w, http.StatusOK, s.LogiSvc.GetBalloonTaskDetail(r.PathValue("id")))
}

func (s *Server) handleReprintBalloon(w http.ResponseWriter, r *http.Request) {
	det, err := s.LogiSvc.ReprintBalloonTicket(r.PathValue("id"))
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
		Filename   string `json:"filename"`
		Language   string `json:"language"`
		SourceCode string `json:"source_code"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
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

	// Optional room scope filter for room-scoped staff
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

	rows, _ := s.Store.DB.Query(`
		SELECT t.id, t.name, COALESCE(o.name, ''), t.avatar_url, t.photo_url,
		       COALESCE(st.seat_code, ''), COALESCE(r.id, ''), COALESCE(r.name, ''), COALESCE(st.pos_x, 0), COALESCE(st.pos_y, 0)
		FROM teams t
		LEFT JOIN organizations o ON o.contest_id=t.contest_id AND o.id=t.org_id
		LEFT JOIN seat_assignments sa ON sa.contest_id=t.contest_id AND sa.team_id=t.id
		LEFT JOIN seats st ON st.id=sa.seat_id
		LEFT JOIN rooms r ON r.id=st.room_id
		WHERE t.contest_id=?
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
			out = append(out, map[string]interface{}{
				"team_id":       tid,
				"team_name":     tname,
				"organization":  oname,
				"unfrozen_rank": rankMap[tid],
				"solved_count":  solvedMap[tid],
				"seat_code":     scode,
				"room_id":       rid,
				"room_name":     rname,
				"pos_x":         px,
				"pos_y":         py,
				"avatar_url":    avatar,
				"photo_url":     photo,
				"has_photo":     photo != "",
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
	respondJSON(w, http.StatusOK, res)
}

func (s *Server) handleSetResolverVisualMode(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	var req struct {
		VisualMode string `json:"resolver_visual_mode"` // ORG_LOGO | TEAM_AVATAR | SITE_PHOTO | BADGE_AND_PHOTO
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	_, _ = s.Store.DB.Exec(`UPDATE contests SET resolver_visual_mode=? WHERE id=?`, req.VisualMode, cid)
	s.CtrlHub.DispatchCommand(cid, control.Scope{Type: "TYPE", Target: "screen"}, "SET_VISUAL_MODE", req, "ceremony")
	respondJSON(w, http.StatusOK, map[string]string{"resolver_visual_mode": req.VisualMode})
}

func (s *Server) handleAdvanceCheckin(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	var req struct {
		TeamID       string            `json:"team_id"`
		TargetStage  string            `json:"target_stage"`
		VerifyInputs map[string]string `json:"verify_inputs"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	st, err := s.Proctor.AdvanceCheckinStage(cid, req.TeamID, req.TargetStage, req.VerifyInputs)
	if err != nil {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	respondJSON(w, http.StatusOK, map[string]string{"checkin_stage": st})
}

func (s *Server) handleVerifySuperPass(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Password string `json:"password"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	if !s.Proctor.VerifySuperPassword(req.Password) {
		respondJSON(w, http.StatusUnauthorized, map[string]string{"error": "超级密码无效"})
		return
	}
	respondJSON(w, http.StatusOK, map[string]bool{"verified": true, "self_learning_enabled": true})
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
		RoomID string                 `json:"room_id"`
		Items  []proctor.LearningItem `json:"items"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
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

func (s *Server) handleUpdateAlertStatus(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	aid := r.PathValue("id")
	var req struct {
		Status string `json:"status"` // ACKNOWLEDGED | CONFIRMED_CHEAT | DISMISSED
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	_, _ = s.Store.DB.Exec(`UPDATE proctor_alerts SET status=?, updated_at=? WHERE id=?`, req.Status, time.Now().Format(time.RFC3339), aid)
	if req.Status == "CONFIRMED_CHEAT" {
		var tid string
		if s.Store.DB.QueryRow(`SELECT team_id FROM proctor_alerts WHERE id=?`, aid).Scan(&tid) == nil && tid != "" {
			_, _ = s.Store.DB.Exec(`UPDATE teams SET disqualified=1 WHERE contest_id=? AND id=?`, cid, tid)
		}
	}
	respondJSON(w, http.StatusOK, map[string]string{"id": aid, "status": req.Status})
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
	_, _ = s.Store.DB.Exec(`UPDATE floor_tickets SET status='RESOLVED', assignee=?, resolved_at=? WHERE id=?`,
		user, time.Now().Format(time.RFC3339), id)
	respondJSON(w, http.StatusOK, map[string]string{"id": id, "status": "RESOLVED"})
}

func (s *Server) handleCreateBroadcast(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	var req struct {
		RoomID  string `json:"room_id"`
		Level   string `json:"level"`
		Title   string `json:"title"`
		Content string `json:"content"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	id, err := s.Proctor.PublishBroadcast(cid, req.RoomID, req.Level, req.Title, req.Content)
	if err != nil {
		respondJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	respondJSON(w, http.StatusOK, map[string]string{"id": id})
}

func (s *Server) handleListBroadcasts(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	rows, _ := s.Store.DB.Query(`SELECT id, room_id, level, title, content, created_at FROM broadcasts WHERE contest_id=? ORDER BY created_at DESC LIMIT 50`, cid)
	defer func() {
		if rows != nil {
			rows.Close()
		}
	}()
	out := []map[string]interface{}{}
	for rows != nil && rows.Next() {
		var id, rid, lvl, title, content, cat string
		if rows.Scan(&id, &rid, &lvl, &title, &content, &cat) == nil {
			out = append(out, map[string]interface{}{"id": id, "room_id": rid, "level": lvl, "title": title, "content": content, "created_at": cat})
		}
	}
	respondJSON(w, http.StatusOK, out)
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

func (s *Server) handleDispatchDeviceCommand(w http.ResponseWriter, r *http.Request) {
	user, _ := s.CDS.ResolveCaller(r)
	var req struct {
		ContestID string          `json:"contest_id"`
		Scope     control.Scope   `json:"scope"`
		Action    string          `json:"action"`
		Payload   json.RawMessage `json:"payload"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}

	// Enforce caller room_scopes against actual command target(s) in request body
	var scopesRaw string
	_ = s.Store.DB.QueryRow(`SELECT COALESCE(room_scopes, '[]') FROM portal_users WHERE username = ?`, user).Scan(&scopesRaw)
	var roomScopes []string
	_ = json.Unmarshal([]byte(scopesRaw), &roomScopes)
	if len(roomScopes) > 0 {
		allowed := make(map[string]bool, len(roomScopes))
		for _, rs := range roomScopes {
			allowed[rs] = true
		}
		if !allowed["*"] {
			switch strings.ToUpper(strings.TrimSpace(req.Scope.Type)) {
			case "ROOM":
				if !allowed[req.Scope.Target] {
					respondJSON(w, http.StatusForbidden, map[string]string{"error": "command target room outside token room scope"})
					return
				}
			case "CLIENT":
				var devRoom string
				_ = s.Store.DB.QueryRow(`SELECT COALESCE(room_id,'') FROM devices WHERE client_id = ?`, req.Scope.Target).Scan(&devRoom)
				if devRoom == "" {
					for _, online := range s.CtrlHub.OnlineSnapshot() {
						if online.ClientID == req.Scope.Target {
							devRoom = online.RoomID
							break
						}
					}
				}
				if devRoom == "" || !allowed[devRoom] {
					respondJSON(w, http.StatusForbidden, map[string]string{"error": "command target device outside token room scope"})
					return
				}
			default:
				respondJSON(w, http.StatusForbidden, map[string]string{"error": "room-scoped token cannot dispatch global/multi-room commands"})
				return
			}
		}
	}

	cmdID, delivered := s.CtrlHub.DispatchCommand(req.ContestID, req.Scope, req.Action, req.Payload, user)
	respondJSON(w, http.StatusOK, map[string]interface{}{"command_id": cmdID, "delivered": delivered})
}

func (s *Server) handleGenerateDeviceScreenQR(w http.ResponseWriter, r *http.Request) {
	clientID := r.PathValue("clientId")
	cid := r.URL.Query().Get("contest_id")
	if cid == "" {
		cid = "DEFAULT"
	}
	code := s.Signer.Generate(scan.TypeDevice, cid, clientID)
	respondJSON(w, http.StatusOK, map[string]string{"code": code, "client_id": clientID})
}

// handleScanResolve resolves ANY XCPC1 QR/Barcode and returns vector floorplan destination navigation + available staff actions!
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
		_, _ = s.Store.DB.Exec(`UPDATE teams SET relogin_locked=0, checkin_stage='COUNTDOWN_LOCKED' WHERE contest_id=? AND id=?`, parsed.ContestID, tid)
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
		SeatID    string `json:"seat_id"`
		ClientID  string `json:"client_id"`
		MachineFP string `json:"machine_fp"`
		MAC       string `json:"mac"`
		IP        string `json:"ip"`
		Subnet    string `json:"subnet"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	if req.IP == "" {
		req.IP = strings.Split(r.RemoteAddr, ":")[0]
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
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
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
	var cid, cit, tname, oname, members, coach, iat string
	err := s.Store.DB.QueryRow(`
		SELECT contest_id, citation, team_name, org_name, members_text, coach_name, issued_at
		FROM certificates WHERE code=? OR scan_code=?
	`, code, code).Scan(&cid, &cit, &tname, &oname, &members, &coach, &iat)
	if err != nil {
		respondJSON(w, http.StatusNotFound, map[string]interface{}{"authentic": false, "error": "未查询到对应获奖证书"})
		return
	}
	respondJSON(w, http.StatusOK, map[string]interface{}{
		"authentic":    true,
		"code":         code,
		"contest_id":   cid,
		"citation":     cit,
		"team_name":    tname,
		"organization": oname,
		"members":      members,
		"coach_name":   coach,
		"issued_at":    iat,
	})
}

// handleCommandCenterThreeDomains feeds the rotating Command Center BigScreen (竞赛口 / 系统口 / 监考口)!
// Unprivileged callers strictly receive public freeze-compliant standings and AC counts.
func (s *Server) handleCommandCenterThreeDomains(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	_, role := s.CDS.ResolveCaller(r)
	isPriv := cds.IsPrivilegedRole(role)

	// 1. 竞赛口 (Contest Operations View)
	var totalTeams, checkedInTeams, totalSubs, totalAC, balPending, balDelivered, prtQueued, prtDone int
	_ = s.Store.DB.QueryRow(`SELECT COUNT(*) FROM teams WHERE contest_id=?`, cid).Scan(&totalTeams)
	_ = s.Store.DB.QueryRow(`SELECT COUNT(*) FROM teams WHERE contest_id=? AND checkin_stage IN ('COUNTDOWN_LOCKED','RUNNING')`, cid).Scan(&checkedInTeams)
	_ = s.Store.DB.QueryRow(`SELECT COUNT(*) FROM submissions WHERE contest_id=?`, cid).Scan(&totalSubs)
	if isPriv {
		_ = s.Store.DB.QueryRow(`SELECT COUNT(*) FROM judgements WHERE contest_id=? AND judgement_type_id='AC'`, cid).Scan(&totalAC)
	} else {
		_ = s.Store.DB.QueryRow(`SELECT COUNT(*) FROM judgements WHERE contest_id=? AND judgement_type_id='AC' AND is_frozen=0`, cid).Scan(&totalAC)
	}
	_ = s.Store.DB.QueryRow(`SELECT COUNT(*) FROM balloon_tasks WHERE contest_id=? AND status != 'DELIVERED'`, cid).Scan(&balPending)
	_ = s.Store.DB.QueryRow(`SELECT COUNT(*) FROM balloon_tasks WHERE contest_id=? AND status = 'DELIVERED'`, cid).Scan(&balDelivered)
	_ = s.Store.DB.QueryRow(`SELECT COUNT(*) FROM print_jobs WHERE contest_id=? AND status = 'QUEUED'`, cid).Scan(&prtQueued)
	_ = s.Store.DB.QueryRow(`SELECT COUNT(*) FROM print_jobs WHERE contest_id=? AND status != 'QUEUED'`, cid).Scan(&prtDone)

	sb, _ := s.CDS.ComputeScoreboard(cid, isPriv)
	topRows := []cds.ScoreboardRow{}
	if rows, ok := sb["rows"].([]cds.ScoreboardRow); ok {
		if len(rows) > 10 {
			topRows = rows[:10]
		} else {
			topRows = rows
		}
	}

	// 2. 系统口 (System & Infrastructure View)
	var onlineExam, onlinePrinters, onlineScreens int
	_ = s.Store.DB.QueryRow(`SELECT COUNT(*) FROM devices WHERE client_type='exam' AND status='online'`).Scan(&onlineExam)
	_ = s.Store.DB.QueryRow(`SELECT COUNT(*) FROM devices WHERE client_type IN ('balloon_printer','code_printer') AND status='online'`).Scan(&onlinePrinters)
	_ = s.Store.DB.QueryRow(`SELECT COUNT(*) FROM devices WHERE client_type IN ('screen','command') AND status='online'`).Scan(&onlineScreens)

	// 3. 监考口 (Proctoring & Security View)
	_ = s.Proctor.ScanAbnormalOffline(cid)
	var openAlerts, criticalAlerts, openTickets, activeHLS int
	if err := s.Store.DB.QueryRowContext(r.Context(), `
		SELECT COUNT(*), COUNT(CASE WHEN severity = 'CRITICAL' THEN 1 END)
		FROM proctor_alerts WHERE contest_id = ? AND status = 'OPEN'
	`, cid).Scan(&openAlerts, &criticalAlerts); err != nil {
		respondJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not count open proctor alerts"})
		return
	}
	_ = s.Store.DB.QueryRow(`SELECT COUNT(*) FROM floor_tickets WHERE contest_id=? AND status='OPEN'`, cid).Scan(&openTickets)
	_ = s.Store.DB.QueryRow(`SELECT COUNT(*) FROM devices WHERE client_type='exam' AND status='online' AND hls_stream_url != ''`).Scan(&activeHLS)

	respondJSON(w, http.StatusOK, map[string]interface{}{
		"contest_id":     cid,
		"server_time_ms": s.NTP.Now().UnixMilli(),
		"contest_view": map[string]interface{}{
			"total_teams":        totalTeams,
			"checked_in_teams":   checkedInTeams,
			"total_submissions":  totalSubs,
			"total_ac":           totalAC,
			"balloon_pending":    balPending,
			"balloon_delivered":  balDelivered,
			"print_queued":       prtQueued,
			"print_completed":    prtDone,
			"top_standings":      topRows,
		},
		"system_view": map[string]interface{}{
			"uptime_sec":             int(time.Since(s.StartedAt).Seconds()),
			"ntp_status":             s.NTP.Status(),
			"cds_feed_subscribers":   s.Bus.ActiveFeedSubscribers(),
			"adapter_statuses":       s.Adapter.AllStatuses(),
			"online_exam_clients":    onlineExam,
			"online_printer_clients": onlinePrinters,
			"online_screen_clients":  onlineScreens + len(s.PresHub.ListDisplayClients()),
			"p2p_metrics":            s.P2PMgr.Stats(),
		},
		"proctor_view": map[string]interface{}{
			"open_alerts":       openAlerts,
			"critical_alerts":   criticalAlerts,
			"open_help_tickets": openTickets,
			"active_hls_feeds":  activeHLS,
		},
	})
}

func (s *Server) handleDownloadsCatalog(w http.ResponseWriter, _ *http.Request) {
	published, _ := s.P2PMgr.ListLatestPackages()
	catalog := []map[string]interface{}{
		{"app_id": "launcher", "name": "统一轻量启动器 (P2P 母盘部署端)", "role": "全场客户机通用底座 (~2MB)", "desc": "装机唯一预置程序，启动自动 NTP 校时并通过同机房同网段 LAN P2P 拉取客户端与热更新", "cmd_flag": "--role exam-client"},
		{"app_id": "exam-client", "name": "考试客户端 (Electron + Windows 深度管控)", "role": "参赛选手机位", "desc": "7阶段锁屏签到、屏幕二维码热换座、超级密码自学习、离线完赛保护、内置 PDF.js 与边缘 HLS 录屏", "cmd_flag": "--role exam-client"},
		{"app_id": "screen-client", "name": "大屏客户端 (4K Kiosk & 官方 Presentation)", "role": "赛场主屏 / 机房副屏", "desc": "免地址栏全屏态势大屏、赛前座位分布图、一血炫光弹窗、颁奖典礼展示页及官方 Presentation 中文预配包", "cmd_flag": "--role screen-client"},
		{"app_id": "balloon-client", "name": "气球小票客户端 (Python ESC/POS GUI)", "role": "各机房分球点", "desc": "支持 9100/Win32Raw/USB/串口热敏机、58/80mm 实时仿真预览、可编辑模板、双签收模式、启停与重打", "cmd_flag": "--role balloon-client"},
		{"app_id": "print-client", "name": "代码打印客户端 (激光机分机房路由端)", "role": "各机房代码打印站", "desc": "自动拉取带大字机位封面与 PRT 二维码的代码 PDF 输出至对应激光打印机", "cmd_flag": "--role print-client"},
		{"app_id": "command-client", "name": "指挥中心客户端 (总控驾驶舱 & 三口轮播大屏)", "role": "赛事总控室 / 导演组", "desc": "全设备超级远控中心、竞赛口/系统口/监考口三视角轮播监控大屏", "cmd_flag": "--role command-client"},
		{"app_id": "live-client", "name": "直播客户端套件 (ICPC Live v3 + OBS + Resolver)", "role": "赛事直播导播台 / 闭幕式滚榜", "desc": "预置本地增强型 CDS 地址与微软雅黑字体的 ICPC Live v3 透明图层模板与官方 Resolver 滚榜套件", "cmd_flag": "--role live-client"},
	}
	respondJSON(w, http.StatusOK, map[string]interface{}{
		"catalog":            catalog,
		"published_packages": published,
		"p2p_metrics":        s.P2PMgr.Stats(),
	})
}

func (s *Server) handleGetP2PManifest(w http.ResponseWriter, r *http.Request) {
	pm, err := s.P2PMgr.GetLatestManifest(r.PathValue("appId"))
	if err != nil {
		respondJSON(w, http.StatusNotFound, map[string]string{"error": "manifest not published yet"})
		return
	}
	respondJSON(w, http.StatusOK, pm)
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
	http.ServeFile(w, r, p)
}

func (s *Server) handleExportExcel(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	resource := r.PathValue("resource") // teams | seats | balloons | prints | alerts | awards
	var headers []string
	var dataRows [][]string

	switch resource {
	case "teams":
		headers = []string{"队伍ID", "全局编号(icpc_id)", "学校/组织", "学院", "班级", "队名", "指导老师", "机房", "座位号", "赛场账号", "赛场密码", "签到阶段", "是否打星"}
		qRows, _ := s.Store.DB.Query(`
			SELECT t.id, t.icpc_id, COALESCE(o.name,''), t.department_name, t.class_name, t.name, t.coach_name,
			       COALESCE(rm.name,''), COALESCE(st.seat_code,''), t.oj_username, t.oj_password, t.checkin_stage, t.is_star
			FROM teams t
			LEFT JOIN organizations o ON o.contest_id=t.contest_id AND o.id=t.org_id
			LEFT JOIN seat_assignments sa ON sa.contest_id=t.contest_id AND sa.team_id=t.id
			LEFT JOIN seats st ON st.id=sa.seat_id
			LEFT JOIN rooms rm ON rm.id=st.room_id
			WHERE t.contest_id=? ORDER BY st.seat_code, t.id
		`, cid)
		for qRows != nil && qRows.Next() {
			var id, icpc, oname, dept, cls, name, coach, rname, scode, u, p, cstage string
			var star int
			if qRows.Scan(&id, &icpc, &oname, &dept, &cls, &name, &coach, &rname, &scode, &u, &p, &cstage, &star) == nil {
				dataRows = append(dataRows, []string{id, icpc, oname, dept, cls, name, coach, rname, scode, u, p, cstage, strconv.Itoa(star)})
			}
		}
		if qRows != nil {
			qRows.Close()
		}
	case "balloons":
		headers = []string{"任务ID", "机房", "座位号", "队伍ID", "题号", "气球颜色", "是否首杀", "状态", "重打次数", "创建时间", "送达时间"}
		qRows, _ := s.Store.DB.Query(`SELECT id, room_name, seat_code, team_id, problem_label, color_name, is_first_blood, status, reprint_count, created_at, COALESCE(delivered_at,'') FROM balloon_tasks WHERE contest_id=? ORDER BY created_at ASC`, cid)
		for qRows != nil && qRows.Next() {
			var id, rn, sc, tid, pl, cn, st, cat, dat string
			var fb, rc int
			if qRows.Scan(&id, &rn, &sc, &tid, &pl, &cn, &fb, &st, &rc, &cat, &dat) == nil {
				dataRows = append(dataRows, []string{id, rn, sc, tid, pl, cn, strconv.Itoa(fb), st, strconv.Itoa(rc), cat, dat})
			}
		}
		if qRows != nil {
			qRows.Close()
		}
	case "awards":
		headers = []string{"奖项ID", "奖项名称", "等级", "获奖队伍ID", "队伍名称", "所属学校"}
		qRows, _ := s.Store.DB.Query(`SELECT id, citation, award_tier, team_ids_json FROM awards WHERE contest_id=? ORDER BY sort_order ASC`, cid)
		for qRows != nil && qRows.Next() {
			var aid, cit, tier, tidsRaw string
			if qRows.Scan(&aid, &cit, &tier, &tidsRaw) == nil {
				var tids []string
				_ = json.Unmarshal([]byte(tidsRaw), &tids)
				for _, tid := range tids {
					var tname, oname string
					_ = s.Store.DB.QueryRow(`SELECT t.name, COALESCE(o.name,'') FROM teams t LEFT JOIN organizations o ON o.contest_id=t.contest_id AND o.id=t.org_id WHERE t.contest_id=? AND t.id=?`, cid, tid).Scan(&tname, &oname)
					dataRows = append(dataRows, []string{aid, cit, tier, tid, tname, oname})
				}
			}
		}
		if qRows != nil {
			qRows.Close()
		}
	default:
		headers = []string{"告警ID", "机房", "座位", "队伍ID", "严重度", "类型", "标题", "触发次数", "状态", "时间"}
		qRows, _ := s.Store.DB.Query(`SELECT id, room_id, seat_code, team_id, severity, alert_type, title, hit_count, status, created_at FROM proctor_alerts WHERE contest_id=? ORDER BY created_at DESC`, cid)
		for qRows != nil && qRows.Next() {
			var id, rid, sc, tid, sev, at, ti, st, cat string
			var hc int
			if qRows.Scan(&id, &rid, &sc, &tid, &sev, &at, &ti, &hc, &st, &cat) == nil {
				dataRows = append(dataRows, []string{id, rid, sc, tid, sev, at, ti, strconv.Itoa(hc), st, cat})
			}
		}
		if qRows != nil {
			qRows.Close()
		}
	}

	xlsxBytes, err := export.BuildXLSX(resource, headers, dataRows)
	if err != nil {
		respondJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s_%s.xlsx"`, cid, resource))
	_, _ = w.Write(xlsxBytes)
}

func (s *Server) handleOpenAPISpec(w http.ResponseWriter, _ *http.Request) {
	respondJSON(w, http.StatusOK, buildFullOpenAPISpec())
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
