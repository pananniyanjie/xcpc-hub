package api

import (
	"net/http"
	"testing"
	"time"
)

// 大屏数据来源：只显示所选分组的队伍；单独计算时排名与一血在范围内重算，合并计算时沿用全场结果。
func TestVenueDataSourceSeparateAndMerged(t *testing.T) {
	srv, mux := newTestAPIServer(t)
	db := srv.Store.DB
	cid := "c_src"
	now := time.Now()
	exec := func(q string, args ...interface{}) {
		t.Helper()
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatalf("exec %q: %v", q, err)
		}
	}
	exec(`INSERT INTO contests (id, name, exam_stage, start_time, started_at, created_at) VALUES (?, '筛选杯', 'RUNNING', ?, ?, ?)`,
		cid, now.Add(-2*time.Hour).Format(time.RFC3339), now.Add(-2*time.Hour).Format(time.RFC3339), now.Format(time.RFC3339))
	exec(`INSERT INTO problems (id, contest_id, label, name, ordinal, rgb) VALUES ('pa', ?, 'A', '签到', 1, '#ff0000')`, cid)
	// ON 线上队最先通过 A；OFF1、OFF2 为线下队
	exec(`INSERT INTO teams (id, contest_id, icpc_id, name, participation_way) VALUES
		('ON', ?, 'ON', '线上一队', 'online'), ('OFF1', ?, 'OFF1', '线下一队', 'offline'), ('OFF2', ?, 'OFF2', '线下二队', 'offline')`, cid, cid, cid)
	sub := func(id, team, ct string) {
		exec(`INSERT INTO submissions (id, contest_id, team_id, problem_id, language_id, submit_time, contest_time) VALUES (?, ?, ?, 'pa', 'cpp', ?, ?)`, id, cid, team, now.Format(time.RFC3339), ct)
		exec(`INSERT INTO judgements (id, contest_id, submission_id, judgement_type_id, start_time, start_contest_time, is_frozen) VALUES (?, ?, ?, 'AC', ?, ?, 0)`, "j"+id, cid, id, now.Format(time.RFC3339), ct)
	}
	sub("s1", "ON", "0:05:00.000")
	sub("s2", "OFF1", "0:10:00.000")
	sub("s3", "OFF2", "0:20:00.000")

	srv.ensureBuiltinDimensionsAndScopes(cid)
	get := func(q string) map[string]interface{} {
		t.Helper()
		rec, body := doReqJSON(t, mux, http.MethodGet, "/api/v1/contests/"+cid+"/screen/venue"+q, "", nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("venue%s = %d: %s", q, rec.Code, rec.Body)
		}
		return body
	}
	rowsOf := func(b map[string]interface{}) []map[string]interface{} {
		out := []map[string]interface{}{}
		for _, r := range b["rows"].([]interface{}) {
			out = append(out, r.(map[string]interface{}))
		}
		return out
	}
	fbTeams := func(b map[string]interface{}) []string {
		out := []string{}
		for _, f := range b["first_bloods"].([]interface{}) {
			out = append(out, f.(map[string]interface{})["team_id"].(string))
		}
		return out
	}

	all := get("")
	if len(rowsOf(all)) != 3 || fbTeams(all)[0] != "ON" {
		t.Fatalf("全部：rows=%v fb=%v", rowsOf(all), fbTeams(all))
	}

	sep := get("?src=group:grp_offline&calc=separate")
	rs := rowsOf(sep)
	if len(rs) != 2 || rs[0]["team_id"] != "OFF1" || rs[0]["rank"].(float64) != 1 || rs[1]["rank"].(float64) != 2 {
		t.Fatalf("单独计算排名错误：%v", rs)
	}
	if fb := fbTeams(sep); len(fb) != 1 || fb[0] != "OFF1" {
		t.Fatalf("单独计算一血应为线下一队：%v", fb)
	}
	if !rs[0]["cells"].([]interface{})[0].(map[string]interface{})["first"].(bool) {
		t.Fatal("单独计算时榜单格子应标记线下一血")
	}
	if src := sep["source"].(map[string]interface{}); src["name"] != "线下" || src["calc"] != "separate" {
		t.Fatalf("source = %v", src)
	}
	if sep["contest"].(map[string]interface{})["team_count"].(float64) != 2 {
		t.Fatal("队伍数应为筛选后的 2")
	}

	mer := get("?src=group:grp_offline&calc=merged")
	rm := rowsOf(mer)
	if len(rm) != 2 || rm[0]["rank"].(float64) != 2 || rm[1]["rank"].(float64) != 3 {
		t.Fatalf("合并计算应保留全场名次：%v", rm)
	}
	if fb := fbTeams(mer); len(fb) != 0 {
		t.Fatalf("合并计算时全场一血不属于线下，不应出现：%v", fb)
	}
	for _, h := range mer["highlights"].([]interface{}) {
		if h.(map[string]interface{})["team_id"] == "ON" {
			t.Fatal("合并计算只播放范围内队伍的事件")
		}
	}

	// 已删除或不存在的来源按“全部”处理
	if len(rowsOf(get("?src=group:nope"))) != 3 {
		t.Fatal("无效来源应回退为全部")
	}
	if rerank := rerankSubset([]int{2, 2, 5, 7}); rerank[0] != 1 || rerank[1] != 1 || rerank[2] != 3 || rerank[3] != 4 {
		t.Fatalf("rerankSubset = %v", rerank)
	}
}
