package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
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

// Finding #3 (P1): Room-scoped proctor cannot dispatch commands to out-of-scope rooms, devices, or global broadcasts.
func TestSecurityP1CommandDispatchRoomScope(t *testing.T) {
	srv, mux := newTestAPIServer(t)
	_, _ = srv.Store.DB.Exec(`INSERT INTO portal_users (id, username, password_hash, role, room_scopes, api_token, display_name, created_at)
		VALUES ('u_p302', 'p302', 'h', 'proctor', '["room_302"]', 'tok_p302_only', '302监考', '2026-12-01T00:00:00Z')`)
	if _, err := srv.Store.DB.Exec(`INSERT INTO devices (client_id, client_type, room_id, status, last_seen_at) VALUES ('dev_302', 'exam', 'room_302', 'online', '2026-12-01T00:00:00Z'), ('dev_303', 'exam', 'room_303', 'online', '2026-12-01T00:00:00Z')`); err != nil {
		t.Fatalf("insert devices: %v", err)
	}

	postCmd := func(body string) int {
		req := httptest.NewRequest("POST", "/api/v1/devices/command", strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer tok_p302_only")
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec.Code
	}

	if code := postCmd(`{"contest_id":"c1","scope":{"type":"ROOM","target":"room_302"},"action":"PING"}`); code != 200 {
		t.Fatalf("in-scope ROOM command expected 200, got %d", code)
	}
	if code := postCmd(`{"contest_id":"c1","scope":{"type":"CLIENT","target":"dev_302"},"action":"PING"}`); code != 200 {
		t.Fatalf("in-scope CLIENT command expected 200, got %d", code)
	}
	if code := postCmd(`{"contest_id":"c1","scope":{"type":"ROOM","target":"room_303"},"action":"PING"}`); code != 403 {
		t.Fatalf("out-of-scope ROOM command expected 403, got %d", code)
	}
	if code := postCmd(`{"contest_id":"c1","scope":{"type":"CLIENT","target":"dev_303"},"action":"PING"}`); code != 403 {
		t.Fatalf("out-of-scope CLIENT command expected 403, got %d", code)
	}
	if code := postCmd(`{"contest_id":"c1","scope":{"type":"CONTEST","target":"c1"},"action":"PING"}`); code != 403 {
		t.Fatalf("global CONTEST broadcast by room-scoped proctor expected 403, got %d", code)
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

	// Anonymous caller on command-center must NOT see post-freeze AC
	recAnon := httptest.NewRecorder()
	mux.ServeHTTP(recAnon, httptest.NewRequest("GET", "/api/v1/command-center/"+cid, nil))
	var ccAnon map[string]interface{}
	_ = json.Unmarshal(recAnon.Body.Bytes(), &ccAnon)
	cvAnon := ccAnon["contest_view"].(map[string]interface{})
	if int(cvAnon["total_ac"].(float64)) != 0 {
		t.Fatalf("anonymous command-center leaked frozen AC count: %+v", cvAnon)
	}

	// Authorized admin sees internal post-freeze AC = 1
	reqAdm := httptest.NewRequest("GET", "/api/v1/command-center/"+cid, nil)
	reqAdm.Header.Set("Authorization", "Bearer "+srv.Store.AdminToken())
	recAdm := httptest.NewRecorder()
	mux.ServeHTTP(recAdm, reqAdm)
	var ccAdm map[string]interface{}
	_ = json.Unmarshal(recAdm.Body.Bytes(), &ccAdm)
	cvAdm := ccAdm["contest_view"].(map[string]interface{})
	if int(cvAdm["total_ac"].(float64)) != 1 {
		t.Fatalf("admin command-center expected internal AC=1, got %+v", cvAdm)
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
	edgeSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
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

	// Same-org coach A can view T1 stream (200)
	reqOK := httptest.NewRequest("GET", "/stream/"+cid+"/teams/T1/desktop/live.m3u8", nil)
	reqOK.Header.Set("Authorization", "Bearer tok_coach_A")
	recOK := httptest.NewRecorder()
	mux.ServeHTTP(recOK, reqOK)
	if recOK.Code != 200 || !strings.Contains(recOK.Body.String(), "#EXTM3U") {
		t.Fatalf("same-org coach expected 200 HLS, got %d %s", recOK.Code, recOK.Body.String())
	}

	// Cross-org coach B forbidden from viewing T1 (403)
	reqCross := httptest.NewRequest("GET", "/stream/"+cid+"/teams/T1/desktop/live.m3u8", nil)
	reqCross.Header.Set("Authorization", "Bearer tok_coach_B")
	recCross := httptest.NewRecorder()
	mux.ServeHTTP(recCross, reqCross)
	if recCross.Code != 403 {
		t.Fatalf("cross-org coach expected 403, got %d", recCross.Code)
	}

	// Unregistered SSRF host on d2 rejected with 403
	reqSSRF := httptest.NewRequest("GET", "/stream/"+cid+"/teams/T2/desktop/live.m3u8", nil)
	reqSSRF.Header.Set("Authorization", "Bearer "+srv.Store.AdminToken())
	recSSRF := httptest.NewRecorder()
	mux.ServeHTTP(recSSRF, reqSSRF)
	if recSSRF.Code != 403 {
		t.Fatalf("unregistered SSRF HLS origin expected 403, got %d", recSSRF.Code)
	}

	// Cross-host redirect to metadata IP blocked (502, never follows redirect)
	reqRedir := httptest.NewRequest("GET", "/stream/"+cid+"/teams/T1/desktop/redir.m3u8", nil)
	reqRedir.Header.Set("Authorization", "Bearer "+srv.Store.AdminToken())
	recRedir := httptest.NewRecorder()
	mux.ServeHTTP(recRedir, reqRedir)
	if recRedir.Code != 502 {
		t.Fatalf("cross-host redirect expected 502 blocked, got %d", recRedir.Code)
	}
}
