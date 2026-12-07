package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"xcpc-hub/server/internal/control"
	"xcpc-hub/server/internal/domain/proctor"
)

func TestExamActivityUsesTeamCheckinAndOriginalObservation(t *testing.T) {
	srv, mux := newTestAPIServer(t)
	const cid = "ca_exam_activity"
	db := srv.Store.DB
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := db.Exec(query, args...); err != nil {
			t.Fatal(err)
		}
	}
	// The contest is already running, while this machine's assigned team is still checking in.
	exec(`INSERT INTO contests (id, name, exam_stage, control_mode, created_at) VALUES (?, 'Check-in test', 'RUNNING', 'MANUAL', '')`, cid)
	exec(`INSERT INTO teams (id, contest_id, icpc_id, name, checkin_stage) VALUES ('team', ?, 'team', 'Team', 'IDENTITY_VERIFY')`, cid)
	exec(`INSERT INTO rooms (id, name) VALUES ('room', 'Room')`)
	exec(`INSERT INTO seats (id, room_id, seat_code) VALUES ('seat', 'room', 'A-01')`)
	exec(`INSERT INTO seat_assignments (contest_id, seat_id, team_id, device_id, assigned_at) VALUES (?, 'seat', 'team', 'pc', '')`, cid)
	exec(`INSERT INTO devices (client_id, client_type, contest_id, room_id, seat_id, machine_fp, last_seen_at)
		VALUES ('pc', 'exam', ?, 'room', 'seat', 'test-hardware-fp', '')`, cid)
	token := srv.issueDeviceToken("pc", cid)

	post := func(path string, body any) map[string]int {
		t.Helper()
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(http.MethodPost, "/api/v1/contests/"+cid+path, bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Device-Token", token)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s returned %d: %s", path, rec.Code, rec.Body)
		}
		var result map[string]int
		if path == "/proctor/offline-flush" {
			if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
				t.Fatal(err)
			}
		}
		return result
	}
	count := func(query string, args ...any) int {
		t.Helper()
		var n int
		if err := db.QueryRow(query, args...).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	audits := func(action, target string) int {
		return count(`SELECT COUNT(*) FROM audit_logs WHERE contest_id = ? AND actor_username = 'pc' AND action = ? AND target_type = ?`, cid, action, target)
	}
	alertHits := func(kind string) int {
		return count(`SELECT COALESCE(SUM(hit_count), 0) FROM proctor_alerts WHERE contest_id = ? AND team_id = 'team' AND alert_type = ?`, cid, kind)
	}
	flush := func(items ...proctor.OfflineEventItem) map[string]int {
		t.Helper()
		return post("/proctor/offline-flush", map[string]any{"client_id": "pc", "items": items})
	}
	observation := func(key, kind string, at time.Time) proctor.OfflineEventItem {
		return proctor.OfflineEventItem{
			EventKey: key, AlertType: kind, ObservedAt: at.Format(time.RFC3339Nano),
			ObservedContestID: cid, ObservedTeamID: "team", ObservedSeatID: "seat",
			Detail: map[string]any{"message": "cookie observation"},
		}
	}

	httpServer := httptest.NewServer(mux)
	t.Cleanup(httpServer.Close)
	subID, events := srv.Bus.SubscribeSystem(64)
	t.Cleanup(func() { srv.Bus.UnsubscribeSystem(subID) })
	waitPresence := func(want string) {
		t.Helper()
		timer := time.NewTimer(3 * time.Second)
		defer timer.Stop()
		for {
			select {
			case event := <-events:
				if event.ContestID != cid || event.Topic != "device" {
					continue
				}
				fields, _ := event.Payload.(map[string]interface{})
				info, _ := fields["client"].(control.HelloPayload)
				if info.ClientID == "pc" && fields["event"] == want {
					return
				}
			case <-timer.C:
				t.Fatalf("did not see %q presence transition", want)
			}
		}
	}
	dial := func() *websocket.Conn {
		t.Helper()
		ws, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(httpServer.URL, "http")+"/api/v1/control/ws", nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = ws.Close() })
		hello := json.RawMessage(`{"client_id":"pc","client_type":"exam","machine_fp":"test-hardware-fp"}`)
		if err := ws.WriteJSON(control.Frame{Kind: "HELLO", Payload: hello}); err != nil {
			t.Fatal(err)
		}
		waitPresence("online")
		return ws
	}
	closeAndWait := func(ws *websocket.Conn) {
		t.Helper()
		if err := ws.Close(); err != nil {
			t.Fatal(err)
		}
		waitPresence("offline")
	}

	beforeCheckin := srv.NTP.Now().Add(-time.Second)
	first := dial()
	flush(observation("pre-login", "COOKIE_SESSION_ESTABLISHED", beforeCheckin))
	closeAndWait(first)
	for _, action := range []string{"考试机上线", "考试机下线", "建立评测系统登录态基线"} {
		if got := audits(action, "team"); got != 1 {
			t.Fatalf("before check-in, %s should be audited once, got %d", action, got)
		}
	}
	if got := count(`SELECT COUNT(*) FROM proctor_alerts WHERE contest_id = ?`, cid); got != 0 {
		t.Fatalf("before check-in, got %d alerts", got)
	}
	if got := count(`SELECT COUNT(*) FROM video_recordings WHERE contest_id = ?`, cid); got != 0 {
		t.Fatalf("before check-in, got %d alert recordings", got)
	}

	post("/checkin/advance", map[string]any{
		"client_id": "pc", "team_id": "team", "target_stage": "COUNTDOWN_LOCKED",
		"verify_inputs": map[string]string{"name": "Team"},
	})
	afterCheckin := srv.NTP.Now()
	// Progressing into the contest must preserve the completed check-in time.
	if _, err := srv.Proctor.AdvanceCheckinStage(cid, "team", "RUNNING", nil); err != nil {
		t.Fatal(err)
	}
	second := dial()
	replacement := dial()
	_ = second.Close()
	if got := alertHits("DEVICE_ONLINE"); got != 1 {
		t.Fatalf("after check-in, want exactly one online hit across socket replacement, got %d", got)
	}

	oldSeat := observation("old-seat", "COOKIE_SESSION_SWAPPED", afterCheckin)
	oldSeat.ObservedSeatID = "previous-seat"
	legacy := proctor.OfflineEventItem{EventKey: "legacy", AlertType: "COOKIE_SESSION_LOGGED_OUT"}
	batch := []proctor.OfflineEventItem{
		observation("baseline", "COOKIE_SESSION_ESTABLISHED", afterCheckin),
		observation("logout", "COOKIE_SESSION_LOGGED_OUT", afterCheckin),
		observation("swap", "COOKIE_SESSION_SWAPPED", afterCheckin),
		observation("delayed", "COOKIE_SESSION_LOGGED_OUT", beforeCheckin),
		oldSeat,
		legacy,
	}
	res := flush(batch...)
	if res["accepted"] != 2 || res["received"] != 6 {
		t.Fatalf("unexpected batch result: %v", res)
	}
	if replay := flush(batch...); replay["accepted"] != 0 || replay["received"] != len(batch) {
		t.Fatalf("retry should acknowledge the same events without reprocessing them: %v", replay)
	}
	for _, kind := range []string{"COOKIE_SESSION_LOGGED_OUT", "COOKIE_SESSION_SWAPPED"} {
		if got := alertHits(kind); got != 1 {
			t.Fatalf("after check-in, want one %s hit, got %d", kind, got)
		}
	}
	if alertHits("COOKIE_SESSION_ESTABLISHED") != 0 || audits("建立评测系统登录态基线", "team") != 2 {
		t.Fatal("the first login after check-in must only be audited")
	}
	if audits("评测系统登录态已退出", "team") != 1 || audits("评测系统登录态已退出", "device") != 1 ||
		audits("评测系统登录态变化，疑似换号", "device") != 1 {
		t.Fatal("delayed and stale observations must be retained as audit entries")
	}
	closeAndWait(replacement)
	if got := alertHits("ABNORMAL_OFFLINE"); got != 1 {
		t.Fatalf("after check-in, want one offline hit, got %d", got)
	}
}
