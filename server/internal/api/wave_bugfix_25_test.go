package api

import (
	"net/http"
	"testing"
	"time"
)

func TestBugfix25EndToEndSuite(t *testing.T) {
	srv, mux := newTestAPIServer(t)
	db := srv.Store.DB
	admin := srv.Store.AdminToken()
	cid := "c_bf25"
	now := time.Now().Format(time.RFC3339)

	exec := func(q string, args ...interface{}) {
		t.Helper()
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatalf("exec %q: %v", q, err)
		}
	}

	exec(`INSERT INTO contests (id, name, formal_name, exam_stage, penalty_minutes, start_time, duration_sec, freeze_duration_sec, thawed_at, created_at)
		VALUES (?, '真机联调赛', '2026 XCPC 真机联调锦标赛', 'RUNNING', 20, ?, 18000, 3600, ?, ?)`, cid, now, now, now)
	exec(`INSERT INTO problems (id, contest_id, label, name, ordinal, rgb) VALUES ('pa', ?, 'A', 'A题', 1, '#ef4444'), ('pb', ?, 'B', 'B题', 2, '#22c55e')`, cid, cid)

	// 1. Global Maintenance PIN (#2, #15)
	rec, _ := doReqJSON(t, mux, http.MethodPut, "/api/v1/system/maintenance-pin", admin, map[string]interface{}{
		"maintenance_pin": "654321",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("set global maintenance pin = %d %s", rec.Code, rec.Body.String())
	}
	rec, vBody := doReqJSON(t, mux, http.MethodPost, "/api/v1/proctor/verify-super-pass", "", map[string]interface{}{
		"password":   "654321",
		"contest_id": cid,
		"client_id":  "launcher_pc_01",
	})
	if rec.Code != http.StatusOK || vBody["verified"] != true {
		t.Fatalf("verify-super-pass = %d %v", rec.Code, vBody)
	}

	// 2. Rooms Enable/Disable, Optional Seat Prefix, IP Bindings, Spare Sync & Manual Seating (#3b, #6, #14, #16b)
	exec(`INSERT INTO rooms (id, name, floor_z, enabled) VALUES ('r_on', '301机房', 3, 1), ('r_off', '302停用机房', 3, 0)`)
	for i := 1; i <= 6; i++ {
		st := "normal"
		if i == 6 {
			st = "spare"
		}
		exec(`INSERT INTO seats (id, room_id, seat_code, row_idx, col_idx, pos_x, pos_y, status) VALUES (?, 'r_on', ?, 0, ?, ?, 0, ?)`,
			"s_on_"+string(rune('0'+i)), "00"+string(rune('0'+i)), i-1, float64((i-1)*110), st)
	}
	exec(`INSERT INTO seats (id, room_id, seat_code, row_idx, col_idx, pos_x, pos_y, status) VALUES ('s_off_1', 'r_off', '901', 0, 0, 0, 0, 'normal')`)

	// Disabled room should not appear in venueRoomList
	venueRooms := srv.venueRoomList(cid)
	if len(venueRooms) != 1 || venueRooms[0]["id"] != "r_on" {
		t.Fatalf("venueRoomList should exclude disabled room, got %v", venueRooms)
	}

	// Import & Export Seat-IP bindings (#16b)
	rec, bindImp := doReqJSON(t, mux, http.MethodPost, "/api/v1/rooms/r_on/bindings", admin, map[string]interface{}{
		"items": []map[string]string{
			{"seat_code": "001", "bound_ip": "10.10.1.11", "bound_mac": "AA:BB:CC:DD:EE:01"},
		},
	})
	if rec.Code != http.StatusOK || bindImp["updated"].(float64) != 1 {
		t.Fatalf("import bindings = %d %v", rec.Code, bindImp)
	}
	rec, _ = doReqJSON(t, mux, http.MethodGet, "/api/v1/rooms/r_on/bindings", admin, nil)
	if rec.Code != http.StatusOK || !contains(rec.Body.String(), "10.10.1.11") {
		t.Fatalf("export bindings = %d %s", rec.Code, rec.Body.String())
	}

	// Teams + Manual Seating (#14)
	exec(`INSERT INTO teams (id, contest_id, icpc_id, name, is_girl_team, is_freshman) VALUES
		('T1', ?, '001', '星海一队', 0, 0),
		('T2', ?, '002', '巾帼先锋', 1, 0),
		('T3', ?, '003', '萌新突击', 0, 1),
		('T4', ?, '004', '特别贡献者', 0, 0)`, cid, cid, cid, cid)

	rec, _ = doReqJSON(t, mux, http.MethodPost, "/api/v1/contests/"+cid+"/seats/manual", admin, map[string]interface{}{
		"action":  "assign",
		"seat_id": "s_on_1",
		"team_id": "T1",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("manual seat assign T1 = %d %s", rec.Code, rec.Body.String())
	}
	rec, _ = doReqJSON(t, mux, http.MethodPost, "/api/v1/contests/"+cid+"/seats/manual", admin, map[string]interface{}{
		"action":  "assign",
		"seat_id": "s_on_2",
		"team_id": "T2",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("manual seat assign T2 = %d %s", rec.Code, rec.Body.String())
	}
	rec, _ = doReqJSON(t, mux, http.MethodPost, "/api/v1/contests/"+cid+"/seats/manual", admin, map[string]interface{}{
		"action": "swap",
		"seat_a": "s_on_1",
		"seat_b": "s_on_2",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("manual seat swap = %d %s", rec.Code, rec.Body.String())
	}

	// 3. Policy Export / Import (#1, #7, #13, #17)
	rec, _ = doReqJSON(t, mux, http.MethodPost, "/api/v1/contests/"+cid+"/policy/import", admin, map[string]interface{}{
		"network_policy": map[string]interface{}{
			"enforce_mode":    "MANDATORY",
			"enforce_backend": "dual",
			"allowed_domains": []string{"oj.example.edu"},
			"dom_check": map[string]interface{}{
				"enabled":   true,
				"selectors": []string{".user-profile-name"},
			},
		},
		"client_ui_config": map[string]interface{}{
			"default_home_url": "https://oj.example.edu/contest/1",
			"enable_print":     true,
			"enable_helpdesk":  false,
		},
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("policy import = %d %s", rec.Code, rec.Body.String())
	}
	rec, _ = doReqJSON(t, mux, http.MethodGet, "/api/v1/contests/"+cid+"/policy/export", admin, nil)
	if rec.Code != http.StatusOK || !contains(rec.Body.String(), "oj.example.edu") || !contains(rec.Body.String(), ".user-profile-name") {
		t.Fatalf("policy export = %d %s", rec.Code, rec.Body.String())
	}

	// 4. Submissions, Big Screen Style & Highlight Replay (#19, #25)
	exec(`INSERT INTO submissions (id, contest_id, team_id, problem_id, language_id, submit_time, contest_time) VALUES
		('sub1', ?, 'T1', 'pa', 'cpp', ?, '0:08:00.000'),
		('sub2', ?, 'T1', 'pb', 'cpp', ?, '0:18:00.000'),
		('sub3', ?, 'T2', 'pa', 'cpp', ?, '0:25:00.000'),
		('sub4', ?, 'T3', 'pa', 'cpp', ?, '0:55:00.000')`, cid, now, cid, now, cid, now, cid, now)
	exec(`INSERT INTO judgements (id, contest_id, submission_id, judgement_type_id, start_time, start_contest_time, is_frozen) VALUES
		('j1', ?, 'sub1', 'AC', ?, '0:08:02.000', 0),
		('j2', ?, 'sub2', 'AC', ?, '0:18:02.000', 0),
		('j3', ?, 'sub3', 'AC', ?, '0:25:02.000', 0),
		('j4', ?, 'sub4', 'WA', ?, '0:55:02.000', 0)`, cid, now, cid, now, cid, now, cid, now)

	_, scCtrl := doReqJSON(t, mux, http.MethodGet, "/api/v1/contests/"+cid+"/screen-control", admin, nil)
	grps := scCtrl["groups"].([]interface{})
	gid := grps[0].(map[string]interface{})["id"].(string)
	hls := scCtrl["highlights"].([]interface{})
	if len(hls) == 0 {
		t.Fatalf("expected highlights in screen-control")
	}
	hlID := hls[0].(map[string]interface{})["id"].(string)

	rec, _ = doReqJSON(t, mux, http.MethodPut, "/api/v1/contests/"+cid+"/screen-groups/"+gid, admin, map[string]interface{}{
		"theme_style": "icpc_live",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("update screen theme_style = %d %s", rec.Code, rec.Body.String())
	}
	rec, _ = doReqJSON(t, mux, http.MethodPost, "/api/v1/contests/"+cid+"/screen-groups/action", admin, map[string]interface{}{
		"group_ids":    []string{gid},
		"action":       "replay_event",
		"highlight_id": hlID,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("replay_event = %d %s", rec.Code, rec.Body.String())
	}

	// 5. Hybrid Custom Awards (#8)
	hybridPool := map[string]interface{}{
		"id":   "pool_hyb_" + cid,
		"name": "混合发奖池",
		"rule": map[string]interface{}{
			"scheme":       "HYBRID",
			"mode":         "fixed",
			"quotas":       map[string]int{"t1": 1, "t2": 1, "t3": 0, "hm": 0},
			"require_ac":   true,
			"exclude_star": true,
			"specials": map[string]interface{}{
				"champion":   true,
				"runner_up":  true,
				"best_girl":  true,
				"most_ac":    true,
				"tenacity":   "last_ac",
				"first_solve": "per_problem",
			},
			"custom_items": []map[string]interface{}{
				{"id": "ci_sv", "enabled": true, "kind": "solve_threshold", "citation": "解题达标奖", "min_solved": 1, "exclude_tiered": false, "display_mode": "LIST"},
				{"id": "ci_mn", "enabled": true, "kind": "manual", "citation": "组委会特别提名奖", "team_ids": []string{"T4"}, "display_mode": "DETAIL"},
			},
		},
		"adjustments": []interface{}{},
	}
	rec, pubRes := doReqJSON(t, mux, http.MethodPost, "/api/v1/contests/"+cid+"/awards/publish", admin, map[string]interface{}{
		"pools":   []interface{}{hybridPool},
		"confirm": "发布",
	})
	if rec.Code != http.StatusOK || pubRes["published"] != true {
		t.Fatalf("hybrid awards publish = %d %v", rec.Code, pubRes)
	}
	var manualCit string
	_ = db.QueryRow(`SELECT citation FROM awards WHERE contest_id = ? AND id = 'ci-mn'`, cid).Scan(&manualCit)
	if manualCit != "组委会特别提名奖" {
		t.Fatalf("expected manual award in awards table, got %q", manualCit)
	}

	// 6. Team Photo Coverage & Public Photo Live (#9, #10)
	exec(`INSERT INTO team_photos (id, contest_id, team_id, room_id, seat_code, photo_url, tag, is_primary, photographer, created_at, status, is_public)
		VALUES ('pho_live_1', ?, 'T1', 'r_on', '002', '/assets/photos/c_bf25/p1.jpg', 'desk', 1, '摄影师A', ?, 'approved', 1)`, cid, now)
	rec, cov := doReqJSON(t, mux, http.MethodGet, "/api/v1/contests/"+cid+"/media/team-coverage", admin, nil)
	if rec.Code != http.StatusOK || cov["totals"].(map[string]interface{})["shot"].(float64) != 1 {
		t.Fatalf("team-coverage = %d %v", rec.Code, cov)
	}
	rec, _ = doReqJSON(t, mux, http.MethodPost, "/api/v1/contests/"+cid+"/media/photos/live", admin, map[string]interface{}{
		"photo_ids": []string{"pho_live_1"},
		"is_live":   true,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("publish photo live = %d %s", rec.Code, rec.Body.String())
	}
	rec, pubLive := doReqJSON(t, mux, http.MethodGet, "/api/v1/contests/"+cid+"/photo-live", "", nil)
	if rec.Code != http.StatusOK || pubLive["enabled"] != true || pubLive["total"].(float64) != 1 {
		t.Fatalf("public photo-live = %d %v", rec.Code, pubLive)
	}
}
