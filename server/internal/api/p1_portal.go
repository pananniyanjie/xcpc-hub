package api

import (
	"net/http"
	"strings"
	"unicode/utf8"
)

// 公众门户（原型 portal.html）只暴露公开信息：赛事基本信息、全场公告、寻座结果与机房座位排布（不含队伍信息）。

// registrationOpenStages 自助报名开放的赛程阶段：开始到位检录（ARRIVAL_CHECKIN）后关闭。
var registrationOpenStages = map[string]bool{"": true, "PREP": true, "FREE_MODE": true, "SEAT_REGISTRATION": true, "PRE_LOCKED": true}

// handlePublicPortal GET /api/v1/contests/{cid}/portal —— 门户首页数据。
func (s *Server) handlePublicPortal(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	var stage string
	if err := s.Store.DB.QueryRow(`SELECT COALESCE(exam_stage,'') FROM contests WHERE id = ?`, cid).Scan(&stage); err != nil {
		respondJSON(w, http.StatusNotFound, map[string]string{"error": "赛事不存在"})
		return
	}
	var teamCount, seatedCount int
	_ = s.Store.DB.QueryRow(`SELECT COUNT(*) FROM teams WHERE contest_id = ? AND COALESCE(hidden,0) = 0 AND COALESCE(registration_status,'approved') = 'approved'`, cid).Scan(&teamCount)
	_ = s.Store.DB.QueryRow(`SELECT COUNT(*) FROM seat_assignments WHERE contest_id = ?`, cid).Scan(&seatedCount)

	// 只公开全场公告（机房定向广播属于现场内部通知）
	notices := []map[string]interface{}{}
	if rows, err := s.Store.DB.Query(`SELECT id, level, title, content, created_at FROM broadcasts WHERE contest_id = ? AND COALESCE(room_id,'') = '' AND COALESCE(target_rooms,'[]') IN ('[]','') AND COALESCE(target_teams,'[]') IN ('[]','') ORDER BY created_at DESC LIMIT 10`, cid); err == nil {
		for rows.Next() {
			var id, lvl, title, content, cat string
			if rows.Scan(&id, &lvl, &title, &content, &cat) == nil {
				notices = append(notices, map[string]interface{}{"id": id, "level": lvl, "title": title, "content": content, "created_at": cat})
			}
		}
		rows.Close()
	}
	regOpen, regWhy := s.registrationState(cid, stage)
	respondJSON(w, http.StatusOK, map[string]interface{}{
		"participation_mode":  s.participationMode(cid),
		"registration_reason": regWhy,
		"contest_id":          cid,
		"exam_stage":          stage,
		"team_count":          teamCount,
		"seats_published":     seatedCount > 0,
		"registration_open":   regOpen,
		"notices":             notices,
	})
}

// handlePublicRoomMap GET /api/v1/contests/{cid}/rooms/{rid}/map —— 寻座平面图：只返回座位编号与行列。
func (s *Server) handlePublicRoomMap(w http.ResponseWriter, r *http.Request) {
	cid, rid := r.PathValue("cid"), r.PathValue("rid")
	// 只允许查询本赛事实际使用的机房
	var used int
	_ = s.Store.DB.QueryRow(`SELECT COUNT(*) FROM seat_assignments sa JOIN seats st ON st.id = sa.seat_id WHERE sa.contest_id = ? AND st.room_id = ?`, cid, rid).Scan(&used)
	if used == 0 {
		respondJSON(w, http.StatusNotFound, map[string]string{"error": "机房不存在"})
		return
	}
	var name string
	_ = s.Store.DB.QueryRow(`SELECT COALESCE(name,'') FROM rooms WHERE id = ?`, rid).Scan(&name)
	type seat struct {
		Code string `json:"code"`
		Row  int    `json:"row"`
		Col  int    `json:"col"`
	}
	seats := []seat{}
	hasLayout := false
	if rows, err := s.Store.DB.Query(`SELECT seat_code, COALESCE(row_idx,0), COALESCE(col_idx,0) FROM seats WHERE room_id = ? AND status != 'disabled' ORDER BY row_idx, col_idx, seat_code`, rid); err == nil {
		for rows.Next() {
			var st seat
			if rows.Scan(&st.Code, &st.Row, &st.Col) == nil {
				seats = append(seats, st)
				if st.Row > 0 || st.Col > 0 {
					hasLayout = true
				}
			}
		}
		rows.Close()
	}
	respondJSON(w, http.StatusOK, map[string]interface{}{"room_id": rid, "room_name": name, "has_layout": hasLayout, "seats": seats})
}

// locateQueryOK 公开寻座的关键字至少 2 个字符，避免空查询枚举全部队伍。
func locateQueryOK(q string) bool {
	return utf8.RuneCountInString(strings.TrimSpace(q)) >= 2
}

// participationMode 返回赛事参赛形式（team / individual），公开页与大屏据此切换“队伍 / 选手”用词（13 MD-02）。
func (s *Server) participationMode(cid string) string {
	mode := "team"
	_ = s.Store.DB.QueryRow(`SELECT COALESCE(participation_mode,'team') FROM contests WHERE id = ?`, cid).Scan(&mode)
	if mode != "individual" {
		mode = "team"
	}
	return mode
}
