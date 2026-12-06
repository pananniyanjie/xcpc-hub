package api

import "log"

// dedupeProblems 修复旧版本留下的重复题目：创建赛事时预置的题目（id 为 prob_<题号>）
// 与上游同步的同题号题目并存，导致榜单、机位气球图每题出现两次。
// 同题号存在其他记录、且自身没有任何提交的预置题目会被删除；颜色转给保留的那条（保留的那条没有颜色时）。
func (s *Server) dedupeProblems() {
	rows, err := s.Store.DB.Query(`
		SELECT p.contest_id, p.id, p.label, COALESCE(p.rgb,''), COALESCE(p.color_name,'')
		FROM problems p
		WHERE SUBSTR(p.id, 1, 5) = 'prob_'
		  AND EXISTS (SELECT 1 FROM problems q WHERE q.contest_id = p.contest_id AND q.label = p.label AND q.id != p.id)
		  AND NOT EXISTS (SELECT 1 FROM submissions sb WHERE sb.contest_id = p.contest_id AND sb.problem_id = p.id)`)
	if err != nil {
		return
	}
	type dup struct{ cid, id, label, rgb, color string }
	var list []dup
	for rows.Next() {
		var d dup
		if rows.Scan(&d.cid, &d.id, &d.label, &d.rgb, &d.color) == nil {
			list = append(list, d)
		}
	}
	rows.Close()
	for _, d := range list {
		var keep string
		if s.Store.DB.QueryRow(`SELECT id FROM problems WHERE contest_id = ? AND label = ? AND id != ? ORDER BY id LIMIT 1`, d.cid, d.label, d.id).Scan(&keep) != nil {
			continue
		}
		if d.rgb != "" {
			_, _ = s.Store.DB.Exec(`UPDATE problems SET rgb = ?, color_name = ? WHERE contest_id = ? AND id = ? AND COALESCE(rgb,'') = ''`, d.rgb, d.color, d.cid, keep)
		}
		_, _ = s.Store.DB.Exec(`UPDATE balloon_tasks SET problem_id = ? WHERE contest_id = ? AND problem_id = ?`, keep, d.cid, d.id)
		_, _ = s.Store.DB.Exec(`DELETE FROM problems WHERE contest_id = ? AND id = ?`, d.cid, d.id)
	}
	if len(list) > 0 {
		log.Printf("[题目] 已合并 %d 个重复题目（创建赛事时预置的题目与评测系统同步的同题号题目）", len(list))
	}
}
