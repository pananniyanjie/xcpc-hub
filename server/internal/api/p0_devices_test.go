package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// 设备管理页：看板带队伍/机房、版本落后与网络策略状态、详情、CSV 导出。
func TestDeviceBoardDetailExport(t *testing.T) {
	srv, mux := newTestAPIServer(t)
	db := srv.Store.DB
	cid := "c_dv"
	now := time.Now().Format(time.RFC3339)
	exec := func(q string, args ...interface{}) {
		t.Helper()
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatalf("exec %q: %v", q, err)
		}
	}
	exec(`INSERT INTO contests (id, name, exam_stage, created_at) VALUES (?, 'DV Cup', 'RUNNING', ?)`, cid, now)
	exec(`INSERT INTO rooms (id, name) VALUES ('r1', '实训楼 302')`)
	exec(`INSERT INTO seats (id, room_id, seat_code) VALUES ('s1', 'r1', '302-017'), ('s2', 'r1', '302-018')`)
	exec(`INSERT INTO teams (id, contest_id, icpc_id, name, department_name) VALUES ('T1', ?, 'T1', '星辰大海', '浙江工业大学')`, cid)
	exec(`INSERT INTO seat_assignments (contest_id, seat_id, team_id, assigned_at) VALUES (?, 's1', 'T1', ?)`, cid, now)
	exec(`INSERT INTO devices (client_id, client_type, room_id, seat_id, contest_id, version, status, telemetry_json, last_seen_at) VALUES
		('d1','exam','r1','s1',?,'2.3.1','online','{"firewall_enforced":true,"network_policy_version":1,"network_blocked_count":4}',?),
		('d2','exam','r1','s2',?,'2.2.8','online','{"firewall_enforced":false}',?)`, cid, now, cid, now)

	call := func(path string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Header.Set("Authorization", "Bearer "+srv.Store.AdminToken())
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}
	base := "/api/v1/contests/" + cid

	rec := call(base + "/devices/board")
	if rec.Code != 200 {
		t.Fatalf("board %d: %s", rec.Code, rec.Body)
	}
	var board struct {
		Devices []deviceRow `json:"devices"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &board)
	if len(board.Devices) != 2 {
		t.Fatalf("devices: %+v", board.Devices)
	}
	byID := map[string]deviceRow{}
	for _, d := range board.Devices {
		byID[d.ClientID] = d
	}
	d1, d2 := byID["d1"], byID["d2"]
	if d1.TeamName != "星辰大海" || d1.RoomName != "实训楼 302" || d1.SeatCode != "302-017" || d1.Outdated || d1.PolicyState != "applied" || d1.BlockedCount != 4 {
		t.Fatalf("d1 unexpected: %+v", d1)
	}
	if !d2.Outdated || d2.PolicyState != "off" {
		t.Fatalf("d2 unexpected: %+v", d2)
	}

	rec = call(base + "/devices/d1")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"recent_commands"`) {
		t.Fatalf("detail %d: %s", rec.Code, rec.Body)
	}
	if rec := call(base + "/devices/nope"); rec.Code != 404 {
		t.Fatalf("missing detail = %d", rec.Code)
	}

	rec = call(base + "/devices.csv?ids=d2")
	body := rec.Body.String()
	if rec.Code != 200 || !strings.Contains(body, "302-018") || strings.Contains(body, "302-017") || !strings.Contains(body, "未生效") {
		t.Fatalf("csv %d: %s", rec.Code, body)
	}
}

func TestCompareVersion(t *testing.T) {
	if compareVersion("2.10.0", "2.9.1") <= 0 || compareVersion("2.3.1", "2.3.1") != 0 || compareVersion("1.0", "1.0.1") >= 0 {
		t.Fatal("compareVersion wrong")
	}
}
