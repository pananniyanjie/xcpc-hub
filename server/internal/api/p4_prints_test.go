package api

import (
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestCodePrintP4(t *testing.T) {
	srv, mux := newTestAPIServer(t)
	db := srv.Store.DB
	admin := srv.Store.AdminToken()
	cid := "c_pr"
	now := time.Now().Format(time.RFC3339)
	for _, q := range []string{
		`INSERT INTO contests (id, name, created_at) VALUES ('c_pr', '打印杯', '` + now + `')`,
		`INSERT INTO teams (id, contest_id, icpc_id, name) VALUES ('T1', 'c_pr', 'T1', '一队')`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	// 规则：单次不超过 2 页，不打印封面
	rec, _ := doReqJSON(t, mux, http.MethodPut, "/api/v1/contests/"+cid+"/print-config", admin, map[string]any{"max_team_pages": 5, "max_single_pages": 2, "cover_page": false})
	if rec.Code != 200 {
		t.Fatalf("config = %d %s", rec.Code, rec.Body.String())
	}
	long := strings.Repeat("int x;\n", 160) // 约 4 页
	rec, _ = doReqJSON(t, mux, http.MethodPost, "/api/v1/contests/"+cid+"/prints", admin, map[string]any{"team_id": "T1", "filename": "a.cpp", "source_code": long})
	if rec.Code != 400 {
		t.Fatalf("over single limit accepted: %d", rec.Code)
	}
	rec, b := doReqJSON(t, mux, http.MethodPost, "/api/v1/contests/"+cid+"/prints", admin, map[string]any{"team_id": "T1", "filename": "a.cpp", "source_code": "int main(){}\n"})
	if rec.Code != 200 {
		t.Fatalf("submit = %d %s", rec.Code, rec.Body.String())
	}
	id := b["id"].(string)
	_, b = doReqJSON(t, mux, http.MethodGet, "/api/v1/contests/"+cid+"/prints/board", admin, nil)
	jobs := b["jobs"].([]any)
	if len(jobs) != 1 || jobs[0].(map[string]any)["team_name"] != "一队" || b["config"].(map[string]any)["cover_page"] != false {
		t.Fatalf("board = %v", b)
	}
	rec, _ = doReqJSON(t, mux, http.MethodPost, "/api/v1/contests/"+cid+"/prints/"+id+"/cancel", admin, map[string]any{"reason": "选手撤回"})
	if rec.Code != 200 {
		t.Fatalf("cancel = %d", rec.Code)
	}
	rec, _ = doReqJSON(t, mux, http.MethodPost, "/api/v1/contests/"+cid+"/prints/"+id+"/reprint", admin, nil)
	if rec.Code != 409 {
		t.Fatalf("reprint cancelled = %d", rec.Code)
	}
}
