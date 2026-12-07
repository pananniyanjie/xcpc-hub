package api

import (
	"encoding/json"
	"net/http"
	"time"

	"xcpc-hub/server/internal/bus"
)

// 赛程控制页（原型 console-schedule.html）：时间轴计划/实际时间、按机房状态（在线、暂停、延时）、变更记录、登记进度。

// handleSetControlMode PUT /contests/{cid}/schedule/mode {control_mode} —— 切换运行方式，立即生效并记入赛程记录。
func (s *Server) handleSetControlMode(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	var req struct {
		Mode string `json:"control_mode"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	if req.Mode != ControlModeAuto && req.Mode != ControlModeManual && req.Mode != ControlModeFree {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "请选择运行方式"})
		return
	}
	var cur, stage string
	if err := s.Store.DB.QueryRow(`SELECT COALESCE(control_mode,'AUTO'), exam_stage FROM contests WHERE id = ?`, cid).Scan(&cur, &stage); err != nil {
		respondJSON(w, http.StatusNotFound, map[string]string{"error": "赛事不存在"})
		return
	}
	if NormalizeControlMode(cur) == req.Mode {
		respondJSON(w, http.StatusOK, map[string]string{"control_mode": req.Mode})
		return
	}
	actor := s.actorName(r)
	mode := s.applyControlMode(cid, req.Mode, actor)
	label := map[string]string{ControlModeAuto: "按时间表自动运行", ControlModeManual: "手动推进", ControlModeFree: "准备期自由模式"}[mode]
	s.recordScheduleLog(cid, "", actor, "", "", "运行方式切换为“"+label+"”", "", "")
	s.auditFromReq(r, cid, "切换赛程运行方式", "contest", cid, label, "medium")
	s.Bus.PublishSystem(bus.SystemEvent{ContestID: cid, Topic: "stage", Payload: map[string]interface{}{"control_mode": mode, "stage": stage}})
	respondJSON(w, http.StatusOK, map[string]string{"control_mode": mode})
}

// handleScheduleBoard GET /contests/{cid}/schedule/board
func (s *Server) handleScheduleBoard(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	var stage, cmode, startRaw, extRaw string
	var started, frozen, ended, thawed string
	var durSec, frzSec int
	if err := s.Store.DB.QueryRow(`
		SELECT exam_stage, COALESCE(control_mode,'AUTO'), COALESCE(start_time,''), duration_sec, freeze_duration_sec,
		       COALESCE(started_at,''), COALESCE(frozen_at,''), COALESCE(ended_at,''), COALESCE(thawed_at,''), COALESCE(room_extensions,'{}')
		FROM contests WHERE id = ?`, cid).Scan(&stage, &cmode, &startRaw, &durSec, &frzSec, &started, &frozen, &ended, &thawed, &extRaw); err != nil {
		respondJSON(w, http.StatusNotFound, map[string]string{"error": "赛事不存在"})
		return
	}
	plan := map[string]string{}
	if st, ok := ParseContestTime(startRaw); ok {
		if durSec <= 0 {
			durSec = 14400
		}
		end := st.Add(time.Duration(durSec) * time.Second)
		plan["start"] = st.Format(time.RFC3339)
		plan["end"] = end.Format(time.RFC3339)
		if frzSec > 0 {
			plan["freeze"] = end.Add(-time.Duration(frzSec) * time.Second).Format(time.RFC3339)
		}
	}

	// 各阶段首次进入时间（来自赛程记录），补充数据库中的关键时间戳
	entered := map[string]string{}
	if rows, err := s.Store.DB.Query(`SELECT to_stage, MIN(created_at) FROM schedule_logs WHERE contest_id = ? AND room_id = '' AND to_stage != '' GROUP BY to_stage`, cid); err == nil {
		for rows.Next() {
			var st, at string
			if rows.Scan(&st, &at) == nil {
				entered[st] = at
			}
		}
		rows.Close()
	}
	for k, v := range map[string]string{"RUNNING": started, "FROZEN": frozen, "ENDED_LOCKED": ended, "THAWED": thawed} {
		if v != "" {
			entered[k] = v
		}
	}

	// 机房：机位数、考试机在线、暂停状态（最近一次本机房暂停/恢复记录）、延时
	exts := map[string]struct {
		Minutes   int    `json:"extra_minutes"`
		Reason    string `json:"reason"`
		UpdatedAt string `json:"updated_at"`
	}{}
	_ = json.Unmarshal([]byte(extRaw), &exts)
	live := map[string]bool{}
	for _, c := range s.CtrlHub.OnlineSnapshot() {
		live[c.ClientID] = true
	}
	now := s.NTP.Now()
	type roomRow struct {
		RoomID       string `json:"room_id"`
		Name         string `json:"name"`
		Seats        int    `json:"seats"`
		Devices      int    `json:"devices"`
		Online       int    `json:"online"`
		Paused       bool   `json:"paused"`
		PausedAt     string `json:"paused_at"`
		ExtraMinutes int    `json:"extra_minutes"`
		ExtReason    string `json:"ext_reason"`
		ExtAt        string `json:"ext_at"`
	}
	subj := s.resolveRequestSubject(r)
	rooms := []roomRow{}
	idx := map[string]int{}
	if rows, err := s.Store.DB.Query(`SELECT r.id, r.name, (SELECT COUNT(*) FROM seats st WHERE st.room_id = r.id AND st.status IN ('normal','spare')) FROM rooms r ORDER BY r.name`); err == nil {
		for rows.Next() {
			var rr roomRow
			if rows.Scan(&rr.RoomID, &rr.Name, &rr.Seats) == nil {
				if subj != nil && !subj.AllowsRoom(rr.RoomID) {
					continue
				}
				e := exts[rr.RoomID]
				rr.ExtraMinutes, rr.ExtReason, rr.ExtAt = e.Minutes, e.Reason, e.UpdatedAt
				idx[rr.RoomID] = len(rooms)
				rooms = append(rooms, rr)
			}
		}
		rows.Close()
	}
	totalExam, onlineExam, boundExam := 0, 0, 0
	if rows, err := s.Store.DB.Query(`SELECT client_id, room_id, seat_id, status, last_seen_at FROM devices WHERE client_type = 'exam' AND (contest_id = ? OR contest_id = '')`, cid); err == nil {
		for rows.Next() {
			var id, rid, sid, st, lsa string
			if rows.Scan(&id, &rid, &sid, &st, &lsa) != nil {
				continue
			}
			if subj != nil && rid != "" && !subj.AllowsRoom(rid) {
				continue
			}
			on := st == "online"
			if ls, e := time.Parse(time.RFC3339, lsa); on && e == nil && now.Sub(ls) > 30*time.Second {
				on = live[id]
			}
			totalExam++
			if on {
				onlineExam++
			}
			if sid != "" {
				boundExam++
			}
			if i, ok := idx[rid]; ok {
				rooms[i].Devices++
				if on {
					rooms[i].Online++
				}
			}
		}
		rows.Close()
	}
	if rows, err := s.Store.DB.Query(`
		SELECT l.room_id, l.to_stage, l.created_at FROM schedule_logs l
		WHERE l.contest_id = ? AND l.room_id != '' AND l.to_stage != ''
		  AND l.created_at = (SELECT MAX(created_at) FROM schedule_logs x WHERE x.contest_id = l.contest_id AND x.room_id = l.room_id AND x.to_stage != '')`, cid); err == nil {
		for rows.Next() {
			var rid, to, at string
			if rows.Scan(&rid, &to, &at) == nil {
				if i, ok := idx[rid]; ok && to == "PAUSED_LOCKED" {
					rooms[i].Paused, rooms[i].PausedAt = true, at
				}
			}
		}
		rows.Close()
	}
	var screens, seatTotal int
	_ = s.Store.DB.QueryRow(`SELECT COUNT(*) FROM devices WHERE client_type IN ('screen','command') AND status = 'online' AND (contest_id = ? OR contest_id = '')`, cid).Scan(&screens)
	// 座位总数与各机房一致（含备用座位），并只统计本人可见的机房
	for _, rr := range rooms {
		seatTotal += rr.Seats
	}

	// 变更记录（带机房名）
	type logRow struct {
		ID        string `json:"id"`
		RoomID    string `json:"room_id"`
		RoomName  string `json:"room_name"`
		Actor     string `json:"actor"`
		From      string `json:"from_stage"`
		To        string `json:"to_stage"`
		Desc      string `json:"action_desc"`
		Reason    string `json:"reason"`
		Delivered string `json:"delivered_summary"`
		CreatedAt string `json:"created_at"`
	}
	logs := []logRow{}
	if rows, err := s.Store.DB.Query(`
		SELECT l.id, l.room_id, COALESCE(rm.name, l.room_id), l.actor, l.from_stage, l.to_stage, l.action_desc, l.reason, l.delivered_summary, l.created_at
		FROM schedule_logs l LEFT JOIN rooms rm ON rm.id = l.room_id
		WHERE l.contest_id = ? ORDER BY l.created_at DESC LIMIT 60`, cid); err == nil {
		for rows.Next() {
			var l logRow
			if rows.Scan(&l.ID, &l.RoomID, &l.RoomName, &l.Actor, &l.From, &l.To, &l.Desc, &l.Reason, &l.Delivered, &l.CreatedAt) == nil {
				logs = append(logs, l)
			}
		}
		rows.Close()
	}

	respondJSON(w, http.StatusOK, map[string]interface{}{
		"stage":         stage,
		"control_mode":  NormalizeControlMode(cmode),
		"plan":          plan,
		"entered":       entered,
		"rooms":         rooms,
		"logs":          logs,
		"exam_total":    totalExam,
		"exam_online":   onlineExam,
		"exam_bound":    boundExam,
		"seat_total":    seatTotal,
		"screen_online": screens,
		"server_time":   now.Format(time.RFC3339),
	})
}
