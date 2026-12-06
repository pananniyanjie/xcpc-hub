package api

import (
	"fmt"
	"net/http"
	"testing"
	"time"
)

func TestCeremonyResolverP3(t *testing.T) {
	srv, mux := newTestAPIServer(t)
	db := srv.Store.DB
	admin := srv.Store.AdminToken()
	cid := "c_rs"
	now := time.Now().Format(time.RFC3339)
	exec := func(q string, args ...interface{}) {
		t.Helper()
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatalf("exec %q: %v", q, err)
		}
	}
	// 5 小时比赛，最后 1 小时封榜（4:00 之后的提交封榜）；已解封，is_frozen 已被清除
	exec(`INSERT INTO contests (id, name, exam_stage, penalty_minutes, duration_sec, freeze_duration_sec, frozen_at, thawed_at, created_at) VALUES (?, '滚榜杯', 'ENDED', 20, 18000, 3600, ?, ?, ?)`, cid, now, now, now)
	exec(`INSERT INTO problems (id, contest_id, label, name, ordinal, rgb) VALUES ('pa', ?, 'A', 'a', 1, '#f00'), ('pb', ?, 'B', 'b', 2, '#0f0')`, cid, cid)
	for i := 1; i <= 4; i++ {
		exec(`INSERT INTO teams (id, contest_id, icpc_id, name) VALUES (?, ?, ?, ?)`, fmt.Sprintf("T%d", i), cid, fmt.Sprintf("T%d", i), fmt.Sprintf("队%d", i))
	}
	n := 0
	sub := func(team, prob, ct, verdict string) {
		n++
		id := fmt.Sprintf("s%d", n)
		exec(`INSERT INTO submissions (id, contest_id, team_id, problem_id, language_id, submit_time, contest_time) VALUES (?, ?, ?, ?, 'cpp', ?, ?)`, id, cid, team, prob, now, ct)
		exec(`INSERT INTO judgements (id, contest_id, submission_id, judgement_type_id, start_time, start_contest_time, is_frozen) VALUES (?, ?, ?, ?, ?, ?, 0)`, "j"+id, cid, id, verdict, now, ct)
	}
	sub("T1", "pa", "0:30:00.000", "AC")
	sub("T2", "pa", "1:00:00.000", "AC")
	sub("T3", "pa", "2:00:00.000", "AC")
	// 封榜后：T4 通过两题冲到第一，T3 的 B 题错误
	sub("T4", "pa", "4:10:00.000", "AC")
	sub("T4", "pb", "4:20:00.000", "AC")
	sub("T3", "pb", "4:30:00.000", "WA")

	rec, b := doReqJSON(t, mux, http.MethodGet, "/api/v1/contests/"+cid+"/ceremony/state", admin, nil)
	if rec.Code != 200 {
		t.Fatalf("state = %d %s", rec.Code, rec.Body.String())
	}
	rs := b["resolver"].(map[string]interface{})
	// 3 次揭晓 + 4 次定格
	if rs["total"].(float64) != 7 || rs["pending_cells"].(float64) != 3 {
		t.Fatalf("resolver summary = %v", rs)
	}
	// 第 0 步：封榜画面，T4 排最后且 A 题待揭晓
	rec, b = doReqJSON(t, mux, http.MethodGet, "/api/v1/contests/"+cid+"/screen/resolver", "", nil)
	rows := b["rows"].([]interface{})
	last := rows[len(rows)-1].(map[string]interface{})
	if last["team_id"] != "T4" || last["solved"].(float64) != 0 || b["cursor"].(float64) != 3 {
		t.Fatalf("frozen view wrong: %s", rec.Body.String())
	}
	// 第 1 步：揭晓 T4 的 A 题，T4 升到第 3 名（1 题，罚时 250）
	_, b = doReqJSON(t, mux, http.MethodPost, "/api/v1/contests/"+cid+"/ceremony/resolver", admin, map[string]string{"action": "next"})
	if b["step"].(float64) != 1 {
		t.Fatalf("next = %v", b)
	}
	// 走完：最终顺序与 CDS 完整榜单一致
	doReqJSON(t, mux, http.MethodPost, "/api/v1/contests/"+cid+"/ceremony/resolver", admin, map[string]string{"action": "finish"})
	_, b = doReqJSON(t, mux, http.MethodGet, "/api/v1/contests/"+cid+"/screen/resolver", "", nil)
	if b["finished"] != true {
		t.Fatalf("not finished: %v", b)
	}
	got := []string{}
	for _, r := range b["rows"].([]interface{}) {
		got = append(got, r.(map[string]interface{})["team_id"].(string))
	}
	sb, _ := srv.CDS.ComputeScoreboard(cid, true)
	want := []string{}
	for _, r := range scoreboardRows(sb) {
		want = append(want, r.TeamID)
	}
	if fmt.Sprint(got) != fmt.Sprint(want) || got[0] != "T4" {
		t.Fatalf("final order %v, want %v", got, want)
	}
	// 回退一步后不越界，重置回到 0
	_, b = doReqJSON(t, mux, http.MethodPost, "/api/v1/contests/"+cid+"/ceremony/resolver", admin, map[string]string{"action": "prev"})
	if b["step"].(float64) != 6 {
		t.Fatalf("prev = %v", b["step"])
	}

	// 颁奖批次：发布评奖后按铜→银→金顺序
	pub, _ := doReqJSON(t, mux, http.MethodPost, "/api/v1/contests/"+cid+"/awards/publish", admin, map[string]interface{}{"confirm": "发布",
		"pools": []interface{}{map[string]interface{}{"id": "pool_main_" + cid, "name": "全部", "rule": map[string]interface{}{"scheme": "MEDAL", "mode": "fixed", "quotas": map[string]int{"t1": 1, "t2": 1, "t3": 1}, "require_ac": true}}}})
	if pub.Code != 200 {
		t.Fatalf("publish = %d %s", pub.Code, pub.Body.String())
	}
	_, b = doReqJSON(t, mux, http.MethodGet, "/api/v1/contests/"+cid+"/ceremony/state", admin, nil)
	batches := b["batches"].([]interface{})
	if len(batches) < 3 {
		t.Fatalf("batches = %v", batches)
	}
	first := batches[0].(map[string]interface{})
	if first["tier"] != "BRONZE" {
		t.Fatalf("first batch should be bronze: %v", first)
	}
	zones := b["resolver"].(map[string]interface{})["zones"].([]interface{})
	if len(zones) != 3 {
		t.Fatalf("zones = %v", zones)
	}
	doReqJSON(t, mux, http.MethodPost, "/api/v1/contests/"+cid+"/ceremony/awards", admin, map[string]string{"action": "next"})
	_, b = doReqJSON(t, mux, http.MethodGet, "/api/v1/contests/"+cid+"/screen/ceremony", "", nil)
	if b["index"].(float64) != 1 || b["batch"] == nil {
		t.Fatalf("screen ceremony = %v", b)
	}
	// 插播
	doReqJSON(t, mux, http.MethodPost, "/api/v1/contests/"+cid+"/ceremony/message", admin, map[string]interface{}{"title": "提示", "content": "颁奖即将开始", "seconds": 60})
	if srv.activeScreenMessage(cid) == nil {
		t.Fatalf("message not active")
	}
}
