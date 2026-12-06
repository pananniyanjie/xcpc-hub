package api

import "testing"

func TestImportMergesSchools(t *testing.T) {
	srv, mux := newTestAPIServer(t)
	db := srv.Store.DB
	for _, q := range []string{
		`INSERT INTO contests (id, name, created_at) VALUES ('ci', '导入杯', '')`,
		`INSERT INTO organizations (id, contest_id, icpc_id, name, formal_name, short_name, aliases) VALUES ('o1', 'ci', 'o1', '浙江大学', '浙江大学', '浙大', '["ZJU"]')`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(q, err)
		}
	}
	rows := []map[string]any{
		{"name": "甲", "school": "浙江大学", "members": []string{"a", "b", "c"}},
		{"name": "乙", "school": "浙 大", "members": []string{"a", "b", "c"}},
		{"name": "丙", "school": "zju", "members": []string{"a", "b", "c"}},
		{"name": "丁", "school": "浙江大学（紫金港校区）", "members": []string{"a", "b", "c"}},
		{"name": "戊", "school": "杭州电子科技大学", "members": []string{"a", "b", "c"}},
		{"name": "己", "school": "杭州电子科技大学 ", "members": []string{"a", "b", "c"}},
	}
	admin := srv.Store.AdminToken()
	rec, body := doReqJSON(t, mux, "POST", "/api/v1/contests/ci/teams/import/preview", admin, map[string]any{"rows": rows})
	if rec.Code != 200 {
		t.Fatalf("preview %d %s", rec.Code, rec.Body.String())
	}
	acts := []string{}
	for _, r := range body["rows"].([]any) {
		acts = append(acts, r.(map[string]any)["org_action"].(string))
	}
	want := []string{"已有学校", "合并到“浙江大学”", "合并到“浙江大学”", "合并到“浙江大学”", "新建学校", "已有学校"}
	for i := range want {
		if acts[i] != want[i] {
			t.Fatalf("row %d action=%q want %q (all=%v)", i, acts[i], want[i], acts)
		}
	}
	rec, body = doReqJSON(t, mux, "POST", "/api/v1/contests/ci/teams/import/commit", admin, map[string]any{"rows": rows})
	if rec.Code != 200 || body["created_orgs"].(float64) != 1 {
		t.Fatalf("commit %d %v", rec.Code, body)
	}
	var orgs, inZJU int
	_ = db.QueryRow(`SELECT COUNT(*) FROM organizations WHERE contest_id='ci'`).Scan(&orgs)
	_ = db.QueryRow(`SELECT COUNT(*) FROM teams WHERE contest_id='ci' AND org_id='o1'`).Scan(&inZJU)
	if orgs != 2 || inZJU != 4 {
		t.Fatalf("orgs=%d zju teams=%d", orgs, inZJU)
	}
}
