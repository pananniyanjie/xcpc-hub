package api

import (
	"bytes"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// 赛事设置：素材上传后可通过 /assets 访问；新建赛事可复制配置；报名设置控制公开报名与审核。
func TestContestSetupP2(t *testing.T) {
	srv, mux := newTestAPIServer(t)
	db := srv.Store.DB
	admin := srv.Store.AdminToken()
	now := time.Now().Format(time.RFC3339)
	if _, err := db.Exec(`INSERT INTO contests (id, name, exam_stage, notice_markdown, created_at) VALUES ('c_src', '源赛事', 'PREP', '源须知', ?)`, now); err != nil {
		t.Fatal(err)
	}
	_, _ = db.Exec(`INSERT INTO problems (id, contest_id, label, name, ordinal, rgb, color_name) VALUES ('pA', 'c_src', 'A', '甲', 0, '#f04438', '红')`)

	// 上传横幅
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	_ = mw.WriteField("kind", "banner")
	fw, _ := mw.CreateFormFile("file", "b.png")
	_, _ = fw.Write([]byte("\x89PNG fake"))
	_ = mw.Close()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/contests/c_src/assets", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+admin)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "/assets/contest/c_src/banner_") {
		t.Fatalf("upload = %d %s", rec.Code, rec.Body)
	}
	url := rec.Body.String()
	url = url[strings.Index(url, "/assets/"):]
	url = url[:strings.Index(url, `"`)]
	get := httptest.NewRecorder()
	mux.ServeHTTP(get, httptest.NewRequest(http.MethodGet, url, nil))
	if get.Code != 200 || !strings.Contains(get.Body.String(), "PNG fake") {
		t.Fatalf("serve asset = %d", get.Code)
	}
	trav := httptest.NewRecorder()
	mux.ServeHTTP(trav, httptest.NewRequest(http.MethodGet, "/assets/../evil", nil))
	if trav.Code == 200 {
		t.Fatalf("path traversal served")
	}

	// 复制赛事
	if rec, _ := doReqJSON(t, mux, http.MethodPost, "/api/v1/contests", admin, map[string]interface{}{"id": "c_new", "name": "新赛事", "copy_from_contest_id": "c_src"}); rec.Code != 200 {
		t.Fatalf("create copy = %d %s", rec.Code, rec.Body)
	}
	var notice string
	var probs int
	_ = db.QueryRow(`SELECT notice_markdown FROM contests WHERE id='c_new'`).Scan(&notice)
	_ = db.QueryRow(`SELECT COUNT(*) FROM problems WHERE contest_id='c_new'`).Scan(&probs)
	if notice != "源须知" || probs != 1 {
		t.Fatalf("copy: notice=%q probs=%d", notice, probs)
	}

	// 报名设置：关闭公开报名
	if rec, _ := doReqJSON(t, mux, http.MethodPut, "/api/v1/contests/c_new", admin, map[string]interface{}{"registration_config": map[string]interface{}{"public_open": false}}); rec.Code != 200 {
		t.Fatalf("save reg = %d", rec.Code)
	}
	if rec, _ := doReqJSON(t, mux, http.MethodPost, "/api/v1/contests/c_new/register", "", map[string]interface{}{"team_name": "甲队", "members": []string{"甲"}}); rec.Code != http.StatusConflict {
		t.Fatalf("closed register = %d", rec.Code)
	}
	// 开放但需审核
	_, _ = doReqJSON(t, mux, http.MethodPut, "/api/v1/contests/c_new", admin, map[string]interface{}{"registration_config": map[string]interface{}{"public_open": true, "require_review": true}})
	rec2, body := doReqJSON(t, mux, http.MethodPost, "/api/v1/contests/c_new/register", "", map[string]interface{}{"team_name": "乙队", "members": []string{"乙"}})
	if rec2.Code != 200 || body["pending_review"] != true {
		t.Fatalf("review register = %d %v", rec2.Code, body)
	}
	var st string
	_ = db.QueryRow(`SELECT registration_status FROM teams WHERE contest_id='c_new' AND name='乙队'`).Scan(&st)
	if st != "pending" {
		t.Fatalf("status = %q", st)
	}
	if rec, b := doReqJSON(t, mux, http.MethodGet, "/api/v1/contests/c_new/setup-stats", admin, nil); rec.Code != 200 || b["team_count"].(float64) != 1 {
		t.Fatalf("stats = %d %v", rec.Code, b)
	}
}
