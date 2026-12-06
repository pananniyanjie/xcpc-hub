package api

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"xcpc-hub/server/internal/config"
	"xcpc-hub/server/internal/control"
	"xcpc-hub/server/internal/domain/room"
	"xcpc-hub/server/internal/storage"
)

func setupV2Server(t *testing.T) (*Server, *httptest.Server, string) {
	t.Helper()
	tmp := t.TempDir()
	st, err := storage.Open("sqlite", filepath.Join(tmp, "v2.db"), "admin", "AdminPass2026!")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	cfg := config.Load()
	cfg.NTPAddr = "127.0.0.1:0"
	cfg.DataDir = tmp
	srv, err := NewServer(cfg, st)
	if err != nil {
		t.Fatalf("new server: %v", err)
	}
	mux := http.NewServeMux()
	srv.RegisterAllRoutes(mux)
	ts := httptest.NewServer(srv.WithCORS(mux))
	t.Cleanup(ts.Close)

	var adminTok string
	if err := st.DB.QueryRow(`SELECT api_token FROM portal_users WHERE username = 'admin'`).Scan(&adminTok); err != nil {
		t.Fatalf("get admin token: %v", err)
	}
	return srv, ts, adminTok
}

func TestNaturalSeatSortingAndRegistrationLastWriterWins(t *testing.T) {
	// 1. Natural ascending order: 302-2 < 302-10
	if room.NaturalCompareSeatCode("302-2", "302-10") >= 0 {
		t.Fatalf("expected 302-2 < 302-10 in natural sort")
	}
	if room.NaturalCompareSeatCode("302-001", "302-002") >= 0 {
		t.Fatalf("expected 302-001 < 302-002")
	}

	srv, ts, adminTok := setupV2Server(t)
	cid := "reg2026"
	_, _ = srv.Store.DB.Exec(`INSERT INTO contests (id, name, exam_stage, created_at) VALUES (?, '2026 浙江省赛', 'PRE_LOCKED', ?)`, cid, time.Now().Format(time.RFC3339))
	_, _ = srv.Store.DB.Exec(`INSERT INTO rooms (id, name) VALUES ('r302', '302 机房')`)
	_, _ = srv.Store.DB.Exec(`INSERT INTO seats (id, room_id, seat_code, status) VALUES ('s10', 'r302', '302-10', 'normal'), ('s2', 'r302', '302-2', 'normal')`)
	_, _ = srv.Store.DB.Exec(`INSERT INTO teams (id, contest_id, icpc_id, name, class_name) VALUES ('T01', ?, 'T01', '育英一队', '25信安A')`, cid)
	_, _ = srv.Store.DB.Exec(`INSERT INTO seat_assignments (contest_id, seat_id, team_id, assigned_at) VALUES (?, 's2', 'T01', ?)`, cid, time.Now().Format(time.RFC3339))

	// Connect PC_A and PC_B over /api/v1/control/ws
	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http") + "/api/v1/control/ws"
	connectPC := func(clientID, fp string) *websocket.Conn {
		c, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
		if err != nil {
			t.Fatalf("dial ws %s: %v", clientID, err)
		}
		payload, _ := json.Marshal(control.HelloPayload{
			ClientID: clientID, ClientType: "exam", MachineFP: fp, ContestID: cid, IPAddr: "192.168.30.11",
		})
		_ = c.WriteJSON(control.Frame{Ver: 1, Kind: "HELLO", Payload: payload, TS: time.Now().UnixMilli()})
		return c
	}
	pcA := connectPC("pc_A", "fp_A")
	defer pcA.Close()
	pcB := connectPC("pc_B", "fp_B")
	defer pcB.Close()
	time.Sleep(80 * time.Millisecond)

	// Switch to SEAT_REGISTRATION mode via Admin API
	req, _ := http.NewRequest("POST", ts.URL+"/api/v1/contests/"+cid+"/stage/registration", bytes.NewBufferString(`{"enabled":true}`))
	req.Header.Set("Authorization", "Bearer "+adminTok)
	resp, err := http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("enter SEAT_REGISTRATION failed: err=%v status=%v", err, resp)
	}
	resp.Body.Close()

	// Verify natural sort order in GET /registration/seats
	listResp, err := http.Get(ts.URL + "/api/v1/contests/" + cid + "/registration/seats")
	if err != nil {
		t.Fatalf("get registration seats: %v", err)
	}
	var snap room.RegistrationSeatsSnapshot
	_ = json.NewDecoder(listResp.Body).Decode(&snap)
	listResp.Body.Close()
	if snap.UnboundCount != 2 || snap.Unbound[0].SeatCode != "302-2" || snap.Unbound[1].SeatCode != "302-10" {
		t.Fatalf("unexpected natural sort order: %+v", snap.Unbound)
	}

	// PC_A claims seat s2 (302-2)
	claim1, _ := http.Post(ts.URL+"/api/v1/contests/"+cid+"/registration/claim", "application/json",
		bytes.NewBufferString(`{"seat_id":"s2","client_id":"pc_A","machine_fp":"fp_A","mac":"aa:bb:cc:00:00:01","ip":"192.168.30.11"}`))
	if claim1.StatusCode != 200 {
		t.Fatalf("pc_A claim failed: %d", claim1.StatusCode)
	}
	claim1.Body.Close()

	// PC_B claims SAME seat s2 (Last-Writer-Wins!) -> pc_A must be released and receive SEAT_RELEASED
	claim2, _ := http.Post(ts.URL+"/api/v1/contests/"+cid+"/registration/claim", "application/json",
		bytes.NewBufferString(`{"seat_id":"s2","client_id":"pc_B","machine_fp":"fp_B","mac":"aa:bb:cc:00:00:02","ip":"192.168.30.12"}`))
	if claim2.StatusCode != 200 {
		t.Fatalf("pc_B claim failed: %d", claim2.StatusCode)
	}
	var res2 room.ClaimSeatResult
	_ = json.NewDecoder(claim2.Body).Decode(&res2)
	claim2.Body.Close()
	if res2.ReleasedDeviceID != "pc_A" {
		t.Fatalf("expected pc_A to be released, got %q", res2.ReleasedDeviceID)
	}
	if res2.Seat.DeviceID != "pc_B" || res2.Seat.TeamName != "育英一队" {
		t.Fatalf("expected seat s2 bound to pc_B with team 育英一队, got %+v", res2.Seat)
	}

	// Verify pc_A's seat_id was cleared in DB
	var pcASeat string
	_ = srv.Store.DB.QueryRow(`SELECT seat_id FROM devices WHERE client_id='pc_A'`).Scan(&pcASeat)
	if pcASeat != "" {
		t.Fatalf("expected pc_A seat_id cleared, got %q", pcASeat)
	}

	// Drain pc_A WebSocket frames and confirm SEAT_RELEASED arrived
	gotReleased := false
	_ = pcA.SetReadDeadline(time.Now().Add(2 * time.Second))
	for i := 0; i < 8; i++ {
		var f control.Frame
		if err := pcA.ReadJSON(&f); err != nil {
			break
		}
		if f.Kind == "CMD" && f.Action == "SEAT_RELEASED" {
			gotReleased = true
			break
		}
	}
	if !gotReleased {
		t.Fatalf("expected pc_A to receive SEAT_RELEASED command over WSS")
	}
}

func TestNetworkPolicyHotPushAndCJKPDFsAndThawStream(t *testing.T) {
	srv, ts, adminTok := setupV2Server(t)
	cid := "net2026"
	now := time.Now().Format(time.RFC3339)
	_, _ = srv.Store.DB.Exec(`INSERT INTO contests (id, name, exam_stage, frozen_at, created_at) VALUES (?, '2026 育英校赛正式赛', 'RUNNING', ?, ?)`, cid, now, now)
	_, _ = srv.Store.DB.Exec(`INSERT INTO organizations (id, contest_id, icpc_id, name) VALUES ('org1', ?, 'org1', '浙江育英职业技术学院')`, cid)
	_, _ = srv.Store.DB.Exec(`INSERT INTO problems (id, contest_id, label, name, ordinal) VALUES ('pA', ?, 'A', '签到题', 0)`, cid)
	_, _ = srv.Store.DB.Exec(`INSERT INTO teams (id, contest_id, icpc_id, org_id, name, is_freshman, oj_username, oj_password) VALUES ('T1', ?, 'T1', 'org1', '图灵之光', 1, 'team01', 'PASS01')`, cid)
	_, _ = srv.Store.DB.Exec(`INSERT INTO persons (id, contest_id, team_id, student_no, name, role) VALUES ('P1', ?, 'T1', '2026001', '张三', 'contestant')`, cid)
	_, _ = srv.Store.DB.Exec(`INSERT INTO rooms (id, name) VALUES ('r302', '302 实训机房')`)
	_, _ = srv.Store.DB.Exec(`INSERT INTO seats (id, room_id, seat_code, status) VALUES ('s1', 'r302', '302-001', 'normal')`)
	_, _ = srv.Store.DB.Exec(`INSERT INTO seat_assignments (contest_id, seat_id, team_id, assigned_at) VALUES (?, 's1', 'T1', ?)`, cid, now)

	// 1. Save & broadcast network allowlist policy
	putReq, _ := http.NewRequest("PUT", ts.URL+"/api/v1/contests/"+cid+"/network-policy", bytes.NewBufferString(`{
		"enforce_mode": "MANDATORY",
		"allowed_domains": ["acm.creative3605.com", "*.icpc.global"],
		"allowed_urls": ["https://acm.creative3605.com/contest/2026/*"],
		"allowed_cidrs": ["127.0.0.0/8", "192.168.30.0/24"]
	}`))
	putReq.Header.Set("Authorization", "Bearer "+adminTok)
	putResp, err := http.DefaultClient.Do(putReq)
	if err != nil || putResp.StatusCode != 200 {
		t.Fatalf("PUT network-policy failed: err=%v status=%v", err, putResp)
	}
	putResp.Body.Close()

	if anon, _ := http.Get(ts.URL + "/api/v1/contests/" + cid + "/network-policy"); anon.StatusCode != http.StatusUnauthorized {
		t.Fatalf("anonymous network-policy read = %d, want 401", anon.StatusCode)
	}
	getReq, _ := http.NewRequest("GET", ts.URL+"/api/v1/contests/"+cid+"/network-policy", nil)
	getReq.Header.Set("Authorization", "Bearer "+adminTok)
	getPol, _ := http.DefaultClient.Do(getReq)
	var polBody map[string]interface{}
	_ = json.NewDecoder(getPol.Body).Decode(&polBody)
	getPol.Body.Close()
	if polBody["enforce_mode"] != "MANDATORY" || polBody["policy_version"].(float64) < 1 {
		t.Fatalf("unexpected network policy: %+v", polBody)
	}

	// 2. Frozen judgement -> THAWED must re-emit unmasked judgement event to clics_events
	_, _ = srv.Store.DB.Exec(`INSERT INTO submissions (id, contest_id, team_id, problem_id, language_id, submit_time, contest_time) VALUES ('sub1', ?, 'T1', 'pA', '2', ?, '3:15:00.000')`, cid, now)
	_, _ = srv.Store.DB.Exec(`INSERT INTO judgements (id, contest_id, submission_id, judgement_type_id, start_time, start_contest_time, end_time, end_contest_time, is_frozen) VALUES ('j1', ?, 'sub1', 'AC', ?, '3:15:00.000', ?, '3:15:02.000', 1)`, cid, now, now)

	// Optimistic scoreboard treats pending frozen submission as solved even for public caller
	optResp, _ := http.Get(ts.URL + "/api/contests/" + cid + "/optimisticScoreboard")
	var optSB map[string]interface{}
	_ = json.NewDecoder(optResp.Body).Decode(&optSB)
	optResp.Body.Close()
	rows := optSB["rows"].([]interface{})
	firstRow := rows[0].(map[string]interface{})
	if firstRow["score"].(map[string]interface{})["num_solved"].(float64) != 1 {
		t.Fatalf("expected optimisticScoreboard to count frozen pending submission as solved, got %+v", firstRow)
	}

	// Trigger THAWED
	thawReq, _ := http.NewRequest("POST", ts.URL+"/api/v1/contests/"+cid+"/stage/next", bytes.NewBufferString(`{"target_stage":"THAWED","force":true,"reason":"测试：赛后揭榜"}`))
	thawReq.Header.Set("Authorization", "Bearer "+adminTok)
	thawResp, _ := http.DefaultClient.Do(thawReq)
	thawResp.Body.Close()

	var thawedEvents int
	_ = srv.Store.DB.QueryRow(`SELECT COUNT(*) FROM clics_events WHERE contest_id=? AND event_type='judgements' AND is_frozen=0`, cid).Scan(&thawedEvents)
	if thawedEvents < 1 {
		t.Fatalf("expected THAWED to append unmasked judgement event to clics_events")
	}

	// 3. Awards (including First-to-Solve + Best Freshman) + UTF-8 CJK PDFs (badges, stickers, certificate)
	awdReq, _ := http.NewRequest("POST", ts.URL+"/api/v1/contests/"+cid+"/awards/compute", bytes.NewBufferString(`{"scheme":"PRIZE","use_percentage":true,"tier1_quota":0.5,"include_special":true}`))
	awdReq.Header.Set("Authorization", "Bearer "+adminTok)
	awdResp, _ := http.DefaultClient.Do(awdReq)
	var awds []map[string]interface{}
	_ = json.NewDecoder(awdResp.Body).Decode(&awds)
	awdResp.Body.Close()
	foundFB, foundFresh := false, false
	for _, a := range awds {
		if a["id"] == "first-to-solve-pA" {
			foundFB = true
		}
		if a["id"] == "group-winner-freshman" {
			foundFresh = true
		}
	}
	if !foundFB || !foundFresh {
		t.Fatalf("expected first-to-solve-pA and group-winner-freshman awards, got %+v", awds)
	}

	// Verify badges PDF (TEM QR + CJK)
	badgeReq, _ := http.NewRequest("GET", ts.URL+"/api/v1/contests/"+cid+"/materials/badges", nil)
	badgeReq.Header.Set("Authorization", "Bearer "+adminTok)
	badgeResp, err := http.DefaultClient.Do(badgeReq)
	if err != nil || badgeResp.StatusCode != 200 {
		t.Fatalf("badges PDF failed: err=%v status=%v", err, badgeResp)
	}
	var pdfBuf bytes.Buffer
	_, _ = pdfBuf.ReadFrom(badgeResp.Body)
	badgeResp.Body.Close()
	if !bytes.HasPrefix(pdfBuf.Bytes(), []byte("%PDF-")) {
		t.Fatalf("expected valid PDF header for badges")
	}
}

func TestAutoFreeManualLifecycleInferenceAndScheduler(t *testing.T) {
	srv, ts, adminTok := setupV2Server(t)
	cid := "auto_life_2026"
	baseStart := time.Date(2026, 12, 1, 13, 0, 0, 0, time.FixedZone("CST", 8*3600))

	reqJSON := func(method, url string, payload interface{}) (int, map[string]interface{}) {
		raw, _ := json.Marshal(payload)
		req, _ := http.NewRequest(method, url, bytes.NewReader(raw))
		req.Header.Set("Authorization", "Bearer "+adminTok)
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("%s %s failed: %v", method, url, err)
		}
		defer resp.Body.Close()
		var out map[string]interface{}
		_ = json.NewDecoder(resp.Body).Decode(&out)
		return resp.StatusCode, out
	}

	// Create contest in AUTO mode with 2h duration and 30m freeze
	status, _ := reqJSON("POST", ts.URL+"/api/v1/contests", map[string]interface{}{
		"id": cid, "name": "全自动赛程测试", "control_mode": "AUTO",
		"start_time":          baseStart.Format(time.RFC3339),
		"duration_sec":        7200,
		"freeze_duration_sec": 1800,
	})
	if status != 200 {
		t.Fatalf("create contest failed: %d", status)
	}

	// 1. Pure inference checks
	if got := InferClientEffectiveStage("FREE", "PRE_LOCKED", "PRE_LOCKED", baseStart.Add(-10*time.Minute), baseStart, 7200); got != "FREE_MODE" {
		t.Fatalf("FREE mode expected FREE_MODE, got %s", got)
	}
	if got := InferClientEffectiveStage("AUTO", "PRE_LOCKED", "PRE_LOCKED", baseStart.Add(-10*time.Minute), baseStart, 7200); got != "PRE_LOCKED" {
		t.Fatalf("AUTO before start unlogged expected PRE_LOCKED, got %s", got)
	}
	if got := InferClientEffectiveStage("AUTO", "PRE_LOCKED", "COUNTDOWN_LOCKED", baseStart.Add(-10*time.Minute), baseStart, 7200); got != "COUNTDOWN_LOCKED" {
		t.Fatalf("AUTO before start logged-in expected COUNTDOWN_LOCKED, got %s", got)
	}
	if got := InferClientEffectiveStage("AUTO", "PRE_LOCKED", "COUNTDOWN_LOCKED", baseStart.Add(5*time.Second), baseStart, 7200); got != "RUNNING" {
		t.Fatalf("AUTO after start logged-in expected RUNNING, got %s", got)
	}
	if got := InferClientEffectiveStage("AUTO", "RUNNING", "RUNNING", baseStart.Add(3*time.Hour), baseStart, 7200); got != "ENDED_LOCKED" {
		t.Fatalf("AUTO after end expected ENDED_LOCKED, got %s", got)
	}
	// Special mode SEAT_REGISTRATION must win even in FREE or AUTO mode
	if got := InferClientEffectiveStage("AUTO", "SEAT_REGISTRATION", "COUNTDOWN_LOCKED", baseStart.Add(5*time.Second), baseStart, 7200); got != "SEAT_REGISTRATION" {
		t.Fatalf("SEAT_REGISTRATION must override AUTO, got %s", got)
	}

	// 2. Background scheduler transitions: PRE_LOCKED -> RUNNING -> FROZEN -> ENDED_LOCKED
	if n := srv.TickAutoLifecycleOnce(baseStart.Add(10 * time.Second)); n != 1 {
		t.Fatalf("expected 1 transition to RUNNING, got %d", n)
	}
	var stage, frozenAt string
	_ = srv.Store.DB.QueryRow(`SELECT exam_stage, COALESCE(frozen_at,'') FROM contests WHERE id=?`, cid).Scan(&stage, &frozenAt)
	if stage != "RUNNING" || frozenAt != "" {
		t.Fatalf("expected RUNNING & unfrozen, got stage=%s frozenAt=%s", stage, frozenAt)
	}

	if n := srv.TickAutoLifecycleOnce(baseStart.Add(100 * time.Minute)); n != 1 {
		t.Fatalf("expected 1 transition to FROZEN, got %d", n)
	}
	_ = srv.Store.DB.QueryRow(`SELECT exam_stage, COALESCE(frozen_at,'') FROM contests WHERE id=?`, cid).Scan(&stage, &frozenAt)
	if stage != "RUNNING" || frozenAt == "" {
		t.Fatalf("expected RUNNING & frozen_at set, got stage=%s frozenAt=%s", stage, frozenAt)
	}

	if n := srv.TickAutoLifecycleOnce(baseStart.Add(130 * time.Minute)); n != 1 {
		t.Fatalf("expected 1 transition to ENDED_LOCKED, got %d", n)
	}
	_ = srv.Store.DB.QueryRow(`SELECT exam_stage FROM contests WHERE id=?`, cid).Scan(&stage)
	if stage != "ENDED_LOCKED" {
		t.Fatalf("expected ENDED_LOCKED, got %s", stage)
	}

	// 3. Switch to MANUAL mode via PUT /contests/{cid} -> scheduler must NOT overwrite manual stage
	status, modeRes := reqJSON("PUT", ts.URL+"/api/v1/contests/"+cid, map[string]string{
		"control_mode": "MANUAL",
	})
	if status != 200 {
		t.Fatalf("switch to MANUAL failed: %d %+v", status, modeRes)
	}
	var savedMode string
	_ = srv.Store.DB.QueryRow(`SELECT control_mode FROM contests WHERE id=?`, cid).Scan(&savedMode)
	if savedMode != "MANUAL" {
		t.Fatalf("expected control_mode MANUAL, got %s", savedMode)
	}
	_, _ = reqJSON("POST", ts.URL+"/api/v1/contests/"+cid+"/stage/next", map[string]interface{}{"target_stage": "RUNNING", "force": true, "reason": "测试：手动恢复"})
	if n := srv.TickAutoLifecycleOnce(baseStart.Add(200 * time.Minute)); n != 0 {
		t.Fatalf("MANUAL mode should not be auto-transitioned, got %d", n)
	}
}

func TestDownloadsZipBundleAndWorkerCredentialAuth(t *testing.T) {
	srv, ts, adminTok := setupV2Server(t)
	// 启动包必须带上启动器：用一个假的启动器文件代替编译产物
	fakeLauncher := filepath.Join(t.TempDir(), "xcpc-launcher.exe")
	_ = os.WriteFile(fakeLauncher, []byte("MZ-fake-launcher"), 0755)
	t.Setenv("XCPC_LAUNCHER_BIN", fakeLauncher)

	// Seed a low-privilege coach account to verify role-scoped rejection
	_, _ = srv.Store.DB.Exec(`
		INSERT INTO portal_users (id, username, password_hash, role, contest_id, org_id, team_id, room_scopes, api_token, display_name, created_at)
		VALUES ('usr_coach1', 'coach1', ?, 'coach', 'c1', 'org1', '', '[]', 'tok_coach_test_1', '教练', ?)
	`, storage.HashPassword("CoachPass123"), time.Now().Format(time.RFC3339))

	// 1. Anonymous download of exam-client.zip succeeds without credentials
	resp, err := http.Get(ts.URL + "/api/v1/downloads/bundle/exam-client.zip?contest_id=c1&room_id=r302")
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("exam-client zip failed: err=%v status=%v", err, resp)
	}
	rawExam, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	zr, err := zip.NewReader(bytes.NewReader(rawExam), int64(len(rawExam)))
	if err != nil {
		t.Fatalf("invalid exam zip: %v", err)
	}
	foundBat, foundLauncher := false, false
	for _, f := range zr.File {
		if f.Name == "xcpc-launcher.exe" {
			foundLauncher = true
		}
		if f.Name == "start.bat" {
			foundBat = true
			rc, _ := f.Open()
			b, _ := io.ReadAll(rc)
			rc.Close()
			if strings.Contains(string(b), "--password") {
				t.Fatalf("exam-client start.bat must not contain --password")
			}
		}
	}
	if !foundBat || !foundLauncher {
		t.Fatalf("exam-client zip missing start.bat (%v) or xcpc-launcher.exe (%v)", foundBat, foundLauncher)
	}
	// 公开下载页使用的旧名称 balloon-printer 等同气球打印站（匿名需要 401，而不是 404）
	if rp, _ := http.Get(ts.URL + "/api/v1/downloads/bundle/balloon-printer"); rp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("balloon-printer alias = %d, want 401", rp.StatusCode)
	}
	// 找不到启动器时明确报错，不再下发不能运行的压缩包
	t.Setenv("XCPC_LAUNCHER_BIN", filepath.Join(t.TempDir(), "missing.exe"))
	if launcherFound, _ := locateLauncherBinary(); launcherFound == "" {
		if rm, _ := http.Get(ts.URL + "/api/v1/downloads/bundle/exam-client"); rm.StatusCode != http.StatusServiceUnavailable {
			t.Fatalf("missing launcher = %d, want 503", rm.StatusCode)
		}
	}
	t.Setenv("XCPC_LAUNCHER_BIN", fakeLauncher)

	// 2. Anonymous download of balloon-client.zip must be rejected (401)
	resp2, _ := http.Get(ts.URL + "/api/v1/downloads/bundle/balloon-client.zip")
	if resp2.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 for anonymous balloon-client zip, got %d", resp2.StatusCode)
	}
	resp2.Body.Close()

	// 3. Coach trying to download balloon-client.zip must be rejected (403)
	coachBody, _ := json.Marshal(map[string]string{"username": "coach1", "password": "CoachPass123"})
	resp3, _ := http.Post(ts.URL+"/api/v1/downloads/bundle/balloon-client.zip", "application/json", bytes.NewReader(coachBody))
	if resp3.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 for coach downloading balloon-client zip, got %d", resp3.StatusCode)
	}
	resp3.Body.Close()

	// 4. Logged-in admin downloads balloon-client.zip -> auto-provisions scoped balloon account embedded in start.bat
	req4, _ := http.NewRequest("POST", ts.URL+"/api/v1/downloads/bundle/balloon-client.zip", bytes.NewReader([]byte(`{"contest_id":"c1","room_id":"r302"}`)))
	req4.Header.Set("Authorization", "Bearer "+adminTok)
	req4.Header.Set("Content-Type", "application/json")
	resp4, err := http.DefaultClient.Do(req4)
	if err != nil || resp4.StatusCode != 200 {
		t.Fatalf("admin balloon-client zip failed: err=%v status=%v", err, resp4)
	}
	workerAcc := resp4.Header.Get("X-Worker-Account")
	rawBal, _ := io.ReadAll(resp4.Body)
	resp4.Body.Close()
	if workerAcc == "" {
		t.Fatalf("expected X-Worker-Account header")
	}
	zr2, err := zip.NewReader(bytes.NewReader(rawBal), int64(len(rawBal)))
	if err != nil {
		t.Fatalf("invalid balloon zip: %v", err)
	}
	var startBatText string
	for _, f := range zr2.File {
		if f.Name == "start.bat" {
			rc, _ := f.Open()
			b, _ := io.ReadAll(rc)
			rc.Close()
			startBatText = string(b)
		}
	}
	if !strings.Contains(startBatText, `--username "`+workerAcc+`"`) || !strings.Contains(startBatText, `--password "WK-`) {
		t.Fatalf("expected embedded worker credentials in start.bat, got:\n%s", startBatText)
	}
	// Extract embedded password and verify /api/v1/auth/login enforces role scope!
	pwIdx := strings.Index(startBatText, `--password "`)
	pwRest := startBatText[pwIdx+len(`--password "`):]
	embeddedPass := pwRest[:strings.Index(pwRest, `"`)]

	loginOKBody, _ := json.Marshal(map[string]string{"username": workerAcc, "password": embeddedPass, "app_id": "balloon-client"})
	lResp, _ := http.Post(ts.URL+"/api/v1/auth/login", "application/json", bytes.NewReader(loginOKBody))
	if lResp.StatusCode != 200 {
		t.Fatalf("expected scoped balloon worker login to succeed for balloon-client, got %d", lResp.StatusCode)
	}
	lResp.Body.Close()

	// Same balloon worker account MUST be rejected for command-client (403)
	loginDenyBody, _ := json.Marshal(map[string]string{"username": workerAcc, "password": embeddedPass, "app_id": "command-client"})
	lResp2, _ := http.Post(ts.URL+"/api/v1/auth/login", "application/json", bytes.NewReader(loginDenyBody))
	if lResp2.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403 when balloon worker tries to start command-client, got %d", lResp2.StatusCode)
	}
	lResp2.Body.Close()
}

func TestVectorRoomVerticalNumberingAndDIYSeatBatchEditDelete(t *testing.T) {
	srv, ts, adminTok := setupV2Server(t)

	// 1. Generate 2x2 room with vertical numbering (col-major: (0,0)=V-001, (1,0)=V-002, (0,1)=V-003, (1,1)=V-004)
	body, _ := json.Marshal(map[string]interface{}{
		"room_id": "r_vert", "room_name": "纵向测试机房",
		"rows": 2, "cols": 2, "prefix": "V-", "direction": "vertical", "snake_order": false,
	})
	req, _ := http.NewRequest("POST", ts.URL+"/api/v1/rooms/vector-batch", bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+adminTok)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("vector-batch failed: err=%v resp=%v", err, resp)
	}
	resp.Body.Close()

	var rowIdx, colIdx int
	if err := srv.Store.DB.QueryRow(`SELECT row_idx, col_idx FROM seats WHERE room_id='r_vert' AND seat_code='V-002'`).Scan(&rowIdx, &colIdx); err != nil {
		t.Fatalf("query V-002 failed: %v", err)
	}
	if rowIdx != 1 || colIdx != 0 {
		t.Fatalf("expected vertical numbering V-002 at (row=1, col=0), got (%d, %d)", rowIdx, colIdx)
	}

	// 2. DIY save: delete V-004 (seat_r_vert_004), rename V-002 -> V-099, and insert brand-new DIY seat
	saveBody, _ := json.Marshal(map[string]interface{}{
		"delete_seat_ids": []string{"seat_r_vert_004"},
		"seats": []map[string]interface{}{
			{"id": "seat_r_vert_002", "seat_code": "V-099", "pos_x": 200, "pos_y": 300, "status": "spare"},
			{"id": "seat_r_vert_diy1", "seat_code": "V-DIY", "pos_x": 500, "pos_y": 400, "status": "normal"},
		},
	})
	req2, _ := http.NewRequest("PUT", ts.URL+"/api/v1/rooms/r_vert/vector", bytes.NewReader(saveBody))
	req2.Header.Set("Authorization", "Bearer "+adminTok)
	req2.Header.Set("Content-Type", "application/json")
	resp2, err := http.DefaultClient.Do(req2)
	if err != nil || resp2.StatusCode != 200 {
		t.Fatalf("save vector DIY failed: err=%v resp=%v", err, resp2)
	}
	resp2.Body.Close()

	var cnt int
	_ = srv.Store.DB.QueryRow(`SELECT COUNT(*) FROM seats WHERE room_id='r_vert'`).Scan(&cnt)
	if cnt != 4 { // 4 original - 1 deleted + 1 added = 4
		t.Fatalf("expected 4 seats after delete+insert, got %d", cnt)
	}
	var newCode string
	_ = srv.Store.DB.QueryRow(`SELECT seat_code FROM seats WHERE id='seat_r_vert_002'`).Scan(&newCode)
	if newCode != "V-099" {
		t.Fatalf("expected renamed V-099, got %s", newCode)
	}
}

func TestRoomVectorSaveAndReadBack(t *testing.T) {
	srv, mux := newTestAPIServer(t)
	token := srv.Store.AdminToken()
	call := func(method, path, caller string, body any, want int) map[string]interface{} {
		t.Helper()
		rec, data := doReqJSON(t, mux, method, path, caller, body)
		if rec.Code != want {
			t.Fatalf("%s %s returned %d, want %d: %s", method, path, rec.Code, want, rec.Body.String())
		}
		return data
	}
	roomURL := "/api/v1/rooms/room-302/vector"
	call(http.MethodPost, "/api/v1/rooms/vector-batch", token, map[string]interface{}{
		"room_id": "room-302", "room_name": "302 机房", "rows": 5, "cols": 8,
		"prefix": "302-", "snake_order": true, "pad_digits": 2,
	}, http.StatusOK)
	data := call(http.MethodGet, roomURL, token, nil, http.StatusOK)
	seats := data["seats"].([]interface{})
	if len(seats) != 40 || seats[8].(map[string]interface{})["seat_code"] != "302-16" {
		t.Fatalf("expected 40 seats and reversed numbering in the second row, got %v rows", len(seats))
	}
	a, b := seats[0].(map[string]interface{}), seats[1].(map[string]interface{})
	a["seat_code"], b["seat_code"] = b["seat_code"], a["seat_code"]
	a["status"], a["bound_ip"], a["pos_x"] = "spare", "192.168.30.15", 125
	call(http.MethodPut, roomURL, token, map[string]interface{}{
		"seats": []interface{}{a, b},
	}, http.StatusOK)
	data = call(http.MethodGet, roomURL, token, nil, http.StatusOK)
	got := data["seats"].([]interface{})[0].(map[string]interface{})
	for _, key := range []string{"id", "seat_code", "status", "bound_ip", "row_idx", "col_idx"} {
		if got[key] != a[key] {
			t.Fatalf("saved %s = %v, want %v", key, got[key], a[key])
		}
	}
	if got["pos_x"] != float64(125) || len(data["vector_elements"].([]interface{})) != 2 {
		t.Fatalf("coordinates or existing room elements were lost: %v", got)
	}

	if _, err := srv.Store.DB.Exec(`INSERT INTO seat_assignments
		(contest_id,seat_id,team_id,assigned_at) VALUES ('contest-1',?,'team-1',CURRENT_TIMESTAMP)`, b["id"]); err != nil {
		t.Fatal(err)
	}
	call(http.MethodPut, roomURL, token, map[string]interface{}{
		"rows_hint": 1, "delete_seat_ids": []interface{}{a["id"], b["id"]},
	}, http.StatusConflict)
	data = call(http.MethodGet, roomURL, token, nil, http.StatusOK)
	if data["rows_hint"] != float64(5) || len(data["seats"].([]interface{})) != 40 {
		t.Fatal("a rejected deletion changed the room")
	}
	call(http.MethodPost, "/api/v1/rooms/vector-batch", token, map[string]interface{}{
		"room_id": "room-303", "room_name": "303 机房", "rows": 1, "cols": 1, "prefix": "302-", "pad_digits": 2,
	}, http.StatusBadRequest)
	call(http.MethodGet, "/api/v1/rooms/room-303/vector", token, nil, http.StatusNotFound)
	seedStaffAccount(t, srv.Store, "other-room", "other-room", "token-other-room", "role_tech_support", "", []string{"room-303"})
	call(http.MethodGet, roomURL, "token-other-room", nil, http.StatusForbidden)
	call(http.MethodPut, roomURL, "token-other-room", map[string]interface{}{}, http.StatusForbidden)
}
