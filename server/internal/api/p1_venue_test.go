package api

import (
	"net/http"
	"testing"
	"time"
)

// 赛场大屏：匿名可读；隐藏队伍不出现；封榜后的通过不进入评测流，在榜单上以待定计；一血按公开数据计算。
func TestVenueScreenPublicData(t *testing.T) {
	srv, mux := newTestAPIServer(t)
	db := srv.Store.DB
	cid := "c_venue"
	now := time.Now()
	exec := func(q string, args ...interface{}) {
		t.Helper()
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatalf("exec %q: %v", q, err)
		}
	}
	exec(`INSERT INTO contests (id, name, exam_stage, start_time, started_at, frozen_at, created_at) VALUES (?, '大屏杯', 'FROZEN', ?, ?, ?, ?)`,
		cid, now.Add(-4*time.Hour).Format(time.RFC3339), now.Add(-4*time.Hour).Format(time.RFC3339), now.Add(-time.Hour).Format(time.RFC3339), now.Format(time.RFC3339))
	exec(`INSERT INTO problems (id, contest_id, label, name, ordinal, rgb) VALUES ('pa', ?, 'A', '签到', 1, '#ff0000'), ('pb', ?, 'B', '难题', 2, '#00ff00')`, cid, cid)
	exec(`INSERT INTO teams (id, contest_id, icpc_id, name) VALUES ('T1', ?, 'T1', '星辰大海'), ('T2', ?, 'T2', '夜航星')`, cid, cid)
	exec(`INSERT INTO teams (id, contest_id, icpc_id, name, hidden) VALUES ('TH', ?, 'TH', '隐藏队', 1)`, cid)
	sub := func(id, team, prob, ct string, frozen int) {
		exec(`INSERT INTO submissions (id, contest_id, team_id, problem_id, language_id, submit_time, contest_time) VALUES (?, ?, ?, ?, 'cpp', ?, ?)`, id, cid, team, prob, now.Format(time.RFC3339), ct)
		exec(`INSERT INTO judgements (id, contest_id, submission_id, judgement_type_id, start_time, start_contest_time, is_frozen) VALUES (?, ?, ?, 'AC', ?, ?, ?)`, "j"+id, cid, id, now.Format(time.RFC3339), ct, frozen)
	}
	sub("s1", "T1", "pa", "0:12:00.000", 0)
	sub("s2", "T2", "pa", "0:30:00.000", 0)
	sub("s3", "TH", "pb", "0:05:00.000", 0)
	sub("s4", "T2", "pb", "3:30:00.000", 1) // 封榜后

	rec, body := doReqJSON(t, mux, http.MethodGet, "/api/v1/contests/"+cid+"/screen/venue", "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("venue %d: %s", rec.Code, rec.Body)
	}
	rows := body["rows"].([]interface{})
	if len(rows) != 2 {
		t.Fatalf("hidden team must be excluded: %v", rows)
	}
	feed := body["feed"].([]interface{})
	for _, f := range feed {
		m := f.(map[string]interface{})
		if m["team_name"] == "隐藏队" || m["minute"].(float64) >= 180 {
			t.Fatalf("feed leaked hidden/frozen item: %v", m)
		}
	}
	if len(feed) != 2 {
		t.Fatalf("feed = %v", feed)
	}
	fbs := body["first_bloods"].([]interface{})
	if len(fbs) != 1 || fbs[0].(map[string]interface{})["team_name"] != "星辰大海" {
		t.Fatalf("first bloods = %v", fbs)
	}
	c := body["contest"].(map[string]interface{})
	if c["frozen"] != true || c["team_count"].(float64) != 2 {
		t.Fatalf("contest = %v", c)
	}
}
