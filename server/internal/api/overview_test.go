package api

import (
	"encoding/json"
	"net/http/httptest"
	"testing"
	"time"
)

// 赛况总览接口：机房卡逐机位状态、离线考试机待办、未到名单、侧栏计数、评测同步状态（05 §1.1）。
func TestContestOverviewRoomSeatsOfflineTodoAndCounts(t *testing.T) {
	srv, mux := newTestAPIServer(t)
	db := srv.Store.DB
	cid := "c_ov"
	now := time.Now()
	stale := now.Add(-3 * time.Minute).Format(time.RFC3339)
	fresh := now.Format(time.RFC3339)

	mustExec := func(q string, args ...interface{}) {
		t.Helper()
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatalf("exec %q: %v", q, err)
		}
	}
	mustExec(`INSERT INTO contests (id, name, exam_stage, start_time, duration_sec, freeze_duration_sec, created_at) VALUES (?, 'OV Cup', 'RUNNING', ?, 18000, 3600, ?)`, cid, fresh, fresh)
	mustExec(`INSERT INTO rooms (id, name) VALUES ('r1', '实训楼 302')`)
	mustExec(`INSERT INTO seats (id, room_id, seat_code, row_idx, col_idx, status) VALUES
		('s1','r1','302-001',1,1,'normal'), ('s2','r1','302-002',1,2,'normal'), ('s3','r1','302-003',1,3,'normal')`)
	mustExec(`INSERT INTO teams (id, contest_id, icpc_id, name, checkin_stage) VALUES
		('T1', ?, 'T1', 'Alpha', 'RUNNING'), ('T2', ?, 'T2', 'Beta', 'RUNNING'), ('T3', ?, 'T3', 'Gamma', 'PRE_LOCKED')`, cid, cid, cid)
	mustExec(`INSERT INTO seat_assignments (contest_id, seat_id, team_id, assigned_at) VALUES
		(?, 's1', 'T1', ?), (?, 's2', 'T2', ?), (?, 's3', 'T3', ?)`, cid, fresh, cid, fresh, cid, fresh)
	mustExec(`INSERT INTO devices (client_id, client_type, room_id, seat_id, contest_id, status, last_seen_at) VALUES
		('d1','exam','r1','s1',?,'online',?), ('d2','exam','r1','s2',?,'offline',?)`, cid, fresh, cid, stale)
	mustExec(`INSERT INTO proctor_alerts (id, contest_id, room_id, seat_code, team_id, severity, alert_type, title, status, created_at, updated_at)
		VALUES ('a1', ?, 'r1', '302-001', 'T1', 'CRITICAL', 'REMOTE_LOGIN', '远程登录', 'OPEN', ?, ?)`, cid, fresh, fresh)

	req := httptest.NewRequest("GET", "/api/v1/contests/"+cid+"/overview", nil)
	req.Header.Set("Authorization", "Bearer "+srv.Store.AdminToken())
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("overview expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var body struct {
		Metrics     map[string]float64       `json:"metrics"`
		AbsentSeats []string                 `json:"absent_seats"`
		Upstream    map[string]interface{}   `json:"upstream"`
		Todos       []map[string]interface{} `json:"todos"`
		Rooms       []struct {
			Seats []struct {
				SeatCode string `json:"seat_code"`
				State    string `json:"state"`
			} `json:"seats"`
		} `json:"rooms"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}

	if body.Metrics["open_alerts"] != 1 {
		t.Errorf("open_alerts = %v, want 1", body.Metrics["open_alerts"])
	}
	if len(body.AbsentSeats) != 1 || body.AbsentSeats[0] != "302-003" {
		t.Errorf("absent_seats = %v, want [302-003]", body.AbsentSeats)
	}
	if body.Upstream["type"] == nil {
		t.Errorf("upstream.type missing: %v", body.Upstream)
	}

	if len(body.Rooms) != 1 || len(body.Rooms[0].Seats) != 3 {
		t.Fatalf("expected 1 room with 3 seat states, got %+v", body.Rooms)
	}
	states := map[string]string{}
	for _, s := range body.Rooms[0].Seats {
		states[s.SeatCode] = s.State
	}
	if states["302-001"] != "danger" {
		t.Errorf("302-001 with open critical alert should be danger, got %q", states["302-001"])
	}
	if states["302-002"] != "offline" {
		t.Errorf("302-002 with stale offline device should be offline, got %q", states["302-002"])
	}

	foundOffline := false
	for _, td := range body.Todos {
		if td["kind"] == "device" {
			foundOffline = true
			if td["detail"] == nil || td["detail"] == "" {
				t.Errorf("offline device todo should list seat codes, got %v", td)
			}
		}
	}
	if !foundOffline {
		t.Errorf("expected an offline-device todo, got %v", body.Todos)
	}
}
