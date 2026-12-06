package api

import (
	"net/http"
	"testing"
	"time"
)

// 指挥大屏：匿名拒绝；机房范围账号只看到本机房的机位与告警。
func TestCommandScreenScope(t *testing.T) {
	srv, mux := newTestAPIServer(t)
	db := srv.Store.DB
	cid := "c_cmd"
	now := time.Now().Format(time.RFC3339)
	exec := func(q string, args ...interface{}) {
		t.Helper()
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatalf("exec %q: %v", q, err)
		}
	}
	exec(`INSERT INTO contests (id, name, exam_stage, start_time, created_at) VALUES (?, '指挥杯', 'RUNNING', ?, ?)`, cid, now, now)
	exec(`INSERT INTO rooms (id, name) VALUES ('r1', '302'), ('r2', '303')`)
	exec(`INSERT INTO seats (id, room_id, seat_code, status) VALUES ('s1','r1','302-001','normal'), ('s2','r2','303-001','normal')`)
	exec(`INSERT INTO teams (id, contest_id, icpc_id, name) VALUES ('T1', ?, 'T1', '一队'), ('T2', ?, 'T2', '二队')`, cid, cid)
	exec(`INSERT INTO seat_assignments (contest_id, seat_id, team_id, assigned_at) VALUES (?, 's1', 'T1', ?), (?, 's2', 'T2', ?)`, cid, now, cid, now)
	exec(`INSERT INTO proctor_alerts (id, contest_id, room_id, seat_code, team_id, severity, alert_type, title, status, created_at, updated_at)
		VALUES ('a2', ?, 'r2', '303-001', 'T2', 'CRITICAL', 'NETWORK', '未授权访问', 'OPEN', ?, ?)`, cid, now, now)
	seedStaffAccount(t, srv.Store, "uC", "proctor_r1", "tok_c1", "role_proctor", cid, []string{"r1"})

	path := "/api/v1/contests/" + cid + "/screen/command"
	if rec, _ := doReqJSON(t, mux, http.MethodGet, path, "", nil); rec.Code == http.StatusOK {
		t.Fatalf("anonymous must be rejected")
	}
	rec, body := doReqJSON(t, mux, http.MethodGet, path, "tok_c1", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("scoped = %d %s", rec.Code, rec.Body)
	}
	rooms := body["venue"].(map[string]interface{})["rooms"].([]interface{})
	if len(rooms) != 1 || rooms[0].(map[string]interface{})["id"] != "r1" {
		t.Fatalf("rooms leaked: %v", rooms)
	}
	al := body["alerts"].(map[string]interface{})
	if al["danger"].(float64) != 0 || al["focus"] != nil {
		t.Fatalf("alert leaked: %v", al)
	}
	if rec, b := doReqJSON(t, mux, http.MethodGet, path, srv.Store.AdminToken(), nil); rec.Code != 200 || b["alerts"].(map[string]interface{})["danger"].(float64) != 1 {
		t.Fatalf("admin view: %d %v", rec.Code, b["alerts"])
	}
}
