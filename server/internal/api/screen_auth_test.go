package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func screenGet(t *testing.T, mux http.Handler, path, tok string) map[string]interface{} {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	req.Header.Set("X-Screen-Token", tok)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET %s = %d %s", path, rec.Code, rec.Body.String())
	}
	var out map[string]interface{}
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return out
}

// 指挥大屏凭大屏凭据读取本赛事的指挥数据（18 L-03），不能读其他赛事，场馆大屏凭据也不行。
func TestPairedCommandScreenCredential(t *testing.T) {
	srv, mux := newTestAPIServer(t)
	db := srv.Store.DB
	now := time.Now().Format(time.RFC3339)
	for _, q := range []string{
		`INSERT INTO contests (id, name, exam_stage, created_at) VALUES ('c1', '甲', 'RUNNING', '` + now + `'), ('c2', '乙', 'RUNNING', '` + now + `')`,
		`INSERT INTO paired_screens (id, pair_code, screen_type, name, contest_id, paired_at, last_seen_at, token_hash) VALUES
			('cmd1', '111111', 'command', '指挥屏', 'c1', '` + now + `', '` + now + `', '` + hashScreenToken("tok-cmd") + `'),
			('ven1', '222222', 'venue', '场馆屏', 'c1', '` + now + `', '` + now + `', '` + hashScreenToken("tok-ven") + `')`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(q, err)
		}
	}
	call := func(path, tok string) int {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		if tok != "" {
			req.Header.Set("X-Screen-Token", tok)
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec.Code
	}
	if c := call("/api/v1/contests/c1/screen/command", "tok-cmd"); c != 200 {
		t.Fatalf("paired command screen = %d", c)
	}
	if c := call("/api/v1/contests/c2/screen/command", "tok-cmd"); c != 401 {
		t.Fatalf("command screen on other contest = %d", c)
	}
	if c := call("/api/v1/contests/c1/screen/command", "tok-ven"); c != 401 {
		t.Fatalf("venue screen token on command data = %d", c)
	}
	if c := call("/api/v1/contests/c1/screen/command", ""); c != 401 {
		t.Fatalf("anonymous command data = %d", c)
	}
	// 旧版本没有凭据的大屏：恢复时补发一次
	if _, err := db.Exec(`INSERT INTO paired_screens (id, pair_code, screen_type, name, contest_id, last_seen_at) VALUES ('old1', '333333', 'venue', '', '', '` + now + `')`); err != nil {
		t.Fatal(err)
	}
	_, out := doReqJSON(t, mux, http.MethodPost, "/api/v1/screens/register", "", map[string]string{"id": "old1"})
	if out["id"] != "old1" || out["screen_token"] == nil || out["screen_token"] == "" {
		t.Fatalf("legacy screen not migrated: %v", out)
	}
}

// 可见级别与防误推（16 §5）
func TestScreenVisibilityGuards(t *testing.T) {
	srv, mux := newTestAPIServer(t)
	db := srv.Store.DB
	admin := srv.Store.AdminToken()
	now := time.Now().Format(time.RFC3339)
	for _, q := range []string{
		`INSERT INTO contests (id, name, exam_stage, created_at) VALUES ('cv', '甲', 'RUNNING', '` + now + `')`,
		`INSERT INTO screen_groups (id, contest_id, name, visibility, mode, rundown_json, events_json, rot_epoch, sort_order, created_at) VALUES
			('gp', 'cv', '主屏', 'public', 'auto', '{}', '{}', 0, 0, '` + now + `'), ('gi', 'cv', '指挥中心', 'internal', 'auto', '{}', '{}', 0, 1, '` + now + `')`,
		`INSERT INTO paired_screens (id, pair_code, screen_type, name, contest_id, paired_at, last_seen_at, token_hash, group_id) VALUES
			('ven', '100001', 'venue', '场馆', 'cv', '` + now + `', '` + now + `', '', 'gp'),
			('cmd', '100002', 'command', '指挥', 'cv', '` + now + `', '` + now + `', '` + hashScreenToken("tok-c") + `', '')`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(q, err)
		}
	}
	// 奖项发布前，公开屏不能进入滚榜
	if rec, _ := doReqJSON(t, mux, http.MethodPut, "/api/v1/screens/ven/scene", admin, map[string]string{"contest_id": "cv", "scene": "resolver"}); rec.Code != http.StatusConflict {
		t.Fatalf("resolver on public screen before publish = %d", rec.Code)
	}
	if rec, _ := doReqJSON(t, mux, http.MethodPost, "/api/v1/contests/cv/screen-groups/action", admin, map[string]interface{}{"group_ids": []string{"gp"}, "action": "take", "scene": "ceremony"}); rec.Code != http.StatusConflict {
		t.Fatalf("ceremony take on public group before publish = %d", rec.Code)
	}
	if rec, _ := doReqJSON(t, mux, http.MethodPost, "/api/v1/contests/cv/screen-groups/action", admin, map[string]interface{}{"group_ids": []string{"gi"}, "action": "take", "scene": "ceremony"}); rec.Code != http.StatusOK {
		t.Fatalf("ceremony take on internal group = %d", rec.Code)
	}
	// 场馆大屏不能显示指挥场景
	if rec, _ := doReqJSON(t, mux, http.MethodPut, "/api/v1/screens/ven/scene", admin, map[string]string{"contest_id": "cv", "scene": "command"}); rec.Code != http.StatusConflict {
		t.Fatalf("command scene on venue screen = %d", rec.Code)
	}
	// 指挥大屏不能加入公开屏组；加入内部屏组后凭据仍有效
	if rec, _ := doReqJSON(t, mux, http.MethodPut, "/api/v1/contests/cv/screens/cmd", admin, map[string]string{"group_id": "gp"}); rec.Code != http.StatusConflict {
		t.Fatalf("command screen into public group = %d", rec.Code)
	}
	if rec, _ := doReqJSON(t, mux, http.MethodPut, "/api/v1/contests/cv/screens/cmd", admin, map[string]string{"group_id": "gi"}); rec.Code != http.StatusOK {
		t.Fatalf("command screen into internal group = %d", rec.Code)
	}
	screenGet(t, mux, "/api/v1/contests/cv/screen/command", "tok-c")
	// 屏组改为公开后，指挥数据不再下发
	_, _ = db.Exec(`UPDATE screen_groups SET visibility = 'public' WHERE id = 'gi'`)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/contests/cv/screen/command", nil)
	req.Header.Set("X-Screen-Token", "tok-c")
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("command data to public group = %d", rec.Code)
	}
}
