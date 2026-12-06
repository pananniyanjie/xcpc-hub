package api

import "fmt"

// venueRoomList 大屏寻座用的机房列表（大屏设备未登录，不能调用需要登录的 /api/v1/rooms）。
// 已排座时只列出本赛事用到的机房；尚未排座时列出所有有可用机位的机房。
func (s *Server) venueRoomList(cid string) []map[string]interface{} {
	out := []map[string]interface{}{}
	rows, err := s.Store.DB.Query(`
		SELECT r.id, r.name, COALESCE(r.floor_z, 1),
		       (SELECT COUNT(*) FROM seats st WHERE st.room_id = r.id AND st.status = 'normal'),
		       (SELECT COUNT(*) FROM seat_assignments sa JOIN seats st ON st.id = sa.seat_id WHERE sa.contest_id = ? AND st.room_id = r.id)
		FROM rooms r ORDER BY r.name, r.id`, cid)
	if err != nil {
		return out
	}
	type row struct {
		id, name               string
		floor, seats, assigned int
	}
	var all []row
	anyAssigned := false
	for rows.Next() {
		var x row
		if rows.Scan(&x.id, &x.name, &x.floor, &x.seats, &x.assigned) == nil {
			all = append(all, x)
			if x.assigned > 0 {
				anyAssigned = true
			}
		}
	}
	rows.Close()
	for _, x := range all {
		if (anyAssigned && x.assigned == 0) || (!anyAssigned && x.seats == 0) {
			continue
		}
		out = append(out, map[string]interface{}{
			"id": x.id, "name": x.name, "floor": fmt.Sprintf("%d 层", x.floor),
			"seat_count": x.seats, "assigned_count": x.assigned,
		})
	}
	return out
}
