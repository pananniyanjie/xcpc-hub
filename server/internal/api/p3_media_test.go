package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestMediaP3(t *testing.T) {
	srv, mux := newTestAPIServer(t)
	db := srv.Store.DB
	admin := srv.Store.AdminToken()
	cid := "c_md"
	now := time.Now().Format(time.RFC3339)
	exec := func(q string, args ...interface{}) {
		t.Helper()
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatalf("exec %q: %v", q, err)
		}
	}
	exec(`INSERT INTO contests (id, name, exam_stage, penalty_minutes, thawed_at, created_at) VALUES (?, '影像杯', 'ENDED', 20, ?, ?)`, cid, now, now)
	exec(`INSERT INTO problems (id, contest_id, label, name, ordinal, rgb) VALUES ('pa', ?, 'A', 'a', 1, '#f00')`, cid)
	for i := 1; i <= 3; i++ {
		exec(`INSERT INTO teams (id, contest_id, icpc_id, name) VALUES (?, ?, ?, ?)`, fmt.Sprintf("T%d", i), cid, fmt.Sprintf("N%03d", i), fmt.Sprintf("队%d", i))
		exec(`INSERT INTO persons (id, contest_id, team_id, name, role) VALUES (?, ?, ?, ?, 'contestant')`, fmt.Sprintf("p%d", i), cid, fmt.Sprintf("T%d", i), fmt.Sprintf("张三%d", i))
		sid := fmt.Sprintf("s%d", i)
		exec(`INSERT INTO submissions (id, contest_id, team_id, problem_id, language_id, submit_time, contest_time) VALUES (?, ?, ?, 'pa', 'cpp', ?, ?)`, sid, cid, fmt.Sprintf("T%d", i), now, fmt.Sprintf("0:0%d:00.000", i))
		exec(`INSERT INTO judgements (id, contest_id, submission_id, judgement_type_id, start_time, start_contest_time, is_frozen) VALUES (?, ?, ?, 'AC', ?, ?, 0)`, "j"+sid, cid, sid, now, "0:01:00.000")
	}

	upload := func(fields map[string]string, files map[string][]byte) map[string]interface{} {
		t.Helper()
		var buf bytes.Buffer
		mw := multipart.NewWriter(&buf)
		for k, v := range fields {
			_ = mw.WriteField(k, v)
		}
		for name, data := range files {
			fw, _ := mw.CreateFormFile("photos", name)
			_, _ = fw.Write(data)
		}
		mw.Close()
		req := httptest.NewRequest(http.MethodPost, "/api/v1/contests/"+cid+"/media/upload", &buf)
		req.Header.Set("Content-Type", mw.FormDataContentType())
		req.Header.Set("Authorization", "Bearer "+admin)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != 200 {
			t.Fatalf("upload = %d %s", rec.Code, rec.Body.String())
		}
		var out map[string]interface{}
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return out
	}
	jpg := []byte{0xff, 0xd8, 0xff, 0xe0, 0, 0}
	// 按队伍编号匹配（带序号后缀）、未匹配、格式不支持
	out := upload(map[string]string{"tag": "desk"}, map[string][]byte{"N001_2.jpg": jpg, "unknown.png": jpg, "x.heic": jpg})
	if out["uploaded"].(float64) != 2 || out["matched"].(float64) != 1 {
		t.Fatalf("upload result = %v", out)
	}
	var pid string
	for _, x := range out["results"].([]interface{}) {
		m := x.(map[string]interface{})
		if m["filename"] == "N001_2.jpg" {
			pid = m["id"].(string)
			if m["team_id"] != "T1" {
				t.Fatalf("match = %v", m)
			}
		}
		if m["filename"] == "x.heic" && m["error"] == nil {
			t.Fatalf("heic should be rejected")
		}
	}
	var prim int
	_ = db.QueryRow(`SELECT is_primary FROM team_photos WHERE id = ?`, pid).Scan(&prim)
	if prim != 0 {
		t.Fatalf("upload must not set primary")
	}

	// 获奖照片清单：未发布时按草稿，T1 有待审照片
	rec, b := doReqJSON(t, mux, http.MethodGet, "/api/v1/contests/"+cid+"/media/award-photos", admin, nil)
	if rec.Code != 200 {
		t.Fatalf("award-photos = %d %v", rec.Code, b)
	}
	tot := b["totals"].(map[string]interface{})
	if tot["need"].(float64) < 1 || tot["pending"].(float64) != 1 {
		t.Fatalf("totals = %v", tot)
	}

	// 退回重拍必须写原因，并生成拍摄请求；上传后请求清除
	if rec, _ := doReqJSON(t, mux, http.MethodPut, "/api/v1/contests/"+cid+"/media/photos/"+pid, admin, map[string]interface{}{"status": "rejected"}); rec.Code != 400 {
		t.Fatalf("reject without reason = %d", rec.Code)
	}
	doReqJSON(t, mux, http.MethodPut, "/api/v1/contests/"+cid+"/media/photos/"+pid, admin, map[string]interface{}{"status": "rejected", "reject_reason": "闭眼"})
	var reqs int
	_ = db.QueryRow(`SELECT COUNT(*) FROM photo_requests WHERE contest_id = ? AND team_id = 'T1' AND done = 0`, cid).Scan(&reqs)
	if reqs != 1 {
		t.Fatalf("photo request after reject = %d", reqs)
	}
	rec, b = doReqJSON(t, mux, http.MethodGet, "/api/v1/contests/"+cid+"/photos/checklist", admin, nil)
	if rec.Code != 200 || !contains(rec.Body.String(), "闭眼") {
		t.Fatalf("checklist should carry request: %d %s", rec.Code, rec.Body.String())
	}
	out = upload(map[string]string{"team_id": "T1"}, map[string][]byte{"a.jpg": jpg})
	_ = db.QueryRow(`SELECT COUNT(*) FROM photo_requests WHERE contest_id = ? AND team_id = 'T1' AND done = 0`, cid).Scan(&reqs)
	if reqs != 0 {
		t.Fatalf("upload should clear request")
	}
	newID := out["results"].([]interface{})[0].(map[string]interface{})["id"].(string)

	// 改关联队伍 + 设为主图 → teams.photo_url 同步
	doReqJSON(t, mux, http.MethodPut, "/api/v1/contests/"+cid+"/media/photos/"+newID, admin, map[string]interface{}{"team_id": "T2", "set_primary": true})
	var purl string
	_ = db.QueryRow(`SELECT photo_url FROM teams WHERE contest_id = ? AND id = 'T2'`, cid).Scan(&purl)
	if purl == "" {
		t.Fatalf("primary not synced")
	}
	// 删除主图 → 清空 teams.photo_url
	doReqJSON(t, mux, http.MethodDelete, "/api/v1/contests/"+cid+"/media/photos/"+newID, admin, nil)
	_ = db.QueryRow(`SELECT photo_url FROM teams WHERE contest_id = ? AND id = 'T2'`, cid).Scan(&purl)
	if purl != "" {
		t.Fatalf("photo_url not cleared on delete")
	}

	// 档案：只返回勾选的内容，姓名打码
	doReqJSON(t, mux, http.MethodPut, "/api/v1/contests/"+cid+"/archive", admin, map[string]interface{}{
		"slug": "md2026", "status": "published", "sections": map[string]bool{"scoreboard": true}, "privacy": map[string]string{"name_mode": "masked"},
	})
	rec, b = doReqJSON(t, mux, http.MethodGet, "/api/v1/public/archive/md2026", "", nil)
	if rec.Code != 200 {
		t.Fatalf("public archive = %d %s", rec.Code, rec.Body.String())
	}
	if _, ok := b["photos"]; ok {
		t.Fatalf("photos should be hidden: %v", b)
	}
	if b["scoreboard"] == nil || contains(rec.Body.String(), "张三1") {
		t.Fatalf("scoreboard/masking wrong: %s", rec.Body.String())
	}
	rec, b = doReqJSON(t, mux, http.MethodGet, "/api/v1/contests/"+cid+"/archive/preview?sections="+`%7B%22problems%22%3Atrue%2C%22stats%22%3Atrue%7D`, admin, nil)
	if rec.Code != 200 || b["problems"] == nil || b["scoreboard"] != nil {
		t.Fatalf("preview = %d %v", rec.Code, b)
	}
}
