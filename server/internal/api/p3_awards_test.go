package api

import (
	"fmt"
	"net/http"
	"testing"
	"time"
)

func TestAwardsP3(t *testing.T) {
	srv, mux := newTestAPIServer(t)
	db := srv.Store.DB
	admin := srv.Store.AdminToken()
	cid := "c_aw"
	now := time.Now().Format(time.RFC3339)
	exec := func(q string, args ...interface{}) {
		t.Helper()
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatalf("exec %q: %v", q, err)
		}
	}
	exec(`INSERT INTO contests (id, name, exam_stage, penalty_minutes, thawed_at, created_at) VALUES (?, '评奖杯', 'ENDED', 20, ?, ?)`, cid, now, now)
	exec(`INSERT INTO problems (id, contest_id, label, name, ordinal, rgb) VALUES ('pa', ?, 'A', 'a', 1, '#f00'), ('pb', ?, 'B', 'b', 2, '#0f0')`, cid, cid)
	for i := 1; i <= 10; i++ {
		org := fmt.Sprintf("O%d", i)
		if i <= 2 {
			org = "O1"
		}
		exec(`INSERT INTO teams (id, contest_id, icpc_id, name, org_id, is_star, is_girl_team) VALUES (?, ?, ?, ?, ?, ?, ?)`,
			fmt.Sprintf("T%d", i), cid, fmt.Sprintf("T%d", i), fmt.Sprintf("队%d", i), org, map[bool]int{true: 1}[i == 9], map[bool]int{true: 1}[i == 5])
	}
	n := 0
	sub := func(team, prob, ct string) {
		n++
		id := fmt.Sprintf("s%d", n)
		exec(`INSERT INTO submissions (id, contest_id, team_id, problem_id, language_id, submit_time, contest_time) VALUES (?, ?, ?, ?, 'cpp', ?, ?)`, id, cid, team, prob, now, ct)
		exec(`INSERT INTO judgements (id, contest_id, submission_id, judgement_type_id, start_time, start_contest_time, is_frozen) VALUES (?, ?, ?, 'AC', ?, ?, 0)`, "j"+id, cid, id, now, ct)
	}
	sub("T9", "pa", "0:01:00.000") // 打星队最先通过，不参与特别奖
	sub("T1", "pa", "0:05:00.000")
	sub("T1", "pb", "0:10:00.000")
	sub("T2", "pa", "0:10:00.000")
	sub("T2", "pb", "0:25:00.000")
	sub("T3", "pa", "0:20:00.000")
	sub("T3", "pb", "0:15:00.000") // 与 T2 同题同罚时
	for i := 4; i <= 8; i++ {
		sub(fmt.Sprintf("T%d", i), "pa", fmt.Sprintf("0:%d:00.000", 30+i))
	}

	rule := func(extra map[string]interface{}) map[string]interface{} {
		r := map[string]interface{}{"scheme": "MEDAL", "mode": "fixed", "quotas": map[string]int{"t1": 2, "t2": 2, "t3": 2}, "require_ac": true, "exclude_star": true,
			"specials": map[string]interface{}{"first_solve": "per_problem", "best_girl": true}}
		for k, v := range extra {
			r[k] = v
		}
		return r
	}
	tiers := func(b map[string]interface{}) map[string]string {
		out := map[string]string{}
		for _, x := range b["rows"].([]interface{}) {
			m := x.(map[string]interface{})
			out[m["team_id"].(string)] = m["tier"].(string)
		}
		return out
	}
	// 末位并列：金牌 2 个名额，T2 与 T3 并列 → 金牌 3 队
	_, b := doReqJSON(t, mux, http.MethodPost, "/api/v1/contests/"+cid+"/awards/preview", admin, map[string]interface{}{"rule": rule(nil)})
	tr := tiers(b)
	if tr["T1"] != "t1" || tr["T2"] != "t1" || tr["T3"] != "t1" || tr["T4"] != "t2" || tr["T9"] != "none" || tr["T10"] != "none" {
		t.Fatalf("tie tiers = %v", tr)
	}
	if b["eligible"].(float64) != 8 {
		t.Fatalf("eligible = %v", b["eligible"])
	}
	specials := fmt.Sprint(b["specials"])
	if !contains(specials, "T1") || contains(specials, "T9") || !contains(specials, "最佳女队") {
		t.Fatalf("specials = %s", specials)
	}
	// 同校上限：T1、T2 同校，金牌每校 1 队 → T2 顺延为银牌
	_, b = doReqJSON(t, mux, http.MethodPost, "/api/v1/contests/"+cid+"/awards/preview", admin, map[string]interface{}{"rule": rule(map[string]interface{}{"org_cap_t1": 1})})
	tr = tiers(b)
	if tr["T1"] != "t1" || tr["T2"] != "t2" || tr["T3"] != "t1" {
		t.Fatalf("cap tiers = %v", tr)
	}
	// 人工调整必须有理由
	pool := map[string]interface{}{"id": "pool_main_" + cid, "name": "全部队伍", "rule": rule(nil), "adjustments": []map[string]string{{"team_id": "T4", "tier": "t1"}}}
	if rec, _ := doReqJSON(t, mux, http.MethodPut, "/api/v1/contests/"+cid+"/awards/draft", admin, map[string]interface{}{"pools": []interface{}{pool}}); rec.Code != http.StatusBadRequest {
		t.Fatalf("adjust without reason = %d", rec.Code)
	}
	pool["adjustments"] = []map[string]string{{"team_id": "T4", "tier": "t1", "reason": "复核"}}
	if rec, _ := doReqJSON(t, mux, http.MethodPost, "/api/v1/contests/"+cid+"/awards/publish", admin, map[string]interface{}{"pools": []interface{}{pool}}); rec.Code != http.StatusBadRequest {
		t.Fatalf("publish without confirm = %d", rec.Code)
	}
	rec, b := doReqJSON(t, mux, http.MethodPost, "/api/v1/contests/"+cid+"/awards/publish", admin, map[string]interface{}{"pools": []interface{}{pool}, "confirm": "发布"})
	if rec.Code != 200 {
		t.Fatalf("publish = %d %v", rec.Code, b)
	}
	var gold string
	_ = db.QueryRow(`SELECT team_ids_json FROM awards WHERE contest_id=? AND id='gold-medal'`, cid).Scan(&gold)
	if !contains(gold, "T4") || !contains(gold, "T3") {
		t.Fatalf("gold = %s", gold)
	}
	_, st := doReqJSON(t, mux, http.MethodGet, "/api/v1/contests/"+cid+"/awards/state", admin, nil)
	if st["published"] != true {
		t.Fatalf("state = %v", st)
	}
	if rec, _ := doReqJSON(t, mux, http.MethodPost, "/api/v1/contests/"+cid+"/awards/revoke", admin, nil); rec.Code != 200 {
		t.Fatalf("revoke = %d", rec.Code)
	}
	var cnt int
	_ = db.QueryRow(`SELECT COUNT(*) FROM awards WHERE contest_id=?`, cid).Scan(&cnt)
	if cnt != 0 {
		t.Fatalf("awards after revoke = %d", cnt)
	}
	rec, _ = doReqJSON(t, mux, http.MethodGet, "/api/v1/contests/"+cid+"/awards/history", admin, nil)
	if !contains(rec.Body.String(), `"action":"publish"`) || !contains(rec.Body.String(), `"action":"revoke"`) {
		t.Fatalf("history = %s", rec.Body)
	}
}
