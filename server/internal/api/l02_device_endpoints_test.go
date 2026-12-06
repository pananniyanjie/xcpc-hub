package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// L-02 / B-04：代码打印、学习样本、离线告警补传必须有身份，设备凭据只在所属赛事有效。
func TestDeviceEndpointsRequireContestCredential(t *testing.T) {
	srv, mux := newTestAPIServer(t)
	now := time.Now().Format(time.RFC3339)
	db := srv.Store.DB
	mustExec := func(q string, a ...any) {
		t.Helper()
		if _, err := db.Exec(q, a...); err != nil {
			t.Fatal(err)
		}
	}
	mustExec(`INSERT INTO contests (id, name, created_at) VALUES ('ca', 'A', ''), ('cb', 'B', '')`)
	mustExec(`INSERT INTO teams (id, contest_id, icpc_id, name) VALUES ('t1', 'ca', 't1', 'T1'), ('t2', 'ca', 't2', 'T2')`)
	mustExec(`INSERT INTO seats (id, room_id, seat_code) VALUES ('s1', 'R1', 'R1-01')`)
	mustExec(`INSERT INTO seat_assignments (contest_id, seat_id, team_id, device_id, assigned_at) VALUES ('ca', 's1', 't1', 'pc1', ?)`, now)
	mustExec(`INSERT INTO devices (client_id, client_type, room_id, seat_id, contest_id, last_seen_at) VALUES ('pc1', 'exam', 'R1', 's1', 'ca', ?)`, now)
	tok := srv.issueDeviceToken("pc1", "ca")

	post := func(path, token string, body any) int {
		b, _ := json.Marshal(body)
		req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(b))
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.Header.Set("X-Device-Token", token)
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec.Code
	}

	// 代码打印
	print := map[string]any{"team_id": "t2", "filename": "a.cpp", "language": "C++", "source_code": "int main(){}"}
	if c := post("/api/v1/contests/ca/prints", "", print); c != 401 {
		t.Fatalf("匿名提交打印 = %d，应为 401", c)
	}
	print["client_id"] = "pc1"
	if c := post("/api/v1/contests/ca/prints", "dvt_bad", print); c != 401 {
		t.Fatalf("错误凭据提交打印 = %d", c)
	}
	if c := post("/api/v1/contests/ca/prints", tok, print); c != 403 {
		t.Fatalf("冒用其他队伍提交打印 = %d，应为 403", c)
	}
	if c := post("/api/v1/contests/cb/prints", tok, print); c != 401 {
		t.Fatalf("在其他赛事使用凭据 = %d，应为 401", c)
	}
	delete(print, "team_id")
	if c := post("/api/v1/contests/ca/prints", tok, print); c == 401 || c == 403 {
		t.Fatalf("本机队伍提交打印被拒绝 = %d", c)
	}

	// 学习样本
	learn := map[string]any{"room_id": "R9", "items": []map[string]any{{"category": "WEB", "fingerprint": "x.com", "display_value": "x.com"}}}
	if c := post("/api/v1/contests/ca/learning/samples", "", learn); c != 401 {
		t.Fatalf("匿名上报学习样本 = %d", c)
	}
	learn["client_id"] = "pc1"
	if c := post("/api/v1/contests/ca/learning/samples", tok, learn); c != 200 {
		t.Fatalf("考试机上报学习样本 = %d", c)
	}
	var room string
	_ = db.QueryRow(`SELECT COALESCE(room_id,'') FROM learning_samples WHERE contest_id='ca' LIMIT 1`).Scan(&room)
	if room != "" && room != "R1" {
		t.Fatalf("学习样本机房应以设备登记为准，得到 %q", room)
	}

	// 离线告警补传：队伍、机位以服务器记录为准
	flush := map[string]any{"client_id": "pc1", "team_id": "t2", "room_id": "R9", "seat_code": "X",
		"items": []map[string]any{{"event_key": "k1", "alert_type": "NETWORK_POLICY_BLOCKED", "severity": "HIGH", "title": "x"}}}
	if c := post("/api/v1/contests/ca/proctor/offline-flush", "", flush); c != 401 {
		t.Fatalf("无凭据补传告警 = %d", c)
	}
	if c := post("/api/v1/contests/cb/proctor/offline-flush", tok, flush); c != 401 {
		t.Fatalf("其他赛事补传告警 = %d", c)
	}
	if c := post("/api/v1/contests/ca/proctor/offline-flush", tok, flush); c != 200 {
		t.Fatalf("本机补传告警 = %d", c)
	}
	var team string
	_ = db.QueryRow(`SELECT COALESCE(team_id,'') FROM proctor_alerts WHERE contest_id='ca' ORDER BY rowid DESC LIMIT 1`).Scan(&team)
	if team != "t1" {
		t.Fatalf("补传告警的队伍应为本机机位上的 t1，得到 %q", team)
	}
}
