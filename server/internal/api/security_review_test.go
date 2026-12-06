package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"xcpc-hub/server/internal/control"
	"xcpc-hub/server/internal/storage"
)

// Finding #1 (P0): Unique per-deployment admin tokens + automatic revocation of legacy fixed tokens on upgrade.
func TestSecurityP0UniqueAdminTokensAndLegacyRevocation(t *testing.T) {
	db1Path := filepath.Join(t.TempDir(), "dep1.db")
	db2Path := filepath.Join(t.TempDir(), "dep2.db")

	s1, err := storage.Open("sqlite", db1Path, "admin", "pass1")
	if err != nil {
		t.Fatalf("open db1: %v", err)
	}
	defer s1.Close()

	s2, err := storage.Open("sqlite", db2Path, "admin", "pass2")
	if err != nil {
		t.Fatalf("open db2: %v", err)
	}
	defer s2.Close()

	tok1 := s1.AdminToken()
	tok2 := s2.AdminToken()
	if tok1 == "" || tok2 == "" || tok1 == tok2 {
		t.Fatalf("two empty deployments must produce distinct random admin tokens: tok1=%q tok2=%q", tok1, tok2)
	}
	if tok1 == "tok_admin_default_2026" || tok2 == "tok_admin_default_2026" {
		t.Fatalf("must never generate legacy hardcoded token")
	}

	// Simulate an upgraded legacy DB still containing tok_admin_default_2026
	_, _ = s1.DB.Exec(`UPDATE portal_users SET api_token = 'tok_admin_default_2026' WHERE id = 'usr_admin'`)
	_ = s1.Close()

	reopened, err := storage.Open("sqlite", db1Path, "admin", "pass1")
	if err != nil {
		t.Fatalf("reopen db1: %v", err)
	}
	defer reopened.Close()

	rotated := reopened.AdminToken()
	if rotated == "tok_admin_default_2026" || rotated == "" {
		t.Fatalf("legacy token was not revoked upon DB reopen: %q", rotated)
	}
}

// Finding #2 (P1): WebSocket device identity spoofing is rejected without disrupting live connection.
func TestSecurityP1ControlWSSpoofingRejected(t *testing.T) {
	srv, mux := newTestAPIServer(t)
	ts := httptest.NewServer(mux)
	defer ts.Close()
	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http") + "/api/v1/control/ws"

	// Legitimate device registers with fp_legit_001
	legitConn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial legit: %v", err)
	}
	defer legitConn.Close()
	helloLegit, _ := json.Marshal(control.HelloPayload{
		ClientID: "pc_room302_01", ClientType: "exam", MachineFP: "fp_legit_001", RoomID: "room_302", ContestID: "c1",
	})
	_ = legitConn.WriteJSON(control.Frame{Ver: 1, MsgID: "h1", Kind: "HELLO", Payload: helloLegit})

	deadline := time.Now().Add(2 * time.Second)
	for len(srv.CtrlHub.OnlineSnapshot()) < 1 && time.Now().Before(deadline) {
		time.Sleep(15 * time.Millisecond)
	}

	// Spoofer attempts to hijack pc_room302_01 with a different MachineFP -> must be closed with 4403
	spoofConn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial spoofer: %v", err)
	}
	defer spoofConn.Close()
	helloSpoof, _ := json.Marshal(control.HelloPayload{
		ClientID: "pc_room302_01", ClientType: "exam", MachineFP: "fp_evil_999", RoomID: "room_999", ContestID: "c1",
	})
	_ = spoofConn.WriteJSON(control.Frame{Ver: 1, MsgID: "h2", Kind: "HELLO", Payload: helloSpoof})
	_ = spoofConn.SetReadDeadline(time.Now().Add(2 * time.Second))
	if _, _, err := spoofConn.ReadMessage(); err == nil {
		t.Fatalf("expected spoofer WS connection to be rejected/closed")
	}

	// Original legitimate connection must STILL be alive and receive dispatched commands!
	cmdID, sent := srv.CtrlHub.DispatchCommand("c1", control.Scope{Type: "CLIENT", Target: "pc_room302_01"}, "PING", nil, "admin")
	if sent != 1 {
		t.Fatalf("expected original legit connection to remain online (sent=1), got %d", sent)
	}
	_ = legitConn.SetReadDeadline(time.Now().Add(2 * time.Second))
	var recv control.Frame
	if err := legitConn.ReadJSON(&recv); err != nil || recv.MsgID != cmdID {
		t.Fatalf("legit connection failed to receive command after spoof attempt: err=%v frame=%+v", err, recv)
	}
}

// Finding #3 (P1): Room-scoped proctor cannot dispatch commands to out-of-scope rooms or devices.
func TestSecurityP1CommandDispatchRoomScope(t *testing.T) {
	srv, mux := newTestAPIServer(t)
	seedStaffAccount(t, srv.Store, "u_p302", "p302", "tok_p302_only", "role_proctor", "", []string{"room_302"})
	if _, err := srv.Store.DB.Exec(`INSERT INTO devices (client_id, client_type, room_id, status, last_seen_at) VALUES ('dev_302', 'exam', 'room_302', 'online', '2026-12-01T00:00:00Z'), ('dev_303', 'exam', 'room_303', 'online', '2026-12-01T00:00:00Z')`); err != nil {
		t.Fatalf("insert devices: %v", err)
	}

	postCmd := func(body string) int {
		req := httptest.NewRequest("POST", "/api/v1/devices/commands", strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer tok_p302_only")
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec.Code
	}

	if code := postCmd(`{"contest_id":"c1","room_id":"room_302","action":"REFRESH_CONFIG"}`); code != 200 {
		t.Fatalf("in-scope room command expected 200, got %d", code)
	}
	if code := postCmd(`{"contest_id":"c1","device_ids":["dev_302"],"action":"REFRESH_CONFIG"}`); code != 200 {
		t.Fatalf("in-scope device command expected 200, got %d", code)
	}
	if code := postCmd(`{"contest_id":"c1","room_id":"room_303","action":"REFRESH_CONFIG"}`); code != 403 {
		t.Fatalf("out-of-scope room command expected 403, got %d", code)
	}
	if code := postCmd(`{"contest_id":"c1","device_ids":["dev_302","dev_303"],"action":"REFRESH_CONFIG"}`); code != 403 {
		t.Fatalf("mixed in/out-of-scope devices expected 403, got %d", code)
	}
	if code := postCmd(`{"contest_id":"c1","device_ids":["dev_302"],"action":"SHUTDOWN_OS"}`); code != 403 {
		t.Fatalf("high-risk command by proctor expected 403, got %d", code)
	}
}

func TestDeviceCommandPermissionsAndRetry(t *testing.T) {
	srv, mux := newTestAPIServer(t)
	seedStaffAccount(t, srv.Store, "operator", "operator", "operator-token", "role_proctor", "c1", []string{"A"})
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := srv.Store.DB.Exec(query, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO user_role_bindings(id,user_id,role_id,contest_id,room_ids,org_ids,team_ids,created_by,created_at)
        VALUES ('screenBinding','operator','role_broadcast_dir','c1','["B"]','[]','[]','test',CURRENT_TIMESTAMP)`)
	exec(`INSERT INTO devices(client_id,client_type,contest_id,room_id,last_seen_at) VALUES
        ('examA','exam','c1','A',CURRENT_TIMESTAMP),('examB','exam','c1','B',CURRENT_TIMESTAMP),
        ('screenB','screen','c1','B',CURRENT_TIMESTAMP),('other','exam','c2','A',CURRENT_TIMESTAMP)`)
	const path = "/api/v1/devices/commands"
	post := func(token, action, contest string, ids ...string) (int, map[string]interface{}) {
		rec, out := doReqJSON(t, mux, http.MethodPost, path, token, map[string]interface{}{"action": action, "contest_id": contest, "device_ids": ids})
		return rec.Code, out
	}
	for _, tc := range []struct {
		action, contest string
		ids             []string
	}{
		{"REFRESH_CONFIG", "c1", []string{"examA", "examB"}}, {"SET_SCENE", "c1", []string{"examB"}},
		{"REFRESH_CONFIG", "c1", []string{"other"}}, {"REFRESH_CONFIG", "c2", []string{"other"}},
		{"REFRESH_CONFIG", "c1", []string{"missing"}}, {"SHUTDOWN_OS", "c1", []string{"examA"}},
	} {
		if status, _ := post("operator-token", tc.action, tc.contest, tc.ids...); status != 403 {
			t.Fatalf("%v: got %d", tc, status)
		}
	}
	var count int
	if err := srv.Store.DB.QueryRow(`SELECT COUNT(*) FROM remote_commands WHERE scope_type='BATCH'`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("rejected batch wrote commands: %d (%v)", count, err)
	}
	if status, out := post("operator-token", "SET_SCENE", "c1", "screenB", "screenB"); status != 200 || out["total"] != float64(1) {
		t.Fatalf("screen binding: %d %v", status, out)
	}
	admin := srv.Store.AdminToken()
	status, cmd := post(admin, "SHUTDOWN_OS", "c1", "examA")
	if status != 200 {
		t.Fatalf("admin command: %d %v", status, cmd)
	}
	id := cmd["command_id"].(string)
	exec(`UPDATE command_receipts SET status='FAILED' WHERE command_id=?`, id)
	retry := func(token, target string, want int) {
		t.Helper()
		rec, _ := doReqJSON(t, mux, http.MethodPost, path+"/"+id+"/retry", token, map[string]string{"client_id": target})
		if rec.Code != want {
			t.Fatalf("retry %s: got %d, %s", target, rec.Code, rec.Body.String())
		}
	}
	retry("operator-token", "examA", 403)
	retry(admin, "examB", 409)
	retry(admin, "examA", 200)
	retry(admin, "examA", 409)
	var state string
	if err := srv.Store.DB.QueryRow(`SELECT status FROM command_receipts WHERE command_id=? AND client_id='examA'`, id).Scan(&state); err != nil || state != "WAITING_ONLINE" {
		t.Fatalf("retry receipt: %s %v", state, err)
	}
}

// Finding #4 (P1): OAuth2 team binding enforces team ownership.
func TestSecurityP1OAuthTeamOwnership(t *testing.T) {
	srv, mux := newTestAPIServer(t)
	_, _ = srv.Store.DB.Exec(`INSERT INTO portal_users (id, username, password_hash, role, contest_id, team_id, api_token, display_name, created_at)
		VALUES ('u_t1', 'team_a', 'h', 'team', 'c1', 'T_A', 'tok_team_a', 'Team A', '2026-12-01T00:00:00Z')`)

	// Anonymous cannot initiate binding to an existing team_id
	recAnon := httptest.NewRecorder()
	mux.ServeHTTP(recAnon, httptest.NewRequest("GET", "/api/v1/oauth/zjyycoj/authorize?contest_id=c1&team_id=T_B", nil))
	if recAnon.Code != 401 {
		t.Fatalf("anonymous team_id oauth authorize expected 401, got %d", recAnon.Code)
	}

	// Team A cannot initiate binding to Team B
	reqCross := httptest.NewRequest("GET", "/api/v1/oauth/zjyycoj/authorize?contest_id=c1&team_id=T_B", nil)
	reqCross.Header.Set("Authorization", "Bearer tok_team_a")
	recCross := httptest.NewRecorder()
	mux.ServeHTTP(recCross, reqCross)
	if recCross.Code != 403 {
		t.Fatalf("cross-team oauth authorize expected 403, got %d", recCross.Code)
	}

	// Team A can initiate binding for its own team T_A
	reqOwn := httptest.NewRequest("GET", "/api/v1/oauth/zjyycoj/authorize?contest_id=c1&team_id=T_A", nil)
	reqOwn.Header.Set("Authorization", "Bearer tok_team_a")
	recOwn := httptest.NewRecorder()
	mux.ServeHTTP(recOwn, reqOwn)
	if recOwn.Code != 200 {
		t.Fatalf("own-team oauth authorize expected 200, got %d: %s", recOwn.Code, recOwn.Body.String())
	}
}

// Finding #5 (P1): Anonymous /photos/checklist and /command-center/{cid} strictly respect scoreboard freeze.
func TestSecurityP1FreezePrivacyOnPhotoAndCommandCenter(t *testing.T) {
	srv, mux := newTestAPIServer(t)
	cid := "frz2026"
	_, _ = srv.Store.DB.Exec(`INSERT INTO contests (id, name, start_time, duration_sec, freeze_duration_sec, frozen_at, exam_stage, created_at)
		VALUES (?, 'Freeze Cup', '2026-11-30T09:00:00+08:00', 18000, 3600, '2026-11-30T13:00:00+08:00', 'RUNNING', '2026-11-30T08:00:00Z')`, cid)
	_, _ = srv.Store.DB.Exec(`INSERT INTO problems (id, contest_id, label, name, ordinal) VALUES ('pA', ?, 'A', 'Prob A', 0)`, cid)
	_, _ = srv.Store.DB.Exec(`INSERT INTO teams (id, contest_id, icpc_id, name) VALUES ('T1', ?, 'T1', 'Alpha')`, cid)

	// Ingest a post-freeze AC submission (4:10:00 > 4:00:00 freeze mark)
	_ = srv.CDS.IngestUpstreamEvent(cid, "submissions", strPtr("s_frz"), []byte(`{"id":"s_frz","team_id":"T1","problem_id":"pA","language_id":"cpp","time":"2026-11-30T13:10:00+08:00","contest_time":"4:10:00.000"}`))
	_ = srv.CDS.IngestUpstreamEvent(cid, "judgements", strPtr("j_frz"), []byte(`{"id":"j_frz","submission_id":"s_frz","judgement_type_id":"AC","start_time":"2026-11-30T13:10:01+08:00","end_time":"2026-11-30T13:10:01+08:00"}`))

	// L-03：无鉴权的旧指挥大屏接口已删除；指挥大屏改用需要权限的 /contests/{cid}/screen/command
	recAnon := httptest.NewRecorder()
	mux.ServeHTTP(recAnon, httptest.NewRequest("GET", "/api/v1/command-center/"+cid, nil))
	if recAnon.Code == http.StatusOK {
		t.Fatalf("legacy command-center must be gone, got 200: %s", recAnon.Body.String())
	}
	recCmd := httptest.NewRecorder()
	mux.ServeHTTP(recCmd, httptest.NewRequest("GET", "/api/v1/contests/"+cid+"/screen/command", nil))
	if recCmd.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous screen/command expected 401, got %d", recCmd.Code)
	}

	// Anonymous caller on /photos/checklist must NOT see post-freeze solved=1
	recPhotoAnon := httptest.NewRecorder()
	mux.ServeHTTP(recPhotoAnon, httptest.NewRequest("GET", "/api/v1/contests/"+cid+"/photos/checklist", nil))
	if strings.Contains(recPhotoAnon.Body.String(), `"solved":1`) {
		t.Fatalf("anonymous photos/checklist leaked post-freeze solved count: %s", recPhotoAnon.Body.String())
	}
}

// Finding #6 (P1): Code print list & source code PDF downloads enforce authentication & ownership.
func TestSecurityP1CodePrintPDFAuthAndOwnership(t *testing.T) {
	srv, mux := newTestAPIServer(t)
	cid := "prt2026"
	_, _ = srv.Store.DB.Exec(`INSERT INTO contests (id, name, exam_stage, created_at) VALUES (?, 'Print Cup', 'RUNNING', '2026-12-01T00:00:00Z')`, cid)
	_, _ = srv.Store.DB.Exec(`INSERT INTO teams (id, contest_id, icpc_id, name) VALUES ('T1', ?, 'T1', 'Team One'), ('T2', ?, 'T2', 'Team Two')`, cid, cid)
	_, _ = srv.Store.DB.Exec(`INSERT INTO portal_users (id, username, password_hash, role, contest_id, team_id, api_token, display_name, created_at)
		VALUES ('ut1', 'team1', 'h', 'team', ?, 'T1', 'tok_t1', 'T1', '2026-12-01T00:00:00Z'),
		       ('ut2', 'team2', 'h', 'team', ?, 'T2', 'tok_t2', 'T2', '2026-12-01T00:00:00Z')`, cid, cid)

	// Submit a print job for T1
	subReq := httptest.NewRequest("POST", "/api/v1/contests/"+cid+"/prints", bytes.NewBufferString(`{"team_id":"T1","filename":"sol.cpp","language":"cpp","source_code":"int main(){}"}`))
	subReq.Header.Set("Authorization", "Bearer "+srv.Store.AdminToken())
	subRec := httptest.NewRecorder()
	mux.ServeHTTP(subRec, subReq)
	var job struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(subRec.Body.Bytes(), &job)
	if job.ID == "" {
		t.Fatalf("failed to create print job: %s", subRec.Body.String())
	}

	// Anonymous list & PDF download rejected (401)
	recListAnon := httptest.NewRecorder()
	mux.ServeHTTP(recListAnon, httptest.NewRequest("GET", "/api/v1/contests/"+cid+"/prints", nil))
	if recListAnon.Code != 401 {
		t.Fatalf("anonymous print list expected 401, got %d", recListAnon.Code)
	}
	recPdfAnon := httptest.NewRecorder()
	mux.ServeHTTP(recPdfAnon, httptest.NewRequest("GET", "/api/v1/prints/"+job.ID+"/pdf", nil))
	if recPdfAnon.Code != 401 {
		t.Fatalf("anonymous print PDF expected 401, got %d", recPdfAnon.Code)
	}

	// Team T2 cannot download Team T1's source code PDF (403)
	reqT2 := httptest.NewRequest("GET", "/api/v1/prints/"+job.ID+"/pdf", nil)
	reqT2.Header.Set("Authorization", "Bearer tok_t2")
	recT2 := httptest.NewRecorder()
	mux.ServeHTTP(recT2, reqT2)
	if recT2.Code != 403 {
		t.Fatalf("other team print PDF expected 403, got %d", recT2.Code)
	}

	// Owning team T1 and admin can download PDF (200)
	reqT1 := httptest.NewRequest("GET", "/api/v1/prints/"+job.ID+"/pdf", nil)
	reqT1.Header.Set("Authorization", "Bearer tok_t1")
	recT1 := httptest.NewRecorder()
	mux.ServeHTTP(recT1, reqT1)
	if recT1.Code != 200 || !bytes.HasPrefix(recT1.Body.Bytes(), []byte("%PDF")) {
		t.Fatalf("owning team print PDF expected 200 PDF, got %d", recT1.Code)
	}
}

// Finding #7 (P1): Coach HLS viewing restricted to own organization; unregistered SSRF host & cross-host redirects blocked.
func TestSecurityP1HLSOrgIsolationAndSSRFPinning(t *testing.T) {
	// Edge mock HLS server on 127.0.0.1
	edgeHits := 0
	edgeSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		edgeHits++
		if strings.HasSuffix(r.URL.Path, "redir.m3u8") {
			http.Redirect(w, r, "http://169.254.169.254/latest/meta-data/", http.StatusFound)
			return
		}
		_, _ = w.Write([]byte("#EXTM3U\n#EXT-X-VERSION:3\n"))
	}))
	defer edgeSrv.Close()

	srv, mux := newTestAPIServer(t)
	cid := "hls2026"
	_, _ = srv.Store.DB.Exec(`INSERT INTO contests (id, name, exam_stage, created_at) VALUES (?, 'HLS Cup', 'RUNNING', '2026-12-01T00:00:00Z')`, cid)
	_, _ = srv.Store.DB.Exec(`INSERT INTO rooms (id, name, code) VALUES ('r1', 'R1', 'R1')`)
	_, _ = srv.Store.DB.Exec(`INSERT INTO seats (id, room_id, seat_code, row_idx, col_idx) VALUES ('s1', 'r1', 'R1-01', 1, 1), ('s2', 'r1', 'R1-02', 1, 2)`)
	_, _ = srv.Store.DB.Exec(`INSERT INTO teams (id, contest_id, icpc_id, org_id, name) VALUES ('T1', ?, 'T1', 'org_A', 'A1'), ('T2', ?, 'T2', 'org_B', 'B1')`, cid, cid)
	if _, err := srv.Store.DB.Exec(`INSERT INTO seat_assignments (contest_id, seat_id, team_id, assigned_at) VALUES (?, 's1', 'T1', '2026-12-01T00:00:00Z'), (?, 's2', 'T2', '2026-12-01T00:00:00Z')`, cid, cid); err != nil {
		t.Fatalf("insert seat_assignments: %v", err)
	}
	if _, err := srv.Store.DB.Exec(`INSERT INTO devices (client_id, client_type, ip_addr, seat_id, hls_stream_url, status, last_seen_at)
		VALUES ('d1', 'exam', '127.0.0.1', 's1', ?, 'online', '2026-12-01T00:00:00Z'),
		       ('d2', 'exam', '10.0.0.99', 's2', 'http://169.254.169.254/live.m3u8', 'online', '2026-12-01T00:00:00Z')`, edgeSrv.URL+"/live.m3u8"); err != nil {
		t.Fatalf("insert devices: %v", err)
	}
	_, _ = srv.Store.DB.Exec(`INSERT INTO portal_users (id, username, password_hash, role, org_id, api_token, display_name, created_at)
		VALUES ('ucA', 'coachA', 'h', 'coach', 'org_A', 'tok_coach_A', 'Coach A', '2026-12-01T00:00:00Z'),
		       ('ucB', 'coachB', 'h', 'coach', 'org_B', 'tok_coach_B', 'Coach B', '2026-12-01T00:00:00Z')`)

	// The legacy proxy must also deny a same-organization coach.
	reqOK := httptest.NewRequest("GET", "/stream/"+cid+"/teams/T1/desktop/live.m3u8", nil)
	reqOK.Header.Set("Authorization", "Bearer tok_coach_A")
	recOK := httptest.NewRecorder()
	mux.ServeHTTP(recOK, reqOK)
	if recOK.Code != http.StatusForbidden {
		t.Fatalf("same-org coach expected 403, got %d %s", recOK.Code, recOK.Body.String())
	}

	// Cross-org coach B forbidden from viewing T1 (403)
	reqCross := httptest.NewRequest("GET", "/stream/"+cid+"/teams/T1/desktop/live.m3u8", nil)
	reqCross.Header.Set("Authorization", "Bearer tok_coach_B")
	recCross := httptest.NewRecorder()
	mux.ServeHTTP(recCross, reqCross)
	if recCross.Code != 403 {
		t.Fatalf("cross-org coach expected 403, got %d", recCross.Code)
	}

	// An unrestricted photography binding must not expand a proctor's room access.
	seedStaffAccount(t, srv.Store, "uMixed", "mixed", "tok_mixed", "role_proctor", cid, []string{"r2"})
	if _, err := srv.Store.DB.Exec(`INSERT INTO user_role_bindings
        (id,user_id,role_id,contest_id,room_ids,org_ids,team_ids,created_by,created_at)
        VALUES ('mixed_photo','uMixed','role_photographer',?,'[]','[]','[]','test',CURRENT_TIMESTAMP)`, cid); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/stream/" + cid + "/teams/T1/desktop/live.m3u8", "/api/v1/contests/" + cid + "/live/T1"} {
		rec, _ := doReqJSON(t, mux, http.MethodGet, path, "tok_mixed", nil)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("out-of-room proctor received %d on %s", rec.Code, path)
		}
	}
	if _, err := srv.Store.DB.Exec(`UPDATE user_role_bindings SET room_ids='["r1"]' WHERE user_id='uMixed' AND role_id='role_proctor'`); err != nil {
		t.Fatal(err)
	}
	// 画面来自考试机推到服务器的分片（S-01：服务器不再从考试机拉流）
	liveDir := filepath.Join(srv.Cfg.DataDir, "streams", cid, "d1", "live")
	_ = os.MkdirAll(liveDir, 0755)
	_ = os.WriteFile(filepath.Join(liveDir, "seg_000001.ts"), []byte("TS"), 0644)
	appendSegIndex(liveDir, segEntry{Name: "seg_000001.ts", Dur: 2, StartMs: time.Now().UnixMilli() - 3000})
	recAllowed, _ := doReqJSON(t, mux, http.MethodGet, "/stream/"+cid+"/teams/T1/desktop/live.m3u8", "tok_mixed", nil)
	if recAllowed.Code != http.StatusOK || !strings.Contains(recAllowed.Body.String(), "#EXTM3U") {
		t.Fatalf("authorized proctor stream: %d %s", recAllowed.Code, recAllowed.Body.String())
	}

	// 设备登记的 hls_stream_url 指向任意地址（含云元数据地址）都不会被服务器访问：没有推流分片就返回 404
	reqSSRF := httptest.NewRequest("GET", "/stream/"+cid+"/teams/T2/desktop/live.m3u8", nil)
	reqSSRF.Header.Set("Authorization", "Bearer "+srv.Store.AdminToken())
	recSSRF := httptest.NewRecorder()
	mux.ServeHTTP(recSSRF, reqSSRF)
	if recSSRF.Code != http.StatusNotFound {
		t.Fatalf("no pushed segments expected 404, got %d", recSSRF.Code)
	}
	if edgeHits != 0 {
		t.Fatalf("server must never connect to exam machines, edge hits = %d", edgeHits)
	}
}
