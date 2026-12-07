package api

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/gorilla/websocket"
)

var consoleWSUpgrader = websocket.Upgrader{
	CheckOrigin: func(r *http.Request) bool { return true },
}

// handleConsoleRealtimeWS provides a single topic-filtered WebSocket stream (/api/v1/console/ws)
// for Console, Mobile Workbench, and Paired Screens (S0-04, G-16).
func (s *Server) handleConsoleRealtimeWS(w http.ResponseWriter, r *http.Request) {
	cid := strings.TrimSpace(r.URL.Query().Get("contest_id"))
	topicsParam := strings.TrimSpace(r.URL.Query().Get("topics"))
	topicFilter := map[string]bool{}
	if topicsParam != "" {
		for _, t := range strings.Split(topicsParam, ",") {
			t = strings.TrimSpace(t)
			if t != "" {
				topicFilter[t] = true
			}
		}
	}

	ws, err := consoleWSUpgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer ws.Close()
	consoleWSConns.Add(1)
	defer consoleWSConns.Add(-1)

	subj := s.resolveRequestSubject(r)
	isPrivileged := subj != nil && (subj.HasWildcard || len(subj.Permissions) > 0)

	sysID, sysCh := s.Bus.SubscribeSystem(128)
	defer s.Bus.UnsubscribeSystem(sysID)
	feedID, feedCh := s.Bus.SubscribeFeed("", 128)
	defer s.Bus.UnsubscribeFeed(feedID)

	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			_, raw, err := ws.ReadMessage()
			if err != nil {
				return
			}
			var msg struct {
				Kind      string   `json:"kind"`
				ContestID string   `json:"contest_id"`
				Topics    []string `json:"topics"`
			}
			if json.Unmarshal(raw, &msg) == nil {
				if msg.ContestID != "" {
					cid = msg.ContestID
				}
				if len(msg.Topics) > 0 {
					next := map[string]bool{}
					for _, t := range msg.Topics {
						next[t] = true
					}
					topicFilter = next
				}
			}
		}
	}()

	// Send initial connected frame with calibrated server time
	_ = ws.WriteJSON(map[string]interface{}{
		"kind":           "CONNECTED",
		"server_time_ms": s.NTP.Now().UnixMilli(),
		"authenticated":  isPrivileged,
	})

	pingTicker := time.NewTicker(25 * time.Second)
	defer pingTicker.Stop()

	for {
		select {
		case <-done:
			return
		case ev := <-sysCh:
			if cid != "" && ev.ContestID != "" && ev.ContestID != cid {
				continue
			}
			if len(topicFilter) > 0 && !topicFilter[ev.Topic] && !topicFilter["*"] {
				continue
			}
			_ = ws.SetWriteDeadline(time.Now().Add(5 * time.Second))
			if err := ws.WriteJSON(map[string]interface{}{
				"kind":       "SYSTEM",
				"contest_id": ev.ContestID,
				"topic":      ev.Topic,
				"payload":    ev.Payload,
				"ts":         s.NTP.Now().UnixMilli(),
			}); err != nil {
				return
			}
		case fe := <-feedCh:
			if cid != "" && fe.ContestID != "" && fe.ContestID != cid {
				continue
			}
			if len(topicFilter) > 0 && !topicFilter["submissions"] && !topicFilter["feed"] && !topicFilter["*"] {
				continue
			}
			frozen := s.CDS.IsContestFrozenForPublic(fe.ContestID)
			role := "public"
			if isPrivileged {
				role = "admin"
			}
			safeEv := s.CDS.SanitizeEventForRole(fe.ContestID, fe, role, frozen)
			_ = ws.SetWriteDeadline(time.Now().Add(5 * time.Second))
			if err := ws.WriteJSON(map[string]interface{}{
				"kind":       "FEED",
				"contest_id": safeEv.ContestID,
				"topic":      safeEv.Type,
				"entity_id":  safeEv.ID,
				"payload":    safeEv.Data,
				"is_frozen":  safeEv.IsFrozen,
				"ts":         s.NTP.Now().UnixMilli(),
			}); err != nil {
				return
			}
		case <-pingTicker.C:
			_ = ws.SetWriteDeadline(time.Now().Add(5 * time.Second))
			if err := ws.WriteJSON(map[string]interface{}{
				"kind":           "TIME_SYNC",
				"server_time_ms": s.NTP.Now().UnixMilli(),
			}); err != nil {
				return
			}
		}
	}
}
