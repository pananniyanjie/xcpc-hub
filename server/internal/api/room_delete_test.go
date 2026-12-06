package api

import "testing"

func TestDeleteRoomUnbinds(t *testing.T) {
	srv, mux := newTestAPIServer(t)
	db := srv.Store.DB
	for _, q := range []string{
		`INSERT INTO contests (id, name, created_at) VALUES ('cd', '删除杯', '')`,
		`INSERT INTO rooms (id, name) VALUES ('RD', '待删机房')`,
		`INSERT INTO seats (id, room_id, seat_code) VALUES ('SD1', 'RD', 'A01')`,
		`INSERT INTO teams (id, contest_id, icpc_id, name) VALUES ('TD', 'cd', 'TD', '甲')`,
		`INSERT INTO seat_assignments (contest_id, seat_id, team_id, assigned_at) VALUES ('cd', 'SD1', 'TD', '')`,
		`INSERT INTO devices (client_id, client_type, room_id, seat_id, contest_id, status, last_seen_at) VALUES ('pcd', 'exam', 'RD', 'SD1', 'cd', 'online', '')`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(q, err)
		}
	}
	rec, body := doReqJSON(t, mux, "DELETE", "/api/v1/rooms/RD", srv.Store.AdminToken(), nil)
	if rec.Code != 200 {
		t.Fatalf("delete = %d %s", rec.Code, rec.Body.String())
	}
	if body["unseated"].(float64) != 1 || body["unbound_devices"].(float64) != 1 {
		t.Fatalf("body = %v", body)
	}
	var n int
	_ = db.QueryRow(`SELECT COUNT(*) FROM seat_assignments WHERE seat_id='SD1'`).Scan(&n)
	var room, seat string
	_ = db.QueryRow(`SELECT room_id, seat_id FROM devices WHERE client_id='pcd'`).Scan(&room, &seat)
	if n != 0 || room != "" || seat != "" {
		t.Fatalf("not unbound: assignments=%d device=%q/%q", n, room, seat)
	}
}
