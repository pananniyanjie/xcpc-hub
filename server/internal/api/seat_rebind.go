package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
)

// handleSeatRebind POST /api/v1/contests/{cid}/seats/rebind {team_id, seat_id | seat_code, mode?}
// 手机端赛中特殊情况：把参赛方绑定到指定机位。
//   - 目标机位空闲：把参赛方换到该机位（原机位释放，考试机接管）；
//   - 目标机位已有其他参赛方：两者互换机位（mode=swap，默认）；mode=move 时拒绝，避免误把别人挤掉。
func (s *Server) handleSeatRebind(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	var req struct {
		TeamID   string `json:"team_id"`
		SeatID   string `json:"seat_id"`
		SeatCode string `json:"seat_code"`
		RoomID   string `json:"room_id"`
		Mode     string `json:"mode"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.TeamID) == "" {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "请选择参赛方"})
		return
	}
	if req.SeatID == "" && req.SeatCode != "" {
		q := `SELECT id FROM seats WHERE seat_code = ?`
		args := []any{strings.TrimSpace(req.SeatCode)}
		if req.RoomID != "" {
			q += ` AND room_id = ?`
			args = append(args, req.RoomID)
		}
		rows, err := s.Store.DB.Query(q, args...)
		if err == nil {
			var ids []string
			for rows.Next() {
				var id string
				if rows.Scan(&id) == nil {
					ids = append(ids, id)
				}
			}
			rows.Close()
			if len(ids) > 1 {
				respondJSON(w, http.StatusConflict, map[string]string{"error": "多个机房都有这个机位号，请先选择机房"})
				return
			}
			if len(ids) == 1 {
				req.SeatID = ids[0]
			}
		}
	}
	var seatCode, roomID, seatStatus string
	if req.SeatID == "" || s.Store.DB.QueryRow(`SELECT seat_code, room_id, status FROM seats WHERE id = ?`, req.SeatID).Scan(&seatCode, &roomID, &seatStatus) != nil {
		respondJSON(w, http.StatusNotFound, map[string]string{"error": "机位不存在"})
		return
	}
	if subj := s.resolveRequestSubject(r); subj != nil && !subj.AllowsRoom(roomID) {
		respondJSON(w, http.StatusForbidden, map[string]string{"error": "你没有该机房的操作权限"})
		return
	}
	if seatStatus == "broken" || seatStatus == "disabled" {
		respondJSON(w, http.StatusConflict, map[string]string{"error": "该机位已标记为故障或停用"})
		return
	}
	var teamName string
	if s.Store.DB.QueryRow(`SELECT name FROM teams WHERE contest_id = ? AND id = ?`, cid, req.TeamID).Scan(&teamName) != nil {
		respondJSON(w, http.StatusNotFound, map[string]string{"error": "参赛方不存在"})
		return
	}
	var occupant, occName string
	_ = s.Store.DB.QueryRow(`SELECT sa.team_id, COALESCE(t.name,'') FROM seat_assignments sa LEFT JOIN teams t ON t.contest_id = sa.contest_id AND t.id = sa.team_id
		WHERE sa.contest_id = ? AND sa.seat_id = ?`, cid, req.SeatID).Scan(&occupant, &occName)
	if occupant == req.TeamID {
		respondJSON(w, http.StatusOK, map[string]string{"result": "unchanged", "message": teamName + " 已在 " + seatCode})
		return
	}
	var curSeat string
	_ = s.Store.DB.QueryRow(`SELECT seat_id FROM seat_assignments WHERE contest_id = ? AND team_id = ?`, cid, req.TeamID).Scan(&curSeat)
	if occupant != "" {
		if req.Mode == "move" {
			respondJSON(w, http.StatusConflict, map[string]string{"error": fmt.Sprintf("机位 %s 已由“%s”使用", seatCode, occName)})
			return
		}
		if curSeat == "" {
			respondJSON(w, http.StatusConflict, map[string]string{"error": fmt.Sprintf("“%s”还没有机位，不能与“%s”互换；请选择空闲机位", teamName, occName)})
			return
		}
		if err := s.RoomSvc.SwapTeamsSeats(cid, req.TeamID, occupant); err != nil {
			respondJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		s.auditFromReq(r, cid, "互换机位", "seat", req.SeatID, fmt.Sprintf("%s ⇄ %s（%s）", teamName, occName, seatCode), "medium")
		respondJSON(w, http.StatusOK, map[string]string{"result": "swapped", "message": fmt.Sprintf("已互换：%s ⇄ %s", teamName, occName)})
		return
	}
	var dev string
	_ = s.Store.DB.QueryRow(`SELECT client_id FROM devices WHERE seat_id = ? ORDER BY last_seen_at DESC LIMIT 1`, req.SeatID).Scan(&dev)
	if err := s.RoomSvc.HotSwapSeat(cid, req.TeamID, req.SeatID, dev); err != nil {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	s.auditFromReq(r, cid, "更换机位", "seat", req.SeatID, fmt.Sprintf("%s → %s", teamName, seatCode), "medium")
	respondJSON(w, http.StatusOK, map[string]string{"result": "moved", "message": fmt.Sprintf("已把“%s”换到 %s", teamName, seatCode)})
}
