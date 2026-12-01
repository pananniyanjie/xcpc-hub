package control

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
	"xcpc-hub/server/internal/bus"
	"xcpc-hub/server/internal/storage"
)

type Scope struct {
	Type   string `json:"type"`   // CLIENT | ROOM | TYPE | CONTEST
	Target string `json:"target"` // client_id | room_id | client_type | contest_id ("*" = all)
}

type Frame struct {
	Ver     int             `json:"ver"`
	MsgID   string          `json:"msg_id"`
	Kind    string          `json:"kind"` // HELLO | TELEMETRY | CMD | ACK | EVENT | LEARNING_BATCH
	Action  string          `json:"action,omitempty"`
	Scope   *Scope          `json:"scope,omitempty"`
	Payload json.RawMessage `json:"payload,omitempty"`
	TS      int64           `json:"ts"`
}

type HelloPayload struct {
	ClientID   string          `json:"client_id"`
	ClientType string          `json:"client_type"` // exam | balloon_printer | code_printer | screen | command | rider
	Name       string          `json:"name"`
	MachineFP  string          `json:"machine_fp"`
	SubnetCIDR string          `json:"subnet_cidr"`
	IPAddr     string          `json:"ip_addr"`
	RoomID     string          `json:"room_id"`
	SeatID     string          `json:"seat_id"`
	ContestID  string          `json:"contest_id"`
	Version    string          `json:"version"`
	HLSURL     string          `json:"hls_stream_url"`
	Telemetry  json.RawMessage `json:"telemetry"`
}

type ClientConn struct {
	Info     HelloPayload
	Conn     *websocket.Conn
	SendCh   chan Frame
	LastSeen time.Time
}

type OnEventFunc func(client HelloPayload, frame Frame)

type Hub struct {
	mu       sync.RWMutex
	store    *storage.Store
	bus      *bus.EventBus
	clients  map[string]*ClientConn
	pending  map[string][]Frame // offline command mailbox keyed by client_id
	upgrader websocket.Upgrader
	onEvent  OnEventFunc
}

func NewHub(store *storage.Store, evBus *bus.EventBus) *Hub {
	return &Hub{
		store:   store,
		bus:     evBus,
		clients: make(map[string]*ClientConn),
		pending: make(map[string][]Frame),
		upgrader: websocket.Upgrader{
			CheckOrigin: func(r *http.Request) bool { return true },
		},
	}
}

func (h *Hub) SetEventHandler(fn OnEventFunc) {
	h.mu.Lock()
	h.onEvent = fn
	h.mu.Unlock()
}

func (h *Hub) ServeWS(w http.ResponseWriter, r *http.Request) {
	ws, err := h.upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}

	ws.SetReadLimit(4 * 1024 * 1024)
	_ = ws.SetReadDeadline(time.Now().Add(90 * time.Second))
	ws.SetPongHandler(func(string) error {
		_ = ws.SetReadDeadline(time.Now().Add(90 * time.Second))
		return nil
	})

	// Expect first frame to be HELLO (or query params fallback)
	var hello HelloPayload
	hello.ClientID = r.URL.Query().Get("client_id")
	hello.ClientType = r.URL.Query().Get("client_type")
	hello.RoomID = r.URL.Query().Get("room_id")
	hello.ContestID = r.URL.Query().Get("contest_id")
	hello.IPAddr = r.RemoteAddr

	_, raw, err := ws.ReadMessage()
	if err != nil {
		_ = ws.Close()
		return
	}
	var first Frame
	if err := json.Unmarshal(raw, &first); err == nil && first.Kind == "HELLO" {
		_ = json.Unmarshal(first.Payload, &hello)
	}
	if hello.ClientID == "" {
		hello.ClientID = newID("dev")
	}
	if hello.MachineFP == "" {
		hello.MachineFP = strings.TrimSpace(r.Header.Get("X-Machine-FP"))
	}
	if hello.ClientType == "" {
		hello.ClientType = "exam"
	}

	if err := h.authenticateAndBindDevice(r, &hello); err != nil {
		_ = ws.WriteControl(websocket.CloseMessage,
			websocket.FormatCloseMessage(4403, err.Error()),
			time.Now().Add(time.Second))
		_ = ws.Close()
		return
	}

	cc := &ClientConn{
		Info:     hello,
		Conn:     ws,
		SendCh:   make(chan Frame, 128),
		LastSeen: time.Now(),
	}

	h.register(cc)
	go h.writePump(cc)
	h.readPump(cc)
}

func (h *Hub) isAuthorizedStaffToken(r *http.Request) bool {
	tok := ""
	if auth := r.Header.Get("Authorization"); strings.HasPrefix(auth, "Bearer ") {
		tok = strings.TrimSpace(strings.TrimPrefix(auth, "Bearer "))
	}
	if tok == "" {
		tok = strings.TrimSpace(r.URL.Query().Get("token"))
	}
	if tok == "" {
		return false
	}
	var role string
	if err := h.store.DB.QueryRow(`SELECT role FROM portal_users WHERE api_token = ?`, tok).Scan(&role); err != nil {
		return false
	}
	switch role {
	case "admin", "staff", "proctor", "balloon", "presAdmin":
		return true
	default:
		return false
	}
}

// authenticateAndBindDevice verifies device credentials before registering or replacing
// an existing WebSocket connection, and enforces server-side room/contest/role bindings.
func (h *Hub) authenticateAndBindDevice(r *http.Request, hello *HelloPayload) error {
	isStaff := h.isAuthorizedStaffToken(r)

	var dbFP, dbType, dbRoom, dbSeat, dbContest string
	err := h.store.DB.QueryRow(`
		SELECT COALESCE(machine_fp,''), COALESCE(client_type,''), COALESCE(room_id,''), COALESCE(seat_id,''), COALESCE(contest_id,'')
		FROM devices WHERE client_id = ?
	`, hello.ClientID).Scan(&dbFP, &dbType, &dbRoom, &dbSeat, &dbContest)
	hasDB := err == nil

	h.mu.RLock()
	live, hasLive := h.clients[hello.ClientID]
	var liveFP string
	if hasLive {
		liveFP = live.Info.MachineFP
	}
	h.mu.RUnlock()

	if !isStaff {
		// Prevent spoofing an already-registered device's client_id
		if hasDB && dbFP != "" && hello.MachineFP != dbFP {
			return errors.New("device identity mismatch with registered fingerprint")
		}
		if hasLive {
			if liveFP == "" || hello.MachineFP != liveFP {
				return errors.New("cannot replace active device connection without matching fingerprint")
			}
		}
	}

	// Enforce server-authoritative device bindings when already registered
	if hasDB {
		if dbType != "" {
			hello.ClientType = dbType
		}
		if dbRoom != "" {
			hello.RoomID = dbRoom
		}
		if dbSeat != "" {
			hello.SeatID = dbSeat
		}
		if dbContest != "" {
			hello.ContestID = dbContest
		}
	}
	return nil
}

func (h *Hub) register(cc *ClientConn) {
	h.mu.Lock()
	if old, ok := h.clients[cc.Info.ClientID]; ok {
		_ = old.Conn.Close()
	}
	h.clients[cc.Info.ClientID] = cc
	offlineQueue := h.pending[cc.Info.ClientID]
	delete(h.pending, cc.Info.ClientID)
	h.mu.Unlock()

	h.upsertDeviceDB(cc.Info, "online")
	for _, f := range offlineQueue {
		select {
		case cc.SendCh <- f:
		default:
		}
	}
	h.bus.PublishSystem(bus.SystemEvent{
		ContestID: cc.Info.ContestID,
		Topic:     "device",
		Payload:   map[string]interface{}{"event": "online", "client": cc.Info},
	})
}

func (h *Hub) unregister(cc *ClientConn) {
	removed := false
	h.mu.Lock()
	if cur, ok := h.clients[cc.Info.ClientID]; ok && cur == cc {
		delete(h.clients, cc.Info.ClientID)
		close(cc.SendCh)
		removed = true
	}
	h.mu.Unlock()
	if removed {
		_, _ = h.store.DB.Exec(`UPDATE devices SET status='offline', last_seen_at=? WHERE client_id=?`,
			time.Now().Format(time.RFC3339), cc.Info.ClientID)
		h.bus.PublishSystem(bus.SystemEvent{
			ContestID: cc.Info.ContestID,
			Topic:     "device",
			Payload:   map[string]interface{}{"event": "offline", "client": cc.Info},
		})
	}
}

func (h *Hub) readPump(cc *ClientConn) {
	defer func() {
		h.unregister(cc)
		_ = cc.Conn.Close()
	}()
	for {
		_, raw, err := cc.Conn.ReadMessage()
		if err != nil {
			return
		}
		_ = cc.Conn.SetReadDeadline(time.Now().Add(90 * time.Second))
		cc.LastSeen = time.Now()

		var f Frame
		if err := json.Unmarshal(raw, &f); err != nil {
			continue
		}
		switch f.Kind {
		case "TELEMETRY":
			var patch HelloPayload
			if err := json.Unmarshal(f.Payload, &patch); err == nil {
				h.mu.Lock()
				if patch.RoomID != "" {
					cc.Info.RoomID = patch.RoomID
				}
				if patch.SeatID != "" {
					cc.Info.SeatID = patch.SeatID
				}
				if patch.ContestID != "" {
					cc.Info.ContestID = patch.ContestID
				}
				if patch.HLSURL != "" {
					cc.Info.HLSURL = patch.HLSURL
				}
				if len(patch.Telemetry) > 0 {
					cc.Info.Telemetry = patch.Telemetry
				} else {
					cc.Info.Telemetry = f.Payload
				}
				infoCopy := cc.Info
				h.mu.Unlock()
				h.upsertDeviceDB(infoCopy, "online")
			}
		case "ACK":
			_, _ = h.store.DB.Exec(`
				UPDATE remote_commands
				SET ack_count = ack_count + 1, last_ack_json = ?
				WHERE id = ?
			`, string(f.Payload), f.MsgID)
		default:
			h.mu.RLock()
			fn := h.onEvent
			infoCopy := cc.Info
			h.mu.RUnlock()
			if fn != nil {
				fn(infoCopy, f)
			}
		}
	}
}

func (h *Hub) writePump(cc *ClientConn) {
	ticker := time.NewTicker(25 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case frame, ok := <-cc.SendCh:
			if !ok {
				return
			}
			_ = cc.Conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
			if err := cc.Conn.WriteJSON(frame); err != nil {
				return
			}
		case <-ticker.C:
			_ = cc.Conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
			if err := cc.Conn.WriteMessage(websocket.PingMessage, nil); err != nil {
				return
			}
		}
	}
}

func (h *Hub) DispatchCommand(contestID string, scope Scope, action string, payload interface{}, issuedBy string) (string, int) {
	cmdID := newID("cmd")
	rawPayload, _ := json.Marshal(payload)
	now := time.Now()
	frame := Frame{
		Ver:     1,
		MsgID:   cmdID,
		Kind:    "CMD",
		Action:  action,
		Scope:   &scope,
		Payload: rawPayload,
		TS:      now.UnixMilli(),
	}

	_, _ = h.store.DB.Exec(`
		INSERT INTO remote_commands (id, contest_id, scope_type, scope_target, action, payload_json, issued_by, ack_count, last_ack_json, expires_at, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, 0, '{}', ?, ?)
	`, cmdID, contestID, scope.Type, scope.Target, action, string(rawPayload), issuedBy,
		now.Add(15*time.Minute).Format(time.RFC3339), now.Format(time.RFC3339))

	delivered := 0
	h.mu.Lock()
	if scope.Type == "CLIENT" {
		if cc, ok := h.clients[scope.Target]; ok {
			select {
			case cc.SendCh <- frame:
				delivered++
			default:
			}
		} else {
			h.pending[scope.Target] = append(h.pending[scope.Target], frame)
		}
	} else {
		for _, cc := range h.clients {
			if matchScope(cc.Info, contestID, scope) {
				select {
				case cc.SendCh <- frame:
					delivered++
				default:
				}
			}
		}
	}
	h.mu.Unlock()
	return cmdID, delivered
}

func (h *Hub) OnlineSnapshot() []HelloPayload {
	h.mu.RLock()
	defer h.mu.RUnlock()
	out := make([]HelloPayload, 0, len(h.clients))
	for _, cc := range h.clients {
		out = append(out, cc.Info)
	}
	return out
}

func (h *Hub) OnlineCountByRoom(roomID string) (online int) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	for _, cc := range h.clients {
		if roomID == "" || cc.Info.RoomID == roomID {
			online++
		}
	}
	return online
}

func matchScope(info HelloPayload, contestID string, s Scope) bool {
	switch s.Type {
	case "ROOM":
		return s.Target == "*" || info.RoomID == s.Target
	case "TYPE":
		return s.Target == "*" || info.ClientType == s.Target
	case "CONTEST":
		return s.Target == "*" || info.ContestID == s.Target || info.ContestID == contestID || info.ContestID == ""
	default:
		return false
	}
}

func (h *Hub) upsertDeviceDB(info HelloPayload, status string) {
	tele := "{}"
	if len(info.Telemetry) > 0 {
		tele = string(info.Telemetry)
	}
	_, _ = h.store.DB.Exec(`
		INSERT INTO devices (client_id, client_type, name, machine_fp, subnet_cidr, ip_addr, room_id, seat_id, contest_id, version, hls_stream_url, status, telemetry_json, last_seen_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(client_id) DO UPDATE SET
			client_type=excluded.client_type,
			name=CASE WHEN excluded.name != '' THEN excluded.name ELSE devices.name END,
			machine_fp=CASE WHEN excluded.machine_fp != '' THEN excluded.machine_fp ELSE devices.machine_fp END,
			subnet_cidr=CASE WHEN excluded.subnet_cidr != '' THEN excluded.subnet_cidr ELSE devices.subnet_cidr END,
			ip_addr=CASE WHEN excluded.ip_addr != '' THEN excluded.ip_addr ELSE devices.ip_addr END,
			room_id=CASE WHEN excluded.room_id != '' THEN excluded.room_id ELSE devices.room_id END,
			seat_id=CASE WHEN excluded.seat_id != '' THEN excluded.seat_id ELSE devices.seat_id END,
			contest_id=CASE WHEN excluded.contest_id != '' THEN excluded.contest_id ELSE devices.contest_id END,
			version=CASE WHEN excluded.version != '' THEN excluded.version ELSE devices.version END,
			hls_stream_url=CASE WHEN excluded.hls_stream_url != '' THEN excluded.hls_stream_url ELSE devices.hls_stream_url END,
			status=excluded.status,
			telemetry_json=excluded.telemetry_json,
			last_seen_at=excluded.last_seen_at
	`, info.ClientID, info.ClientType, info.Name, info.MachineFP, info.SubnetCIDR, info.IPAddr,
		info.RoomID, info.SeatID, info.ContestID, info.Version, info.HLSURL, status, tele, time.Now().Format(time.RFC3339))
}

func newID(prefix string) string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return prefix + "_" + hex.EncodeToString(b)
}
