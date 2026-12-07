package api

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"xcpc-hub/server/internal/cds"
)

// handleVenueScreen GET /api/v1/contests/{cid}/screen/venue —— 赛场大屏聚合数据（原型 screen-venue.html）。
//
// 只返回公开信息：榜单按公众视角计算（隐藏队伍不出现，封榜后的评测以“待定”表示），
// 实时评测流只含公开的通过记录（封榜期间不含封榜后的通过），公告只含面向全场的广播。
type venueProb struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Name  string `json:"name"`
	RGB   string `json:"rgb"`
	Color string `json:"color_name"`
}

type venueTeamInfo struct{ Name, Org string }

type venueHighlightView struct {
	highlight
	TeamName     string `json:"team_name"`
	Org          string `json:"org"`
	Label        string `json:"label,omitempty"`
	RGB          string `json:"rgb,omitempty"`
	PrevTeamName string `json:"prev_team_name,omitempty"`
}

func (s *Server) handleVenueScreen(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	var name, formal, location, startTime, stage, bannerURL string
	var durSec, frzSec int
	if err := s.Store.DB.QueryRow(`
		SELECT name, formal_name, COALESCE(location,''), start_time, duration_sec, freeze_duration_sec, exam_stage, COALESCE(banner_url,'')
		FROM contests WHERE id = ?`, cid).Scan(&name, &formal, &location, &startTime, &durSec, &frzSec, &stage, &bannerURL); err != nil {
		respondJSON(w, http.StatusNotFound, map[string]string{"error": "赛事不存在"})
		return
	}
	frozen := s.CDS.IsContestFrozenForPublic(cid)
	// 内部实时排名（16 §5）：只给内部屏组的大屏或有播控权限的工作人员，不受封榜限制；其他请求一律按公众视角
	internalView := r.URL.Query().Get("view") == "internal"
	if internalView && !s.internalVenueViewer(r, cid) {
		respondJSON(w, http.StatusForbidden, map[string]string{"error": "该大屏不在内部屏组，不能显示内部内容"})
		return
	}
	publicFrozen := frozen
	if internalView {
		frozen = false
	}

	// 题目
	problems := []venueProb{}
	labelOf := map[string]venueProb{}
	if rows, err := s.Store.DB.Query(`SELECT id, label, name, rgb, color_name FROM problems WHERE contest_id = ? ORDER BY ordinal, label`, cid); err == nil {
		for rows.Next() {
			var p venueProb
			if rows.Scan(&p.ID, &p.Label, &p.Name, &p.RGB, &p.Color) == nil {
				problems = append(problems, p)
				labelOf[p.ID] = p
			}
		}
		rows.Close()
	}

	// 队伍名称与学校（只取公开队伍）
	teams := map[string]venueTeamInfo{}
	if rows, err := s.Store.DB.Query(`
		SELECT t.id, t.name, COALESCE(NULLIF(o.name,''), t.department_name, '')
		FROM teams t LEFT JOIN organizations o ON o.contest_id = t.contest_id AND o.id = t.org_id
		WHERE t.contest_id = ? AND COALESCE(t.hidden,0) = 0`, cid); err == nil {
		for rows.Next() {
			var id string
			var ti venueTeamInfo
			if rows.Scan(&id, &ti.Name, &ti.Org) == nil {
				teams[id] = ti
			}
		}
		rows.Close()
	}

	// 榜单（公众视角）
	type cell struct {
		Solved  bool `json:"solved"`
		First   bool `json:"first"`
		Time    int  `json:"time"`
		Tries   int  `json:"tries"`
		Pending int  `json:"pending"`
	}
	type row struct {
		Rank    int    `json:"rank"`
		TeamID  string `json:"team_id"`
		Name    string `json:"name"`
		Org     string `json:"org"`
		Solved  int    `json:"solved"`
		Penalty int    `json:"penalty"`
		Cells   []cell `json:"cells"`
	}
	type firstBlood struct {
		ProblemID string `json:"problem_id"`
		TeamID    string `json:"team_id"`
		TeamName  string `json:"team_name"`
		Org       string `json:"org"`
		Minute    int    `json:"minute"`
	}
	// 数据来源筛选与事件计算方式（大屏所在屏组的设置由前端带入查询参数）
	members, sourceName := s.venueTeamFilter(cid, r.URL.Query().Get("src"))
	calc := "separate"
	if r.URL.Query().Get("calc") == "merged" {
		calc = "merged"
	}
	inSet := func(id string) bool { return members == nil || members[id] }
	separate := members != nil && calc == "separate"
	visibleSubs := s.publicSubs(cid, frozen, func(id string) bool { _, ok := teams[id]; return ok })
	// 单独计算时，一血按筛选范围内最早的公开通过（精确到秒）重新认定
	subsetFirst := map[string]string{} // problem -> team
	if separate {
		best := map[string]float64{}
		for _, sb := range visibleSubs {
			if sb.Verdict != "AC" || !inSet(sb.Team) {
				continue
			}
			if t, ok := best[sb.Prob]; !ok || sb.Sec < t {
				best[sb.Prob], subsetFirst[sb.Prob] = sb.Sec, sb.Team
			}
		}
	}

	board := []row{}
	origRanks := []int{}
	fbs := map[string]firstBlood{}
	if sb, err := s.CDS.ComputeScoreboard(cid, internalView); err == nil {
		for _, sr := range scoreboardRows(sb) {
			ti, ok := teams[sr.TeamID]
			if !ok || !inSet(sr.TeamID) {
				continue
			}
			origRanks = append(origRanks, sr.Rank)
			rw := row{Rank: sr.Rank, TeamID: sr.TeamID, Name: ti.Name, Org: ti.Org}
			rw.Solved = intOf(sr.Score["num_solved"])
			rw.Penalty = intOf(sr.Score["total_time"])
			byProb := map[string]map[string]interface{}{}
			for _, pc := range sr.Problems {
				if pid, _ := pc["problem_id"].(string); pid != "" {
					byProb[pid] = pc
				}
			}
			for _, p := range problems {
				pc := byProb[p.ID]
				c := cell{}
				if pc != nil {
					c.Solved, _ = pc["solved"].(bool)
					c.First, _ = pc["first_to_solve"].(bool)
					c.Time = intOf(pc["time"])
					c.Tries = intOf(pc["num_judged"])
					c.Pending = intOf(pc["num_pending"])
				}
				if separate {
					c.First = c.Solved && subsetFirst[p.ID] == sr.TeamID
				}
				if c.Solved && c.First {
					if cur, ok := fbs[p.ID]; !ok || c.Time < cur.Minute {
						fbs[p.ID] = firstBlood{ProblemID: p.ID, TeamID: sr.TeamID, TeamName: ti.Name, Org: ti.Org, Minute: c.Time}
					}
				}
				rw.Cells = append(rw.Cells, c)
			}
			board = append(board, rw)
		}
	}
	if separate {
		for i, rk := range rerankSubset(origRanks) {
			board[i].Rank = rk
		}
	}
	firstBloods := []firstBlood{}
	for _, p := range problems {
		if fb, ok := fbs[p.ID]; ok {
			firstBloods = append(firstBloods, fb)
		}
	}

	// 实时评测队列（ICPC-Live 风格：支持评测中进度条 + AC 保留 + 非 AC 条件自动挤出；公众封榜后不泄露评测结果）
	type feedItem struct {
		ID         string  `json:"id"`
		TeamName   string  `json:"team_name"`
		Org        string  `json:"org"`
		ProblemID  string  `json:"problem_id"`
		Label      string  `json:"label"`
		RGB        string  `json:"rgb"`
		Minute     int     `json:"minute"`
		Sec        float64 `json:"sec"`
		Status     string  `json:"status"`  // JUDGING | AC | REJECTED | FROZEN
		Verdict    string  `json:"verdict"` // AC | WA | TLE | RE | ... | ? | JUDGING
		Progress   int     `json:"progress"`
		FirstBlood bool    `json:"first_blood"`
	}
	feed := []feedItem{}
	{
		type rawFeed struct {
			id, tid, pid, ct, verdict string
			isFrozen                  int
		}
		rawList := []rawFeed{}
		rawIdx := map[string]int{}
		if rows, err := s.Store.DB.Query(`
			SELECT s.id, s.team_id, s.problem_id, s.contest_time, COALESCE(j.judgement_type_id,''), COALESCE(j.is_frozen,0)
			FROM submissions s
			LEFT JOIN judgements j ON j.contest_id = s.contest_id AND j.submission_id = s.id
			WHERE s.contest_id = ?
			ORDER BY s.contest_time DESC, s.id DESC, j.start_time DESC LIMIT 120`, cid); err == nil {
			for rows.Next() {
				var rf rawFeed
				if rows.Scan(&rf.id, &rf.tid, &rf.pid, &rf.ct, &rf.verdict, &rf.isFrozen) != nil {
					continue
				}
				ti, ok := teams[rf.tid]
				_ = ti
				if !ok || !inSet(rf.tid) {
					continue
				}
				if _, seen := rawIdx[rf.id]; seen {
					continue
				}
				rawIdx[rf.id] = len(rawList)
				rawList = append(rawList, rf)
				if len(rawList) >= 60 {
					break
				}
			}
			rows.Close()
		}
		// 确定最新提交相对秒数，用于非 AC 自动老化挤出
		latestSec := 0.0
		if len(rawList) > 0 {
			latestSec = relTimeSeconds(rawList[0].ct)
		}
		nonACCount := 0
		for idxPos, rf := range rawList {
			if len(feed) >= 14 {
				break
			}
			ti := teams[rf.tid]
			p := labelOf[rf.pid]
			sec := relTimeSeconds(rf.ct)
			min := int(sec) / 60
			status := "AC"
			verdict := rf.verdict
			prog := 100
			isFB := false

			// 封榜保护：封榜期间产生的评测或提交不进入实时评测队列（榜单上以 ? 表示）
			freezeStartSec := float64(durSec - frzSec)
			postFreeze := frozen && (rf.isFrozen != 0 || (frzSec > 0 && durSec > 0 && sec >= freezeStartSec))
			if postFreeze {
				continue
			} else if verdict == "" {
				status = "JUDGING"
				verdict = "JUDGING"
				// 基于 ID 散列与时间生成稳定的推进进度 35%..88%
				h := 0
				for i := 0; i < len(rf.id); i++ {
					h = (h*31 + int(rf.id[i])) & 0x7fff
				}
				prog = 38 + (h+int(s.NTP.Now().Unix()*7))%50
			} else if verdict == "AC" {
				status = "AC"
				fb := fbs[rf.pid]
				isFB = fb.TeamID == rf.tid && fb.Minute == min
			} else {
				status = "REJECTED"
			}

			// 显示控制：AC 与 JUDGING 优先保留；非 AC / FROZEN 超过最近 6 条提交或距最新提交超过 90 秒或满 4 条后自动挤出
			if status == "REJECTED" || status == "FROZEN" {
				if nonACCount >= 4 || idxPos >= 8 || (latestSec-sec > 90 && idxPos >= 3) {
					continue
				}
				nonACCount++
			}
			feed = append(feed, feedItem{
				ID: rf.id, TeamName: ti.Name, Org: ti.Org, ProblemID: rf.pid, Label: p.Label, RGB: p.RGB,
				Minute: min, Sec: sec, Status: status, Verdict: verdict, Progress: prog, FirstBlood: isFB,
			})
		}
	}

	// 自动事件（一血 / 破零 / 连杀 / AK / 坚持不懈 / 登顶），只基于公开评测
	highlights := s.computeContestHighlightViews(cid, visibleSubs, teams, labelOf, len(problems), members, separate)

	// 面向全场的公告（不含定向到机房/队伍的广播），最近 6 小时
	notices := []string{}
	since := s.NTP.Now().Add(-6 * time.Hour).Format(time.RFC3339)
	if rows, err := s.Store.DB.Query(`
		SELECT title, content FROM broadcasts
		WHERE contest_id = ? AND COALESCE(room_id,'') = '' AND COALESCE(target_rooms,'[]') IN ('[]','') AND COALESCE(target_teams,'[]') IN ('[]','')
		  AND created_at >= ?
		ORDER BY created_at DESC LIMIT 6`, cid, since); err == nil {
		for rows.Next() {
			var title, content string
			if rows.Scan(&title, &content) == nil {
				txt := strings.TrimSpace(content)
				if txt == "" {
					txt = strings.TrimSpace(title)
				}
				if txt != "" {
					notices = append(notices, txt)
				}
			}
		}
		rows.Close()
	}

	var offlineTeams, checkedIn, roomCount int
	_ = s.Store.DB.QueryRow(`SELECT COUNT(*) FROM teams WHERE contest_id = ? AND COALESCE(hidden,0) = 0 AND COALESCE(participation_way,'offline') = 'offline'`, cid).Scan(&offlineTeams)
	_ = s.Store.DB.QueryRow(`SELECT COUNT(*) FROM teams WHERE contest_id = ? AND COALESCE(hidden,0) = 0 AND COALESCE(participation_way,'offline') = 'offline' AND checkin_stage IN ('COUNTDOWN_LOCKED','RUNNING')`, cid).Scan(&checkedIn)
	_ = s.Store.DB.QueryRow(`SELECT COUNT(DISTINCT st.room_id) FROM seat_assignments sa JOIN seats st ON st.id = sa.seat_id WHERE sa.contest_id = ?`, cid).Scan(&roomCount)
	venueRooms := s.venueRoomList(cid)

	teamCount := len(teams)
	if members != nil {
		teamCount = 0
		for id := range teams {
			if members[id] {
				teamCount++
			}
		}
	}
	respondJSON(w, http.StatusOK, map[string]interface{}{
		"source":             map[string]string{"value": r.URL.Query().Get("src"), "name": sourceName, "calc": calc},
		"participation_mode": s.participationMode(cid),
		"contest": map[string]interface{}{
			"id": cid, "name": name, "formal_name": formal, "location": location,
			"start_time": startTime, "duration_sec": durSec, "freeze_duration_sec": frzSec,
			"exam_stage": stage, "frozen": publicFrozen, "internal_view": internalView,
			"team_count": teamCount, "offline_team_count": offlineTeams, "checked_in": checkedIn, "room_count": roomCount,
			"banner_url": bannerURL,
		},
		"rooms":        venueRooms,
		"problems":     problems,
		"rows":         board,
		"first_bloods": firstBloods,
		"feed":         feed,
		"highlights":   highlights,
		"notices":      notices,
		"server_time":  s.NTP.Now().Format(time.RFC3339),
	})
}

// publicSubs 公开的提交及其最终评测：剔除隐藏队伍；公众视角封榜时，封榜后的评测视为未评测
func (s *Server) publicSubs(cid string, frozen bool, visible func(teamID string) bool) []hlSub {
	rows, err := s.Store.DB.Query(`
		SELECT s.id, s.team_id, s.problem_id, s.contest_time, COALESCE(j.judgement_type_id,''), COALESCE(j.is_frozen,0)
		FROM submissions s
		LEFT JOIN judgements j ON j.contest_id = s.contest_id AND j.submission_id = s.id
		WHERE s.contest_id = ?
		ORDER BY s.contest_time, s.id, j.start_time`, cid)
	if err != nil {
		return nil
	}
	defer rows.Close()
	idx := map[string]int{}
	out := []hlSub{}
	for rows.Next() {
		var id, tid, pid, ct, verdict string
		var isFrozen int
		if rows.Scan(&id, &tid, &pid, &ct, &verdict, &isFrozen) != nil || !visible(tid) {
			continue
		}
		if frozen && isFrozen != 0 {
			verdict = ""
		}
		if i, ok := idx[id]; ok {
			// 重判：以最后一次有结果的评测为准
			if verdict != "" {
				out[i].Verdict = verdict
			}
			continue
		}
		idx[id] = len(out)
		out = append(out, hlSub{ID: id, Team: tid, Prob: pid, Sec: relTimeSeconds(ct), Verdict: verdict})
	}
	return out
}

func scoreboardRows(sb map[string]interface{}) []cds.ScoreboardRow {
	rows, _ := sb["rows"].([]cds.ScoreboardRow)
	return rows
}

func intOf(v interface{}) int {
	switch n := v.(type) {
	case int:
		return n
	case int64:
		return int(n)
	case float64:
		return int(n)
	}
	return 0
}

// relTimeSeconds 解析 CLICS 相对时间 "h:mm:ss.sss"。
func relTimeSeconds(rel string) float64 {
	rel = strings.TrimSpace(rel)
	parts := strings.Split(rel, ":")
	if len(parts) != 3 {
		v, _ := strconv.ParseFloat(rel, 64)
		return v
	}
	h, _ := strconv.ParseFloat(parts[0], 64)
	m, _ := strconv.ParseFloat(parts[1], 64)
	sec, _ := strconv.ParseFloat(parts[2], 64)
	return h*3600 + m*60 + sec
}

func (s *Server) computeContestHighlightViews(cid string, visibleSubs []hlSub, teams map[string]venueTeamInfo, labelOf map[string]venueProb, probCount int, members map[string]bool, separate bool) []venueHighlightView {
	inSet := func(id string) bool { return members == nil || members[id] }
	subs := visibleSubs
	if separate {
		subs = make([]hlSub, 0, len(visibleSubs))
		for _, sb := range visibleSubs {
			if inSet(sb.Team) {
				subs = append(subs, sb)
			}
		}
	}
	var penaltyMin int
	_ = s.Store.DB.QueryRow(`SELECT penalty_minutes FROM contests WHERE id = ?`, cid).Scan(&penaltyMin)
	all := computeHighlights(subs, probCount, penaltyMin)
	if !separate && members != nil {
		kept := all[:0]
		for _, h := range all {
			if inSet(h.TeamID) {
				kept = append(kept, h)
			}
		}
		all = kept
	}
	if len(all) > 60 {
		all = all[len(all)-60:]
	}
	out := make([]venueHighlightView, 0, len(all))
	for _, h := range all {
		o := venueHighlightView{highlight: h, TeamName: teams[h.TeamID].Name, Org: teams[h.TeamID].Org}
		if p, ok := labelOf[h.ProblemID]; ok {
			o.Label, o.RGB = p.Label, p.RGB
		}
		if h.PrevTeamID != "" {
			o.PrevTeamName = teams[h.PrevTeamID].Name
		}
		out = append(out, o)
	}
	return out
}

func (s *Server) listContestHighlights(cid string, respectPublicFreeze bool) []venueHighlightView {
	frozen := false
	if respectPublicFreeze {
		frozen = s.CDS.IsContestFrozenForPublic(cid)
	}
	labelOf := map[string]venueProb{}
	probCount := 0
	if rows, err := s.Store.DB.Query(`SELECT id, label, name, rgb, color_name FROM problems WHERE contest_id = ? ORDER BY ordinal, label`, cid); err == nil {
		for rows.Next() {
			var p venueProb
			if rows.Scan(&p.ID, &p.Label, &p.Name, &p.RGB, &p.Color) == nil {
				labelOf[p.ID] = p
				probCount++
			}
		}
		rows.Close()
	}
	teams := map[string]venueTeamInfo{}
	if rows, err := s.Store.DB.Query(`
		SELECT t.id, t.name, COALESCE(NULLIF(o.name,''), t.department_name, '')
		FROM teams t LEFT JOIN organizations o ON o.contest_id = t.contest_id AND o.id = t.org_id
		WHERE t.contest_id = ? AND COALESCE(t.hidden,0) = 0`, cid); err == nil {
		for rows.Next() {
			var id string
			var ti venueTeamInfo
			if rows.Scan(&id, &ti.Name, &ti.Org) == nil {
				teams[id] = ti
			}
		}
		rows.Close()
	}
	subs := s.publicSubs(cid, frozen, func(id string) bool { _, ok := teams[id]; return ok })
	return s.computeContestHighlightViews(cid, subs, teams, labelOf, probCount, nil, false)
}
