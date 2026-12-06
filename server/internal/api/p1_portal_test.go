package api

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

// 公众门户：只公开全场公告；寻座拒绝过短关键字并附带队员；平面图只开放本赛事机房；检录后关闭报名。
func TestPublicPortal(t *testing.T) {
	srv, mux := newTestAPIServer(t)
	db := srv.Store.DB
	cid := "c_portal"
	now := time.Now().Format(time.RFC3339)
	exec := func(q string, args ...interface{}) {
		t.Helper()
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatalf("exec %q: %v", q, err)
		}
	}
	exec(`INSERT INTO contests (id, name, exam_stage, created_at) VALUES (?, '门户杯', 'PREP', ?)`, cid, now)
	exec(`INSERT INTO rooms (id, name) VALUES ('r1', '302'), ('r9', '999')`)
	exec(`INSERT INTO seats (id, room_id, seat_code, row_idx, col_idx, status) VALUES ('s1','r1','302-001',0,0,'normal'), ('s2','r1','302-002',0,1,'normal'), ('s9','r9','999-001',0,0,'normal')`)
	exec(`INSERT INTO teams (id, contest_id, icpc_id, name) VALUES ('T1', ?, 'T1', '星辰大海')`, cid)
	exec(`INSERT INTO persons (id, contest_id, team_id, name, role) VALUES ('p1', ?, 'T1', '林一', 'contestant')`, cid)
	exec(`INSERT INTO seat_assignments (contest_id, seat_id, team_id, assigned_at) VALUES (?, 's1', 'T1', ?)`, cid, now)
	exec(`INSERT INTO broadcasts (id, contest_id, room_id, level, title, content, created_at) VALUES ('b1', ?, '', 'INFO', '检录已开始', '请携带学生证', ?), ('b2', ?, 'r1', 'WARN', '302 内部通知', 'x', ?)`, cid, now, cid, now)

	rec, body := doReqJSON(t, mux, http.MethodGet, "/api/v1/contests/"+cid+"/portal", "", nil)
	if rec.Code != 200 {
		t.Fatalf("portal = %d %s", rec.Code, rec.Body)
	}
	if n := body["notices"].([]interface{}); len(n) != 1 || n[0].(map[string]interface{})["id"] != "b1" {
		t.Fatalf("room notice leaked: %v", n)
	}
	if body["team_count"].(float64) != 1 || body["registration_open"] != true || body["seats_published"] != true {
		t.Fatalf("portal body = %v", body)
	}

	if rec, _ := doReqJSON(t, mux, http.MethodGet, "/api/v1/contests/"+cid+"/seats/locate?q=", "", nil); rec.Code != http.StatusBadRequest {
		t.Fatalf("empty locate = %d", rec.Code)
	}
	rec2, _ := doReqJSON(t, mux, http.MethodGet, "/api/v1/contests/"+cid+"/seats/locate?q="+url.QueryEscape("林一"), "", nil)
	if raw := rec2.Body.String(); rec2.Code != 200 || !strings.Contains(raw, "302-001") || !strings.Contains(raw, "林一") {
		t.Fatalf("locate = %d %s", rec2.Code, raw)
	}

	if rec, b := doReqJSON(t, mux, http.MethodGet, "/api/v1/contests/"+cid+"/rooms/r1/map", "", nil); rec.Code != 200 || len(b["seats"].([]interface{})) != 2 {
		t.Fatalf("room map = %d %v", rec.Code, b)
	}
	if rec, _ := doReqJSON(t, mux, http.MethodGet, "/api/v1/contests/"+cid+"/rooms/r9/map", "", nil); rec.Code != http.StatusNotFound {
		t.Fatalf("unused room map = %d", rec.Code)
	}

	exec(`UPDATE contests SET exam_stage = 'ARRIVAL_CHECKIN' WHERE id = ?`, cid)
	if rec, _ := doReqJSON(t, mux, http.MethodPost, "/api/v1/contests/"+cid+"/register", "", map[string]interface{}{"team_name": "迟到队", "members": []string{"甲"}}); rec.Code != http.StatusConflict {
		t.Fatalf("late register = %d", rec.Code)
	}
}
