package api

import (
	"fmt"
	"net/http"
	"testing"
	"time"
)

// 回归：排座后服务整体无响应。原因是不少接口在遍历结果集的同时再查库（同时占用两个连接），
// 并发轮询一多，SQLite 的 4 个连接全被“占一个、等一个”的请求卡住，之后所有请求（包括登录）都无法完成。
// 这里把连接池限制为 1：任何仍然嵌套查询的接口都会立刻卡死，被超时判定失败。
func TestHotEndpointsWorkWithSingleDBConnection(t *testing.T) {
	srv, mux := newTestAPIServer(t)
	db := srv.Store.DB
	cid := "c_pool"
	now := time.Now()
	exec := func(q string, args ...interface{}) {
		t.Helper()
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatalf("exec %q: %v", q, err)
		}
	}
	exec(`INSERT INTO contests (id, name, exam_stage, start_time, created_at) VALUES (?, '连接池杯', 'RUNNING', ?, ?)`, cid, now.Format(time.RFC3339), now.Format(time.RFC3339))
	exec(`INSERT INTO organizations (id, contest_id, name) VALUES ('o1', ?, '一中'), ('o2', ?, '二中')`, cid, cid)
	exec(`INSERT INTO rooms (id, name) VALUES ('rp1', '机房一'), ('rp2', '机房二')`)
	for i := 0; i < 6; i++ {
		room := []string{"rp1", "rp2"}[i%2]
		exec(`INSERT INTO teams (id, contest_id, icpc_id, name, org_id) VALUES (?, ?, ?, ?, ?)`, fmt.Sprintf("tp%d", i), cid, fmt.Sprintf("tp%d", i), fmt.Sprintf("队伍%d", i), []string{"o1", "o2"}[i%2])
		exec(`INSERT INTO persons (id, contest_id, team_id, name, role) VALUES (?, ?, ?, ?, 'contestant')`, fmt.Sprintf("pp%d", i), cid, fmt.Sprintf("tp%d", i), fmt.Sprintf("选手%d", i))
		exec(`INSERT INTO seats (id, room_id, seat_code, row_idx, col_idx, pos_x, pos_y, status) VALUES (?, ?, ?, 0, ?, ?, 0, 'normal')`, fmt.Sprintf("sp%d", i), room, fmt.Sprintf("S%d", i), i, float64(i*40))
	}
	exec(`INSERT INTO floor_tickets (id, contest_id, room_id, seat_code, team_id, category, message, status, assignee, created_at) VALUES ('tk1', ?, 'rp1', 'S0', 'tp0', 'other', 'x', 'OPEN', '', ?)`, cid, now.Format(time.RFC3339))
	srv.ensureBuiltinDimensionsAndScopes(cid)
	tok := loginTestUser(t, mux, "admin", "admin123")

	// 先在正常连接池下生成并应用一次排座方案，再把连接池收紧到 1
	_, plan := doReqJSON(t, mux, http.MethodPost, "/api/v1/contests/"+cid+"/seats/plan", tok, map[string]interface{}{"strategy": "disperse_school"})
	pid, _ := plan["plan_id"].(string)
	if pid == "" {
		t.Fatalf("排座预览失败：%v", plan)
	}
	db.SetMaxOpenConns(1)
	defer db.SetMaxOpenConns(4)

	paths := []struct{ method, path string }{
		{http.MethodPost, "/api/v1/contests/" + cid + "/seats/plan/" + pid + "/apply"},
		{http.MethodGet, "/api/v1/contests/" + cid + "/seats"},
		{http.MethodGet, "/api/v1/contests/" + cid + "/seats/undo"},
		{http.MethodGet, "/api/v1/contests/" + cid + "/overview"},
		{http.MethodGet, "/api/v1/contests"},
		{http.MethodGet, "/api/contests"},
		{http.MethodGet, "/api/contests/" + cid + "/teams"},
		{http.MethodGet, "/api/v1/contests/" + cid + "/teams"},
		{http.MethodGet, "/api/v1/rooms?contest_id=" + cid},
		{http.MethodGet, "/api/v1/contests/" + cid + "/registration/seats"},
		{http.MethodGet, "/api/v1/contests/" + cid + "/balloons"},
		{http.MethodGet, "/api/v1/contests/" + cid + "/helpdesk"},
		{http.MethodGet, "/api/v1/contests/" + cid + "/prints"},
		{http.MethodGet, "/api/v1/devices/commands?contest_id=" + cid},
		{http.MethodGet, "/api/v1/institutions"},
		{http.MethodGet, "/api/v1/contests/" + cid + "/orgs"},
		{http.MethodGet, "/api/v1/roles"},
		{http.MethodGet, "/api/v1/accounts"},
		{http.MethodGet, "/api/v1/contests/" + cid + "/group-dimensions"},
		{http.MethodGet, "/api/v1/contests/" + cid + "/team-scopes"},
		{http.MethodGet, "/api/v1/contests/" + cid + "/media/albums"},
		{http.MethodGet, "/api/v1/contests/" + cid + "/screen/sources"},
		{http.MethodGet, "/api/v1/contests/" + cid + "/screen/venue"},
		{http.MethodPost, "/api/v1/contests/" + cid + "/seats/plan"},
		{http.MethodPost, "/api/v1/auth/login"},
	}
	for _, p := range paths {
		done := make(chan int, 1)
		go func(method, path string) {
			var body interface{}
			if method == http.MethodPost {
				body = map[string]string{"username": "admin", "password": "admin123", "strategy": "disperse_school"}
			}
			rec, _ := doReqJSON(t, mux, method, path, tok, body)
			done <- rec.Code
		}(p.method, p.path)
		select {
		case code := <-done:
			t.Logf("%d %s %s", code, p.method, p.path)
			if code >= 500 || code == http.StatusUnauthorized || code == http.StatusForbidden {
				t.Errorf("%s %s = %d", p.method, p.path, code)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("%s %s 在只有 1 个数据库连接时卡死（存在嵌套查询 / 连接未释放）", p.method, p.path)
		}
	}
	if st := db.Stats(); st.InUse != 0 {
		t.Fatalf("请求结束后仍有 %d 个连接未归还", st.InUse)
	}
}
