package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"xcpc-hub/server/internal/bus"
	"xcpc-hub/server/internal/control"
)

// 求助工单页（原型 console-tickets.html）：看板列表、统计、转派候选人、带结果的完成。

type ticketRow struct {
	ID         string `json:"id"`
	RoomID     string `json:"room_id"`
	RoomName   string `json:"room_name"`
	SeatCode   string `json:"seat_code"`
	TeamID     string `json:"team_id"`
	TeamName   string `json:"team_name"`
	OrgName    string `json:"org_name"`
	DeviceID   string `json:"device_id"`
	Category   string `json:"category"`
	Message    string `json:"message"`
	Status     string `json:"status"`
	Assignee   string `json:"assignee"`
	Resolution string `json:"resolution"`
	CreatedAt  string `json:"created_at"`
	AcceptedAt string `json:"accepted_at"`
	ResolvedAt string `json:"resolved_at"`
}

// handleTicketBoard GET /contests/{cid}/helpdesk/board —— 看板数据与统计（今日单量、平均响应）。
func (s *Server) handleTicketBoard(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	subj := s.resolveRequestSubject(r)
	rows, err := s.Store.DB.Query(`
		SELECT tk.id, tk.room_id, COALESCE(rm.name, tk.room_id), tk.seat_code, tk.team_id, COALESCE(t.name,''),
		       COALESCE(o.name, t.department_name, ''), tk.device_id, tk.category, tk.message, tk.status, tk.assignee,
		       COALESCE(tk.resolution,''), tk.created_at, COALESCE(tk.accepted_at,''), COALESCE(tk.resolved_at,'')
		FROM floor_tickets tk
		LEFT JOIN teams t ON t.contest_id = tk.contest_id AND t.id = tk.team_id
		LEFT JOIN organizations o ON o.contest_id = t.contest_id AND o.id = t.org_id
		LEFT JOIN rooms rm ON rm.id = tk.room_id
		WHERE tk.contest_id = ?
		ORDER BY tk.created_at DESC LIMIT 1000
	`, cid)
	list := []ticketRow{}
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var t ticketRow
			if rows.Scan(&t.ID, &t.RoomID, &t.RoomName, &t.SeatCode, &t.TeamID, &t.TeamName, &t.OrgName, &t.DeviceID,
				&t.Category, &t.Message, &t.Status, &t.Assignee, &t.Resolution, &t.CreatedAt, &t.AcceptedAt, &t.ResolvedAt) != nil {
				continue
			}
			if subj != nil && !subj.AllowsRoom(t.RoomID) {
				continue
			}
			list = append(list, t)
		}
	}

	// 统计：今日单量（按服务器本地日期）与平均响应时长（创建 → 接单，取已接单的工单）
	now := s.NTP.Now()
	today := now.Format("2006-01-02")
	todayCount, respN := 0, 0
	var respSum time.Duration
	for _, t := range list {
		ct, err1 := time.Parse(time.RFC3339, t.CreatedAt)
		if err1 == nil && ct.In(now.Location()).Format("2006-01-02") == today {
			todayCount++
		}
		if at, err2 := time.Parse(time.RFC3339, t.AcceptedAt); err1 == nil && err2 == nil && !at.Before(ct) {
			respSum += at.Sub(ct)
			respN++
		}
	}
	avg := 0
	if respN > 0 {
		avg = int((respSum / time.Duration(respN)).Seconds())
	}
	respondJSON(w, http.StatusOK, map[string]interface{}{
		"tickets":          list,
		"today_count":      todayCount,
		"avg_response_sec": avg,
		"server_time":      now.Format(time.RFC3339),
	})
}

// handleTicketAssignees GET /contests/{cid}/helpdesk/{id}/assignees —— 可转派的工作人员（有接单权限、管辖该机房）及其处理中单数。
func (s *Server) handleTicketAssignees(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	tid := r.PathValue("id")
	var roomID string
	_ = s.Store.DB.QueryRow(`SELECT room_id FROM floor_tickets WHERE id = ? AND contest_id = ?`, tid, cid).Scan(&roomID)

	busy := map[string]int{}
	if rows, err := s.Store.DB.Query(`SELECT assignee, COUNT(*) FROM floor_tickets WHERE contest_id = ? AND status = 'CLAIMED' AND assignee != '' GROUP BY assignee`, cid); err == nil {
		for rows.Next() {
			var a string
			var n int
			if rows.Scan(&a, &n) == nil {
				busy[a] = n
			}
		}
		rows.Close()
	}

	type cand struct {
		Username    string `json:"username"`
		DisplayName string `json:"display_name"`
		Roles       string `json:"roles"`
		Scope       string `json:"scope"`
		Busy        int    `json:"busy"`
	}
	out := []cand{}
	rows, err := s.Store.DB.Query(`SELECT username FROM portal_users WHERE COALESCE(status,'active') != 'disabled' ORDER BY username`)
	if err == nil {
		var names []string
		for rows.Next() {
			var u string
			if rows.Scan(&u) == nil {
				names = append(names, u)
			}
		}
		rows.Close()
		for _, u := range names {
			subj := s.Store.ResolveSubject(u, cid)
			if subj == nil || !subj.HasPerm("ticket.handle") || !subj.AllowsTarget("ticket.handle", cid, roomID, "", "") {
				continue
			}
			scope := "全部机房"
			if !subj.HasWildcard && len(subj.RoomScopes) > 0 && !containsStr(subj.RoomScopes, "all") && !containsStr(subj.RoomScopes, "*") {
				scope = strings.Join(s.roomNames(subj.RoomScopes), "、")
			}
			out = append(out, cand{
				Username: u, DisplayName: subj.DisplayName, Roles: strings.Join(subj.RoleNames, "、"),
				Scope: scope, Busy: busy[subj.DisplayName],
			})
		}
	}
	// 空闲优先，其次按处理中单数
	sort.SliceStable(out, func(i, j int) bool { return out[i].Busy < out[j].Busy })
	respondJSON(w, http.StatusOK, map[string]interface{}{"assignees": out})
}

func containsStr(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

func (s *Server) roomNames(ids []string) []string {
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		var name string
		if s.Store.DB.QueryRow(`SELECT name FROM rooms WHERE id = ?`, id).Scan(&name) != nil || name == "" {
			name = id
		}
		out = append(out, name)
	}
	return out
}

// handleCompleteTicket POST /contests/{cid}/helpdesk/{id}/complete —— 完成工单：记录处理结果与说明，可申请补偿时间（仅登记，需赛事主管确认）。
func (s *Server) handleCompleteTicket(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	tid := r.PathValue("id")
	var req struct {
		Outcome            string `json:"outcome"` // fixed | replaced | swapped | none
		Note               string `json:"note"`
		CompensationMinute int    `json:"compensation_minutes"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	outcomeCN := map[string]string{"fixed": "已修复", "replaced": "已更换设备", "swapped": "已换座", "none": "无需处理"}[req.Outcome]
	if outcomeCN == "" {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "请选择处理结果"})
		return
	}
	if req.CompensationMinute < 0 || req.CompensationMinute > 60 {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "补偿时间需在 0 ~ 60 分钟之间"})
		return
	}
	var roomID, status, devID, teamID, seatCode string
	if err := s.Store.DB.QueryRow(`SELECT room_id, status, device_id, team_id, seat_code FROM floor_tickets WHERE id = ? AND contest_id = ?`, tid, cid).
		Scan(&roomID, &status, &devID, &teamID, &seatCode); err != nil {
		respondJSON(w, http.StatusNotFound, map[string]string{"error": "工单不存在"})
		return
	}
	subj := s.resolveRequestSubject(r)
	if subj != nil && !subj.AllowsRoom(roomID) {
		respondJSON(w, http.StatusForbidden, map[string]string{"error": "你没有该机房的操作权限"})
		return
	}
	if status == "RESOLVED" {
		respondJSON(w, http.StatusConflict, map[string]string{"error": "工单已完成"})
		return
	}
	actor := s.actorName(r)
	resolution := outcomeCN
	if n := strings.TrimSpace(req.Note); n != "" {
		resolution += "：" + n
	}
	if req.CompensationMinute > 0 {
		resolution += fmt.Sprintf("（申请补偿 %d 分钟，待赛事主管确认）", req.CompensationMinute)
	}
	nowISO := s.NTP.Now().Format(time.RFC3339)
	_, _ = s.Store.DB.Exec(`
		UPDATE floor_tickets SET status = 'RESOLVED', resolution = ?, resolved_at = ?,
		       assignee = CASE WHEN assignee = '' THEN ? ELSE assignee END,
		       accepted_at = CASE WHEN COALESCE(accepted_at,'') = '' THEN ? ELSE accepted_at END
		WHERE id = ? AND contest_id = ?
	`, resolution, nowISO, actor, nowISO, tid, cid)
	if devID != "" {
		s.CtrlHub.DispatchCommand(cid, control.Scope{Type: "CLIENT", Target: devID}, "TICKET_UPDATE", map[string]string{
			"ticket_id": tid, "status": "RESOLVED", "assignee": actor, "message": "求助已处理完成",
		}, actor)
	}
	risk := "low"
	if req.CompensationMinute > 0 {
		risk = "medium"
	}
	s.auditFromReq(r, cid, "完成求助工单", "ticket", tid, fmt.Sprintf("%s %s · %s", seatCode, teamID, resolution), risk)
	s.Bus.PublishSystem(bus.SystemEvent{ContestID: cid, Topic: "tickets", Payload: map[string]string{"id": tid, "status": "RESOLVED"}})
	respondJSON(w, http.StatusOK, map[string]string{"id": tid, "status": "RESOLVED", "resolution": resolution})
}
