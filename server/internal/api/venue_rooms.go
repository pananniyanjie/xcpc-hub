package api

import (
	"encoding/json"
	"fmt"
)

// venueRoomList 大屏寻座用的机房列表（大屏设备未登录，不能调用需要登录的 /api/v1/rooms）。
// 已排座时只列出本赛事用到的启用机房；尚未排座时列出所有有可用机位的启用机房，并附带平面图坐标与场景元素。
func (s *Server) venueRoomList(cid string) []map[string]interface{} {
	out := []map[string]interface{}{}
	rows, err := s.Store.DB.Query(`
		SELECT r.id, r.name, COALESCE(r.floor_z, 1), COALESCE(r.vector_elements, '[]'),
		       (SELECT COUNT(*) FROM seats st WHERE st.room_id = r.id AND st.status = 'normal'),
		       (SELECT COUNT(*) FROM seat_assignments sa JOIN seats st ON st.id = sa.seat_id WHERE sa.contest_id = ? AND st.room_id = r.id)
		FROM rooms r WHERE COALESCE(r.enabled, 1) = 1 ORDER BY r.name, r.id`, cid)
	if err != nil {
		return out
	}
	type row struct {
		id, name, vec          string
		floor, seats, assigned int
	}
	var all []row
	anyAssigned := false
	for rows.Next() {
		var x row
		if rows.Scan(&x.id, &x.name, &x.floor, &x.vec, &x.seats, &x.assigned) == nil {
			all = append(all, x)
			if x.assigned > 0 {
				anyAssigned = true
			}
		}
	}
	rows.Close()

	type venueSeat struct {
		ID       string  `json:"id"`
		Code     string  `json:"seat_code"`
		X        float64 `json:"pos_x"`
		Y        float64 `json:"pos_y"`
		Status   string  `json:"status"`
		TeamName string  `json:"team_name,omitempty"`
		Org      string  `json:"org,omitempty"`
		row, col int
	}

	for _, x := range all {
		if (anyAssigned && x.assigned == 0) || (!anyAssigned && x.seats == 0) {
			continue
		}
		vec := x.vec
		if !json.Valid([]byte(vec)) {
			vec = "[]"
		}
		seats := []venueSeat{}
		if sRows, err := s.Store.DB.Query(`
			SELECT st.id, st.seat_code, st.pos_x, st.pos_y, st.row_idx, st.col_idx, st.status,
			       CASE WHEN COALESCE(t.hidden,0) = 0 THEN COALESCE(t.name,'') ELSE '' END,
			       CASE WHEN COALESCE(t.hidden,0) = 0 THEN COALESCE(NULLIF(o.short_name,''), NULLIF(o.name,''), t.department_name, '') ELSE '' END
			FROM seats st
			LEFT JOIN seat_assignments sa ON sa.contest_id = ? AND sa.seat_id = st.id
			LEFT JOIN teams t ON t.contest_id = sa.contest_id AND t.id = sa.team_id
			LEFT JOIN organizations o ON o.contest_id = t.contest_id AND o.id = t.org_id
			WHERE st.room_id = ? AND st.status != 'disabled'
			ORDER BY st.row_idx ASC, st.col_idx ASC, st.seat_code ASC`, cid, x.id); err == nil {
			for sRows.Next() {
				var st venueSeat
				if sRows.Scan(&st.ID, &st.Code, &st.X, &st.Y, &st.row, &st.col, &st.Status, &st.TeamName, &st.Org) == nil {
					seats = append(seats, st)
				}
			}
			sRows.Close()
		}
		hasPos := false
		hasRC := false
		for _, st := range seats {
			if st.X != 0 || st.Y != 0 {
				hasPos = true
			}
			if st.row != 0 || st.col != 0 {
				hasRC = true
			}
		}
		if !hasPos {
			for i := range seats {
				r, c := seats[i].row, seats[i].col
				if !hasRC {
					r, c = i/10, i%10
				}
				seats[i].X = float64(c) * 112
				seats[i].Y = float64(r) * 80
			}
			vec = "[]"
		}
		out = append(out, map[string]interface{}{
			"id": x.id, "name": x.name, "floor": fmt.Sprintf("%d 层", x.floor),
			"seat_count": x.seats, "assigned_count": x.assigned,
			"vector_elements": json.RawMessage(vec),
			"seats":           seats,
		})
	}
	return out
}
