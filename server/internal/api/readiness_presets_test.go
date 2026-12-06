package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"xcpc-hub/server/internal/control"
)

// 就绪清单：考试机录屏（心跳 telemetry.video）与指令通道（刷新配置回执）两项检测。
func TestReadinessVideoAndCommandChannel(t *testing.T) {
	srv, mux := newTestAPIServer(t)
	if _, err := srv.Store.DB.Exec(`INSERT INTO contests (id, name, created_at) VALUES ('cr', 'R', '')`); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(mux)
	defer ts.Close()
	admin := srv.Store.AdminToken()

	call := func(method, path string) (int, map[string]interface{}) {
		req, _ := http.NewRequest(method, ts.URL+path, strings.NewReader("{}"))
		req.Header.Set("Authorization", "Bearer "+admin)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var out map[string]interface{}
		_ = json.NewDecoder(res.Body).Decode(&out)
		return res.StatusCode, out
	}
	item := func(key string) map[string]interface{} {
		t.Helper()
		c, out := call(http.MethodGet, "/api/v1/contests/cr/readiness")
		if c != http.StatusOK {
			t.Fatalf("readiness = %d", c)
		}
		for _, it := range out["items"].([]interface{}) {
			m := it.(map[string]interface{})
			if m["key"] == key {
				return m
			}
		}
		t.Fatalf("readiness 缺少 %s", key)
		return nil
	}

	if it := item("video"); it["status"] != "todo" {
		t.Fatalf("无在线考试机时录屏项应为 todo：%v", it)
	}
	if c, _ := call(http.MethodPost, "/api/v1/contests/cr/readiness/command-check"); c != http.StatusBadRequest {
		t.Fatalf("无在线考试机时检测应返回 400，实际 %d", c)
	}

	// 一台录屏正常、一台录屏进程已退出
	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http") + "/api/v1/control/ws"
	dial := func(id string, video string) *websocket.Conn {
		c, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
		if err != nil {
			t.Fatal(err)
		}
		hello, _ := json.Marshal(control.HelloPayload{
			ClientID: id, ClientType: "exam", Name: id, ContestID: "cr", RoomID: "R1",
			Telemetry: json.RawMessage(`{"video":` + video + `}`),
		})
		_ = c.WriteJSON(control.Frame{Ver: 1, MsgID: "h_" + id, Kind: "HELLO", Payload: hello})
		return c
	}
	good := dial("pc_ok", `{"recording":true,"last_segment_age_sec":3,"cache_sec":600}`)
	defer good.Close()
	bad := dial("pc_bad", `{"recording":false,"last_segment_age_sec":400,"error":"录屏进程已退出（代码 1）"}`)
	defer bad.Close()
	for deadline := time.Now().Add(2 * time.Second); len(srv.CtrlHub.OnlineSnapshot()) < 2 && time.Now().Before(deadline); {
		time.Sleep(15 * time.Millisecond)
	}
	it := item("video")
	if it["status"] != "warn" || !strings.Contains(it["summary"].(string), "pc_bad") || strings.Contains(it["summary"].(string), "pc_ok") {
		t.Fatalf("录屏项应只列出异常机器：%v", it)
	}

	if it := item("command_channel"); it["status"] != "todo" || it["action_api"] != "/readiness/command-check" {
		t.Fatalf("未检测时指令通道项：%v", it)
	}
	c, out := call(http.MethodPost, "/api/v1/contests/cr/readiness/command-check")
	if c != http.StatusOK || out["targets"].(float64) != 2 {
		t.Fatalf("command-check = %d %v", c, out)
	}
	cmdID := out["command_id"].(string)

	// 两台都先回“已送达”，只有一台回“已执行”
	reply := func(conn *websocket.Conn, execute bool) {
		t.Helper()
		_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
		for {
			var f control.Frame
			if err := conn.ReadJSON(&f); err != nil {
				t.Fatalf("read CMD: %v", err)
			}
			if f.MsgID != cmdID {
				continue
			}
			if f.Action != "REFRESH_CONFIG" {
				t.Fatalf("检测指令应为刷新配置：%+v", f)
			}
			break
		}
		_ = conn.WriteJSON(control.Frame{Kind: "COMMAND_ACK", MsgID: cmdID, Payload: json.RawMessage(`{"status":"DELIVERED"}`)})
		if execute {
			_ = conn.WriteJSON(control.Frame{Kind: "COMMAND_RESULT", MsgID: cmdID, Payload: json.RawMessage(`{"ok":true,"status":"EXECUTED"}`)})
		}
	}
	reply(good, true)
	reply(bad, false)
	var delivered, executed int
	for deadline := time.Now().Add(2 * time.Second); time.Now().Before(deadline); {
		_ = srv.Store.DB.QueryRow(`SELECT COALESCE(SUM(CASE WHEN status='DELIVERED' THEN 1 ELSE 0 END),0), COALESCE(SUM(CASE WHEN status='EXECUTED' THEN 1 ELSE 0 END),0) FROM command_receipts WHERE command_id=?`, cmdID).Scan(&delivered, &executed)
		if delivered == 1 && executed == 1 {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if delivered != 1 || executed != 1 {
		t.Fatalf("回执应为 1 台已送达、1 台已执行，实际 %d / %d", delivered, executed)
	}
	// 30 秒内仍有未完成的回执 → 检测中
	if it := item("command_channel"); it["status"] != "todo" || !strings.Contains(it["summary"].(string), "检测中") {
		t.Fatalf("检测进行中：%v", it)
	}
	// 超过 30 秒仍未执行 → 提示异常
	old := time.Now().Add(-time.Minute).Format(time.RFC3339)
	_, _ = srv.Store.DB.Exec(`UPDATE remote_commands SET created_at=? WHERE id=?`, old, cmdID)
	if it := item("command_channel"); it["status"] != "warn" || !strings.Contains(it["summary"].(string), "1 / 2 台已执行") {
		t.Fatalf("部分未执行应为 warn：%v", it)
	}
	// 全部执行 → 通过
	_ = bad.WriteJSON(control.Frame{Kind: "COMMAND_RESULT", MsgID: cmdID, Payload: json.RawMessage(`{"ok":true,"status":"EXECUTED"}`)})
	for deadline := time.Now().Add(2 * time.Second); time.Now().Before(deadline); {
		if item("command_channel")["status"] == "done" {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("全部执行后指令通道应通过：%v", item("command_channel"))
}

// 网络策略方案：保存、同名校验、切换到指定机房（写入该机房策略并记录版本）、删除。
func TestNetworkPolicyPresets(t *testing.T) {
	srv, mux := newTestAPIServer(t)
	if _, err := srv.Store.DB.Exec(`INSERT INTO contests (id, name, created_at) VALUES ('cp', 'P', '')`); err != nil {
		t.Fatal(err)
	}
	admin := srv.Store.AdminToken()
	call := func(method, path, body string) (int, map[string]interface{}, []interface{}) {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+admin)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		var obj map[string]interface{}
		var arr []interface{}
		_ = json.Unmarshal(rec.Body.Bytes(), &obj)
		_ = json.Unmarshal(rec.Body.Bytes(), &arr)
		return rec.Code, obj, arr
	}

	c, p, _ := call(http.MethodPost, "/api/v1/contests/cp/network-policy/presets",
		`{"name":"热身赛","enforce_mode":"audit_only","allowed_domains":["oj.example.com"," oj.example.com ","docs.example.com"]}`)
	if c != http.StatusOK || p["enforce_mode"] != "AUDIT_ONLY" || len(p["allowed_domains"].([]interface{})) != 2 {
		t.Fatalf("保存方案 = %d %v", c, p)
	}
	pid := p["id"].(string)
	if c, _, _ := call(http.MethodPost, "/api/v1/contests/cp/network-policy/presets", `{"name":"热身赛"}`); c != http.StatusConflict {
		t.Fatalf("同名方案应返回 409，实际 %d", c)
	}
	if c, _, _ := call(http.MethodPost, "/api/v1/contests/cp/network-policy/presets", `{"name":"x","enforce_mode":"OPEN"}`); c != http.StatusBadRequest {
		t.Fatalf("非法执行方式应返回 400，实际 %d", c)
	}
	if _, _, list := call(http.MethodGet, "/api/v1/contests/cp/network-policy/presets", ""); len(list) != 1 {
		t.Fatalf("方案列表 = %v", list)
	}

	c, res, _ := call(http.MethodPost, "/api/v1/contests/cp/network-policy/presets/"+pid+"/apply", `{"room_ids":["R2"]}`)
	if c != http.StatusOK {
		t.Fatalf("切换方案 = %d %v", c, res)
	}
	pol := srv.Proctor.GetNetworkPolicy("cp", "R2")
	if pol.EnforceMode != "AUDIT_ONLY" || len(pol.AllowedDomains) != 2 {
		t.Fatalf("R2 机房策略未切换：%+v", pol)
	}
	if global := srv.Proctor.GetNetworkPolicy("cp", ""); global.EnforceMode == "AUDIT_ONLY" {
		t.Fatalf("只切换 R2 时不应改动全部机房策略：%+v", global)
	}
	var hist int
	_ = srv.Store.DB.QueryRow(`SELECT COUNT(*) FROM policy_history WHERE contest_id='cp' AND room_id='R2' AND summary LIKE '%热身赛%'`).Scan(&hist)
	if hist != 1 {
		t.Fatalf("应记录一条版本历史，实际 %d", hist)
	}

	if c, _, _ := call(http.MethodDelete, "/api/v1/contests/cp/network-policy/presets/"+pid, ""); c != http.StatusOK {
		t.Fatalf("删除方案 = %d", c)
	}
	if c, _, _ := call(http.MethodPost, "/api/v1/contests/cp/network-policy/presets/"+pid+"/apply", `{}`); c != http.StatusNotFound {
		t.Fatalf("删除后切换应返回 404，实际 %d", c)
	}
}
