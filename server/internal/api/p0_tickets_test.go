package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// 求助工单页：看板列表 + 统计、转派候选人、带结果完成、撤销接单。
func TestTicketBoardAssigneesComplete(t *testing.T) {
	srv, mux := newTestAPIServer(t)
	db := srv.Store.DB
	cid := "c_tk"
	now := time.Now()
	created := now.Add(-2 * time.Minute).Format(time.RFC3339)
	exec := func(q string, args ...interface{}) {
		t.Helper()
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatalf("exec %q: %v", q, err)
		}
	}
	exec(`INSERT INTO contests (id, name, exam_stage, created_at) VALUES (?, 'TK Cup', 'RUNNING', ?)`, cid, created)
	exec(`INSERT INTO rooms (id, name) VALUES ('r1', '实训楼 303')`)
	exec(`INSERT INTO teams (id, contest_id, icpc_id, name) VALUES ('T1', ?, 'T1', '二分查找人生')`, cid)
	exec(`INSERT INTO floor_tickets (id, contest_id, room_id, seat_code, team_id, category, message, status, created_at)
		VALUES ('k1', ?, 'r1', '303-004', 'T1', 'HARDWARE_FAULT', '键盘失灵', 'OPEN', ?)`, cid, created)

	call := func(method, path, body string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+srv.Store.AdminToken())
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}
	base := "/api/v1/contests/" + cid + "/helpdesk"

	// 接单 → 撤销 → 再接单，统计平均响应
	if rec := call(http.MethodPost, base+"/k1/accept", `{}`); rec.Code != 200 {
		t.Fatalf("accept %d: %s", rec.Code, rec.Body)
	}
	if rec := call(http.MethodPost, base+"/k1/release", `{}`); rec.Code != 200 {
		t.Fatalf("release %d: %s", rec.Code, rec.Body)
	}
	if rec := call(http.MethodPost, base+"/k1/accept", `{}`); rec.Code != 200 {
		t.Fatalf("re-accept %d: %s", rec.Code, rec.Body)
	}

	rec := call(http.MethodGet, base+"/board", "")
	if rec.Code != 200 {
		t.Fatalf("board %d: %s", rec.Code, rec.Body)
	}
	var board struct {
		Tickets        []ticketRow `json:"tickets"`
		TodayCount     int         `json:"today_count"`
		AvgResponseSec int         `json:"avg_response_sec"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &board)
	if len(board.Tickets) != 1 || board.Tickets[0].Status != "CLAIMED" || board.Tickets[0].TeamName != "二分查找人生" || board.Tickets[0].RoomName != "实训楼 303" {
		t.Fatalf("unexpected board: %+v", board.Tickets)
	}
	if board.TodayCount != 1 || board.AvgResponseSec < 100 {
		t.Fatalf("stats today=%d avg=%d", board.TodayCount, board.AvgResponseSec)
	}

	// 转派候选人：admin 拥有全部权限，应出现在列表中
	rec = call(http.MethodGet, base+"/k1/assignees", "")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"username":"admin"`) {
		t.Fatalf("assignees %d: %s", rec.Code, rec.Body)
	}

	// 完成：必须选择结果
	if rec := call(http.MethodPost, base+"/k1/complete", `{"outcome":""}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("complete without outcome = %d", rec.Code)
	}
	rec = call(http.MethodPost, base+"/k1/complete", `{"outcome":"replaced","note":"已更换键盘","compensation_minutes":3}`)
	if rec.Code != 200 {
		t.Fatalf("complete %d: %s", rec.Code, rec.Body)
	}
	var st, res string
	_ = db.QueryRow(`SELECT status, resolution FROM floor_tickets WHERE id='k1'`).Scan(&st, &res)
	if st != "RESOLVED" || !strings.Contains(res, "已更换设备") || !strings.Contains(res, "3 分钟") {
		t.Fatalf("after complete status=%s resolution=%s", st, res)
	}
	if rec := call(http.MethodPost, base+"/k1/complete", `{"outcome":"fixed"}`); rec.Code != http.StatusConflict {
		t.Fatalf("second complete = %d, want 409", rec.Code)
	}
}
