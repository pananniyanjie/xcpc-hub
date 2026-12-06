package api

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"
)

func TestBroadcastP4(t *testing.T) {
	srv, mux := newTestAPIServer(t)
	db := srv.Store.DB
	admin := srv.Store.AdminToken()
	cid := "c_bc"
	now := time.Now().Format(time.RFC3339)
	for _, q := range []string{
		`INSERT INTO contests (id, name, created_at) VALUES ('c_bc', '广播杯', '` + now + `')`,
		`INSERT INTO rooms (id, name) VALUES ('rA', '302'), ('rB', '303')`,
		`INSERT INTO seats (id, room_id, seat_code) VALUES ('sA1', 'rA', '302-01'), ('sA2', 'rA', '302-02'), ('sB1', 'rB', '303-01')`,
		`INSERT INTO teams (id, contest_id, icpc_id, name) VALUES ('T1', 'c_bc', 'T1', '一队'), ('T2', 'c_bc', 'T2', '二队'), ('T3', 'c_bc', 'T3', '三队')`,
		`INSERT INTO seat_assignments (contest_id, seat_id, team_id, assigned_at) VALUES ('c_bc', 'sA1', 'T1', '` + now + `'), ('c_bc', 'sA2', 'T2', '` + now + `'), ('c_bc', 'sB1', 'T3', '` + now + `')`,
		`INSERT INTO problems (id, contest_id, label, name, ordinal) VALUES ('pC', 'c_bc', 'C', 'c', 3)`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	// 题目澄清必须关联题目；标题默认“题目 C 澄清”
	rec, _ := doReqJSON(t, mux, http.MethodPost, "/api/v1/contests/"+cid+"/broadcasts", admin, map[string]any{"type": "clarification", "content": "数据范围更正"})
	if rec.Code != 400 {
		t.Fatalf("clarification without problem = %d", rec.Code)
	}
	rec, b := doReqJSON(t, mux, http.MethodPost, "/api/v1/contests/"+cid+"/broadcasts", admin, map[string]any{"type": "clarification", "problem_id": "pC", "level": "URGENT", "content": "数据范围更正", "screen": true})
	if rec.Code != 200 {
		t.Fatalf("create = %d %s", rec.Code, rec.Body.String())
	}
	allID := b["id"].(string)
	// 指定机房
	_, b = doReqJSON(t, mux, http.MethodPost, "/api/v1/contests/"+cid+"/broadcasts", admin, map[string]any{"scope": "rooms", "room_ids": []string{"rB"}, "content": "303 午餐"})
	roomID := b["id"].(string)

	// 回执：T1 送达并确认，T2 只送达
	doReqJSON(t, mux, http.MethodPost, "/api/v1/contests/"+cid+"/broadcasts/"+allID+"/ack", "", map[string]string{"client_id": "pc1", "team_id": "T1", "stage": "delivered"})
	doReqJSON(t, mux, http.MethodPost, "/api/v1/contests/"+cid+"/broadcasts/"+allID+"/ack", "", map[string]string{"client_id": "pc1", "team_id": "T1"})
	doReqJSON(t, mux, http.MethodPost, "/api/v1/contests/"+cid+"/broadcasts/"+allID+"/ack", "", map[string]string{"client_id": "pc2", "team_id": "T2", "stage": "delivered"})

	rec, _ = doReqJSON(t, mux, http.MethodGet, "/api/v1/contests/"+cid+"/broadcasts", admin, nil)
	var list []map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	byID := map[string]map[string]any{}
	for _, x := range list {
		byID[x["id"].(string)] = x
	}
	a := byID[allID]
	if a["title"] != "题目 C 澄清" || a["target_count"].(float64) != 3 || a["delivered_count"].(float64) != 2 || a["acked_count"].(float64) != 1 || a["screen"] != true {
		t.Fatalf("all broadcast = %v", a)
	}
	if r := byID[roomID]; r["target_count"].(float64) != 1 || r["scope"] != "rooms" {
		t.Fatalf("room broadcast = %v", r)
	}
	_, b = doReqJSON(t, mux, http.MethodGet, "/api/v1/contests/"+cid+"/broadcasts/"+allID+"/receipts", admin, nil)
	items := b["items"].([]any)
	if len(items) != 3 || items[0].(map[string]any)["status"] != "acked" || items[2].(map[string]any)["status"] != "pending" {
		t.Fatalf("receipts = %v", items)
	}
	// 机房广播不出现在公众门户
	var n int
	_ = db.QueryRow(`SELECT COUNT(*) FROM broadcasts WHERE contest_id = ? AND COALESCE(room_id,'') = '' AND COALESCE(target_rooms,'[]') IN ('[]','') AND COALESCE(target_teams,'[]') IN ('[]','')`, cid).Scan(&n)
	if n != 1 {
		t.Fatalf("public broadcasts = %d", n)
	}
}
