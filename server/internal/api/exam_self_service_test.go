package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// 考试端打印配额 / 已用页数 / 求助状态以服务器为准；取消求助只能由提交它的考试机或工作人员执行。
func TestExamDeviceStatusAndCancelTicketAuth(t *testing.T) {
	srv, mux := newTestAPIServer(t)
	db := srv.Store.DB
	now := time.Now().Format(time.RFC3339)
	for _, q := range []string{
		`INSERT INTO contests (id, name, created_at, print_config) VALUES ('ca', 'A', '', '{"max_team_pages":12}')`,
		`INSERT INTO teams (id, contest_id, icpc_id, name) VALUES ('t1', 'ca', 't1', 'T1')`,
		`INSERT INTO seats (id, room_id, seat_code) VALUES ('s1', 'R1', 'R1-01')`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	_, _ = db.Exec(`INSERT INTO seat_assignments (contest_id, seat_id, team_id, device_id, assigned_at) VALUES ('ca', 's1', 't1', 'pc1', ?)`, now)
	_, _ = db.Exec(`INSERT INTO devices (client_id, client_type, room_id, seat_id, contest_id, last_seen_at) VALUES ('pc1', 'exam', 'R1', 's1', 'ca', ?), ('pc2', 'exam', 'R1', '', 'ca', ?)`, now, now)
	_, _ = db.Exec(`INSERT INTO print_jobs (id, contest_id, team_id, source_code, page_count, status, created_at) VALUES ('pj1', 'ca', 't1', 'x', 3, 'PRINTED', ?), ('pj0', 'ca', 't1', 'x', 9, 'REJECTED', '2026-01-01T00:00:00Z')`, now)
	_, _ = db.Exec(`INSERT INTO floor_tickets (id, contest_id, room_id, device_id, category, status, created_at) VALUES ('tk1', 'ca', 'R1', 'pc1', 'HARDWARE_FAULT', 'OPEN', ?)`, now)
	tok1 := srv.issueDeviceToken("pc1", "ca")
	tok2 := srv.issueDeviceToken("pc2", "ca")

	do := func(method, path, devTok string) (int, map[string]interface{}) {
		req := httptest.NewRequest(method, path, strings.NewReader("{}"))
		if devTok != "" {
			req.Header.Set("X-Device-Token", devTok)
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		var out map[string]interface{}
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return rec.Code, out
	}

	if c, _ := do(http.MethodGet, "/api/v1/contests/ca/device-status?client_id=pc1", ""); c != http.StatusUnauthorized {
		t.Fatalf("无凭据读取设备状态 = %d", c)
	}
	c, st := do(http.MethodGet, "/api/v1/contests/ca/device-status?client_id=pc1", tok1)
	if c != http.StatusOK {
		t.Fatalf("设备状态 = %d", c)
	}
	p := st["print"].(map[string]interface{})
	if p["max_team_pages"].(float64) != 12 || p["used_pages"].(float64) != 3 {
		t.Fatalf("配额 / 已用页数不对：%v", p)
	}
	if tk, _ := st["active_ticket"].(map[string]interface{}); tk == nil || tk["id"] != "tk1" {
		t.Fatalf("未返回本机未结束的求助：%v", st["active_ticket"])
	}

	// 取消求助：匿名、其他考试机都不行；本机可以
	if c, _ := do(http.MethodPost, "/api/v1/contests/ca/helpdesk/tk1/cancel", ""); c != http.StatusForbidden {
		t.Fatalf("匿名取消求助 = %d，应为 403", c)
	}
	if c, _ := do(http.MethodPost, "/api/v1/contests/ca/helpdesk/tk1/cancel?client_id=pc2", tok2); c != http.StatusForbidden {
		t.Fatalf("其他考试机取消求助 = %d，应为 403", c)
	}
	if c, _ := do(http.MethodPost, "/api/v1/contests/ca/helpdesk/tk1/cancel?client_id=pc1", tok1); c != http.StatusOK {
		t.Fatalf("本机取消求助 = %d", c)
	}
	var status string
	_ = db.QueryRow(`SELECT status FROM floor_tickets WHERE id = 'tk1'`).Scan(&status)
	if status != "RESOLVED" {
		t.Fatalf("取消后状态 = %s", status)
	}
}
