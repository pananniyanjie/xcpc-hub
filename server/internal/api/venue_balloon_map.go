package api

import (
	"encoding/json"
	"net/http"
	"sort"
	"time"
)

// handleVenueBalloonMap GET /api/v1/contests/{cid}/screen/balloon-map —— 大屏“气球座位图”（验收问题 #6）。
//
// 按机房平面图摆放已排座的队伍，每个机位显示已通过题目的气球；events 为最近的公开评测，
// 大屏据此播放动画（通过：气球升空 + 小烟花；未通过：气球胀破）。
// 与赛场大屏同为公众视角：隐藏队伍不出现，公众封榜后的评测不下发结果。
func (s *Server) handleVenueBalloonMap(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	frozen := s.CDS.IsContestFrozenForPublic(cid)

	type prob struct {
		ID    string `json:"id"`
		Label string `json:"label"`
		RGB   string `json:"rgb"`
	}
	problems := []prob{}
	if rows, err := s.Store.DB.Query(`SELECT id, label, rgb FROM problems WHERE contest_id = ? ORDER BY ordinal, label`, cid); err == nil {
		for rows.Next() {
			var p prob
			if rows.Scan(&p.ID, &p.Label, &p.RGB) == nil {
				problems = append(problems, p)
			}
		}
		rows.Close()
	}

	type seat struct {
		ID       string   `json:"id"`
		Code     string   `json:"seat_code"`
		X        float64  `json:"pos_x"`
		Y        float64  `json:"pos_y"`
		TeamID   string   `json:"team_id"`
		TeamName string   `json:"team_name"`
		Org      string   `json:"org"`
		Solved   []string `json:"solved"`
		Pending  int      `json:"pending"`
		row, col int
	}
	type room struct {
		ID       string          `json:"id"`
		Name     string          `json:"name"`
		Elements json.RawMessage `json:"vector_elements"`
		Seats    []*seat         `json:"seats"`
	}
	members, _ := s.venueTeamFilter(cid, r.URL.Query().Get("src"))
	roomByID := map[string]*room{}
	order := []string{}
	seatOfTeam := map[string]*seat{}
	rows, err := s.Store.DB.Query(`
		SELECT r.id, r.name, COALESCE(r.vector_elements,'[]'), st.id, st.seat_code, st.pos_x, st.pos_y, st.row_idx, st.col_idx,
		       t.id, t.name, COALESCE(NULLIF(o.short_name,''), NULLIF(o.name,''), t.department_name, '')
		FROM seat_assignments sa
		JOIN seats st ON st.id = sa.seat_id
		JOIN rooms r ON r.id = st.room_id
		JOIN teams t ON t.contest_id = sa.contest_id AND t.id = sa.team_id
		LEFT JOIN organizations o ON o.contest_id = t.contest_id AND o.id = t.org_id
		WHERE sa.contest_id = ? AND COALESCE(t.hidden,0) = 0 AND COALESCE(r.enabled, 1) = 1
		ORDER BY r.name, st.seat_code`, cid)
	if err != nil {
		respondJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	for rows.Next() {
		var rid, rname, vec string
		st := &seat{Solved: []string{}}
		if rows.Scan(&rid, &rname, &vec, &st.ID, &st.Code, &st.X, &st.Y, &st.row, &st.col, &st.TeamID, &st.TeamName, &st.Org) != nil {
			continue
		}
		rm := roomByID[rid]
		if rm == nil {
			if !json.Valid([]byte(vec)) {
				vec = "[]"
			}
			rm = &room{ID: rid, Name: rname, Elements: json.RawMessage(vec)}
			roomByID[rid] = rm
			order = append(order, rid)
		}
		if members != nil && !members[st.TeamID] {
			// 不在数据来源范围内：机位照常画出，但不显示队伍与气球
			st.TeamID, st.TeamName, st.Org = "", "", ""
		} else {
			seatOfTeam[st.TeamID] = st
		}
		rm.Seats = append(rm.Seats, st)
	}
	rows.Close()

	// 没有平面坐标的机房按行列号排成网格（与编辑器机位尺寸一致）
	for _, rm := range roomByID {
		hasPos := false
		for _, st := range rm.Seats {
			if st.X != 0 || st.Y != 0 {
				hasPos = true
				break
			}
		}
		if hasPos {
			continue
		}
		hasRC := false
		for _, st := range rm.Seats {
			if st.row != 0 || st.col != 0 {
				hasRC = true
				break
			}
		}
		for i, st := range rm.Seats {
			r, c := st.row, st.col
			if !hasRC {
				r, c = i/10, i%10
			}
			st.X, st.Y = float64(c)*112, float64(r)*80
		}
		rm.Elements = json.RawMessage("[]")
	}

	// 通过情况与最近评测（公开）
	subs := s.publicSubs(cid, frozen, func(id string) bool { return seatOfTeam[id] != nil })
	solved := map[string]map[string]bool{}
	type event struct {
		ID        string  `json:"id"`
		TeamID    string  `json:"team_id"`
		ProblemID string  `json:"problem_id"`
		Verdict   string  `json:"verdict"` // AC | REJECT | PENDING
		Sec       float64 `json:"sec"`
	}
	events := []event{}
	for _, sb := range subs {
		st := seatOfTeam[sb.Team]
		switch {
		case sb.Verdict == "":
			st.Pending++
			events = append(events, event{ID: sb.ID, TeamID: sb.Team, ProblemID: sb.Prob, Verdict: "PENDING", Sec: sb.Sec})
		case sb.Verdict == "AC":
			if solved[sb.Team] == nil {
				solved[sb.Team] = map[string]bool{}
			}
			if !solved[sb.Team][sb.Prob] {
				solved[sb.Team][sb.Prob] = true
				st.Solved = append(st.Solved, sb.Prob)
			}
			events = append(events, event{ID: sb.ID, TeamID: sb.Team, ProblemID: sb.Prob, Verdict: "AC", Sec: sb.Sec})
		case sb.Verdict == "CE":
			// 编译错误不播放
		default:
			events = append(events, event{ID: sb.ID, TeamID: sb.Team, ProblemID: sb.Prob, Verdict: "REJECT", Sec: sb.Sec})
		}
	}
	sort.SliceStable(events, func(i, j int) bool { return events[i].Sec < events[j].Sec })
	if len(events) > 80 {
		events = events[len(events)-80:]
	}

	out := make([]*room, 0, len(order))
	for _, id := range order {
		out = append(out, roomByID[id])
	}
	respondJSON(w, http.StatusOK, map[string]any{
		"problems":    problems,
		"rooms":       out,
		"events":      events,
		"frozen":      frozen,
		"server_time": s.NTP.Now().Format(time.RFC3339),
	})
}
