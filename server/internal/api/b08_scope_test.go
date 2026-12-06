package api

import (
	"net/http"
	"testing"
	"time"
)

// B-08：多角色账号的范围按“权限 × 绑定”判定，不合并。
func TestScopePerBindingB08(t *testing.T) {
	srv, mux := newTestAPIServer(t)
	now := time.Now().Format(time.RFC3339)
	// 监考员（302）+ 摄影师（不限机房）
	seedStaffAccount(t, srv.Store, "mix", "mix", "mix-token", "role_proctor", "c1", []string{"R302"})
	for _, q := range []string{
		`INSERT INTO user_role_bindings(id,user_id,role_id,contest_id,room_ids,org_ids,team_ids,created_by,created_at) VALUES ('mixPhoto','mix','role_photographer','c1','[]','[]','[]','test','` + now + `')`,
		`INSERT INTO contests (id, name, created_at) VALUES ('c1', '范围杯', '` + now + `')`,
		`INSERT INTO floor_tickets (id, contest_id, room_id, seat_code, team_id, device_id, category, message, status, assignee, created_at) VALUES
			('k1','c1','R302','A1','','','help','302 求助','OPEN','','` + now + `'), ('k2','c1','R303','B1','','','help','303 求助','OPEN','','` + now + `')`,
	} {
		if _, err := srv.Store.DB.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	rec, _ := doReqJSON(t, mux, http.MethodGet, "/api/v1/contests/c1/helpdesk", "mix-token", nil)
	if rec.Code != 200 {
		t.Fatalf("helpdesk = %d %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	if !contains(body, "302 求助") || contains(body, "303 求助") {
		t.Fatalf("工单范围应只含 302：%s", body)
	}
	// 另一场赛事的绑定不参与判断
	if _, err := srv.Store.DB.Exec(`INSERT INTO user_role_bindings(id,user_id,role_id,contest_id,room_ids,org_ids,team_ids,created_by,created_at) VALUES ('mixOther','mix','role_proctor','c2','[]','[]','[]','test','` + now + `')`); err != nil {
		t.Fatal(err)
	}
	rec, _ = doReqJSON(t, mux, http.MethodGet, "/api/v1/contests/c1/helpdesk", "mix-token", nil)
	if contains(rec.Body.String(), "303 求助") {
		t.Fatalf("其他赛事的不限范围绑定扩大了 c1 的范围")
	}
}
