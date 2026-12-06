package api

import (
	"net/http"
	"testing"
	"time"
)

func TestScreenControlP3(t *testing.T) {
	srv, mux := newTestAPIServer(t)
	db := srv.Store.DB
	admin := srv.Store.AdminToken()
	cid := "c_sc"
	now := time.Now().Format(time.RFC3339)
	start := time.Now().Add(-time.Hour).Format(time.RFC3339)
	if _, err := db.Exec(`INSERT INTO contests (id, name, exam_stage, start_time, duration_sec, created_at) VALUES (?, '播控杯', 'RUNNING', ?, 18000, ?)`, cid, start, now); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO paired_screens (id, pair_code, screen_type, name, contest_id, paired_at, last_seen_at, token_hash) VALUES ('scr1', '123456', 'venue', '主屏', ?, ?, ?, ?)`, cid, now, now, hashScreenToken("tok-scr1")); err != nil {
		t.Fatal(err)
	}

	rec, b := doReqJSON(t, mux, http.MethodGet, "/api/v1/contests/"+cid+"/screen-control", admin, nil)
	if rec.Code != 200 || b["stage"] != "running" {
		t.Fatalf("control = %d %s", rec.Code, rec.Body.String())
	}
	groups := b["groups"].([]interface{})
	if len(groups) != 1 {
		t.Fatalf("default group missing: %v", groups)
	}
	gid := groups[0].(map[string]interface{})["id"].(string)

	// 加入屏组后，轮询拿到节目单当前项
	doReqJSON(t, mux, http.MethodPut, "/api/v1/contests/"+cid+"/screens/scr1", admin, map[string]string{"group_id": gid})
	b = screenGet(t, mux, "/api/v1/screens/poll/scr1", "tok-scr1")
	ctl := b["control"].(map[string]interface{})
	sh := ctl["showing"].(map[string]interface{})
	if sh["total"].(float64) != 3 {
		t.Fatalf("showing = %v", sh)
	}

	// 多项轮播必须有时长
	rec, _ = doReqJSON(t, mux, http.MethodPut, "/api/v1/contests/"+cid+"/screen-groups/"+gid, admin, map[string]interface{}{
		"rundown": map[string]interface{}{"running": []interface{}{map[string]interface{}{"scene": "scoreboard", "dur": 0}, map[string]interface{}{"scene": "stats", "dur": 10}}}})
	if rec.Code != 400 {
		t.Fatalf("invalid rundown accepted: %d", rec.Code)
	}

	// 手动切出 → 回到自动
	doReqJSON(t, mux, http.MethodPost, "/api/v1/contests/"+cid+"/screen-groups/action", admin, map[string]interface{}{"group_ids": []string{gid}, "action": "take", "scene": "notice"})
	b = screenGet(t, mux, "/api/v1/screens/poll/scr1", "tok-scr1")
	if b["control"].(map[string]interface{})["showing"].(map[string]interface{})["scene"] != "notice" {
		t.Fatalf("take failed: %v", b["control"])
	}
	doReqJSON(t, mux, http.MethodPost, "/api/v1/contests/"+cid+"/screen-groups/action", admin, map[string]interface{}{"group_ids": []string{gid}, "action": "auto"})

	// 文字公告素材 + 底部横幅插播
	rec, a := doReqJSON(t, mux, http.MethodPost, "/api/v1/contests/"+cid+"/screen-assets", admin, map[string]string{"kind": "notice", "text": "午餐在二楼"})
	if rec.Code != 200 {
		t.Fatalf("asset = %d %s", rec.Code, rec.Body.String())
	}
	aid := a["id"].(string)
	rec, _ = doReqJSON(t, mux, http.MethodPost, "/api/v1/contests/"+cid+"/screen-groups/action", admin, map[string]interface{}{"group_ids": []string{gid}, "action": "insert", "asset_id": aid, "mode": "ticker", "seconds": 60})
	if rec.Code != 200 {
		t.Fatalf("insert = %d %s", rec.Code, rec.Body.String())
	}
	b = screenGet(t, mux, "/api/v1/screens/poll/scr1", "tok-scr1")
	if b["control"].(map[string]interface{})["insert"] == nil {
		t.Fatalf("insert missing")
	}

	// 节目单引用素材时禁止删除
	doReqJSON(t, mux, http.MethodPut, "/api/v1/contests/"+cid+"/screen-groups/"+gid, admin, map[string]interface{}{
		"rundown": map[string]interface{}{"running": []interface{}{map[string]interface{}{"scene": "asset", "asset_id": aid, "dur": 10}, map[string]interface{}{"scene": "stats", "dur": 10}}}})
	rec, _ = doReqJSON(t, mux, http.MethodDelete, "/api/v1/contests/"+cid+"/screen-assets/"+aid, admin, nil)
	if rec.Code != 409 {
		t.Fatalf("delete in-use asset = %d", rec.Code)
	}

	// 紧急广播
	doReqJSON(t, mux, http.MethodPut, "/api/v1/contests/"+cid+"/screen-emergency", admin, map[string]string{"text": "请保持冷静"})
	b = screenGet(t, mux, "/api/v1/screens/poll/scr1", "tok-scr1")
	if b["control"].(map[string]interface{})["emergency"] != "请保持冷静" {
		t.Fatalf("emergency missing")
	}
}
