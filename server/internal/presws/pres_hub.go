package presws

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
	"xcpc-hub/server/internal/cds"
)

type PresClient struct {
	UID          uint32            `json:"uid_num"`
	UIDHex       string            `json:"uid"`
	Name         string            `json:"name"`
	User         string            `json:"user"`
	IsAdmin      bool              `json:"is_admin"`
	Version      string            `json:"version"`
	ClientType   string            `json:"client.type"`
	ContestIDs   []string          `json:"contest.ids"`
	Presentation string            `json:"presentation"`
	Width        int               `json:"width"`
	Height       int               `json:"height"`
	FPS          int               `json:"fps"`
	LastSnapshot string            `json:"last_snapshot,omitempty"`
	Props        map[string]string `json:"props"`
	PingDeltas   []int64           `json:"-"`
	Conn         *websocket.Conn   `json:"-"`
	SendCh       chan string       `json:"-"`
}

// Hub implements the official ICPC Tools CDS PresentationWebSocket (/presentation/ws) & PropertyServlet (/presentation/admin/*).
type Hub struct {
	mu       sync.RWMutex
	cdsEng   *cds.Engine
	clients  map[uint32]*PresClient
	defProps map[string]string
	upgrader websocket.Upgrader
}

func NewHub(cdsEng *cds.Engine) *Hub {
	return &Hub{
		cdsEng:   cdsEng,
		clients:  make(map[uint32]*PresClient),
		defProps: make(map[string]string),
		upgrader: websocket.Upgrader{CheckOrigin: func(r *http.Request) bool { return true }},
	}
}

func (h *Hub) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /presentation/ws", h.handleWS)
	mux.HandleFunc("GET /presentation/admin/clients", h.handleAdminClients)
	mux.HandleFunc("GET /presentation/admin/present", h.handleAdminPresentList)
	mux.HandleFunc("PUT /presentation/admin/present/{presId}", h.handleAdminSetPresentation)
	mux.HandleFunc("PUT /presentation/admin/property/{kv}", h.handleAdminSetProperty)
}

func (h *Hub) ListClients() []PresClient {
	h.mu.RLock()
	defer h.mu.RUnlock()
	out := make([]PresClient, 0, len(h.clients))
	for _, c := range h.clients {
		if !c.IsAdmin {
			out = append(out, *c)
		}
	}
	return out
}

func (h *Hub) handleWS(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	name := q.Get("name")
	uidStr := q.Get("uid")
	ver := q.Get("version")
	roleParam := q.Get("role")

	if name == "" || uidStr == "" || ver != "1.0" {
		http.Error(w, "CDS: Missing or incompatible name/uid/version", http.StatusBadRequest)
		return
	}
	uid64, err := strconv.ParseUint(uidStr, 16, 32)
	if err != nil || uid64 == 0 {
		http.Error(w, "CDS: Invalid hex uid", http.StatusBadRequest)
		return
	}
	uid := uint32(uid64)

	user, callerRole := h.cdsEng.ResolveCaller(r)
	isAdmin := callerRole == "admin" || callerRole == "presAdmin"
	if roleParam == "presAdmin" && !isAdmin {
		http.Error(w, "CDS: User does not have required role: presAdmin", http.StatusUnauthorized)
		return
	}
	if roleParam == "!admin" && isAdmin {
		// Presentation clients connect with role=!admin; treat anonymous or presentation role cleanly
		isAdmin = false
	}

	ws, err := h.upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	ws.SetReadLimit(1024 * 1024)

	c := &PresClient{
		UID:     uid,
		UIDHex:  fmt.Sprintf("%x", uid),
		Name:    name,
		User:    user,
		IsAdmin: isAdmin,
		Props:   make(map[string]string),
		Conn:    ws,
		SendCh:  make(chan string, 64),
	}

	h.mu.Lock()
	if existing, exists := h.clients[uid]; exists {
		_ = existing.Conn.Close()
	}
	for k, v := range h.defProps {
		c.Props[k] = v
	}
	h.clients[uid] = c
	h.mu.Unlock()

	go h.writePump(c)
	if isAdmin {
		h.sendClientListToAdmin(c)
	} else {
		if len(c.Props) > 0 {
			h.sendPropsToClient(c, c.Props)
		}
		h.broadcastClientListToAdmins()
	}

	h.readPump(c)
}

func (h *Hub) readPump(c *PresClient) {
	defer func() {
		h.mu.Lock()
		if cur, ok := h.clients[c.UID]; ok && cur == c {
			delete(h.clients, c.UID)
			close(c.SendCh)
		}
		h.mu.Unlock()
		_ = c.Conn.Close()
		h.broadcastClientListToAdmins()
	}()

	for {
		_, raw, err := c.Conn.ReadMessage()
		if err != nil {
			return
		}
		var msg map[string]interface{}
		if json.Unmarshal(raw, &msg) != nil {
			continue
		}
		t, _ := msg["type"].(string)
		switch strings.ToLower(t) {
		case "ping":
			if clientTs, ok := msg["time"].(float64); ok {
				rawDelta := time.Now().UnixMilli() - int64(clientTs)
				h.mu.Lock()
				c.PingDeltas = append(c.PingDeltas, rawDelta)
				if len(c.PingDeltas) > 5 {
					c.PingDeltas = c.PingDeltas[len(c.PingDeltas)-5:]
				}
				// Outlier-filtered average when >= 3 samples exist (matches official CDS Client.java)
				delta := rawDelta
				if len(c.PingDeltas) >= 3 {
					var sum, maxAbs int64
					outlierIdx := 0
					for i, d := range c.PingDeltas {
						abs := d
						if abs < 0 {
							abs = -abs
						}
						if i == 0 || abs > maxAbs {
							maxAbs = abs
							outlierIdx = i
						}
					}
					for i, d := range c.PingDeltas {
						if i != outlierIdx {
							sum += d
						}
					}
					delta = sum / int64(len(c.PingDeltas)-1)
				}
				h.mu.Unlock()
				resp, _ := json.Marshal(map[string]interface{}{
					"type":       "ping",
					"time_delta": delta,
				})
				h.enqueue(c, string(resp))
			}
		case "info":
			h.mu.Lock()
			if v, ok := msg["version"].(string); ok {
				c.Version = v
			}
			if ct, ok := msg["client.type"].(string); ok {
				c.ClientType = ct
			}
			if pr, ok := msg["presentation"].(string); ok {
				c.Presentation = pr
			}
			if wv, ok := msg["width"].(float64); ok {
				c.Width = int(wv)
			}
			if hv, ok := msg["height"].(float64); ok {
				c.Height = int(hv)
			}
			if fv, ok := msg["fps"].(float64); ok {
				c.FPS = int(fv)
			}
			if img, ok := msg["image"].(string); ok {
				c.LastSnapshot = img
			}
			h.mu.Unlock()
			h.forwardToAdmins(string(raw))
		case "properties":
			targets := parseClientUIDs(msg["clients"])
			props := map[string]string{}
			if pm, ok := msg["props"].(map[string]interface{}); ok {
				for k, v := range pm {
					props[k] = fmt.Sprint(v)
				}
			}
			h.SetProperties(targets, props)
		case "command":
			targets := parseClientUIDs(msg["clients"])
			src, _ := msg["source"].(string)
			act, _ := msg["action"].(string)
			h.SendCommand(targets, src, act)
		case "pres_list":
			resp, _ := json.Marshal(map[string]interface{}{
				"type": "pres_list",
				"file": "",
			})
			h.enqueue(c, string(resp))
		case "snapshot", "log":
			if targetHex, ok := msg["target"].(string); ok {
				if tuid, err := strconv.ParseUint(targetHex, 16, 32); err == nil {
					h.mu.RLock()
					tc := h.clients[uint32(tuid)]
					h.mu.RUnlock()
					if tc != nil {
						h.enqueue(tc, string(raw))
					}
				}
			}
		}
	}
}

func (h *Hub) writePump(c *PresClient) {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case msg, ok := <-c.SendCh:
			if !ok {
				return
			}
			_ = c.Conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
			if err := c.Conn.WriteMessage(websocket.TextMessage, []byte(msg)); err != nil {
				return
			}
		case <-ticker.C:
			pingMsg, _ := json.Marshal(map[string]interface{}{"type": "ping"})
			_ = c.Conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
			if err := c.Conn.WriteMessage(websocket.TextMessage, pingMsg); err != nil {
				return
			}
		}
	}
}

func (h *Hub) SetProperties(uids []uint32, props map[string]string) int {
	h.mu.Lock()
	var targets []*PresClient
	immediate := map[string]string{}
	for k, v := range props {
		if strings.HasPrefix(k, "default:") {
			h.defProps[strings.TrimPrefix(k, "default:")] = v
			continue
		}
		// Schedule timed properties: "time:+<ms>:<propKey>"
		if strings.HasPrefix(k, "time:+") {
			rest := strings.TrimPrefix(k, "time:+")
			if sep := strings.Index(rest, ":"); sep > 0 {
				if delayMs, err := strconv.ParseInt(rest[:sep], 10, 64); err == nil && delayMs >= 0 {
					propKey := rest[sep+1:]
					propVal := v
					uidsCopy := append([]uint32(nil), uids...)
					time.AfterFunc(time.Duration(delayMs)*time.Millisecond, func() {
						h.SetProperties(uidsCopy, map[string]string{propKey: propVal})
					})
					continue
				}
			}
		}
		immediate[k] = v
	}
	if len(immediate) == 0 {
		h.mu.Unlock()
		return 0
	}
	if len(uids) == 0 {
		for _, c := range h.clients {
			if !c.IsAdmin {
				targets = append(targets, c)
			}
		}
	} else {
		for _, id := range uids {
			if c, ok := h.clients[id]; ok && !c.IsAdmin {
				targets = append(targets, c)
			}
		}
	}
	for _, c := range targets {
		for k, v := range immediate {
			c.Props[k] = v
		}
	}
	h.mu.Unlock()

	for _, c := range targets {
		h.sendPropsToClient(c, immediate)
	}
	return len(targets)
}

func (h *Hub) SendCommand(uids []uint32, source, action string) int {
	msg, _ := json.Marshal(map[string]interface{}{
		"type":   "command",
		"source": source,
		"action": action,
	})
	h.mu.RLock()
	defer h.mu.RUnlock()
	cnt := 0
	for id, c := range h.clients {
		if c.IsAdmin {
			continue
		}
		if len(uids) == 0 || containsUID(uids, id) {
			h.enqueue(c, string(msg))
			cnt++
		}
	}
	return cnt
}

func (h *Hub) ListDisplayClients() []*PresClient {
	h.mu.RLock()
	defer h.mu.RUnlock()
	var list []*PresClient
	for _, c := range h.clients {
		if !c.IsAdmin {
			cp := *c
			list = append(list, &cp)
		}
	}
	return list
}

func (h *Hub) sendPropsToClient(c *PresClient, props map[string]string) {
	msg, _ := json.Marshal(map[string]interface{}{
		"type":  "properties",
		"props": props,
	})
	h.enqueue(c, string(msg))
}

func (h *Hub) sendClientListToAdmin(adm *PresClient) {
	displays := h.ListDisplayClients()
	items := make([]map[string]interface{}, 0, len(displays))
	for _, d := range displays {
		items = append(items, map[string]interface{}{
			"name":         d.Name,
			"uid":          d.UIDHex,
			"width":        d.Width,
			"height":       d.Height,
			"version":      d.Version,
			"client.type":  d.ClientType,
			"contest.ids":  d.ContestIDs,
			"presentation": d.Presentation,
		})
	}
	msg, _ := json.Marshal(map[string]interface{}{
		"type":    "clients",
		"clients": items,
	})
	h.enqueue(adm, string(msg))
}

func (h *Hub) broadcastClientListToAdmins() {
	h.mu.RLock()
	var admins []*PresClient
	for _, c := range h.clients {
		if c.IsAdmin {
			admins = append(admins, c)
		}
	}
	h.mu.RUnlock()
	for _, adm := range admins {
		h.sendClientListToAdmin(adm)
	}
}

func (h *Hub) forwardToAdmins(raw string) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	for _, c := range h.clients {
		if c.IsAdmin {
			h.enqueue(c, raw)
		}
	}
}

func (h *Hub) enqueue(c *PresClient, msg string) {
	select {
	case c.SendCh <- msg:
	default:
	}
}

func (h *Hub) handleAdminClients(w http.ResponseWriter, r *http.Request) {
	_, role := h.cdsEng.ResolveCaller(r)
	if role != "admin" && role != "presAdmin" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	list := h.ListDisplayClients()
	out := make([]map[string]interface{}, 0, len(list))
	for _, c := range list {
		out = append(out, map[string]interface{}{
			"uid":          c.UIDHex,
			"name":         c.Name,
			"presentation": c.Presentation,
			"display":      fmt.Sprintf("%dx%d@%d", c.Width, c.Height, c.FPS),
			"version":      c.Version,
		})
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(out)
}

// AdminCount 返回当前连接的播控管理端数量。
func (h *Hub) AdminCount() int {
	h.mu.RLock()
	defer h.mu.RUnlock()
	n := 0
	for _, c := range h.clients {
		if c.IsAdmin {
			n++
		}
	}
	return n
}

// Presets 返回可推送的展示内容。
func Presets() []map[string]string {
	return []map[string]string{
		{"id": "scoreboard", "name": "ICPC Scoreboard", "category": "Standings", "classname": "org.icpc.tools.presentation.contest.internal.ScoreboardPresentation"},
		{"id": "countdown", "name": "Contest Countdown", "category": "Clock", "classname": "org.icpc.tools.presentation.contest.internal.CountdownPresentation"},
		{"id": "floormap", "name": "Contest Floor Map", "category": "Venue", "classname": "org.icpc.tools.presentation.contest.internal.FloorMapPresentation"},
		{"id": "judgequeue", "name": "Judge Queue", "category": "Submissions", "classname": "org.icpc.tools.presentation.contest.internal.SubmissionPresentation"},
	}
}

func (h *Hub) handleAdminPresentList(w http.ResponseWriter, r *http.Request) {
	presets := Presets()
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(presets)
}

func (h *Hub) handleAdminSetPresentation(w http.ResponseWriter, r *http.Request) {
	_, role := h.cdsEng.ResolveCaller(r)
	if role != "admin" && role != "presAdmin" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	presID := r.PathValue("presId")
	cnt := h.SetProperties(nil, map[string]string{"presentation": presID})
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]interface{}{"updated_clients": cnt})
}

func (h *Hub) handleAdminSetProperty(w http.ResponseWriter, r *http.Request) {
	_, role := h.cdsEng.ResolveCaller(r)
	if role != "admin" && role != "presAdmin" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	kv := r.PathValue("kv")
	parts := strings.SplitN(kv, "=", 2)
	val := ""
	if len(parts) == 2 {
		val = parts[1]
	}
	cnt := h.SetProperties(nil, map[string]string{parts[0]: val})
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]interface{}{"updated_clients": cnt})
}

func parseClientUIDs(v interface{}) []uint32 {
	arr, ok := v.([]interface{})
	if !ok {
		return nil
	}
	var out []uint32
	for _, item := range arr {
		if s, ok := item.(string); ok {
			if u, err := strconv.ParseUint(s, 16, 32); err == nil {
				out = append(out, uint32(u))
			}
		}
	}
	return out
}

func containsUID(list []uint32, target uint32) bool {
	for _, v := range list {
		if v == target {
			return true
		}
	}
	return false
}
