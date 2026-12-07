package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"xcpc-hub/server/internal/bus"
	"xcpc-hub/server/internal/control"
)

// broadcastExamStage pushes a stage change to exam clients and CLICS consumers.
//
// It is the single place that turns a persisted stage change into side effects:
//   - SET_EXAM_STAGE to exam clients (the only stage action the exam client handles)
//   - REGISTRATION_SEATS_UPDATED snapshot when entering seat registration
//   - a CLICS "state" event so Resolver / ICPC Live see start, freeze, end, thaw
//
// roomID limits delivery to one room; empty means the whole contest.
func (s *Server) broadcastExamStage(cid, roomID, stage, actor string) (string, int) {
	return s.broadcastExamStageMsg(cid, roomID, stage, actor, "")
}

// broadcastExamStageMsg 同 broadcastExamStage，并附带锁屏提示（选手可见，如暂停原因）。
func (s *Server) broadcastExamStageMsg(cid, roomID, stage, actor, message string) (string, int) {
	scope := control.Scope{Type: "CONTEST", Target: cid}
	if roomID != "" {
		scope = control.Scope{Type: "ROOM", Target: roomID}
	}
	if roomID == "" {
		if st, err := s.CDS.GetContestState(cid); err == nil {
			_, _ = s.CDS.AppendEvent(cid, "state", nil, st, false)
		}
	}
	cmdID, delivered := s.CtrlHub.DispatchCommand(cid, scope, "SET_EXAM_STAGE", map[string]string{
		"contest_id":  cid,
		"stage":       ClientExamStage(stage),
		"message":     message,
		"server_time": s.NTP.Now().Format("2006-01-02T15:04:05.000+08:00"),
	}, actor)
	if stage == "SEAT_REGISTRATION" {
		if snap, err := s.RoomSvc.ListRegistrationSeats(cid, roomID); err == nil {
			s.CtrlHub.DispatchCommand(cid, scope, "REGISTRATION_SEATS_UPDATED", snap, actor)
		}
	}
	// 全场推送比赛中阶段时，单独暂停的机房仍保持锁定，不能被全场指令“顺带”解锁
	if roomID == "" && (stage == "RUNNING" || stage == "FROZEN") {
		for _, rid := range s.pausedRooms(cid) {
			s.CtrlHub.DispatchCommand(cid, control.Scope{Type: "ROOM", Target: rid}, "SET_EXAM_STAGE", map[string]string{
				"contest_id":  cid,
				"stage":       "PAUSED_LOCKED",
				"message":     "本机房暂停中，请等待监考员通知",
				"server_time": s.NTP.Now().Format("2006-01-02T15:04:05.000+08:00"),
			}, actor)
		}
	}
	return cmdID, delivered
}

// pausedRooms 返回当前处于“机房暂停”的机房（以每个机房最近一条阶段日志为准）。
func (s *Server) pausedRooms(cid string) []string {
	var out []string
	rows, err := s.Store.DB.Query(`
		SELECT l.room_id, l.to_stage FROM schedule_logs l
		WHERE l.contest_id = ? AND l.room_id != '' AND l.to_stage != ''
		  AND l.created_at = (SELECT MAX(created_at) FROM schedule_logs x WHERE x.contest_id = l.contest_id AND x.room_id = l.room_id AND x.to_stage != '')`, cid)
	if err != nil {
		return nil
	}
	defer rows.Close()
	seen := map[string]bool{}
	for rows.Next() {
		var rid, to string
		if rows.Scan(&rid, &to) == nil && to == "PAUSED_LOCKED" && !seen[rid] {
			seen[rid] = true
			out = append(out, rid)
		}
	}
	return out
}

// roomExtraSeconds 机房级延时总秒数：手动延时（extra_minutes）+ 机房暂停补回（paused_seconds）。
func (s *Server) roomExtraSeconds(cid, roomID string) int {
	var raw string
	_ = s.Store.DB.QueryRow(`SELECT COALESCE(room_extensions,'{}') FROM contests WHERE id = ?`, cid).Scan(&raw)
	m := map[string]map[string]interface{}{}
	_ = json.Unmarshal([]byte(raw), &m)
	cur := m[roomID]
	if cur == nil {
		return 0
	}
	total := 0
	if v, ok := cur["extra_minutes"].(float64); ok {
		total += int(v) * 60
	}
	if v, ok := cur["paused_seconds"].(float64); ok {
		total += int(v)
	}
	return total
}

// addRoomPausedSeconds 把机房暂停时长记入该机房延时（暂停期间计时冻结）。
func (s *Server) addRoomPausedSeconds(cid, roomID string, sec int) {
	var raw string
	_ = s.Store.DB.QueryRow(`SELECT COALESCE(room_extensions,'{}') FROM contests WHERE id = ?`, cid).Scan(&raw)
	m := map[string]map[string]interface{}{}
	_ = json.Unmarshal([]byte(raw), &m)
	cur := m[roomID]
	if cur == nil {
		cur = map[string]interface{}{}
	}
	prev, _ := cur["paused_seconds"].(float64)
	cur["paused_seconds"] = int(prev) + sec
	cur["updated_at"] = s.NTP.Now().Format(time.RFC3339)
	m[roomID] = cur
	b, _ := json.Marshal(m)
	_, _ = s.Store.DB.Exec(`UPDATE contests SET room_extensions = ? WHERE id = ?`, string(b), cid)
}

// handleToggleSeatRegistration switches the contest into or out of seat registration mode
// (05 §2 赛程控制 · 机位登记模式). Leaving registration returns to PRE_LOCKED.
func (s *Server) handleToggleSeatRegistration(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	var req struct {
		Enabled bool   `json:"enabled"`
		RoomID  string `json:"room_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "请求格式不正确"})
		return
	}
	var curStage string
	if err := s.Store.DB.QueryRow(`SELECT exam_stage FROM contests WHERE id = ?`, cid).Scan(&curStage); err != nil {
		respondJSON(w, http.StatusNotFound, map[string]string{"error": "赛事不存在"})
		return
	}
	target := "PRE_LOCKED"
	if req.Enabled {
		if curStage != "PRE_LOCKED" && curStage != "SEAT_REGISTRATION" {
			respondJSON(w, http.StatusBadRequest, map[string]string{"error": "只能在检录开始前开启机位登记"})
			return
		}
		target = "SEAT_REGISTRATION"
	} else if curStage != "SEAT_REGISTRATION" {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "当前不在机位登记模式"})
		return
	}
	if req.RoomID == "" {
		_, _ = s.Store.DB.Exec(`UPDATE contests SET exam_stage = ? WHERE id = ?`, target, cid)
	}
	actor := s.actorName(r)
	_, delivered := s.broadcastExamStage(cid, req.RoomID, target, actor)
	action := "关闭机位登记"
	if req.Enabled {
		action = "开启机位登记"
	}
	s.recordScheduleLog(cid, req.RoomID, actor, curStage, target, action, "", fmt.Sprintf("送达 %d 台", delivered))
	s.auditFromReq(r, cid, action, "contest", cid, "", "medium")
	s.Bus.PublishSystem(bus.SystemEvent{
		ContestID: cid,
		Topic:     "stage",
		Payload:   map[string]interface{}{"stage": target, "room_id": req.RoomID, "delivered": delivered},
	})
	respondJSON(w, http.StatusOK, map[string]interface{}{"exam_stage": target, "delivered": delivered})
}

// applyControlMode persists the scheduling mode and notifies exam clients.
func (s *Server) applyControlMode(cid, rawMode, actor string) string {
	mode := NormalizeControlMode(rawMode)
	_, _ = s.Store.DB.Exec(`UPDATE contests SET control_mode = ? WHERE id = ?`, mode, cid)
	if mode == ControlModeAuto {
		s.TickAutoLifecycleOnce(s.NTP.Now())
	}
	var curStage string
	_ = s.Store.DB.QueryRow(`SELECT exam_stage FROM contests WHERE id = ?`, cid).Scan(&curStage)
	s.CtrlHub.DispatchCommand(cid, control.Scope{Type: "CONTEST", Target: cid}, "SET_CONTROL_MODE", map[string]interface{}{
		"contest_id":   cid,
		"control_mode": mode,
		"stage":        curStage,
		"server_time":  s.NTP.Now().Format(time.RFC3339),
	}, actor)
	return mode
}

func (s *Server) actorName(r *http.Request) string {
	if subj := s.resolveRequestSubject(r); subj != nil && subj.DisplayName != "" {
		return subj.DisplayName
	}
	return "系统"
}
