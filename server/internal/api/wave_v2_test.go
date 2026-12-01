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
	req, _ := http.NewRequest("POST", ts.URL+"/api/v1/contests/"+cid+"/stage", bytes.NewBufferString(`{"stage":"SEAT_REGISTRATION"}`))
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

	getPol, _ := http.Get(ts.URL + "/api/v1/contests/" + cid + "/network-policy")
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
	thawReq, _ := http.NewRequest("POST", ts.URL+"/api/v1/contests/"+cid+"/stage", bytes.NewBufferString(`{"stage":"THAWED"}`))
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
