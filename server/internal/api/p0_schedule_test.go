package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// 赛程控制页：看板（计划时间、机房暂停状态、延时）、运行方式切换、暂停/恢复回到原阶段并顺延结束时间。
func TestScheduleBoardModePauseResume(t *testing.T) {
	srv, mux := newTestAPIServer(t)
	db := srv.Store.DB
	cid := "c_sc"
	now := time.Now()
	exec := func(q string, args ...interface{}) {
		t.Helper()
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatalf("exec %q: %v", q, err)
		}
	}
	exec(`INSERT INTO contests (id, name, exam_stage, control_mode, start_time, duration_sec, freeze_duration_sec, created_at)
		VALUES (?, 'SC Cup', 'FROZEN', 'MANUAL', ?, 18000, 3600, ?)`, cid, now.Add(-time.Hour).Format(time.RFC3339), now.Format(time.RFC3339))
	exec(`INSERT INTO rooms (id, name) VALUES ('r1', '实训楼 302'), ('r2', '实训楼 303')`)
	exec(`INSERT INTO seats (id, room_id, seat_code) VALUES ('s1', 'r1', '302-001'), ('s2', 'r2', '303-001')`)
	exec(`INSERT INTO devices (client_id, client_type, room_id, seat_id, contest_id, status, last_seen_at) VALUES ('d1','exam','r1','s1',?,'online',?)`, cid, now.Format(time.RFC3339))

	call := func(method, path, body string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+srv.Store.AdminToken())
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}
	base := "/api/v1/contests/" + cid

	// 机房暂停 → 看板显示该机房暂停；延时记录
	if rec := call(http.MethodPost, base+"/stage/pause", `{"room_id":"r2","reason":"停电"}`); rec.Code != 200 {
		t.Fatalf("room pause %d: %s", rec.Code, rec.Body)
	}
	if rec := call(http.MethodPost, base+"/stage/extend", `{"minutes":5,"room_id":"r2","reason":"停电补时"}`); rec.Code != 200 {
		t.Fatalf("extend %d: %s", rec.Code, rec.Body)
	}
	var board struct {
		Plan  map[string]string `json:"plan"`
		Rooms []struct {
			RoomID       string `json:"room_id"`
			Paused       bool   `json:"paused"`
			Online       int    `json:"online"`
			ExtraMinutes int    `json:"extra_minutes"`
		} `json:"rooms"`
		Logs []struct {
			RoomName string `json:"room_name"`
			Desc     string `json:"action_desc"`
		} `json:"logs"`
	}
	rec := call(http.MethodGet, base+"/schedule/board", "")
	if rec.Code != 200 {
		t.Fatalf("board %d: %s", rec.Code, rec.Body)
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &board)
	if board.Plan["freeze"] == "" || len(board.Rooms) != 2 {
		t.Fatalf("board unexpected: %+v", board)
	}
	for _, r := range board.Rooms {
		if r.RoomID == "r2" && (!r.Paused || r.ExtraMinutes != 5) {
			t.Fatalf("r2 = %+v", r)
		}
		if r.RoomID == "r1" && (r.Paused || r.Online != 1) {
			t.Fatalf("r1 = %+v", r)
		}
	}
	descs := ""
	for _, l := range board.Logs {
		descs += l.Desc + ";"
	}
	if !strings.Contains(descs, "实训楼 303 暂停") || !strings.Contains(descs, "实训楼 303 延长 5 分钟") {
		t.Fatalf("logs: %+v", board.Logs)
	}

	// 全场暂停需要原因；暂停后恢复应回到 FROZEN，并顺延结束时间
	if rec := call(http.MethodPost, base+"/stage/pause", `{"reason":""}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("pause without reason = %d", rec.Code)
	}
	if rec := call(http.MethodPost, base+"/stage/pause", `{"reason":"评测系统故障","message":"请等待"}`); rec.Code != 200 {
		t.Fatalf("pause %d: %s", rec.Code, rec.Body)
	}
	_, _ = db.Exec(`UPDATE schedule_logs SET created_at = ? WHERE contest_id = ? AND room_id = '' AND to_stage = 'PAUSED_LOCKED'`, now.Add(-2*time.Minute).Format(time.RFC3339), cid)
	if rec := call(http.MethodPost, base+"/stage/resume", `{}`); rec.Code != 200 {
		t.Fatalf("resume %d: %s", rec.Code, rec.Body)
	}
	var stage string
	var dur int
	_ = db.QueryRow(`SELECT exam_stage, duration_sec FROM contests WHERE id = ?`, cid).Scan(&stage, &dur)
	if stage != "FROZEN" || dur < 18000+110 {
		t.Fatalf("after resume stage=%s dur=%d", stage, dur)
	}
	if rec := call(http.MethodPost, base+"/stage/resume", `{}`); rec.Code != http.StatusConflict {
		t.Fatalf("second resume = %d", rec.Code)
	}

	// 运行方式切换
	if rec := call(http.MethodPut, base+"/schedule/mode", `{"control_mode":"bogus"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad mode = %d", rec.Code)
	}
	if rec := call(http.MethodPut, base+"/schedule/mode", `{"control_mode":"FREE"}`); rec.Code != 200 {
		t.Fatalf("mode %d: %s", rec.Code, rec.Body)
	}
	var mode string
	_ = db.QueryRow(`SELECT control_mode FROM contests WHERE id = ?`, cid).Scan(&mode)
	if mode != "FREE" {
		t.Fatalf("mode = %s", mode)
	}
}
