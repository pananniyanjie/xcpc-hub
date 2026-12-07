package api

import (
	"net/http"
	"testing"
	"time"
)

// P0 查缺补漏回归：取消评奖资格不清零成绩；告警按机房范围校验；工单不能被重复接单；
// 撤回初判可回到“关注中”；换到备用座位的队伍在机位墙上可见。
func TestP0AuditFixes(t *testing.T) {
	srv, mux := newTestAPIServer(t)
	db := srv.Store.DB
	cid := "c_fix"
	now := time.Now().Format(time.RFC3339)
	exec := func(q string, args ...interface{}) {
		t.Helper()
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatalf("exec %q: %v", q, err)
		}
	}
	exec(`INSERT INTO contests (id, name, exam_stage, created_at) VALUES (?, 'Fix Cup', 'RUNNING', ?)`, cid, now)
	exec(`INSERT INTO rooms (id, name) VALUES ('r1', '302'), ('r2', '303')`)
	exec(`INSERT INTO seats (id, room_id, seat_code, status) VALUES ('s1', 'r1', '302-001', 'spare')`)
	exec(`INSERT INTO seat_assignments (contest_id, seat_id, team_id, assigned_at) VALUES (?, 's1', 'T1', ?)`, cid, now)
	exec(`INSERT INTO teams (id, contest_id, icpc_id, name) VALUES ('T1', ?, 'T1', '星辰大海')`, cid)
	exec(`INSERT INTO proctor_alerts (id, contest_id, room_id, seat_code, team_id, severity, alert_type, title, status, created_at, updated_at)
		VALUES ('a1', ?, 'r1', '302-001', 'T1', 'CRITICAL', 'NETWORK', '未授权访问', 'ACKNOWLEDGED', ?, ?)`, cid, now, now)
	exec(`INSERT INTO floor_tickets (id, contest_id, room_id, seat_code, team_id, category, message, status, created_at)
		VALUES ('k1', ?, 'r1', '302-001', 'T1', 'HARDWARE_FAULT', '键盘失灵', 'OPEN', ?)`, cid, now)
	seedStaffAccount(t, srv.Store, "uR2", "proctor_r2", "tok_r2", "role_proctor", cid, []string{"r2"})
	admin := srv.Store.AdminToken()
	base := "/api/v1/contests/" + cid

	// 其他机房的监考员不能研判本机房告警
	if rec, _ := doReqJSON(t, mux, http.MethodPost, base+"/proctor/alerts/a1/triage", "tok_r2", map[string]string{"action": "watch"}); rec.Code != http.StatusForbidden {
		t.Fatalf("out-of-scope triage = %d", rec.Code)
	}

	// 关注中 → 忽略 → 撤回（restore_status）回到关注中
	if rec, _ := doReqJSON(t, mux, http.MethodPost, base+"/proctor/alerts/a1/triage", admin, map[string]string{"action": "dismiss", "ignore_reason": "误报"}); rec.Code != 200 {
		t.Fatalf("dismiss = %d", rec.Code)
	}
	if rec, b := doReqJSON(t, mux, http.MethodPost, base+"/proctor/alerts/a1/undo", admin, map[string]string{"restore_status": "ACKNOWLEDGED"}); rec.Code != 200 || b["status"] != "ACKNOWLEDGED" {
		t.Fatalf("undo restore = %d %v", rec.Code, b)
	}

	// 取消评奖资格：只记录 verdict_status，不置 disqualified
	if rec, _ := doReqJSON(t, mux, http.MethodPost, base+"/proctor/alerts/a1/verdict", admin, map[string]string{"penalty": "no_award", "reason": "使用外部资料"}); rec.Code != 200 {
		t.Fatalf("verdict = %d", rec.Code)
	}
	var disq int
	var vs string
	_ = db.QueryRow(`SELECT disqualified, verdict_status FROM teams WHERE id = 'T1'`).Scan(&disq, &vs)
	if disq != 0 || vs != "no_award" {
		t.Fatalf("no_award must keep score: disq=%d verdict=%s", disq, vs)
	}

	// 工单不能被重复接单
	if rec, _ := doReqJSON(t, mux, http.MethodPost, base+"/helpdesk/k1/accept", admin, nil); rec.Code != 200 {
		t.Fatalf("accept = %d", rec.Code)
	}
	if rec, _ := doReqJSON(t, mux, http.MethodPost, base+"/helpdesk/k1/accept", admin, nil); rec.Code != http.StatusConflict {
		t.Fatalf("second accept = %d", rec.Code)
	}

	// 备用座位上已有队伍 → 按正常机位显示，而不是“备用”
	seats, _, err := srv.computeSeatWall(cid, "all", map[string]int{})
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range seats {
		if s["seat_code"] == "302-001" && s["wall_state"] == "spare" {
			t.Fatalf("swapped team must not show as spare: %v", s)
		}
	}
}
