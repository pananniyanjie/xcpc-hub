package api

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"
)

// 监考中心：机位墙只返回负责机房；队伍档案：题目、排名总数、发往本机的指令、标记，越权机房 403。
func TestProctorSeatScopeAndDossierExtras(t *testing.T) {
	srv, mux := newTestAPIServer(t)
	db := srv.Store.DB
	cid := "c_pd"
	now := time.Now()
	exec := func(q string, args ...interface{}) {
		t.Helper()
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatalf("exec %q: %v", q, err)
		}
	}
	exec(`INSERT INTO contests (id, name, exam_stage, start_time, duration_sec, created_at) VALUES (?, 'PD Cup', 'RUNNING', ?, 18000, ?)`,
		cid, now.Add(-time.Hour).Format(time.RFC3339), now.Format(time.RFC3339))
	exec(`INSERT INTO rooms (id, name) VALUES ('r1', '302'), ('r2', '303')`)
	exec(`INSERT INTO seats (id, room_id, seat_code, status) VALUES ('s1','r1','302-001','normal'), ('s2','r2','303-001','normal'), ('s3','r1','302-002','spare')`)
	exec(`INSERT INTO teams (id, contest_id, icpc_id, name) VALUES ('T1', ?, 'T001', '星辰大海'), ('T2', ?, 'T002', '二队')`, cid, cid)
	exec(`INSERT INTO seat_assignments (contest_id, seat_id, team_id, assigned_at) VALUES (?, 's1', 'T1', ?), (?, 's2', 'T2', ?)`, cid, now.Format(time.RFC3339), cid, now.Format(time.RFC3339))
	exec(`INSERT INTO devices (client_id, client_type, room_id, seat_id, contest_id, status, last_seen_at) VALUES ('d1','exam','r1','s1',?,'online',?)`, cid, now.Format(time.RFC3339))
	exec(`INSERT INTO problems (id, contest_id, label, name, ordinal, rgb) VALUES ('pa', ?, 'A', '签到', 1, '#ff0000'), ('pb', ?, 'B', '难题', 2, '#00ff00')`, cid, cid)

	seedStaffAccount(t, srv.Store, "uP", "proctor302", "tok_p302", "role_proctor", cid, []string{"r1"})

	// 机位墙：按负责范围返回全部机房（只有 302）的机位；带 online 字段
	rec, body := doReqJSON(t, mux, http.MethodGet, "/api/v1/contests/"+cid+"/seat-states", "tok_p302", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("seat-states %d: %s", rec.Code, rec.Body)
	}
	seats, _ := body["seats"].([]interface{})
	if len(seats) != 2 {
		t.Fatalf("expected 2 seats in r1, got %d: %v", len(seats), seats)
	}
	for _, x := range seats {
		m := x.(map[string]interface{})
		if m["room_id"] != "r1" {
			t.Fatalf("out-of-scope seat leaked: %v", m)
		}
		if m["seat_code"] == "302-001" && m["online"] != true {
			t.Fatalf("302-001 should be online: %v", m)
		}
	}

	// 指令记录 → 档案“工单与沟通”
	exec(`INSERT INTO remote_commands (id, contest_id, scope_type, scope_target, action, payload_json, issued_by, expires_at, created_at)
		VALUES ('cmd1', ?, 'CLIENT', 'd1', 'SEND_MESSAGE', '{"content":"请保持安静"}', '赵敏', ?, ?)`, cid, now.Add(time.Hour).Format(time.RFC3339), now.Format(time.RFC3339))
	exec(`INSERT INTO command_receipts (command_id, client_id, status, updated_at) VALUES ('cmd1', 'd1', 'EXECUTED', ?)`, now.Format(time.RFC3339))
	if rec, _ := doReqJSON(t, mux, http.MethodPost, "/api/v1/contests/"+cid+"/teams/T1/notes", srv.Store.AdminToken(), map[string]interface{}{"content": "巡场核实", "offset_sec": 60}); rec.Code != http.StatusOK {
		t.Fatalf("note %d: %s", rec.Code, rec.Body)
	}

	rec, _ = doReqJSON(t, mux, http.MethodGet, "/api/v1/contests/"+cid+"/teams/T1/dossier", "tok_p302", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("dossier %d: %s", rec.Code, rec.Body)
	}
	var d struct {
		Team struct {
			ICPC string `json:"icpc_id"`
		} `json:"team"`
		Score struct {
			TeamCount int `json:"team_count"`
		} `json:"score"`
		Problems []struct {
			Label string `json:"label"`
			RGB   string `json:"rgb"`
		} `json:"problems"`
		Commands []struct {
			Action string                 `json:"action"`
			Status string                 `json:"status"`
			Params map[string]interface{} `json:"params"`
		} `json:"commands"`
		Notes []struct {
			Content string `json:"content"`
		} `json:"notes"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &d)
	if d.Team.ICPC != "T001" || d.Score.TeamCount != 2 || len(d.Problems) != 2 || d.Problems[0].RGB != "#ff0000" {
		t.Fatalf("dossier basics: %+v", d)
	}
	if len(d.Commands) != 1 || d.Commands[0].Status != "EXECUTED" || d.Commands[0].Params["content"] != "请保持安静" {
		t.Fatalf("dossier commands: %+v", d.Commands)
	}
	if len(d.Notes) != 1 || d.Notes[0].Content != "巡场核实" {
		t.Fatalf("dossier notes: %+v", d.Notes)
	}

	// 303 的队伍：档案与时间线都 403
	for _, p := range []string{"/dossier", "/timeline"} {
		if rec, _ := doReqJSON(t, mux, http.MethodGet, "/api/v1/contests/"+cid+"/teams/T2"+p, "tok_p302", nil); rec.Code != http.StatusForbidden {
			t.Fatalf("out-of-room %s = %d", p, rec.Code)
		}
	}
}
