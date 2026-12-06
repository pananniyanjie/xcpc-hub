package api

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"xcpc-hub/server/internal/bus"
	"xcpc-hub/server/internal/cds"
	"xcpc-hub/server/internal/control"
)

// 05 §5 广播与澄清：类型（通知 / 题目澄清）、级别、范围（全场 / 指定机房 / 指定队伍）、同时显示在赛场大屏。
// 送达与确认来自考试端回执：收到广播时上报“已送达”，选手点击确认时上报“已确认”。
// 统计口径：范围内已排座的队伍（每队一台考试机）。

type bcastTarget struct {
	TeamID, TeamName, SeatCode, RoomID string
}

// broadcastTargets 返回广播范围内已排座的队伍。
func (s *Server) broadcastTargets(cid string, rooms, teams []string) []bcastTarget {
	q := `SELECT t.id, t.name, st.seat_code, st.room_id FROM seat_assignments sa
		JOIN teams t ON t.id = sa.team_id JOIN seats st ON st.id = sa.seat_id
		WHERE sa.contest_id = ?`
	args := []any{cid}
	if len(teams) > 0 {
		q += ` AND t.id IN (` + placeholders(len(teams)) + `)`
		for _, x := range teams {
			args = append(args, x)
		}
	} else if len(rooms) > 0 {
		q += ` AND st.room_id IN (` + placeholders(len(rooms)) + `)`
		for _, x := range rooms {
			args = append(args, x)
		}
	}
	q += ` ORDER BY st.seat_code`
	out := []bcastTarget{}
	rows, err := s.Store.DB.Query(q, args...)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var t bcastTarget
		if rows.Scan(&t.TeamID, &t.TeamName, &t.SeatCode, &t.RoomID) == nil {
			out = append(out, t)
		}
	}
	return out
}

func placeholders(n int) string {
	if n <= 0 {
		return "''"
	}
	return strings.TrimSuffix(strings.Repeat("?,", n), ",")
}

func (s *Server) handleCreateBroadcastV2(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	var req struct {
		Type      string   `json:"type"`
		Level     string   `json:"level"`
		Scope     string   `json:"scope"`
		RoomID    string   `json:"room_id"` // 兼容旧调用
		RoomIDs   []string `json:"room_ids"`
		TeamIDs   []string `json:"team_ids"`
		ProblemID string   `json:"problem_id"`
		Title     string   `json:"title"`
		Content   string   `json:"content"`
		Screen    bool     `json:"screen"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.Content) == "" {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "请填写广播内容"})
		return
	}
	req.Title, req.Content = strings.TrimSpace(req.Title), strings.TrimSpace(req.Content)
	if req.Type != "clarification" {
		req.Type = "notice"
	}
	switch strings.ToUpper(req.Level) {
	case "WARN", "URGENT":
		req.Level = strings.ToUpper(req.Level)
	default:
		req.Level = "INFO"
	}
	if req.Scope == "" {
		req.Scope = "all"
		if req.RoomID != "" {
			req.Scope, req.RoomIDs = "rooms", []string{req.RoomID}
		}
	}
	var probLabel string
	if req.Type == "clarification" {
		if req.ProblemID == "" {
			respondJSON(w, http.StatusBadRequest, map[string]string{"error": "题目澄清请选择关联题目"})
			return
		}
		if s.Store.DB.QueryRow(`SELECT label FROM problems WHERE contest_id = ? AND id = ?`, cid, req.ProblemID).Scan(&probLabel) != nil {
			respondJSON(w, http.StatusBadRequest, map[string]string{"error": "关联题目不存在"})
			return
		}
	}
	if req.Title == "" {
		req.Title = "赛务通知"
		if probLabel != "" {
			req.Title = "题目 " + probLabel + " 澄清"
		}
	}
	if utf8.RuneCountInString(req.Title) > 30 {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "标题不能超过 30 字"})
		return
	}
	subj := s.resolveRequestSubject(r)
	switch req.Scope {
	case "all":
		req.RoomIDs, req.TeamIDs = nil, nil
		if subj == nil || !subj.HasPerm("broadcast.send.all") {
			respondJSON(w, http.StatusForbidden, map[string]string{"error": "全场广播需要“全场广播”权限，请选择你负责的机房", "permission": "broadcast.send.all"})
			return
		}
	case "rooms":
		req.TeamIDs = nil
		if len(req.RoomIDs) == 0 {
			respondJSON(w, http.StatusBadRequest, map[string]string{"error": "请选择机房"})
			return
		}
		for _, rid := range req.RoomIDs {
			if subj == nil || !subj.AllowsRoom(rid) {
				respondJSON(w, http.StatusForbidden, map[string]string{"error": "你没有所选机房的广播权限"})
				return
			}
		}
	case "teams":
		req.RoomIDs = nil
		if len(req.TeamIDs) == 0 {
			respondJSON(w, http.StatusBadRequest, map[string]string{"error": "请选择队伍"})
			return
		}
		ts := s.broadcastTargets(cid, nil, req.TeamIDs)
		if len(ts) < len(req.TeamIDs) {
			respondJSON(w, http.StatusBadRequest, map[string]string{"error": "所选队伍中有未排座的队伍，考试端无法收到"})
			return
		}
		for _, t := range ts {
			if subj == nil || !subj.AllowsRoom(t.RoomID) {
				respondJSON(w, http.StatusForbidden, map[string]string{"error": "所选队伍中有不在你负责机房的队伍"})
				return
			}
		}
	default:
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "广播范围无效"})
		return
	}
	// 大屏只显示全场广播
	channels := []string{"exam", "rider"}
	if req.Screen && req.Scope == "all" {
		channels = append(channels, "screen")
	}
	if req.Scope == "all" {
		channels = append(channels, "portal")
	}
	chJSON, _ := json.Marshal(channels)
	rmJSON, _ := json.Marshal(nonNil(req.RoomIDs))
	tmJSON, _ := json.Marshal(nonNil(req.TeamIDs))
	roomCol := ""
	if len(req.RoomIDs) == 1 {
		roomCol = req.RoomIDs[0]
	}
	requireAck := 0
	if req.Level == "URGENT" {
		requireAck = 1
	}
	id := cds.UniqID("brd")
	now := s.NTP.Now().Format(time.RFC3339)
	if _, err := s.Store.DB.Exec(`INSERT INTO broadcasts (id, contest_id, room_id, level, title, content, channels, created_at, broadcast_type, problem_id, target_rooms, target_teams, require_ack)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, id, cid, roomCol, req.Level, req.Title, req.Content, string(chJSON), now, req.Type, req.ProblemID, string(rmJSON), string(tmJSON), requireAck); err != nil {
		respondJSON(w, http.StatusInternalServerError, map[string]string{"error": "保存失败"})
		return
	}
	payload := map[string]any{"id": id, "contest_id": cid, "room_id": roomCol, "level": req.Level, "title": req.Title, "content": req.Content, "created_at": now,
		"type": req.Type, "problem_id": req.ProblemID, "scope": req.Scope, "screen": req.Screen && req.Scope == "all"}
	s.Bus.PublishSystem(bus.SystemEvent{ContestID: cid, Topic: "broadcast", Payload: payload})
	if s.CtrlHub != nil {
		switch req.Scope {
		case "all":
			s.CtrlHub.DispatchCommand(cid, control.Scope{Type: "CONTEST", Target: cid}, "SHOW_BROADCAST", payload, "director")
		case "rooms":
			for _, rid := range req.RoomIDs {
				s.CtrlHub.DispatchCommand(cid, control.Scope{Type: "ROOM", Target: rid}, "SHOW_BROADCAST", payload, "director")
			}
		case "teams":
			// 定向到队伍座位上的考试机；离线的机器上线后补发
			ph := placeholders(len(req.TeamIDs))
			args := []any{cid}
			for _, t := range req.TeamIDs {
				args = append(args, t)
			}
			if rows, err := s.Store.DB.Query(`SELECT DISTINCT d.client_id FROM devices d JOIN seat_assignments sa ON sa.seat_id = d.seat_id
				WHERE sa.contest_id = ? AND d.client_type = 'exam' AND sa.team_id IN (`+ph+`)`, args...); err == nil {
				var ids []string
				for rows.Next() {
					var c string
					if rows.Scan(&c) == nil {
						ids = append(ids, c)
					}
				}
				rows.Close()
				for _, c := range ids {
					s.CtrlHub.DispatchCommand(cid, control.Scope{Type: "CLIENT", Target: c}, "SHOW_BROADCAST", payload, "director")
				}
			}
		}
	}
	risk := "low"
	if req.Level == "URGENT" {
		risk = "medium"
	}
	s.auditFromReq(r, cid, "发布广播", "broadcast", id, req.Title, risk)
	respondJSON(w, http.StatusOK, map[string]string{"id": id})
}

func nonNil(v []string) []string {
	if v == nil {
		return []string{}
	}
	return v
}

type bcastRow struct {
	ID, RoomID, Level, Title, Content, CreatedAt, Type, ProblemID, Channels string
	Rooms, Teams                                                            []string
}

func (s *Server) loadBroadcastRows(cid, id string) []bcastRow {
	q := `SELECT id, room_id, level, title, content, created_at, COALESCE(broadcast_type,'notice'), COALESCE(problem_id,''), COALESCE(channels,''), COALESCE(target_rooms,'[]'), COALESCE(target_teams,'[]')
		FROM broadcasts WHERE contest_id = ?`
	args := []any{cid}
	if id != "" {
		q += ` AND id = ?`
		args = append(args, id)
	}
	q += ` ORDER BY created_at DESC LIMIT 100`
	out := []bcastRow{}
	rows, err := s.Store.DB.Query(q, args...)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var b bcastRow
		var rm, tm string
		if rows.Scan(&b.ID, &b.RoomID, &b.Level, &b.Title, &b.Content, &b.CreatedAt, &b.Type, &b.ProblemID, &b.Channels, &rm, &tm) != nil {
			continue
		}
		_ = json.Unmarshal([]byte(rm), &b.Rooms)
		_ = json.Unmarshal([]byte(tm), &b.Teams)
		if len(b.Rooms) == 0 && b.RoomID != "" {
			b.Rooms = []string{b.RoomID}
		}
		out = append(out, b)
	}
	return out
}

func (b bcastRow) Scope() string {
	if len(b.Teams) > 0 {
		return "teams"
	}
	if len(b.Rooms) > 0 {
		return "rooms"
	}
	return "all"
}

// broadcastReceiptMap: team_id -> (delivered_at, acked_at)；没有队伍信息的回执按 client_id 计。
func (s *Server) broadcastReceiptMap(bid string) map[string][2]string {
	m := map[string][2]string{}
	rows, err := s.Store.DB.Query(`SELECT client_id, team_id, delivered_at, acked_at FROM broadcast_receipts WHERE broadcast_id = ?`, bid)
	if err != nil {
		return m
	}
	defer rows.Close()
	for rows.Next() {
		var c, t, d, a string
		if rows.Scan(&c, &t, &d, &a) != nil {
			continue
		}
		k := t
		if k == "" {
			k = "client:" + c
		}
		old := m[k]
		if old[0] == "" || (d != "" && d < old[0]) {
			old[0] = d
		}
		if a != "" && (old[1] == "" || a < old[1]) {
			old[1] = a
		}
		m[k] = old
	}
	return m
}

func (s *Server) handleListBroadcastsV2(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	list := s.loadBroadcastRows(cid, "")
	probs := map[string]string{}
	if rows, err := s.Store.DB.Query(`SELECT id, label FROM problems WHERE contest_id = ?`, cid); err == nil {
		for rows.Next() {
			var id, l string
			if rows.Scan(&id, &l) == nil {
				probs[id] = l
			}
		}
		rows.Close()
	}
	out := []map[string]any{}
	for _, b := range list {
		targets := s.broadcastTargets(cid, b.Rooms, b.Teams)
		rec := s.broadcastReceiptMap(b.ID)
		delivered, acked := 0, 0
		in := map[string]bool{}
		for _, t := range targets {
			in[t.TeamID] = true
			if v, ok := rec[t.TeamID]; ok {
				delivered++
				if v[1] != "" {
					acked++
				}
			}
		}
		out = append(out, map[string]any{
			"id": b.ID, "room_id": b.RoomID, "level": b.Level, "title": b.Title, "content": b.Content, "created_at": b.CreatedAt,
			"type": b.Type, "problem_id": b.ProblemID, "problem_label": probs[b.ProblemID], "scope": b.Scope(), "room_ids": nonNil(b.Rooms), "team_ids": nonNil(b.Teams),
			"screen": strings.Contains(b.Channels, "screen"), "target_count": len(targets), "delivered_count": delivered, "acked_count": acked,
		})
	}
	respondJSON(w, http.StatusOK, out)
}

func (s *Server) handleBroadcastReceiptsV2(w http.ResponseWriter, r *http.Request) {
	cid, bid := r.PathValue("cid"), r.PathValue("id")
	list := s.loadBroadcastRows(cid, bid)
	if len(list) == 0 {
		respondJSON(w, http.StatusNotFound, map[string]string{"error": "广播不存在"})
		return
	}
	b := list[0]
	targets := s.broadcastTargets(cid, b.Rooms, b.Teams)
	rec := s.broadcastReceiptMap(bid)
	rooms := map[string]string{}
	if rows, err := s.Store.DB.Query(`SELECT id, name FROM rooms`); err == nil {
		for rows.Next() {
			var id, n string
			if rows.Scan(&id, &n) == nil {
				rooms[id] = n
			}
		}
		rows.Close()
	}
	items := []map[string]string{}
	delivered, acked := 0, 0
	for _, t := range targets {
		v := rec[t.TeamID]
		st := "pending"
		if v[1] != "" {
			st = "acked"
			acked++
			delivered++
		} else if v[0] != "" {
			st = "delivered"
			delivered++
		}
		items = append(items, map[string]string{"team_id": t.TeamID, "team_name": t.TeamName, "seat_code": t.SeatCode, "room_name": rooms[t.RoomID], "status": st, "delivered_at": v[0], "acked_at": v[1]})
	}
	respondJSON(w, http.StatusOK, map[string]any{"broadcast_id": bid, "target_count": len(targets), "delivered_count": delivered, "acked_count": acked, "items": items})
}

// handleBroadcastAckV2 考试端回执：stage=delivered 只记录送达；其余视为选手已确认。
func (s *Server) handleBroadcastAckV2(w http.ResponseWriter, r *http.Request) {
	bid := r.PathValue("id")
	var req struct {
		ClientID string `json:"client_id"`
		TeamID   string `json:"team_id"`
		Stage    string `json:"stage"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	if req.ClientID == "" {
		req.ClientID = "unknown_" + req.TeamID
	}
	now := s.NTP.Now().Format(time.RFC3339)
	if req.Stage == "delivered" {
		_, _ = s.Store.DB.Exec(`INSERT INTO broadcast_receipts (broadcast_id, client_id, team_id, delivered_at, acked_at) VALUES (?, ?, ?, ?, '')
			ON CONFLICT(broadcast_id, client_id) DO NOTHING`, bid, req.ClientID, req.TeamID, now)
		respondJSON(w, http.StatusOK, map[string]bool{"delivered": true})
		return
	}
	_, _ = s.Store.DB.Exec(`INSERT INTO broadcast_receipts (broadcast_id, client_id, team_id, delivered_at, acked_at) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(broadcast_id, client_id) DO UPDATE SET acked_at = excluded.acked_at,
			delivered_at = CASE WHEN broadcast_receipts.delivered_at = '' THEN excluded.delivered_at ELSE broadcast_receipts.delivered_at END,
			team_id = CASE WHEN broadcast_receipts.team_id = '' THEN excluded.team_id ELSE broadcast_receipts.team_id END`, bid, req.ClientID, req.TeamID, now, now)
	respondJSON(w, http.StatusOK, map[string]bool{"acked": true})
}
