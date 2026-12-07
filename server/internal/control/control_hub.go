package control

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log"
	"net"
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

type CommandTarget struct {
	ClientID, ClientType, ContestID, RoomID, SeatID, SeatCode string
}

func (t CommandTarget) matches(info HelloPayload) bool {
	return t.ClientType == info.ClientType && t.ContestID == info.ContestID && t.RoomID == info.RoomID && t.SeatID == info.SeatID
}

type Frame struct {
	target *CommandTarget // Server-side routing snapshot for a batch command.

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
type OnPresenceFunc func(client HelloPayload, online bool, observedAt time.Time)

type pendingOffline struct {
	info      HelloPayload
	droppedAt time.Time
	timer     *time.Timer
	seq       uint64
}

type Hub struct {
	mu              sync.RWMutex
	presenceMu      sync.Mutex
	store           *storage.Store
	bus             *bus.EventBus
	clients         map[string]*ClientConn
	grace           map[string]*pendingOffline // anti-flap grace window on packet-loss drops
	graceSeq        uint64
	disconnectGrace time.Duration
	pending         map[string][]Frame // offline command mailbox keyed by client_id
	upgrader        websocket.Upgrader
	onEvent         OnEventFunc
	onPresence      OnPresenceFunc
}

func NewHub(store *storage.Store, evBus *bus.EventBus) *Hub {
	return &Hub{
		store:   store,
		bus:     evBus,
		clients: make(map[string]*ClientConn),
		grace:   make(map[string]*pendingOffline),
		pending: make(map[string][]Frame),
		upgrader: websocket.Upgrader{
			CheckOrigin: func(r *http.Request) bool { return true },
		},
	}
}

// SetDisconnectGrace configures how long an unexpected WebSocket drop is held in an online
// grace window before committing offline state and alerts, preventing packet-loss flapping.
func (h *Hub) SetDisconnectGrace(d time.Duration) {
	h.mu.Lock()
	if d < 0 {
		d = 0
	}
	h.disconnectGrace = d
	h.mu.Unlock()
}

// TouchClientActivity refreshes a device's liveness timestamp when an authenticated HTTP poll
// (e.g. client-bootstrap or offline-flush) arrives, extending any in-flight reconnect grace timer.
func (h *Hub) TouchClientActivity(clientID string) {
	if clientID == "" {
		return
	}
	now := time.Now()
	extended := false
	h.mu.Lock()
	if cc, ok := h.clients[clientID]; ok {
		cc.LastSeen = now
	} else if pend, ok := h.grace[clientID]; ok && h.disconnectGrace > 0 {
		// Cap maximum HTTP-only extension at 3x disconnectGrace so a permanently broken WS still alerts eventually.
		if now.Sub(pend.droppedAt) < 3*h.disconnectGrace {
			pend.timer.Reset(h.disconnectGrace)
			extended = true
		}
	}
	h.mu.Unlock()
	if extended {
		_, _ = h.store.DB.Exec(`UPDATE devices SET last_seen_at=? WHERE client_id=?`, now.Format(time.RFC3339), clientID)
	}
}

func (h *Hub) SetEventHandler(fn OnEventFunc) {
	h.mu.Lock()
	h.onEvent = fn
	h.mu.Unlock()
}

func (h *Hub) SetPresenceHandler(fn OnPresenceFunc) {
	h.mu.Lock()
	h.onPresence = fn
	h.mu.Unlock()
}

func (h *Hub) ServeWS(w http.ResponseWriter, r *http.Request) {
	peer := clientIP(r)
	ws, err := h.upgrader.Upgrade(w, r, nil)
	if err != nil {
		log.Printf("[控制通道] %s 握手失败：%v（client_id=%s）", peer, err, r.URL.Query().Get("client_id"))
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
	hello.IPAddr = hostOnly(r.RemoteAddr)

	_ = ws.SetReadDeadline(time.Now().Add(20 * time.Second))
	_, raw, err := ws.ReadMessage()
	if err != nil {
		log.Printf("[控制通道] %s 连上后未发送 HELLO 即断开：%v（client_id=%s）", peer, err, hello.ClientID)
		_ = ws.Close()
		return
	}
	_ = ws.SetReadDeadline(time.Now().Add(90 * time.Second))
	var first Frame
	if err := json.Unmarshal(raw, &first); err == nil && first.Kind == "HELLO" {
		_ = json.Unmarshal(first.Payload, &hello)
	}
	// 客户端上报的本机地址为空或不是合法地址时，退回连接来源地址
	if hello.IPAddr = strings.TrimSpace(hello.IPAddr); net.ParseIP(hello.IPAddr) == nil {
		hello.IPAddr = hostOnly(r.RemoteAddr)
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
		log.Printf("[控制通道] 拒绝 %s 连接：%v（client_id=%s type=%s fp=%s）", peer, err, hello.ClientID, hello.ClientType, shortFP(hello.MachineFP))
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
	ws.SetPongHandler(func(string) error {
		now := time.Now()
		_ = ws.SetReadDeadline(now.Add(90 * time.Second))
		h.mu.Lock()
		cc.LastSeen = now
		h.mu.Unlock()
		return nil
	})
	ws.SetPingHandler(func(appData string) error {
		now := time.Now()
		_ = ws.SetReadDeadline(now.Add(90 * time.Second))
		h.mu.Lock()
		cc.LastSeen = now
		h.mu.Unlock()
		err := ws.WriteControl(websocket.PongMessage, []byte(appData), now.Add(5*time.Second))
		if errors.Is(err, websocket.ErrCloseSent) {
			return nil
		}
		if ne, ok := err.(net.Error); ok && ne.Temporary() {
			return nil
		}
		return err
	})

	h.register(cc)
	log.Printf("[控制通道] 上线 %s（%s，room=%s seat=%s contest=%s v%s）来自 %s", hello.ClientID, hello.ClientType, hello.RoomID, hello.SeatID, hello.ContestID, hello.Version, peer)
	go h.writePump(cc)
	h.readPump(cc)
}

func clientIP(r *http.Request) string {
	if f := strings.TrimSpace(strings.Split(r.Header.Get("X-Forwarded-For"), ",")[0]); f != "" {
		return f
	}
	return r.RemoteAddr
}

func shortFP(fp string) string {
	if len(fp) > 10 {
		return fp[:10] + "…"
	}
	if fp == "" {
		return "（空）"
	}
	return fp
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
	} else if pend, inGrace := h.grace[hello.ClientID]; inGrace {
		hasLive = true
		liveFP = pend.info.MachineFP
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
		} else if hello.ClientType == "exam" {
			// 已登记的考试机：机位只能由服务器分配（登记、扫码绑定、换座）。服务器已解绑时不接受客户端带来的旧机位
			hello.SeatID = ""
		}
		if dbContest != "" {
			hello.ContestID = dbContest
		}
	}
	return nil
}

func (h *Hub) register(cc *ClientConn) {
	observedAt := time.Now()
	h.presenceMu.Lock()
	h.mu.Lock()
	old, replacing := h.clients[cc.Info.ClientID]
	if replacing {
		_ = old.Conn.Close()
	}
	pend, recoveredFromBlip := h.grace[cc.Info.ClientID]
	if recoveredFromBlip {
		pend.timer.Stop()
		delete(h.grace, cc.Info.ClientID)
	}
	h.clients[cc.Info.ClientID] = cc
	offlineQueue := h.pending[cc.Info.ClientID]
	delete(h.pending, cc.Info.ClientID)
	info, onPresence := cc.Info, h.onPresence
	h.mu.Unlock()

	h.upsertDeviceDB(info, "online")
	if !replacing && !recoveredFromBlip && onPresence != nil {
		onPresence(info, true, observedAt)
	}
	h.bus.PublishSystem(bus.SystemEvent{
		ContestID: info.ContestID,
		Topic:     "device",
		Payload:   map[string]interface{}{"event": "online", "client": info},
	})
	h.presenceMu.Unlock()
	for _, f := range offlineQueue {
		if f.target != nil {
			h.mu.Lock()
			if h.clients[cc.Info.ClientID] == cc {
				h.deliverBatchFrame(cc, f)
			} else {
				h.setBatchReceipt(f, "FAILED", "设备连接已更换")
			}
			h.mu.Unlock()
			continue
		}
		select {
		case cc.SendCh <- f:
			nowISO := time.Now().Format(time.RFC3339)
			_, _ = h.store.DB.Exec(`
				UPDATE command_receipts SET status = 'SENT', message = '设备上线已补发', updated_at = ?
				WHERE command_id = ? AND client_id = ?
			`, nowISO, f.MsgID, cc.Info.ClientID)
			h.bus.PublishSystem(bus.SystemEvent{
				ContestID: cc.Info.ContestID,
				Topic:     "command-receipt",
				Payload: map[string]interface{}{
					"command_id": f.MsgID,
					"client_id":  cc.Info.ClientID,
					"status":     "SENT",
					"message":    "设备上线已补发",
					"updated_at": nowISO,
				},
			})
		default:
		}
	}
}

func (h *Hub) unregister(cc *ClientConn, gracefulClose bool) {
	observedAt := time.Now()
	h.presenceMu.Lock()
	defer h.presenceMu.Unlock()
	removed := false
	heldInGrace := false
	h.mu.Lock()
	if cur, ok := h.clients[cc.Info.ClientID]; ok && cur == cc {
		delete(h.clients, cc.Info.ClientID)
		close(cc.SendCh)
		removed = true
		if !gracefulClose && h.disconnectGrace > 0 {
			if prev, exists := h.grace[cc.Info.ClientID]; exists {
				prev.timer.Stop()
			}
			h.graceSeq++
			seq := h.graceSeq
			cid := cc.Info.ClientID
			graceDur := h.disconnectGrace
			entry := &pendingOffline{
				info:      cc.Info,
				droppedAt: observedAt,
				seq:       seq,
			}
			entry.timer = time.AfterFunc(graceDur, func() {
				h.commitGraceOffline(cid, seq)
			})
			h.grace[cid] = entry
			heldInGrace = true
		}
	}
	info, onPresence := cc.Info, h.onPresence
	h.mu.Unlock()
	if removed && !heldInGrace {
		h.commitOfflineEffects(info, onPresence, observedAt)
	}
}

func (h *Hub) commitGraceOffline(clientID string, seq uint64) {
	h.presenceMu.Lock()
	defer h.presenceMu.Unlock()
	h.mu.Lock()
	pend, ok := h.grace[clientID]
	if !ok || pend.seq != seq {
		h.mu.Unlock()
		return
	}
	delete(h.grace, clientID)
	if _, backOnline := h.clients[clientID]; backOnline {
		h.mu.Unlock()
		return
	}
	info, droppedAt, onPresence := pend.info, pend.droppedAt, h.onPresence
	h.mu.Unlock()
	h.commitOfflineEffects(info, onPresence, droppedAt)
}

func (h *Hub) commitOfflineEffects(info HelloPayload, onPresence OnPresenceFunc, observedAt time.Time) {
	_, _ = h.store.DB.Exec(`UPDATE devices SET status='offline', last_seen_at=? WHERE client_id=?`,
		observedAt.Format(time.RFC3339), info.ClientID)
	if onPresence != nil {
		onPresence(info, false, observedAt)
	}
	h.bus.PublishSystem(bus.SystemEvent{
		ContestID: info.ContestID,
		Topic:     "device",
		Payload:   map[string]interface{}{"event": "offline", "client": info},
	})
}

func commandResult(payload json.RawMessage) (string, string) {
	var ack struct {
		OK      *bool  `json:"ok"`
		Success *bool  `json:"success"`
		Status  string `json:"status"`
		Ignored bool   `json:"ignored"`
		Error   string `json:"error"`
		Message string `json:"message"`
	}
	if json.Unmarshal(payload, &ack) != nil {
		return "SENT", "已收到回执，等待有效执行结果"
	}
	if ack.Ignored {
		return "FAILED", "客户端不支持此指令"
	}
	// 客户端收到指令、尚未执行完毕（“已送达”）；执行结果随后以 EXECUTED / FAILED 上报
	if strings.EqualFold(ack.Status, "DELIVERED") {
		if ack.Message == "" {
			ack.Message = "客户端已收到，正在执行"
		}
		return "DELIVERED", ack.Message
	}
	if (ack.OK != nil && !*ack.OK) || (ack.Success != nil && !*ack.Success) || strings.EqualFold(ack.Status, "FAILED") || ack.Error != "" {
		if ack.Error != "" {
			return "FAILED", ack.Error
		}
		return "FAILED", ack.Message
	}
	if strings.EqualFold(ack.Status, "EXECUTED") || (ack.Status == "" && (ack.OK != nil || ack.Success != nil)) {
		return "EXECUTED", ack.Message
	}
	return "SENT", ack.Message
}

func (h *Hub) readPump(cc *ClientConn) {
	gracefulClose := false
	defer func() {
		h.unregister(cc, gracefulClose)
		_ = cc.Conn.Close()
	}()
	for {
		_, raw, err := cc.Conn.ReadMessage()
		if err != nil {
			if websocket.IsUnexpectedCloseError(err, websocket.CloseNormalClosure, websocket.CloseGoingAway) {
				log.Printf("[控制通道] 断开 %s：%v（上次心跳 %s 前）", cc.Info.ClientID, err, time.Since(cc.LastSeen).Round(time.Second))
			} else {
				gracefulClose = true
				log.Printf("[控制通道] 下线 %s", cc.Info.ClientID)
			}
			return
		}
		_ = cc.Conn.SetReadDeadline(time.Now().Add(90 * time.Second))
		cc.LastSeen = time.Now()

		var f Frame
		if err := json.Unmarshal(raw, &f); err != nil {
			continue
		}
		switch f.Kind {
		case "TELEMETRY", "HELLO":
			// 心跳（以及会话中途补发的 HELLO）只更新遥测、推流标记和版本。
			// 机房 / 机位 / 赛事的绑定以服务器数据库为准：解绑、热替换、挤占后，客户端内存里的旧绑定不能写回去，
			// 也不能借心跳把自己改到别的机位上（绕过 HELLO 时的绑定校验）。
			var patch HelloPayload
			if err := json.Unmarshal(f.Payload, &patch); err == nil {
				tele := patch.Telemetry
				if len(tele) == 0 {
					tele = f.Payload
				}
				h.mu.Lock()
				if patch.HLSURL != "" {
					cc.Info.HLSURL = patch.HLSURL
				}
				if patch.Version != "" {
					cc.Info.Version = patch.Version
				}
				cc.Info.Telemetry = tele
				clientID, hls, ver := cc.Info.ClientID, cc.Info.HLSURL, cc.Info.Version
				h.mu.Unlock()
				_, _ = h.store.DB.Exec(`UPDATE devices SET
					hls_stream_url = CASE WHEN ? != '' THEN ? ELSE hls_stream_url END,
					version = CASE WHEN ? != '' THEN ? ELSE version END,
					telemetry_json = ?, status = 'online', last_seen_at = ?
					WHERE client_id = ?`, hls, hls, ver, ver, string(tele), time.Now().Format(time.RFC3339), clientID)
				h.refreshBinding(cc)
			}
		case "ACK", "COMMAND_ACK", "COMMAND_RESULT":
			rcStatus, msg := commandResult(f.Payload)
			nowISO := time.Now().Format(time.RFC3339)
			if f.Action == "PRINT_CODE_PDF" {
				// 打印站回执：已经打出纸张的代码打印任务标记为“已打印”
				var ack struct {
					JobID   string `json:"job_id"`
					Outcome string `json:"outcome"`
				}
				if json.Unmarshal(f.Payload, &ack) == nil && ack.JobID != "" && ack.Outcome == "PRINTED" {
					if res, err := h.store.DB.Exec(`UPDATE print_jobs SET status='PRINTED', printed_at=? WHERE id=? AND status='QUEUED'`, nowISO, ack.JobID); err == nil {
						if n, _ := res.RowsAffected(); n > 0 {
							h.bus.PublishSystem(bus.SystemEvent{ContestID: cc.Info.ContestID, Topic: "print", Payload: map[string]interface{}{"id": ack.JobID, "status": "PRINTED"}})
						}
					}
				}
			}
			// 已发出 → 已送达 → 已执行/失败；“已送达”不能覆盖已有的最终结果
			fromStates := `status IN ('SENT','DELIVERED')`
			if rcStatus == "DELIVERED" {
				fromStates = `status='SENT'`
			}
			result, err := h.store.DB.Exec(`UPDATE command_receipts SET status=?,message=?,updated_at=?
                WHERE command_id=? AND client_id=? AND `+fromStates, rcStatus, msg, nowISO, f.MsgID, cc.Info.ClientID)
			if err != nil {
				continue
			}
			n, err := result.RowsAffected()
			if err != nil {
				continue
			}
			if n == 0 && rcStatus == "DELIVERED" {
				continue
			}
			if n == 0 {
				// Older single-scope commands have no per-device receipt rows.
				res, err := h.store.DB.Exec(`UPDATE remote_commands SET ack_count=ack_count+1,last_ack_json=? WHERE id=? AND scope_type<>'BATCH'`, string(f.Payload), f.MsgID)
				if err != nil {
					continue
				}
				if changed, _ := res.RowsAffected(); changed == 0 {
					continue
				}
			} else {
				_, _ = h.store.DB.Exec(`UPDATE remote_commands SET ack_count=(SELECT COUNT(*) FROM command_receipts WHERE command_id=? AND status IN ('EXECUTED','FAILED')),last_ack_json=? WHERE id=?`, f.MsgID, string(f.Payload), f.MsgID)
			}
			h.bus.PublishSystem(bus.SystemEvent{
				ContestID: cc.Info.ContestID,
				Topic:     "command-receipt",
				Payload: map[string]interface{}{
					"command_id": f.MsgID,
					"client_id":  cc.Info.ClientID,
					"status":     rcStatus,
					"message":    msg,
					"updated_at": nowISO,
				},
			})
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
		for _, cc := range h.routeTargets(contestID, scope, action) {
			select {
			case cc.SendCh <- frame:
				delivered++
			default:
			}
		}
		// Buffer broadcast/scoped commands for devices currently mid-reconnect inside packet-loss grace window
		want, isPrint := printerActionType[action]
		for cid, pend := range h.grace {
			if _, live := h.clients[cid]; live {
				continue
			}
			if !matchScope(pend.info, contestID, scope) {
				continue
			}
			if isPrint {
				if pend.info.ClientType != want {
					continue
				}
			} else if scope.Type != "TYPE" && isPrinterType(pend.info.ClientType) {
				continue
			}
			h.pending[cid] = append(h.pending[cid], frame)
			delivered++
		}
	}
	h.mu.Unlock()
	return cmdID, delivered
}

// BroadcastAllClients sends a global system command (such as UPDATE_MAINTENANCE_PIN) to EVERY connected WebSocket client
// across all client_types (exam, balloon_printer, code_printer, screen, etc.) and contests.
func (h *Hub) BroadcastAllClients(action string, payload interface{}) int {
	cmdID := newID("cmd")
	rawPayload, _ := json.Marshal(payload)
	scope := Scope{Type: "GLOBAL", Target: "*"}
	frame := Frame{
		Ver:     1,
		MsgID:   cmdID,
		Kind:    "CMD",
		Action:  action,
		Scope:   &scope,
		Payload: rawPayload,
		TS:      time.Now().UnixMilli(),
	}
	delivered := 0
	h.mu.Lock()
	for _, cc := range h.clients {
		select {
		case cc.SendCh <- frame:
			delivered++
		default:
		}
	}
	for cid := range h.grace {
		if _, live := h.clients[cid]; !live {
			h.pending[cid] = append(h.pending[cid], frame)
			delivered++
		}
	}
	h.mu.Unlock()
	return delivered
}

// printerActionType 打印类指令只发给对应类型的打印端；其他按范围广播的指令不发给打印端（打印端不处理，回执会虚增送达数）。
var printerActionType = map[string]string{
	"PRINT_BALLOON_TICKET":    "balloon_printer",
	"UPDATE_RECEIPT_TEMPLATE": "balloon_printer",
	"SET_PAUSE":               "balloon_printer",
	"PAUSE_BALLOON_PRINT":     "balloon_printer",
	"SET_AUDIO_MUTE":          "balloon_printer",
	"PRINT_CODE_PDF":          "code_printer",
	"CANCEL_PRINT":            "code_printer",
}

func isPrinterType(t string) bool { return t == "balloon_printer" || t == "code_printer" }

// routeTargets 按范围和指令类型选出接收端（调用方持有 h.mu）。
// 打印类指令按机房下发时，本机房没有该类型的在线打印端，则交给“全场”（未设机房）的同类打印端，避免任务无人打印。
func (h *Hub) routeTargets(contestID string, scope Scope, action string) []*ClientConn {
	var out []*ClientConn
	want, isPrint := printerActionType[action]
	for _, cc := range h.clients {
		if !matchScope(cc.Info, contestID, scope) {
			continue
		}
		if isPrint {
			if cc.Info.ClientType != want {
				continue
			}
		} else if scope.Type != "TYPE" && isPrinterType(cc.Info.ClientType) {
			continue
		}
		out = append(out, cc)
	}
	if isPrint && scope.Type == "ROOM" && len(out) == 0 {
		for _, cc := range h.clients {
			if cc.Info.ClientType == want && cc.Info.RoomID == "" && (cc.Info.ContestID == "" || cc.Info.ContestID == contestID) {
				out = append(out, cc)
			}
		}
	}
	return out
}

// DispatchBatchCommand dispatches a typed command to an explicit list of client_ids,
// recording per-device receipt rows and optionally queuing for offline clients (S2-10, F-DV-05~08).
func (h *Hub) DispatchBatchCommand(contestID string, targets []CommandTarget, action string, payload interface{}, queueOffline bool, issuedBy string) (string, int, int, error) {
	cmdID := newID("cmd")
	raw, err := json.Marshal(payload)
	if err != nil {
		return "", 0, 0, err
	}
	now := time.Now()
	ids := make([]string, 0, len(targets))
	for _, target := range targets {
		ids = append(ids, target.ClientID)
	}
	summary, _ := json.Marshal(ids)
	tx, err := h.store.DB.Begin()
	if err != nil {
		return "", 0, 0, err
	}
	defer tx.Rollback()
	_, err = tx.Exec(`INSERT INTO remote_commands (id,contest_id,scope_type,scope_target,action,payload_json,issued_by,ack_count,last_ack_json,expires_at,created_at)
        VALUES (?,?,'BATCH',?,?,?,?,0,'{}',?,?)`, cmdID, contestID, string(summary), action, string(raw), issuedBy, now.Add(30*time.Minute).Format(time.RFC3339), now.Format(time.RFC3339))
	if err != nil {
		return "", 0, 0, err
	}
	for _, target := range targets {
		_, err = tx.Exec(`INSERT INTO command_receipts(command_id,client_id,seat_code,room_id,status,message,updated_at) VALUES (?,?,?,?,'PENDING','等待发送',?)`, cmdID, target.ClientID, target.SeatCode, target.RoomID, now.Format(time.RFC3339))
		if err != nil {
			return "", 0, 0, err
		}
	}
	if err = tx.Commit(); err != nil {
		return "", 0, 0, err
	}
	sent, queued := h.sendBatchFrames(cmdID, action, raw, targets, queueOffline)
	return cmdID, sent, queued, nil
}

// Reserve failed receipts before sending so concurrent retries cannot enqueue the same attempt twice.
func (h *Hub) RetryBatchCommand(cmdID, action string, payload json.RawMessage, targets []CommandTarget) (int, int, error) {
	tx, err := h.store.DB.Begin()
	if err != nil {
		return 0, 0, err
	}
	defer tx.Rollback()
	var reserved []CommandTarget
	for _, t := range targets {
		res, err := tx.Exec(`UPDATE command_receipts SET status='PENDING',message='等待重发',updated_at=? WHERE command_id=? AND client_id=? AND status='FAILED'`, time.Now().Format(time.RFC3339), cmdID, t.ClientID)
		if err != nil {
			return 0, 0, err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return 0, 0, err
		}
		if n == 1 {
			reserved = append(reserved, t)
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, 0, err
	}
	sent, _ := h.sendBatchFrames(cmdID, action, payload, reserved, true)
	return len(reserved), sent, nil
}

func (h *Hub) setBatchReceipt(f Frame, status, message string) bool {
	_, err := h.store.DB.Exec(`UPDATE command_receipts SET status=?,message=?,updated_at=? WHERE command_id=? AND client_id=?`, status, message, time.Now().Format(time.RFC3339), f.MsgID, f.target.ClientID)
	return err == nil
}

// Caller holds h.mu. Record delivery before exposing the frame to the client's ACK handler.
func (h *Hub) deliverBatchFrame(cc *ClientConn, f Frame) bool {
	if time.Since(time.UnixMilli(f.TS)) > 30*time.Minute {
		h.setBatchReceipt(f, "FAILED", "指令已过期")
		return false
	}
	if !f.target.matches(cc.Info) {
		h.setBatchReceipt(f, "FAILED", "设备绑定已变更，请重新选择目标")
		return false
	}
	if !h.setBatchReceipt(f, "SENT", "已发送至客户端连接") {
		return false
	}
	select {
	case cc.SendCh <- f:
		return true
	default:
		h.setBatchReceipt(f, "FAILED", "发送队列满")
		return false
	}
}

func (h *Hub) sendBatchFrames(cmdID, action string, payload json.RawMessage, targets []CommandTarget, queueOffline bool) (sent, queued int) {
	for i := range targets {
		target := &targets[i]
		f := Frame{Ver: 1, MsgID: cmdID, Kind: "CMD", Action: action, Scope: &Scope{Type: "CLIENT", Target: target.ClientID}, Payload: payload, TS: time.Now().UnixMilli(), target: target}
		h.mu.Lock()
		if cc := h.clients[target.ClientID]; cc != nil {
			if h.deliverBatchFrame(cc, f) {
				sent++
			}
		} else if _, inGrace := h.grace[target.ClientID]; inGrace || queueOffline {
			note := "设备离线，等待上线后执行"
			if inGrace {
				note = "网络闪断重连中，重连后立即补发"
			}
			if h.setBatchReceipt(f, "WAITING_ONLINE", note) {
				h.pending[target.ClientID] = append(h.pending[target.ClientID], f)
				queued++
			}
		} else {
			h.setBatchReceipt(f, "SKIPPED", "设备离线，未勾选离线补发")
		}
		h.mu.Unlock()
	}
	return sent, queued
}

func (h *Hub) OnlineSnapshot() []HelloPayload {
	h.mu.RLock()
	defer h.mu.RUnlock()
	out := make([]HelloPayload, 0, len(h.clients)+len(h.grace))
	for _, cc := range h.clients {
		out = append(out, cc.Info)
	}
	for cid, pend := range h.grace {
		if _, live := h.clients[cid]; !live {
			out = append(out, pend.info)
		}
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
	for cid, pend := range h.grace {
		if _, live := h.clients[cid]; !live {
			if roomID == "" || pend.info.RoomID == roomID {
				online++
			}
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

// hostOnly 从 RemoteAddr（"1.2.3.4:5678" 或 "[fe80::1]:5678"）取出地址部分；IPv6 不能按冒号切分。
func hostOnly(addr string) string {
	if host, _, err := net.SplitHostPort(addr); err == nil {
		return host
	}
	return strings.Trim(addr, "[]")
}

// refreshBinding 用数据库里的绑定刷新连接信息（按机房下发指令、在线快照都用它），服务器改绑后最迟一个心跳周期生效。
func (h *Hub) refreshBinding(cc *ClientConn) {
	h.mu.RLock()
	clientID := cc.Info.ClientID
	h.mu.RUnlock()
	var roomID, seatID, contestID string
	if err := h.store.DB.QueryRow(`SELECT COALESCE(room_id,''), COALESCE(seat_id,''), COALESCE(contest_id,'') FROM devices WHERE client_id = ?`, clientID).Scan(&roomID, &seatID, &contestID); err != nil {
		return
	}
	h.mu.Lock()
	cc.Info.RoomID, cc.Info.SeatID = roomID, seatID
	if contestID != "" {
		cc.Info.ContestID = contestID
	}
	h.mu.Unlock()
}
