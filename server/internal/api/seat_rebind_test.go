package api

import "testing"

func TestSeatRebindMoveAndSwap(t *testing.T) {
	srv, mux := newTestAPIServer(t)
	db := srv.Store.DB
	for _, q := range []string{
		`INSERT INTO contests (id, name, created_at) VALUES ('cs', '换座杯', '')`,
		`INSERT INTO rooms (id, name) VALUES ('R', '一号')`,
		`INSERT INTO seats (id, room_id, seat_code) VALUES ('S1','R','A01'),('S2','R','A02'),('S3','R','A03')`,
		`INSERT INTO teams (id, contest_id, icpc_id, name) VALUES ('T1','cs','T1','甲'),('T2','cs','T2','乙')`,
		`INSERT INTO seat_assignments (contest_id, seat_id, team_id, assigned_at) VALUES ('cs','S1','T1',''),('cs','S2','T2','')`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(q, err)
		}
	}
	admin := srv.Store.AdminToken()
	seatOf := func(tid string) string {
		var s string
		_ = db.QueryRow(`SELECT seat_id FROM seat_assignments WHERE contest_id='cs' AND team_id=?`, tid).Scan(&s)
		return s
	}
	// 换到空机位（按机位号）
	if rec, body := doReqJSON(t, mux, "POST", "/api/v1/contests/cs/seats/rebind", admin, map[string]string{"team_id": "T1", "seat_code": "A03"}); rec.Code != 200 || body["result"] != "moved" {
		t.Fatalf("move %d %v", rec.Code, body)
	}
	if seatOf("T1") != "S3" {
		t.Fatalf("T1 at %s", seatOf("T1"))
	}
	// 目标被占：move 模式拒绝，默认互换
	if rec, _ := doReqJSON(t, mux, "POST", "/api/v1/contests/cs/seats/rebind", admin, map[string]string{"team_id": "T1", "seat_id": "S2", "mode": "move"}); rec.Code != 409 {
		t.Fatalf("move onto occupied = %d", rec.Code)
	}
	if rec, body := doReqJSON(t, mux, "POST", "/api/v1/contests/cs/seats/rebind", admin, map[string]string{"team_id": "T1", "seat_id": "S2"}); rec.Code != 200 || body["result"] != "swapped" {
		t.Fatalf("swap %d %v", rec.Code, body)
	}
	if seatOf("T1") != "S2" || seatOf("T2") != "S3" {
		t.Fatalf("after swap T1=%s T2=%s", seatOf("T1"), seatOf("T2"))
	}
}
