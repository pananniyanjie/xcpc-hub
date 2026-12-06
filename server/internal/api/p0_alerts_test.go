package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// 告警研判页：列表带队名/机房名、初判后撤回、提醒选手、CSV 导出。
func TestAlertBoardUndoRemindAndExport(t *testing.T) {
	srv, mux := newTestAPIServer(t)
	db := srv.Store.DB
	cid := "c_al"
	now := time.Now().Format(time.RFC3339)
	exec := func(q string, args ...interface{}) {
		t.Helper()
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatalf("exec %q: %v", q, err)
		}
	}
	exec(`INSERT INTO contests (id, name, exam_stage, created_at) VALUES (?, 'AL Cup', 'RUNNING', ?)`, cid, now)
	exec(`INSERT INTO rooms (id, name) VALUES ('r1', '实训楼 302')`)
	exec(`INSERT INTO seats (id, room_id, seat_code) VALUES ('s1', 'r1', '302-017')`)
	exec(`INSERT INTO teams (id, contest_id, icpc_id, name, department_name) VALUES ('T1', ?, 'T1', '星辰大海', '浙江工业大学')`, cid)
	exec(`INSERT INTO devices (client_id, client_type, room_id, seat_id, contest_id, status, last_seen_at) VALUES ('d1','exam','r1','s1',?,'online',?)`, cid, now)
	exec(`INSERT INTO proctor_alerts (id, contest_id, room_id, seat_code, team_id, severity, alert_type, title, status, created_at, updated_at)
		VALUES ('a1', ?, 'r1', '302-017', 'T1', 'CRITICAL', 'NETWORK', '未授权浏览器访问', 'OPEN', ?, ?)`, cid, now, now)

	call := func(method, path, body string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+srv.Store.AdminToken())
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}
	base := "/api/v1/contests/" + cid + "/proctor/alerts"

	// 列表
	rec := call(http.MethodGet, base+"/board", "")
	if rec.Code != 200 {
		t.Fatalf("board status %d: %s", rec.Code, rec.Body)
	}
	var board struct {
		Alerts []alertRow `json:"alerts"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &board)
	if len(board.Alerts) != 1 || board.Alerts[0].TeamName != "星辰大海" || board.Alerts[0].RoomName != "实训楼 302" || board.Alerts[0].OrgName != "浙江工业大学" {
		t.Fatalf("unexpected board: %+v", board.Alerts)
	}

	// 初判忽略后撤回 → 回到待研判
	if rec := call(http.MethodPost, base+"/a1/triage", `{"action":"dismiss","ignore_reason":"误报"}`); rec.Code != 200 {
		t.Fatalf("triage status %d: %s", rec.Code, rec.Body)
	}
	if rec := call(http.MethodPost, base+"/a1/undo", ""); rec.Code != 200 {
		t.Fatalf("undo status %d: %s", rec.Code, rec.Body)
	}
	var st string
	_ = db.QueryRow(`SELECT status FROM proctor_alerts WHERE id='a1'`).Scan(&st)
	if st != "OPEN" {
		t.Fatalf("status after undo = %s, want OPEN", st)
	}
	// 待研判状态不能再撤回
	if rec := call(http.MethodPost, base+"/a1/undo", ""); rec.Code != http.StatusConflict {
		t.Fatalf("second undo status %d, want 409", rec.Code)
	}

	// 提醒选手：按机位找到考试机
	rec = call(http.MethodPost, base+"/a1/remind", `{}`)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "d1") {
		t.Fatalf("remind status %d: %s", rec.Code, rec.Body)
	}

	// 导出
	rec = call(http.MethodGet, base+".csv", "")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "未授权浏览器访问") || !strings.Contains(rec.Body.String(), "待研判") {
		t.Fatalf("csv status %d: %s", rec.Code, rec.Body)
	}
}
