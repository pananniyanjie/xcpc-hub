package api

import (
	"encoding/json"
	"net/http"
	"strings"
)

// handleBalloonFail POST /balloons/{id}/fail {reason} —— 派送员上报“无法送达”（原型 mobile.html ③）。
// 任务退回待领取（保留打印状态），记录原因并通知气球协调员看板。
func (s *Server) handleBalloonFail(w http.ResponseWriter, r *http.Request) {
	id, cid, status, rider, _, ok := s.loadBalloon(w, r)
	if !ok {
		return
	}
	if status == "CLAIMED" && rider != "" && rider != s.riderName(r) && !s.reqHasPerm(r, "balloon.manage") {
		respondJSON(w, http.StatusConflict, map[string]string{"error": rider + " 已领取该任务，请联系对方或气球协调员"})
		return
	}
	var req struct {
		Reason string `json:"reason"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	req.Reason = strings.TrimSpace(req.Reason)
	if req.Reason == "" {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "请选择无法送达的原因"})
		return
	}
	if status == "DELIVERED" {
		respondJSON(w, http.StatusConflict, map[string]string{"error": "该气球已送达"})
		return
	}
	_, _ = s.Store.DB.Exec(`UPDATE balloon_tasks SET fail_reason = ?, rider_id = '',
		status = CASE WHEN printed_at IS NULL THEN 'PENDING' ELSE 'PRINTED' END WHERE id = ?`, req.Reason, id)
	s.auditFromReq(r, cid, "上报气球无法送达", "balloon", id, s.riderName(r)+"："+req.Reason, "low")
	s.publishBalloon(cid, id)
	respondJSON(w, http.StatusOK, s.LogiSvc.GetBalloonTaskDetail(id))
}

// handleBalloonLocate GET /balloons/{id}/locate —— 送达定位：目标机位所在机房的座位布局（行列），用于手机端小地图与路线提示。
func (s *Server) handleBalloonLocate(w http.ResponseWriter, r *http.Request) {
	id, _, _, _, _, ok := s.loadBalloon(w, r)
	if !ok {
		return
	}
	var roomID, seatCode string
	_ = s.Store.DB.QueryRow(`SELECT room_id, seat_code FROM balloon_tasks WHERE id = ?`, id).Scan(&roomID, &seatCode)
	type seat struct {
		Code string `json:"code"`
		Row  int    `json:"row"`
		Col  int    `json:"col"`
	}
	seats := []seat{}
	var target *seat
	if rows, err := s.Store.DB.Query(`SELECT seat_code, COALESCE(row_idx,0), COALESCE(col_idx,0) FROM seats WHERE room_id = ? AND status != 'disabled' ORDER BY row_idx, col_idx, seat_code`, roomID); err == nil {
		for rows.Next() {
			var st seat
			if rows.Scan(&st.Code, &st.Row, &st.Col) == nil {
				seats = append(seats, st)
				if st.Code == seatCode {
					t := st
					target = &t
				}
			}
		}
		rows.Close()
	}
	var roomName string
	_ = s.Store.DB.QueryRow(`SELECT COALESCE(name,'') FROM rooms WHERE id = ?`, roomID).Scan(&roomName)
	hasLayout := false
	for _, st := range seats {
		if st.Row > 0 || st.Col > 0 {
			hasLayout = true
			break
		}
	}
	respondJSON(w, http.StatusOK, map[string]interface{}{
		"room_id": roomID, "room_name": roomName,
		"seat_code": seatCode, "has_layout": hasLayout, "seats": seats, "target": target,
		"task": s.LogiSvc.GetBalloonTaskDetail(id),
	})
}

// reqHasPerm 当前请求账号是否拥有某权限（未解析出账号视为内部调用，放行）。
func (s *Server) reqHasPerm(r *http.Request, perm string) bool {
	subj := s.resolveRequestSubject(r)
	return subj == nil || subj.HasWildcard || subj.HasPerm(perm)
}
