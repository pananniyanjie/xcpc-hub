package api

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"
)

// 创建赛事预置的 prob_A 与上游同步的同题号题目不应并存（机位气球图每题出现两个气球）。
func TestUpstreamProblemTakesOverSeededProblem(t *testing.T) {
	srv, _ := newTestAPIServer(t)
	db := srv.Store.DB
	cid := "c_dup"
	now := time.Now().Format(time.RFC3339)
	if _, err := db.Exec(`INSERT INTO contests (id, name, created_at) VALUES (?, '去重杯', ?)`, cid, now); err != nil {
		t.Fatal(err)
	}
	_, _ = db.Exec(`INSERT INTO problems (id, contest_id, label, name, ordinal, rgb, color_name) VALUES ('prob_A', ?, 'A', 'Problem A', 0, '#123456', '自定义'), ('prob_B', ?, 'B', 'Problem B', 1, '#654321', '自定义2')`, cid, cid)

	raw, _ := json.Marshal(map[string]interface{}{"id": "1001", "label": "A", "name": "签到", "ordinal": 0})
	if err := srv.CDS.IngestUpstreamEvent(cid, "problems", nil, raw); err != nil {
		t.Fatal(err)
	}
	var n int
	var id, rgb string
	_ = db.QueryRow(`SELECT COUNT(*) FROM problems WHERE contest_id = ? AND label = 'A'`, cid).Scan(&n)
	_ = db.QueryRow(`SELECT id, rgb FROM problems WHERE contest_id = ? AND label = 'A'`, cid).Scan(&id, &rgb)
	if n != 1 || id != "1001" || rgb != "#123456" {
		t.Fatalf("A 题应只剩上游 id 一条并保留本地颜色：n=%d id=%s rgb=%s", n, id, rgb)
	}

	// 旧版本已产生的重复：启动修复删除没有提交的预置题
	_, _ = db.Exec(`INSERT INTO problems (id, contest_id, label, name, ordinal, rgb, color_name) VALUES ('2002', ?, 'B', '第二题', 1, '', '')`, cid)
	srv.dedupeProblems()
	_ = db.QueryRow(`SELECT COUNT(*) FROM problems WHERE contest_id = ? AND label = 'B'`, cid).Scan(&n)
	_ = db.QueryRow(`SELECT id, rgb FROM problems WHERE contest_id = ? AND label = 'B'`, cid).Scan(&id, &rgb)
	if n != 1 || id != "2002" || rgb != "#654321" {
		t.Fatalf("重复的 B 题应合并：n=%d id=%s rgb=%s", n, id, rgb)
	}
}

// 大屏设备未登录：机房列表与横幅图片要随大屏数据下发。
func TestVenueScreenIncludesRoomsAndBanner(t *testing.T) {
	srv, mux := newTestAPIServer(t)
	db := srv.Store.DB
	cid := "c_rm"
	now := time.Now().Format(time.RFC3339)
	_, _ = db.Exec(`INSERT INTO contests (id, name, start_time, created_at, banner_url) VALUES (?, '机房杯', ?, ?, '/assets/banner.png')`, cid, now, now)
	_, _ = db.Exec(`INSERT INTO rooms (id, name, floor_z) VALUES ('ra', '实训楼 301', 3), ('rb', '空机房', 1)`)
	_, _ = db.Exec(`INSERT INTO seats (id, room_id, seat_code, status) VALUES ('sa1', 'ra', 'A1', 'normal'), ('sa2', 'ra', 'A2', 'normal')`)

	rec, body := doReqJSON(t, mux, http.MethodGet, "/api/v1/contests/"+cid+"/screen/venue", "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("venue = %d", rec.Code)
	}
	if body["contest"].(map[string]interface{})["banner_url"] != "/assets/banner.png" {
		t.Fatalf("banner_url 缺失：%v", body["contest"])
	}
	// 考试客户端未指定赛事时，匿名读取赛事列表来找当前赛事
	if rec, _ := doReqJSON(t, mux, http.MethodGet, "/api/v1/contests", "", nil); rec.Code != http.StatusOK || !json.Valid(rec.Body.Bytes()) {
		t.Fatalf("匿名读取赛事列表 = %d", rec.Code)
	}
	rooms, _ := body["rooms"].([]interface{})
	if len(rooms) != 1 || rooms[0].(map[string]interface{})["name"] != "实训楼 301" {
		t.Fatalf("未排座时应列出有机位的机房：%v", rooms)
	}
}

// 下载启动包时自动签发的打印站凭证必须带权限角色，否则打印机拉取气球、标记已打印全部 403。
func TestProvisionedWorkerHasBalloonPermissions(t *testing.T) {
	srv, mux := newTestAPIServer(t)
	u, _, err := srv.provisionScopedWorkerAccount("balloon-client", "balloon", "", "")
	if err != nil {
		t.Fatal(err)
	}
	subj := srv.Store.ResolveSubject(u, "c_any")
	for _, p := range []string{"balloon.view", "balloon.manage", "print.view"} {
		if subj == nil || !subj.HasPerm(p) {
			t.Fatalf("工作机凭证缺少权限 %s", p)
		}
	}
	// 旧版本签发、没有绑定的凭证在启动时补齐
	_, _ = srv.Store.DB.Exec(`INSERT INTO portal_users (id, username, password_hash, role, contest_id, room_scopes, api_token, display_name, created_at) VALUES ('usr_wk_old', 'wk_balloon_old', 'x', 'balloon', '', '[]', 'tok_old_wk', '旧凭证', '2026-01-01T00:00:00Z')`)
	srv.backfillWorkerBindings()
	if s2 := srv.Store.ResolveSubject("wk_balloon_old", ""); s2 == nil || !s2.HasPerm("balloon.view") {
		t.Fatal("旧工作机凭证未补齐权限")
	}

	// 维护口令：工作机凭证可读，匿名不可读
	_, _ = srv.Store.DB.Exec(`INSERT INTO contests (id, name, created_at, client_admin_pin) VALUES ('c_pin', '口令杯', '2026-01-01T00:00:00Z', 'abc123')`)
	if rec, _ := doReqJSON(t, mux, http.MethodGet, "/api/v1/contests/c_pin/client-admin-pin", "", nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("匿名读取维护口令应 401，实际 %d", rec.Code)
	}
	rec, body := doReqJSON(t, mux, http.MethodGet, "/api/v1/contests/c_pin/client-admin-pin", "tok_old_wk", nil)
	if rec.Code != http.StatusOK || body["client_admin_pin"] != "abc123" {
		t.Fatalf("工作机读取维护口令 = %d %v", rec.Code, body)
	}
}
