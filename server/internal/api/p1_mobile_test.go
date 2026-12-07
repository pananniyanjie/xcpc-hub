package api

import (
	"net/http"
	"testing"
	"time"
)

// 手机派送：定位返回机房座位布局与目标；无法送达退回待领取并记录原因；范围外机房拒绝。
func TestBalloonLocateAndFail(t *testing.T) {
	srv, mux := newTestAPIServer(t)
	db := srv.Store.DB
	cid := "c_mob"
	now := time.Now().Format(time.RFC3339)
	exec := func(q string, args ...interface{}) {
		t.Helper()
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatalf("exec %q: %v", q, err)
		}
	}
	exec(`INSERT INTO contests (id, name, exam_stage, created_at) VALUES (?, '手机杯', 'RUNNING', ?)`, cid, now)
	exec(`INSERT INTO rooms (id, name) VALUES ('r1', '302'), ('r2', '303')`)
	exec(`INSERT INTO seats (id, room_id, seat_code, row_idx, col_idx, status) VALUES ('s1','r1','302-001',0,0,'normal'), ('s2','r1','302-002',0,1,'normal'), ('s3','r2','303-001',0,0,'normal')`)
	exec(`INSERT INTO teams (id, contest_id, icpc_id, name) VALUES ('T1', ?, 'T1', '一队')`, cid)
	exec(`INSERT INTO balloon_tasks (id, contest_id, submission_id, team_id, problem_id, problem_label, rgb, color_name, room_id, room_name, seat_code, is_first_blood, status, created_at, printed_at)
		VALUES ('b1', ?, 'sub1', 'T1', 'pa', 'A', '#f00', '红色', 'r1', '302', '302-002', 0, 'CLAIMED', ?, ?),
		       ('b2', ?, 'sub2', 'T1', 'pb', 'B', '#f00', '红色', 'r2', '303', '303-001', 0, 'PRINTED', ?, ?)`, cid, now, now, cid, now, now)
	seedStaffAccount(t, srv.Store, "uRun", "runner302", "tok_run", "role_runner", cid, []string{"r1"})

	rec, body := doReqJSON(t, mux, http.MethodGet, "/api/v1/balloons/b1/locate", "tok_run", nil)
	if rec.Code != 200 {
		t.Fatalf("locate = %d %s", rec.Code, rec.Body)
	}
	if len(body["seats"].([]interface{})) != 2 || body["target"].(map[string]interface{})["col"].(float64) != 1 {
		t.Fatalf("locate body = %v", body)
	}
	if rec, _ := doReqJSON(t, mux, http.MethodGet, "/api/v1/balloons/b2/locate", "tok_run", nil); rec.Code != http.StatusForbidden {
		t.Fatalf("out-of-scope locate = %d", rec.Code)
	}
	if rec, _ := doReqJSON(t, mux, http.MethodPost, "/api/v1/balloons/b1/fail", "tok_run", map[string]string{}); rec.Code != http.StatusBadRequest {
		t.Fatalf("fail without reason = %d", rec.Code)
	}
	rec, body = doReqJSON(t, mux, http.MethodPost, "/api/v1/balloons/b1/fail", "tok_run", map[string]string{"reason": "队伍不在座位"})
	if rec.Code != 200 || body["status"] != "PRINTED" || body["fail_reason"] != "队伍不在座位" || body["rider_id"] != "" {
		t.Fatalf("fail = %d %v", rec.Code, body)
	}
}
