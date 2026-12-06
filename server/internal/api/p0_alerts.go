package api

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"xcpc-hub/server/internal/bus"
	"xcpc-hub/server/internal/control"
)

// 告警研判页（原型 console-alerts.html）所需的列表、提醒选手、撤回初判与导出接口。

type alertRow struct {
	ID          string          `json:"id"`
	RoomID      string          `json:"room_id"`
	RoomName    string          `json:"room_name"`
	SeatCode    string          `json:"seat_code"`
	TeamID      string          `json:"team_id"`
	TeamName    string          `json:"team_name"`
	OrgName     string          `json:"org_name"`
	DeviceID    string          `json:"device_id"`
	Severity    string          `json:"severity"`
	AlertType   string          `json:"alert_type"`
	Title       string          `json:"title"`
	Detail      json.RawMessage `json:"detail"`
	Screenshot  string          `json:"screenshot_url"`
	VideoOffset int             `json:"video_offset_sec"`
	HitCount    int             `json:"hit_count"`
	Status      string          `json:"status"`
	HandledBy   string          `json:"handled_by"`
	TriageNote  string          `json:"triage_note"`
	IgnoreWhy   string          `json:"ignore_reason"`
	Verdict     string          `json:"verdict_action"`
	VerdictWhy  string          `json:"verdict_reason"`
	VerdictBy   string          `json:"verdict_by"`
	VerdictAt   string          `json:"verdict_at"`
	CreatedAt   string          `json:"created_at"`
	UpdatedAt   string          `json:"updated_at"`
}

// queryAlerts 读取告警（含队名、单位、机房名、研判与终判字段），按本人管辖机房过滤。
func (s *Server) queryAlerts(cid, roomID string, allows func(string) bool) []alertRow {
	rows, err := s.Store.DB.Query(`
		SELECT a.id, a.room_id, COALESCE(rm.name, a.room_id), a.seat_code, a.team_id, COALESCE(t.name,''),
		       COALESCE(o.name, t.department_name, ''), a.device_id, a.severity, a.alert_type, a.title, a.detail_json,
		       a.screenshot_url, a.video_offset_sec, a.hit_count, a.status, a.handled_by,
		       COALESCE(a.triage_note,''), COALESCE(a.ignore_reason,''), COALESCE(a.verdict_action,''),
		       COALESCE(a.verdict_reason,''), COALESCE(a.verdict_by,''), COALESCE(a.verdict_at,''),
		       a.created_at, COALESCE(a.updated_at, a.created_at)
		FROM proctor_alerts a
		LEFT JOIN teams t ON t.contest_id = a.contest_id AND t.id = a.team_id
		LEFT JOIN organizations o ON o.contest_id = t.contest_id AND o.id = t.org_id
		LEFT JOIN rooms rm ON rm.id = a.room_id
		WHERE a.contest_id = ? AND (? = '' OR a.room_id = ?)
		ORDER BY a.created_at DESC LIMIT 500
	`, cid, roomID, roomID)
	out := []alertRow{}
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var a alertRow
		var det string
		if rows.Scan(&a.ID, &a.RoomID, &a.RoomName, &a.SeatCode, &a.TeamID, &a.TeamName, &a.OrgName, &a.DeviceID,
			&a.Severity, &a.AlertType, &a.Title, &det, &a.Screenshot, &a.VideoOffset, &a.HitCount, &a.Status, &a.HandledBy,
			&a.TriageNote, &a.IgnoreWhy, &a.Verdict, &a.VerdictWhy, &a.VerdictBy, &a.VerdictAt, &a.CreatedAt, &a.UpdatedAt) != nil {
			continue
		}
		if allows != nil && !allows(a.RoomID) {
			continue
		}
		if !json.Valid([]byte(det)) || det == "" {
			det = "{}"
		}
		a.Detail = json.RawMessage(det)
		out = append(out, a)
	}
	return out
}

// handleListAlertsV2 GET /contests/{cid}/proctor/alerts/board —— 告警研判页列表。
func (s *Server) handleListAlertsV2(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	subj := s.resolveRequestSubject(r)
	var allows func(string) bool
	if subj != nil {
		allows = subj.AllowsRoom
	}
	respondJSON(w, http.StatusOK, map[string]interface{}{
		"alerts": s.queryAlerts(cid, r.URL.Query().Get("room_id"), allows),
	})
}

// handleAlertRemind POST /contests/{cid}/proctor/alerts/{id}/remind —— 向该机位考试机发送监考提醒（不改变告警状态）。
func (s *Server) handleAlertRemind(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	aid := r.PathValue("id")
	var req struct {
		Content string `json:"content"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	content := strings.TrimSpace(req.Content)
	if content == "" {
		content = "监考提醒：请遵守考场纪律，仅使用允许的软件与网站。"
	}
	var roomID, seatCode, deviceID, title string
	if err := s.Store.DB.QueryRow(`SELECT room_id, seat_code, device_id, title FROM proctor_alerts WHERE id = ? AND contest_id = ?`, aid, cid).
		Scan(&roomID, &seatCode, &deviceID, &title); err != nil {
		respondJSON(w, http.StatusNotFound, map[string]string{"error": "告警不存在"})
		return
	}
	if subj := s.resolveRequestSubject(r); subj != nil && !subj.AllowsRoom(roomID) {
		respondJSON(w, http.StatusForbidden, map[string]string{"error": "你没有该机房的操作权限"})
		return
	}
	// 告警未记录设备时，按机位查找当前考试机
	if deviceID == "" && seatCode != "" {
		_ = s.Store.DB.QueryRow(`
			SELECT d.client_id FROM devices d JOIN seats st ON st.id = d.seat_id
			WHERE st.seat_code = ? AND d.client_type = 'exam' ORDER BY d.last_seen_at DESC LIMIT 1
		`, seatCode).Scan(&deviceID)
	}
	if deviceID == "" {
		respondJSON(w, http.StatusConflict, map[string]string{"error": "该机位没有在线的考试机，无法发送提醒"})
		return
	}
	actor := s.actorName(r)
	s.CtrlHub.DispatchCommand(cid, control.Scope{Type: "CLIENT", Target: deviceID}, "STAFF_MESSAGE", map[string]string{
		"title": "监考提醒", "content": content, "alert_id": aid,
	}, actor)
	s.auditFromReq(r, cid, "提醒选手", "alert", aid, seatCode+" "+content, "low")
	respondJSON(w, http.StatusOK, map[string]interface{}{"id": aid, "device_id": deviceID})
}

// handleAlertUndoTriage POST /contests/{cid}/proctor/alerts/{id}/undo —— 撤回初判（关注 / 忽略）回到待研判。
// 只能撤回本人做出的、尚未终判的初判；原型中「撤销」提示按钮使用。
func (s *Server) handleAlertUndoTriage(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	aid := r.PathValue("id")
	actor := "监考员" // 与 handleAlertTriage 写入 handled_by 的规则一致
	if subj := s.resolveRequestSubject(r); subj != nil {
		actor = subj.DisplayName
	}
	// restore_status：撤回到初判之前的状态（关注中的告警被忽略后撤回，应回到“关注中”而不是“待研判”）
	var req struct {
		RestoreStatus string `json:"restore_status"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	target, keepBy := "OPEN", ""
	if req.RestoreStatus == "ACKNOWLEDGED" {
		target, keepBy = "ACKNOWLEDGED", actor
	}
	res, err := s.Store.DB.Exec(`
		UPDATE proctor_alerts SET status = ?, handled_by = ?, triage_note = '', ignore_reason = '', mute_similar = 0, updated_at = ?
		WHERE id = ? AND contest_id = ? AND status IN ('ACKNOWLEDGED','DISMISSED') AND handled_by = ?
	`, target, keepBy, s.NTP.Now().Format(time.RFC3339), aid, cid, actor)
	if err != nil {
		respondJSON(w, http.StatusInternalServerError, map[string]string{"error": "撤回失败"})
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		respondJSON(w, http.StatusConflict, map[string]string{"error": "告警状态已变化，无法撤回"})
		return
	}
	s.auditFromReq(r, cid, "撤回初判", "alert", aid, "", "low")
	s.Bus.PublishSystem(bus.SystemEvent{ContestID: cid, Topic: "alerts", Payload: map[string]interface{}{"id": aid, "status": target}})
	respondJSON(w, http.StatusOK, map[string]interface{}{"id": aid, "status": target})
}

// handleExportAlertsCSV GET /contests/{cid}/proctor/alerts.csv —— 导出告警与研判记录（UTF-8 BOM，Excel 可直接打开）。
func (s *Server) handleExportAlertsCSV(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	subj := s.resolveRequestSubject(r)
	var allows func(string) bool
	if subj != nil {
		allows = subj.AllowsRoom
	}
	list := s.queryAlerts(cid, r.URL.Query().Get("room_id"), allows)
	statusCN := map[string]string{"OPEN": "待研判", "ACKNOWLEDGED": "关注中", "CONFIRMED_CHEAT": "已确认违规", "DISMISSED": "已忽略"}
	sevCN := map[string]string{"CRITICAL": "高危", "HIGH": "高危", "WARN": "可疑", "WATCH": "可疑", "INFO": "提示"}
	penaltyCN := map[string]string{"warning": "警告", "no_award": "取消评奖资格", "disqualified": "取消比赛资格", "revoked": "已撤销"}

	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="alerts-%s.csv"`, cid))
	_, _ = w.Write([]byte("\xEF\xBB\xBF"))
	cw := csv.NewWriter(w)
	_ = cw.Write([]string{"编号", "时间", "级别", "类型", "标题", "机房", "机位", "队伍", "单位", "命中次数", "状态", "处理人", "初判备注", "忽略原因", "终判结果", "终判理由", "终判人", "终判时间"})
	for _, a := range list {
		sev := sevCN[a.Severity]
		if sev == "" {
			sev = a.Severity
		}
		_ = cw.Write([]string{
			a.ID, a.CreatedAt, sev, a.AlertType, a.Title, a.RoomName, a.SeatCode, a.TeamName, a.OrgName,
			fmt.Sprint(a.HitCount), statusCN[a.Status], a.HandledBy, a.TriageNote, a.IgnoreWhy,
			penaltyCN[a.Verdict], a.VerdictWhy, a.VerdictBy, a.VerdictAt,
		})
	}
	cw.Flush()
}
