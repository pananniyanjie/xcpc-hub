package api

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/xuri/excelize/v2"
)

func TestTeamsImportP2(t *testing.T) {
	srv, mux := newTestAPIServer(t)
	db := srv.Store.DB
	admin := srv.Store.AdminToken()
	now := time.Now().Format(time.RFC3339)
	for _, id := range []string{"c_t", "c_old"} {
		if _, err := db.Exec(`INSERT INTO contests (id, name, exam_stage, created_at) VALUES (?, ?, 'PREP', ?)`, id, id, now); err != nil {
			t.Fatal(err)
		}
	}

	// xlsx：表头别名自动识别
	f := excelize.NewFile()
	rows := [][]interface{}{
		{"队伍名称", "所属院校", "指导老师", "队员1姓名", "队员1学号", "队员2姓名", "队员2学号", "是否女队", "备注"},
		{"甲队", "宁波大学", "周老师", "张三", "2024001", "李四", "2024002", "是", ""},
		{"乙队", "", "钱老师", "王五", "2024001", "", "", "", ""},
	}
	for i, r := range rows {
		cell, _ := excelize.CoordinatesToCellName(1, i+1)
		_ = f.SetSheetRow("Sheet1", cell, &r)
	}
	xbuf, _ := f.WriteToBuffer()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, _ := mw.CreateFormFile("file", "名单.xlsx")
	_, _ = fw.Write(xbuf.Bytes())
	_ = mw.Close()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/contests/c_t/teams/import/parse", &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+admin)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("parse = %d %s", rec.Code, rec.Body)
	}
	var parsed struct {
		Recognized int             `json:"recognized"`
		Rows       []ImportTeamRow `json:"rows"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &parsed)
	if parsed.Recognized != 8 || len(parsed.Rows) != 2 || parsed.Rows[0].School != "宁波大学" || !parsed.Rows[0].IsGirl || parsed.Rows[0].Members[1] != "李四:2024002" {
		t.Fatalf("parsed = %+v", parsed)
	}

	// 预检：乙队缺学校 + 学号与第 2 行重复
	_, pv := doReqJSON(t, mux, http.MethodPost, "/api/v1/contests/c_t/teams/import/preview", admin, map[string]interface{}{"rows": parsed.Rows})
	if pv["error_count"].(float64) != 1 {
		t.Fatalf("preview = %v", pv)
	}
	errs := pv["rows"].([]interface{})[1].(map[string]interface{})["errors"].([]interface{})
	joined := ""
	for _, e := range errs {
		joined += e.(string) + ";"
	}
	if !strings.Contains(joined, "缺少学校") || !strings.Contains(joined, "与第 2 行重复") {
		t.Fatalf("errors = %s", joined)
	}

	// 手动添加后编辑：队员不重复，学校按名称复用
	_, _ = doReqJSON(t, mux, http.MethodPost, "/api/v1/contests/c_t/teams/import/commit", admin, map[string]interface{}{"rows": parsed.Rows[:1]})
	var tid string
	_ = db.QueryRow(`SELECT id FROM teams WHERE contest_id='c_t' AND name='甲队'`).Scan(&tid)
	if rec, _ := doReqJSON(t, mux, http.MethodPost, "/api/v1/contests/c_t/teams", admin, map[string]interface{}{"id": tid, "name": "甲队", "organization_name": "宁波大学", "members": []string{"张三"}}); rec.Code != 200 {
		t.Fatalf("edit = %d", rec.Code)
	}
	var persons, orgs int
	_ = db.QueryRow(`SELECT COUNT(*) FROM persons WHERE contest_id='c_t' AND team_id=?`, tid).Scan(&persons)
	_ = db.QueryRow(`SELECT COUNT(*) FROM organizations WHERE contest_id='c_t'`).Scan(&orgs)
	if persons != 1 || orgs != 1 {
		t.Fatalf("persons=%d orgs=%d", persons, orgs)
	}

	// 从其他赛事复制
	_, _ = db.Exec(`INSERT INTO teams (id, contest_id, icpc_id, name) VALUES ('T9', 'c_old', 'T9', '旧队')`)
	_, _ = db.Exec(`INSERT INTO persons (id, contest_id, team_id, name) VALUES ('p9', 'c_old', 'T9', '赵六')`)
	if rec, b := doReqJSON(t, mux, http.MethodPost, "/api/v1/contests/c_t/teams/copy-from", admin, map[string]interface{}{"from_contest_id": "c_old"}); rec.Code != 200 || b["copied"].(float64) != 1 {
		t.Fatalf("copy = %d %v", rec.Code, b)
	}

	// 删除
	if rec, _ := doReqJSON(t, mux, http.MethodDelete, "/api/v1/contests/c_t/teams/T9", admin, nil); rec.Code != 200 {
		t.Fatalf("delete = %d", rec.Code)
	}
	var left int
	_ = db.QueryRow(`SELECT COUNT(*) FROM persons WHERE contest_id='c_t' AND team_id='T9'`).Scan(&left)
	if left != 0 {
		t.Fatalf("persons left %d", left)
	}
	_, _ = db.Exec(`UPDATE contests SET exam_stage='RUNNING' WHERE id='c_t'`)
	if rec, _ := doReqJSON(t, mux, http.MethodDelete, "/api/v1/contests/c_t/teams/"+tid, admin, nil); rec.Code != http.StatusConflict {
		t.Fatalf("delete while running = %d", rec.Code)
	}

	// 模板
	if rec, _ := doReqJSON(t, mux, http.MethodGet, "/api/v1/contests/c_t/teams/import/template", admin, nil); rec.Code != 200 || !strings.Contains(rec.Body.String(), "队员1学号") {
		t.Fatalf("template = %d", rec.Code)
	}
}
