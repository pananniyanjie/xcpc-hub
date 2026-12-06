package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// 气球派送页：看板统计与超时、领取/改派/撤销送达、派送设置、导出。
func TestBalloonBoardClaimAssignUndoSettings(t *testing.T) {
	srv, mux := newTestAPIServer(t)
	db := srv.Store.DB
	cid := "c_bl"
	now := time.Now()
	iso := func(d time.Duration) string { return now.Add(d).Format(time.RFC3339) }
	exec := func(q string, args ...interface{}) {
		t.Helper()
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatalf("exec %q: %v", q, err)
		}
	}
	exec(`INSERT INTO contests (id, name, exam_stage, created_at) VALUES (?, 'BL Cup', 'RUNNING', ?)`, cid, iso(0))
	exec(`INSERT INTO rooms (id, name) VALUES ('r1', '实训楼 302')`)
	exec(`INSERT INTO teams (id, contest_id, icpc_id, name, department_name) VALUES ('T1', ?, 'T1', '星辰大海', '浙江工业大学')`, cid)
	exec(`INSERT INTO balloon_tasks (id, contest_id, submission_id, team_id, problem_id, problem_label, rgb, color_name, room_id, room_name, seat_code, status, created_at, printed_at, delivered_at) VALUES
		('b1', ?, 's1', 'T1', 'A', 'A', '#F04438', '红', 'r1', '实训楼 302', '302-017', 'PRINTED', ?, ?, NULL),
		('b2', ?, 's2', 'T1', 'B', 'B', '#F79009', '橙', 'r1', '实训楼 302', '302-017', 'DELIVERED', ?, ?, ?)`,
		cid, iso(-12*time.Minute), iso(-11*time.Minute), cid, iso(-8*time.Minute), iso(-7*time.Minute), iso(-4*time.Minute))
	exec(`INSERT INTO devices (client_id, client_type, room_id, contest_id, status, telemetry_json, last_seen_at) VALUES ('p1','balloon_printer','r1',?,'online','{"paper_out":true}',?)`, cid, iso(0))

	call := func(method, path, body string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+srv.Store.AdminToken())
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}
	base := "/api/v1/contests/" + cid

	var board struct {
		Tasks    []balloonRow `json:"tasks"`
		Overdue  int          `json:"overdue"`
		Avg      int          `json:"avg_delivery_sec"`
		Stations []struct {
			RoomName string `json:"room_name"`
			Printers []struct {
				PaperOut bool `json:"paper_out"`
			} `json:"printers"`
		} `json:"stations"`
	}
	rec := call(http.MethodGet, base+"/balloons/board", "")
	if rec.Code != 200 {
		t.Fatalf("board %d: %s", rec.Code, rec.Body)
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &board)
	if len(board.Tasks) != 2 || board.Tasks[0].TeamName != "星辰大海" || board.Overdue != 1 || board.Avg < 230 || board.Avg > 250 {
		t.Fatalf("board unexpected: overdue=%d avg=%d tasks=%+v", board.Overdue, board.Avg, board.Tasks)
	}
	if len(board.Stations) != 1 || board.Stations[0].RoomName != "实训楼 302" || !board.Stations[0].Printers[0].PaperOut {
		t.Fatalf("stations: %+v", board.Stations)
	}

	// 领取 → 改派给他人 → 本人再领取应冲突
	if rec := call(http.MethodPost, "/api/v1/balloons/b1/claim", `{}`); rec.Code != 200 {
		t.Fatalf("claim %d: %s", rec.Code, rec.Body)
	}
	if rec := call(http.MethodPost, "/api/v1/balloons/b1/assign", `{"rider":"vol-05"}`); rec.Code != 200 {
		t.Fatalf("assign %d: %s", rec.Code, rec.Body)
	}
	if rec := call(http.MethodPost, "/api/v1/balloons/b1/claim", `{}`); rec.Code != http.StatusConflict {
		t.Fatalf("claim taken = %d, want 409", rec.Code)
	}
	// 送达 → 撤销 → 回到派送中
	if rec := call(http.MethodPost, "/api/v1/balloons/b1/delivered", `{}`); rec.Code != 200 {
		t.Fatalf("delivered %d: %s", rec.Code, rec.Body)
	}
	if rec := call(http.MethodPost, "/api/v1/balloons/b1/undeliver", `{}`); rec.Code != 200 {
		t.Fatalf("undeliver %d: %s", rec.Code, rec.Body)
	}
	var st string
	_ = db.QueryRow(`SELECT status FROM balloon_tasks WHERE id='b1'`).Scan(&st)
	if st != "CLAIMED" {
		t.Fatalf("after undo status=%s", st)
	}

	// 设置：超时 15 分钟后 b1（12 分钟）不再超时；总览指标同步
	if rec := call(http.MethodPut, base+"/balloons/settings", `{"signoff_mode":"MANUAL_SIGN","timeout_min":0}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad settings = %d", rec.Code)
	}
	if rec := call(http.MethodPut, base+"/balloons/settings", `{"signoff_mode":"MANUAL_SIGN","timeout_min":15}`); rec.Code != 200 {
		t.Fatalf("settings %d: %s", rec.Code, rec.Body)
	}
	if srv.balloonTimeoutMin(cid) != 15 {
		t.Fatalf("timeout not saved")
	}
	rec = call(http.MethodGet, base+"/balloons/board", "")
	_ = json.Unmarshal(rec.Body.Bytes(), &board)
	if board.Overdue != 0 {
		t.Fatalf("overdue after settings = %d", board.Overdue)
	}

	rec = call(http.MethodGet, base+"/balloons.csv", "")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "302-017") || !strings.Contains(rec.Body.String(), "派送中") {
		t.Fatalf("csv %d: %s", rec.Code, rec.Body)
	}
}
