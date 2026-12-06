package api

import (
	"testing"
	"time"
)

func TestEventRecordingLifecycle(t *testing.T) {
	srv, _ := newTestAPIServer(t)
	db := srv.Store.DB
	now := time.Now()
	for _, q := range []string{
		`INSERT INTO contests (id, name, created_at, exam_stage) VALUES ('cr', '录像杯', '` + now.Format(time.RFC3339) + `', 'RUNNING')`,
		`INSERT INTO rooms (id, name) VALUES ('R1', '一号机房')`,
		`INSERT INTO seats (id, room_id, seat_code) VALUES ('S1', 'R1', 'A01')`,
		`INSERT INTO teams (id, contest_id, icpc_id, name) VALUES ('T1', 'cr', 'T1', '一队')`,
		`INSERT INTO seat_assignments (contest_id, seat_id, team_id, assigned_at) VALUES ('cr', 'S1', 'T1', '')`,
		`INSERT INTO devices (client_id, client_type, room_id, seat_id, contest_id, status, last_seen_at) VALUES ('pc1', 'exam', 'R1', 'S1', 'cr', 'online', '')`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(q, err)
		}
	}
	rec := func() (id, end, maxEnd, status, backfill string) {
		_ = db.QueryRow(`SELECT id, end_time, max_end_time, status, backfill_from FROM video_recordings WHERE contest_id='cr' ORDER BY created_at DESC, id DESC LIMIT 1`).Scan(&id, &end, &maxEnd, &status, &backfill)
		return
	}
	near := func(iso string, want time.Time) bool {
		got, err := time.Parse(time.RFC3339, iso)
		return err == nil && got.Sub(want) < 5*time.Second && want.Sub(got) < 5*time.Second
	}

	// 告警触发录制：录到事件后 5 分钟
	aid, created := srv.Proctor.RecordAlert("cr", "R1", "A01", "T1", "pc1", "HIGH", "PROCESS", "发现违规进程", nil, "", 0)
	if !created {
		t.Fatal("alert not created")
	}
	id, end, _, status, _ := rec()
	if id == "" || status != "RECORDING" || !near(end, now.Add(5*time.Minute)) {
		t.Fatalf("initial window id=%q status=%s end=%s", id, status, end)
	}

	// 持续型：同一告警再次命中，结束时间推到命中后 5 分钟
	_, _ = db.Exec(`UPDATE video_recordings SET end_time = ? WHERE id = ?`, now.Add(time.Minute).Format(time.RFC3339), id)
	if _, created := srv.Proctor.RecordAlert("cr", "R1", "A01", "T1", "pc1", "HIGH", "PROCESS", "发现违规进程", nil, "", 0); created {
		t.Fatal("repeat hit should be deduplicated")
	}
	if _, end, _, _, _ = rec(); !near(end, now.Add(5*time.Minute)) {
		t.Fatalf("hit did not extend recording: end=%s", end)
	}

	// 手动延长过的窗口，新事件不会把结束时间提前
	far := now.Add(20 * time.Minute).Format(time.RFC3339)
	_, _ = db.Exec(`UPDATE video_recordings SET end_time = ? WHERE id = ?`, far, id)
	srv.TriggerEventRecording("cr", "T1", "", "", "alert_high", "访问未授权网站")
	if id2, end, _, _, _ := rec(); id2 != id || end != far {
		t.Fatalf("merge shortened window: id=%s end=%s", id2, end)
	}

	// 研判：没有其他待研判告警时，收紧到研判后 5 分钟
	_, _ = db.Exec(`UPDATE proctor_alerts SET status = 'DISMISSED' WHERE id = ?`, aid)
	srv.settleRecordingAfterTriage("cr", aid)
	if _, end, _, _, _ = rec(); !near(end, now.Add(5*time.Minute)) {
		t.Fatalf("triage did not settle recording: end=%s", end)
	}
	// 已研判的告警再次命中不再延长
	_, _ = db.Exec(`UPDATE video_recordings SET end_time = ? WHERE id = ?`, now.Add(time.Minute).Format(time.RFC3339), id)
	srv.onAlertHit("cr", "T1", aid)
	if _, end, _, _, _ = rec(); !near(end, now.Add(time.Minute)) {
		t.Fatalf("hit on triaged alert extended recording: end=%s", end)
	}

	// 后台结束到期窗口，不依赖新分片
	if n := srv.closeExpiredRecordings(now.Add(2 * time.Minute)); n != 1 {
		t.Fatalf("closed %d windows", n)
	}
	if _, _, _, status, _ = rec(); status != "COMPLETED" {
		t.Fatalf("status = %s", status)
	}

	// 新窗口的回溯起点不早于上一个窗口的结束
	prevEnd := now.Add(-3 * time.Minute).Format(time.RFC3339)
	_, _ = db.Exec(`UPDATE video_recordings SET end_time = ? WHERE id = ?`, prevEnd, id)
	id3 := srv.TriggerEventRecording("cr", "T1", "", "", "alert_high", "外设接入")
	if id3 == id {
		t.Fatal("expected a new window")
	}
	var bf string
	_ = db.QueryRow(`SELECT backfill_from FROM video_recordings WHERE id = ?`, id3).Scan(&bf)
	if bf != prevEnd {
		t.Fatalf("backfill_from = %s, want %s", bf, prevEnd)
	}
}

func TestRecordingRetention(t *testing.T) {
	srv, mux := newTestAPIServer(t)
	db := srv.Store.DB
	old := time.Now().Add(-100 * 24 * time.Hour).Format(time.RFC3339)
	for _, q := range []string{
		`INSERT INTO contests (id, name, created_at, start_time, duration_sec) VALUES ('co', '旧赛', '` + old + `', '` + old + `', 18000)`,
		`INSERT INTO video_recordings (id, contest_id, team_id, seat_code, client_id, trigger_type, start_time, backfill_from, end_time, max_end_time, status, events_json, created_at, keep_forever)
			VALUES ('r_plain', 'co', 'T1', '', '', 'x', '', '', '', '', 'COMPLETED', '[]', '', 0),
			       ('r_keep', 'co', 'T1', '', '', 'x', '', '', '', '', 'COMPLETED', '[]', '', 1)`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(q, err)
		}
	}
	if n := srv.purgeExpiredRecordings(time.Now()); n != 1 {
		t.Fatalf("purged %d, want 1", n)
	}
	var cnt int
	_ = db.QueryRow(`SELECT COUNT(*) FROM video_recordings WHERE id = 'r_keep'`).Scan(&cnt)
	if cnt != 1 {
		t.Fatal("permanent recording was purged")
	}
	// 手动删除：需要理由，且需赛事主管权限
	admin := srv.Store.AdminToken()
	if rec, _ := doReqJSON(t, mux, "DELETE", "/api/v1/contests/co/teams/T1/recordings/r_keep", admin, map[string]string{}); rec.Code != 400 {
		t.Fatalf("delete without reason = %d", rec.Code)
	}
	seedStaffAccount(t, srv.Store, "pp", "pp", "pp-token", "role_proctor", "", nil)
	if rec, _ := doReqJSON(t, mux, "DELETE", "/api/v1/contests/co/teams/T1/recordings/r_keep", "pp-token", map[string]string{"reason": "x"}); rec.Code != 403 {
		t.Fatalf("proctor delete = %d", rec.Code)
	}
	if rec, _ := doReqJSON(t, mux, "DELETE", "/api/v1/contests/co/teams/T1/recordings/r_keep", admin, map[string]string{"reason": "申诉结案"}); rec.Code != 200 {
		t.Fatalf("director delete = %d %s", rec.Code, rec.Body.String())
	}
	var risk string
	_ = db.QueryRow(`SELECT risk_level FROM audit_logs WHERE action = '删除录像' ORDER BY created_at DESC LIMIT 1`).Scan(&risk)
	if risk != "high" {
		t.Fatalf("delete not audited as high risk: %q", risk)
	}
}
