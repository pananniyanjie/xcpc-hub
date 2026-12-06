package control

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"xcpc-hub/server/internal/bus"
	"xcpc-hub/server/internal/storage"
)

func TestControlWSProtocolScopesAckAndDisconnect(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "control.db")
	st, err := storage.Open("sqlite", dbPath, "admin", "admin123")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer st.Close()

	eb := bus.NewEventBus()
	hub := NewHub(st, eb)

	var eventReceived int32
	hub.SetEventHandler(func(client HelloPayload, frame Frame) {
		if client.ClientID == "pc_302_01" && frame.Kind == "EVENT" {
			atomic.AddInt32(&eventReceived, 1)
		}
	})

	srv := httptest.NewServer(http.HandlerFunc(hub.ServeWS))
	defer srv.Close()
	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http")

	dialAndHello := func(info HelloPayload) *websocket.Conn {
		c, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
		if err != nil {
			t.Fatalf("dial ws: %v", err)
		}
		payload, _ := json.Marshal(info)
		if err := c.WriteJSON(Frame{Ver: 1, MsgID: "m_hello_" + info.ClientID, Kind: "HELLO", Payload: payload, TS: time.Now().UnixMilli()}); err != nil {
			t.Fatalf("write hello: %v", err)
		}
		return c
	}

	c302 := dialAndHello(HelloPayload{
		ClientID: "pc_302_01", ClientType: "exam", Name: "302-01",
		RoomID: "room_302", ContestID: "c2026", IPAddr: "10.30.2.11",
	})
	defer c302.Close()

	c303 := dialAndHello(HelloPayload{
		ClientID: "pc_303_01", ClientType: "exam", Name: "303-01",
		RoomID: "room_303", ContestID: "c2026", IPAddr: "10.30.3.11",
	})
	defer c303.Close()

	// Wait until both clients are registered
	deadline := time.Now().Add(2 * time.Second)
	for len(hub.OnlineSnapshot()) < 2 && time.Now().Before(deadline) {
		time.Sleep(15 * time.Millisecond)
	}
	if got := len(hub.OnlineSnapshot()); got != 2 {
		t.Fatalf("expected 2 online clients, got %d", got)
	}

	// 1. Room-scoped command to room_302 must ONLY reach pc_302_01
	cmdID, sent := hub.DispatchCommand("c2026", Scope{Type: "ROOM", Target: "room_302"}, "SHOW_NOTICE", map[string]string{"text": "Hello 302"}, "admin")
	if sent != 1 || cmdID == "" {
		t.Fatalf("expected room_302 command to target 1 client, got sent=%d cmdID=%q", sent, cmdID)
	}
	_ = c302.SetReadDeadline(time.Now().Add(2 * time.Second))
	var recv Frame
	if err := c302.ReadJSON(&recv); err != nil {
		t.Fatalf("pc_302_01 read CMD failed: %v", err)
	}
	if recv.Kind != "CMD" || recv.Action != "SHOW_NOTICE" || recv.MsgID != cmdID {
		t.Fatalf("unexpected CMD frame on pc_302_01: %+v", recv)
	}

	// 2. Client-scoped command to pc_303_01 reaches pc_303_01 as its VERY FIRST frame (proving room_302 cmd never leaked to it)
	cmd303, sent303 := hub.DispatchCommand("c2026", Scope{Type: "CLIENT", Target: "pc_303_01"}, "PING", nil, "admin")
	if sent303 != 1 {
		t.Fatalf("expected client-scoped command sent=1, got %d", sent303)
	}
	var stray Frame
	_ = c303.SetReadDeadline(time.Now().Add(2 * time.Second))
	if err := c303.ReadJSON(&stray); err != nil || stray.MsgID != cmd303 || stray.Action != "PING" {
		t.Fatalf("pc_303_01 expected first CMD to be %s (PING), got err=%v frame=%+v", cmd303, err, stray)
	}

	// 3. Send ACK, TELEMETRY, and EVENT from pc_302_01
	ackPayload, _ := json.Marshal(map[string]interface{}{"cmd_id": cmdID, "ok": true})
	_ = c302.WriteJSON(Frame{Ver: 1, MsgID: cmdID, Kind: "ACK", Payload: ackPayload, TS: time.Now().UnixMilli()})
	_ = c302.WriteJSON(Frame{Ver: 1, MsgID: "m_tele", Kind: "TELEMETRY", Payload: json.RawMessage(`{"cpu":12}`), TS: time.Now().UnixMilli()})
	_ = c302.WriteJSON(Frame{Ver: 1, MsgID: "m_ev", Kind: "EVENT", Action: "USB_INSERT", Payload: json.RawMessage(`{"dev":"disk"}`), TS: time.Now().UnixMilli()})

	deadline = time.Now().Add(2 * time.Second)
	for atomic.LoadInt32(&eventReceived) == 0 && time.Now().Before(deadline) {
		time.Sleep(15 * time.Millisecond)
	}
	if atomic.LoadInt32(&eventReceived) != 1 {
		t.Fatalf("expected EVENT handler to be invoked once")
	}

	// A retry keeps the original receipt ID through delivery, failure, and final acknowledgement.
	targets := []CommandTarget{{ClientID: "pc_302_01", ClientType: "exam", RoomID: "room_302", ContestID: "c2026"}}
	batchID, online, _, err := hub.DispatchBatchCommand("c2026", targets, "REFRESH_CONFIG", nil, false, "staff")
	if err != nil || online != 1 {
		t.Fatalf("batch send: %d %v", online, err)
	}
	receiveAndReply := func(body, want string) {
		t.Helper()
		var cmd Frame
		c302.SetReadDeadline(time.Now().Add(2 * time.Second))
		if err := c302.ReadJSON(&cmd); err != nil || cmd.MsgID != batchID {
			t.Fatalf("batch delivery: %+v %v", cmd, err)
		}
		if err := c302.WriteJSON(Frame{Kind: "COMMAND_RESULT", MsgID: cmd.MsgID, Payload: json.RawMessage(body)}); err != nil {
			t.Fatal(err)
		}
		var status string
		for deadline := time.Now().Add(2 * time.Second); time.Now().Before(deadline); {
			if err := st.DB.QueryRow(`SELECT status FROM command_receipts WHERE command_id=? AND client_id=?`, batchID, targets[0].ClientID).Scan(&status); err != nil {
				t.Fatal(err)
			}
			if status == want {
				return
			}
			time.Sleep(time.Millisecond * 10)
		}
		t.Fatalf("receipt status %q, want %q", status, want)
	}
	receiveAndReply(`{"ok":false,"error":"配置同步失败"}`, "FAILED")
	retried, online, err := hub.RetryBatchCommand(batchID, "REFRESH_CONFIG", nil, targets)
	if err != nil || retried != 1 || online != 1 {
		t.Fatalf("retry: %d %d %v", retried, online, err)
	}
	receiveAndReply(`{"ok":true,"status":"EXECUTED"}`, "EXECUTED")

	// 已发出 → 已送达 → 已执行；迟到的“已送达”不能覆盖最终结果
	cmd2, online2, _, err := hub.DispatchBatchCommand("c2026", targets, "LOCK_SCREEN", nil, false, "staff")
	if err != nil || online2 != 1 {
		t.Fatalf("batch send 2: %d %v", online2, err)
	}
	waitStatus := func(want string) {
		t.Helper()
		var status string
		for deadline := time.Now().Add(2 * time.Second); time.Now().Before(deadline); {
			_ = st.DB.QueryRow(`SELECT status FROM command_receipts WHERE command_id=? AND client_id=?`, cmd2, targets[0].ClientID).Scan(&status)
			if status == want {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatalf("receipt status %q, want %q", status, want)
	}
	var got2 Frame
	c302.SetReadDeadline(time.Now().Add(2 * time.Second))
	if err := c302.ReadJSON(&got2); err != nil || got2.MsgID != cmd2 {
		t.Fatalf("batch delivery 2: %+v %v", got2, err)
	}
	waitStatus("SENT")
	_ = c302.WriteJSON(Frame{Kind: "COMMAND_ACK", MsgID: cmd2, Payload: json.RawMessage(`{"status":"DELIVERED"}`)})
	waitStatus("DELIVERED")
	_ = c302.WriteJSON(Frame{Kind: "COMMAND_RESULT", MsgID: cmd2, Payload: json.RawMessage(`{"ok":true,"status":"EXECUTED","message":"已锁屏"}`)})
	waitStatus("EXECUTED")
	_ = c302.WriteJSON(Frame{Kind: "COMMAND_ACK", MsgID: cmd2, Payload: json.RawMessage(`{"status":"DELIVERED"}`)})
	time.Sleep(150 * time.Millisecond)
	waitStatus("EXECUTED")

	// 4. Close pc_302_01 and verify offline state & room count drop to 0
	_ = c302.Close()
	deadline = time.Now().Add(2 * time.Second)
	for hub.OnlineCountByRoom("room_302") > 0 && time.Now().Before(deadline) {
		time.Sleep(15 * time.Millisecond)
	}
	if hub.OnlineCountByRoom("room_302") != 0 {
		t.Fatalf("expected room_302 online count 0 after disconnect")
	}
}

func TestCommandResultStates(t *testing.T) {
	for _, tc := range []struct{ payload, status, message string }{
		{`{"ok":false,"status":"FAILED","error":"未执行"}`, "FAILED", "未执行"},
		{`{"ok":true,"ignored":true}`, "FAILED", "客户端不支持此指令"},
		{`{"status":"SENT","ok":true}`, "SENT", ""},
		{`{}`, "SENT", ""},
		{`{"ok":true,"status":"EXECUTED"}`, "EXECUTED", ""},
		{`{"status":"DELIVERED"}`, "DELIVERED", "客户端已收到，正在执行"},
	} {
		status, message := commandResult(json.RawMessage(tc.payload))
		if status != tc.status || message != tc.message {
			t.Errorf("%s: %s %s", tc.payload, status, message)
		}
	}
}
