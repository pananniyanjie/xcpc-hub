package api

import (
	"net/http"
	"testing"
	"time"
)

func TestGroupsScopesP2(t *testing.T) {
	srv, mux := newTestAPIServer(t)
	db := srv.Store.DB
	admin := srv.Store.AdminToken()
	_, _ = db.Exec(`INSERT INTO contests (id, name, exam_stage, created_at) VALUES ('c_g', 'g', 'PREP', ?)`, time.Now().Format(time.RFC3339))
	_, _ = db.Exec(`INSERT INTO teams (id, contest_id, icpc_id, name) VALUES ('T1','c_g','T1','甲'), ('T2','c_g','T2','乙')`)

	// 新建单选维度 + 两个取值
	_, b := doReqJSON(t, mux, http.MethodPost, "/api/v1/contests/c_g/group-dimensions", admin, map[string]interface{}{"name": "组别", "kind": "single"})
	did := b["dimension_id"].(string)
	_, _ = doReqJSON(t, mux, http.MethodPost, "/api/v1/contests/c_g/group-dimensions", admin, map[string]interface{}{"dimension_id": did, "group_id": "g_ug", "group_name": "本科组"})
	_, _ = doReqJSON(t, mux, http.MethodPost, "/api/v1/contests/c_g/group-dimensions", admin, map[string]interface{}{"dimension_id": did, "group_id": "g_vc", "group_name": "高职组"})

	// 单选：设置为高职组时移除本科组
	_, _ = doReqJSON(t, mux, http.MethodPut, "/api/v1/contests/c_g/teams/batch-groups", admin, map[string]interface{}{"team_ids": []string{"T1"}, "add_group_id": "g_ug"})
	_, _ = doReqJSON(t, mux, http.MethodPut, "/api/v1/contests/c_g/teams/batch-groups", admin, map[string]interface{}{"team_ids": []string{"T1"}, "add_group_id": "g_vc"})
	var n int
	_ = db.QueryRow(`SELECT COUNT(*) FROM team_groups WHERE contest_id='c_g' AND team_id='T1'`).Scan(&n)
	if n != 1 {
		t.Fatalf("single dimension groups = %d", n)
	}

	// 范围引用取值 → 取值不能删；范围被奖项池引用 → 范围不能删
	_, sc := doReqJSON(t, mux, http.MethodPost, "/api/v1/contests/c_g/team-scopes", admin, map[string]interface{}{"name": "高职", "expr": map[string]interface{}{"logic": "AND", "conditions": []map[string]string{{"field": "group_id", "op": "eq", "value": "g_vc"}}}})
	if sc["matched_count"].(float64) != 1 {
		t.Fatalf("scope = %v", sc)
	}
	sid := sc["id"].(string)
	if rec, b := doReqJSON(t, mux, http.MethodDelete, "/api/v1/contests/c_g/group-dimensions?group_id=g_vc", admin, nil); rec.Code != http.StatusConflict || b["blocking"] == nil {
		t.Fatalf("delete used value = %d %v", rec.Code, b)
	}
	if rec, _ := doReqJSON(t, mux, http.MethodDelete, "/api/v1/contests/c_g/group-dimensions?group_id=grp_girl", admin, nil); rec.Code != http.StatusBadRequest {
		t.Fatalf("delete builtin = %d", rec.Code)
	}
	if rec, _ := doReqJSON(t, mux, http.MethodDelete, "/api/v1/contests/c_g/group-dimensions?group_id=g_ug", admin, nil); rec.Code != 200 {
		t.Fatalf("delete unused = %d", rec.Code)
	}
	_, _ = db.Exec(`INSERT INTO award_pools (id, contest_id, name, scope_id, rule_json, adjustments_json, status, sort_order) VALUES ('ap1','c_g','奖项池 1',?,'{}','[]','draft',0)`, sid)
	if rec, _ := doReqJSON(t, mux, http.MethodDelete, "/api/v1/contests/c_g/team-scopes/"+sid, admin, nil); rec.Code != http.StatusConflict {
		t.Fatalf("delete used scope = %d", rec.Code)
	}
	rec, _ := doReqJSON(t, mux, http.MethodGet, "/api/v1/contests/c_g/team-scopes", admin, nil)
	if rec.Code != 200 || !contains(rec.Body.String(), `"module":"评奖"`) {
		t.Fatalf("scopes refs = %s", rec.Body)
	}
	_, _ = db.Exec(`DELETE FROM award_pools WHERE id='ap1'`)
	if rec, _ := doReqJSON(t, mux, http.MethodDelete, "/api/v1/contests/c_g/team-scopes/"+sid, admin, nil); rec.Code != 200 {
		t.Fatalf("delete scope = %d", rec.Code)
	}
	if rec, _ := doReqJSON(t, mux, http.MethodDelete, "/api/v1/contests/c_g/group-dimensions?dimension_id="+did, admin, nil); rec.Code != 200 {
		t.Fatalf("delete dimension = %d", rec.Code)
	}
}

func contains(s, sub string) bool {
	return len(sub) == 0 || (len(s) >= len(sub) && indexOf(s, sub) >= 0)
}

func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}
