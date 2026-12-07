package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestUpstreamP4(t *testing.T) {
	srv, mux := newTestAPIServer(t)
	db := srv.Store.DB
	admin := srv.Store.AdminToken()
	cid := "c_up"
	now := time.Now().Format(time.RFC3339)
	for _, q := range []string{
		`INSERT INTO contests (id, name, created_at) VALUES ('c_up', '对接杯', '` + now + `')`,
		`INSERT INTO teams (id, contest_id, icpc_id, name, oj_username) VALUES ('L1', 'c_up', 'L1', '本地一队', 'team001'), ('L2', 'c_up', 'L2', '本地二队', 'team002')`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if u, p, _ := r.BasicAuth(); u != "reader" || p != "secret" {
			w.WriteHeader(401)
			return
		}
		switch r.URL.Path {
		case "/api/contests/x1":
			_ = json.NewEncoder(w).Encode(map[string]string{"id": "x1", "name": "上游赛"})
		case "/api/contests/x1/teams":
			_ = json.NewEncoder(w).Encode([]map[string]string{{"id": "u7", "name": "team001"}, {"id": "u8", "name": "某队"}})
		default:
			w.WriteHeader(404)
		}
	}))
	defer up.Close()

	pw := "secret"
	rec, _ := doReqJSON(t, mux, http.MethodPut, "/api/v1/contests/"+cid+"/upstream", admin, map[string]any{"type": "domjudge", "base_url": up.URL + "/api", "ext_contest_id": "x1", "username": "reader", "password": pw, "interval_ms": 5000, "enabled": false})
	if rec.Code != 200 {
		t.Fatalf("save = %d %s", rec.Code, rec.Body.String())
	}
	_, b := doReqJSON(t, mux, http.MethodGet, "/api/v1/contests/"+cid+"/upstream", admin, nil)
	if c := b["config"].(map[string]any); c["has_password"] != true || c["password"] != nil {
		t.Fatalf("password leaked or missing: %v", c)
	}
	_, b = doReqJSON(t, mux, http.MethodPost, "/api/v1/contests/"+cid+"/upstream/test", admin, map[string]any{})
	if b["ok"] != true || b["contest_name"] != "上游赛" {
		t.Fatalf("test = %v", b)
	}
	// 自动匹配：u7 的名称等于 L1 的评测账号
	_, b = doReqJSON(t, mux, http.MethodPost, "/api/v1/contests/"+cid+"/upstream/teams/auto-match", admin, nil)
	if b["matched"].(float64) != 1 {
		t.Fatalf("auto-match = %v", b)
	}
	// 手动指定 u8 → L2
	doReqJSON(t, mux, http.MethodPut, "/api/v1/contests/"+cid+"/upstream/teams/L2", admin, map[string]string{"upstream_id": "u8"})

	// 回放：上游 u7 的提交应记到本地 L1，u7 的队伍资料不覆盖本地
	dir := t.TempDir()
	feed := filepath.Join(dir, "f.ndjson")
	_ = os.WriteFile(feed, []byte(`{"type":"teams","id":"u7","data":{"id":"u7","name":"上游名"}}
{"type":"submissions","id":"s1","data":{"id":"s1","team_id":"u7","problem_id":"A","language_id":"cpp","time":"`+now+`","contest_time":"0:10:00.000"}}
`), 0644)
	if _, err := srv.Adapter.ReplayNDJSONFile(cid, feed, 0); err != nil {
		t.Fatal(err)
	}
	var team string
	_ = db.QueryRow(`SELECT team_id FROM submissions WHERE id = 's1'`).Scan(&team)
	var name string
	_ = db.QueryRow(`SELECT name FROM teams WHERE contest_id = ? AND id = 'L1'`, cid).Scan(&name)
	var ghost int
	_ = db.QueryRow(`SELECT COUNT(*) FROM teams WHERE contest_id = ? AND id = 'u7'`, cid).Scan(&ghost)
	if team != "L1" || name != "本地一队" || ghost != 0 {
		t.Fatalf("mapping not applied: team=%s name=%s ghost=%d", team, name, ghost)
	}
	_, b = doReqJSON(t, mux, http.MethodGet, "/api/v1/contests/"+cid+"/upstream", admin, nil)
	for _, x := range b["teams"].([]any) {
		m := x.(map[string]any)
		if m["matched"] != true {
			t.Fatalf("team not matched: %v", m)
		}
	}
}
