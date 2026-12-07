package api

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"xcpc-hub/server/internal/bus"
)

// 原型 console-ceremony.html：滚榜（ICPC Resolver 式逐题揭晓）与颁奖（按奖项分批上台），大屏无按钮、全部由控制台播控。
//
// 滚榜计划由数据确定性生成：从封榜时的榜单出发，光标停在最末名；该队还有封榜后的提交就揭晓一题（按题号顺序）
// 并重新排序，队伍上升后光标处换成下一支队伍；光标处的队伍没有待揭晓的题时即“定格”，光标上移一位。
// 控制台只改变“已执行到第几步”，大屏按步数渲染，因此任何时候刷新、换屏都能恢复到同一画面。
// 封榜判定：判题记录带封榜标记，或封榜后（比赛时长 − 封榜时长 之后）提交的记录。解封后 is_frozen 会被清除，所以用时间判定兜底。

type rsCell struct {
	Solved  bool `json:"solved"`
	First   bool `json:"first"`
	Time    int  `json:"time"`
	Tries   int  `json:"tries"`
	Pending int  `json:"pending"`
}

type rsTeam struct {
	ID, Name, Org string
	Short, Logo   string
	Disq          bool
	vis, fin      []rsCell
}

type rsOp struct {
	Kind string // reveal | settle
	Team string
	Prob int
	Pos  int // 执行该步时光标所在位置（0 为第一名）
}

type rsProblem struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Name  string `json:"name"`
	RGB   string `json:"rgb"`
}

type resolverPlan struct {
	problems []rsProblem
	teams    map[string]*rsTeam
	initial  []string
	ops      []rsOp
	penalty  int
	pending  int // 封榜后待揭晓的格子数
	hasFreez bool
}

func (p *resolverPlan) score(cells []rsCell) (solved, total, last int) {
	for _, c := range cells {
		if c.Solved {
			solved++
			total += c.Time + (c.Tries-1)*p.penalty
			if c.Time > last {
				last = c.Time
			}
		}
	}
	return
}

// sortOrder 与 CDS 记分板规则一致：取消资格的排最后，通过数多者优先，罚时少者优先，最后通过时间早者优先。
func (p *resolverPlan) sortOrder(order []string, cur map[string][]rsCell) {
	type key struct{ s, t, l int }
	keys := make(map[string]key, len(order))
	for _, id := range order {
		s, t, l := p.score(cur[id])
		keys[id] = key{s, t, l}
	}
	sort.SliceStable(order, func(i, j int) bool {
		a, b := p.teams[order[i]], p.teams[order[j]]
		if a.Disq != b.Disq {
			return !a.Disq
		}
		ka, kb := keys[order[i]], keys[order[j]]
		if ka.s != kb.s {
			return ka.s > kb.s
		}
		if ka.t != kb.t {
			return ka.t < kb.t
		}
		if ka.l != kb.l {
			return ka.l < kb.l
		}
		return order[i] < order[j]
	})
}

func (s *Server) buildResolverPlan(cid string) (*resolverPlan, error) {
	var penalty, durSec, frzSec int
	var frozenAt sql.NullString
	if err := s.Store.DB.QueryRow(`SELECT penalty_minutes, duration_sec, freeze_duration_sec, frozen_at FROM contests WHERE id = ?`, cid).Scan(&penalty, &durSec, &frzSec, &frozenAt); err != nil {
		return nil, err
	}
	plan := &resolverPlan{teams: map[string]*rsTeam{}, penalty: penalty}
	cut := float64(1 << 40)
	if frzSec > 0 && frozenAt.Valid && frozenAt.String != "" {
		cut = float64(durSec - frzSec)
	}
	idx := map[string]int{}
	if rows, err := s.Store.DB.Query(`SELECT id, label, name, rgb FROM problems WHERE contest_id = ? ORDER BY ordinal, label`, cid); err == nil {
		for rows.Next() {
			var p rsProblem
			if rows.Scan(&p.ID, &p.Label, &p.Name, &p.RGB) == nil {
				idx[p.ID] = len(plan.problems)
				plan.problems = append(plan.problems, p)
			}
		}
		rows.Close()
	}
	n := len(plan.problems)
	if rows, err := s.Store.DB.Query(`SELECT t.id, t.name, COALESCE(NULLIF(o.name,''), t.department_name, ''), t.disqualified, COALESCE(o.short_name,''), COALESCE(o.logo_url,'')
		FROM teams t LEFT JOIN organizations o ON o.contest_id = t.contest_id AND o.id = t.org_id
		WHERE t.contest_id = ? AND COALESCE(t.hidden,0) = 0`, cid); err == nil {
		for rows.Next() {
			t := &rsTeam{}
			var dq int
			if rows.Scan(&t.ID, &t.Name, &t.Org, &dq, &t.Short, &t.Logo) == nil {
				t.Disq = dq == 1
				t.vis, t.fin = make([]rsCell, n), make([]rsCell, n)
				plan.teams[t.ID] = t
				plan.initial = append(plan.initial, t.ID)
			}
		}
		rows.Close()
	}
	rows, err := s.Store.DB.Query(`SELECT s.team_id, s.problem_id, s.contest_time, COALESCE(j.judgement_type_id,''), COALESCE(j.is_frozen,0)
		FROM submissions s LEFT JOIN judgements j ON j.contest_id = s.contest_id AND j.submission_id = s.id
		WHERE s.contest_id = ? ORDER BY s.contest_time, s.id`, cid)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var tid, pid, ct, verdict string
		var frz int
		if rows.Scan(&tid, &pid, &ct, &verdict, &frz) != nil {
			continue
		}
		t, ok := plan.teams[tid]
		pi, ok2 := idx[pid]
		if !ok || !ok2 || verdict == "CE" {
			continue
		}
		sec := relTimeSeconds(ct)
		frozen := frz == 1 || sec >= cut
		apply := func(c *rsCell) {
			if c.Solved {
				return
			}
			if verdict == "" {
				c.Pending++
				return
			}
			c.Tries++
			if verdict == "AC" && !t.Disq {
				c.Solved, c.Time = true, int(sec)/60
			}
		}
		apply(&t.fin[pi])
		if frozen {
			if !t.vis[pi].Solved {
				t.vis[pi].Pending++
			}
		} else {
			apply(&t.vis[pi])
		}
	}
	rows.Close()

	cur := map[string][]rsCell{}
	for id, t := range plan.teams {
		cur[id] = append([]rsCell(nil), t.vis...)
		for _, c := range t.vis {
			if c.Pending > 0 {
				plan.pending++
			}
		}
	}
	plan.hasFreez = cut < float64(1<<40)
	plan.sortOrder(plan.initial, cur)
	order := append([]string(nil), plan.initial...)
	for pos := len(order) - 1; pos >= 0; {
		id := order[pos]
		pi := -1
		for i, c := range cur[id] {
			if c.Pending > 0 {
				pi = i
				break
			}
		}
		if pi < 0 {
			plan.ops = append(plan.ops, rsOp{Kind: "settle", Team: id, Pos: pos})
			pos--
			continue
		}
		f := plan.teams[id].fin[pi]
		f.Pending = 0
		cur[id][pi] = f
		plan.ops = append(plan.ops, rsOp{Kind: "reveal", Team: id, Prob: pi, Pos: pos})
		plan.sortOrder(order, cur)
	}
	return plan, nil
}

// replay 执行前 k 步，返回当前格子与排序。
func (p *resolverPlan) replay(k int) (map[string][]rsCell, []string) {
	cur := map[string][]rsCell{}
	for id, t := range p.teams {
		cur[id] = append([]rsCell(nil), t.vis...)
	}
	order := append([]string(nil), p.initial...)
	for i := 0; i < k && i < len(p.ops); i++ {
		op := p.ops[i]
		if op.Kind == "reveal" {
			f := p.teams[op.Team].fin[op.Prob]
			f.Pending = 0
			cur[op.Team][op.Prob] = f
			p.sortOrder(order, cur)
		}
	}
	return cur, order
}

type rsRow struct {
	Rank    int      `json:"rank"`
	TeamID  string   `json:"team_id"`
	Name    string   `json:"name"`
	Org     string   `json:"org"`
	Short   string   `json:"org_short,omitempty"`
	Logo    string   `json:"logo_url,omitempty"`
	Solved  int      `json:"solved"`
	Penalty int      `json:"penalty"`
	Cells   []rsCell `json:"cells"`
	Settled bool     `json:"settled"`
}

func (p *resolverPlan) rows(k int) []rsRow {
	cur, order := p.replay(k)
	// 一血：当前已公开的通过中用时最短者
	best := make([]int, len(p.problems))
	for i := range best {
		best[i] = 1 << 30
	}
	for _, id := range order {
		for i, c := range cur[id] {
			if c.Solved && c.Time < best[i] {
				best[i] = c.Time
			}
		}
	}
	cursor := -1
	if k < len(p.ops) {
		cursor = p.ops[k].Pos
	}
	out := make([]rsRow, 0, len(order))
	rank := 0
	var ps, pt int
	for i, id := range order {
		t := p.teams[id]
		sv, tt, _ := p.score(cur[id])
		if i == 0 || sv != ps || tt != pt {
			rank = i + 1
		}
		ps, pt = sv, tt
		cells := make([]rsCell, len(cur[id]))
		for j, c := range cur[id] {
			c.First = c.Solved && c.Time == best[j]
			cells[j] = c
		}
		out = append(out, rsRow{Rank: rank, TeamID: id, Name: t.Name, Org: t.Org, Short: t.Short, Logo: t.Logo, Solved: sv, Penalty: tt, Cells: cells, Settled: k >= len(p.ops) || i > cursor})
	}
	return out
}

/* ---------------- 颁奖批次与奖项信息 ---------------- */

var awardTierGroup = map[string]string{
	"GOLD": "t1", "FIRST_PRIZE": "t1",
	"SILVER": "t2", "SECOND_PRIZE": "t2",
	"BRONZE": "t3", "THIRD_PRIZE": "t3",
	"HONORABLE": "hm", "SOLVE_AWARD": "hm",
	"CHAMPION": "champion", "RUNNER_UP": "runner_up", "THIRD_PLACE": "third_place",
}

type cerAward struct {
	ID, Citation, Tier string
	Order              int
	TeamIDs            []string
}

func (s *Server) loadAwardsTable(cid string) []cerAward {
	out := []cerAward{}
	rows, err := s.Store.DB.Query(`SELECT id, citation, award_tier, sort_order, team_ids_json FROM awards WHERE contest_id = ? ORDER BY sort_order, id`, cid)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var a cerAward
		var tj string
		if rows.Scan(&a.ID, &a.Citation, &a.Tier, &a.Order, &tj) == nil {
			_ = json.Unmarshal([]byte(tj), &a.TeamIDs)
			out = append(out, a)
		}
	}
	return out
}

type cerTeam struct {
	TeamID   string          `json:"team_id"`
	Name     string          `json:"name"`
	Org      string          `json:"org"`
	Rank     int             `json:"rank"`
	SeatCode string          `json:"seat_code"`
	PhotoURL string          `json:"photo_url"`
	Crops    json.RawMessage `json:"crops"`
	LogoURL  string          `json:"logo_url"`
	Avatar   string          `json:"avatar_url"`
	Members  []string        `json:"members"`
	// 学校简称（可选，缺省时大屏显示全称）；照片缺失时大屏用赛事横幅图代替
	OrgShort  string `json:"org_short"`
	BannerURL string `json:"banner_url"`
}

type cerBatch struct {
	AwardID  string    `json:"award_id"`
	Citation string    `json:"citation"`
	Tier     string    `json:"tier"`
	Part     int       `json:"part"`
	Parts    int       `json:"parts"`
	Teams    []cerTeam `json:"teams"`
}

func (s *Server) teamCard(cid, tid string, rank int) cerTeam {
	t := cerTeam{TeamID: tid, Rank: rank, Crops: json.RawMessage("{}"), Members: []string{}}
	_ = s.Store.DB.QueryRow(`SELECT t.name, COALESCE(NULLIF(o.name,''), t.department_name, ''), COALESCE(o.logo_url,''), COALESCE(t.avatar_url,''), COALESCE(o.short_name,'')
		FROM teams t LEFT JOIN organizations o ON o.contest_id = t.contest_id AND o.id = t.org_id WHERE t.contest_id = ? AND t.id = ?`, cid, tid).Scan(&t.Name, &t.Org, &t.LogoURL, &t.Avatar, &t.OrgShort)
	_ = s.Store.DB.QueryRow(`SELECT COALESCE(banner_url,'') FROM contests WHERE id = ?`, cid).Scan(&t.BannerURL)
	_ = s.Store.DB.QueryRow(`SELECT COALESCE(st.seat_code,'') FROM seat_assignments sa JOIN seats st ON st.id = sa.seat_id WHERE sa.contest_id = ? AND sa.team_id = ?`, cid, tid).Scan(&t.SeatCode)
	var crops string
	if s.Store.DB.QueryRow(`SELECT photo_url, COALESCE(crops,'{}') FROM team_photos WHERE contest_id = ? AND team_id = ? AND is_primary = 1 AND COALESCE(status,'approved') = 'approved' LIMIT 1`, cid, tid).Scan(&t.PhotoURL, &crops) == nil && json.Valid([]byte(crops)) {
		t.Crops = json.RawMessage(crops)
	}
	if rows, err := s.Store.DB.Query(`SELECT name FROM persons WHERE contest_id = ? AND team_id = ? AND role = 'contestant' ORDER BY id`, cid, tid); err == nil {
		for rows.Next() {
			var n string
			if rows.Scan(&n) == nil {
				t.Members = append(t.Members, n)
			}
		}
		rows.Close()
	}
	return t
}

// buildCeremonyBatches 颁奖顺序：特别奖 → 优胜奖 → 铜 → 银 → 金 → 冠军；同一奖项内名次靠后的先上台，按每批人数切分。
func (s *Server) buildCeremonyBatches(cid string, size int, finalRank map[string]int) []cerBatch {
	if size < 1 {
		size = 6
	}
	cat := func(tier string) int {
		switch awardTierGroup[tier] {
		case "hm":
			return 1
		case "t3":
			return 2
		case "t2":
			return 3
		case "t1":
			return 4
		case "third_place":
			return 5
		case "runner_up":
			return 6
		case "champion":
			return 7
		}
		return 0 // 特别奖 / 指定奖
	}
	awards := s.loadAwardsTable(cid)
	sort.SliceStable(awards, func(i, j int) bool {
		if cat(awards[i].Tier) != cat(awards[j].Tier) {
			return cat(awards[i].Tier) < cat(awards[j].Tier)
		}
		return awards[i].Order < awards[j].Order
	})
	out := []cerBatch{}
	for _, a := range awards {
		ids := append([]string(nil), a.TeamIDs...)
		sort.SliceStable(ids, func(i, j int) bool { return finalRank[ids[i]] > finalRank[ids[j]] })
		parts := (len(ids) + size - 1) / size
		for p := 0; p < parts; p++ {
			end := (p + 1) * size
			if end > len(ids) {
				end = len(ids)
			}
			b := cerBatch{AwardID: a.ID, Citation: a.Citation, Tier: a.Tier, Part: p + 1, Parts: parts}
			for _, tid := range ids[p*size : end] {
				b.Teams = append(b.Teams, s.teamCard(cid, tid, finalRank[tid]))
			}
			out = append(out, b)
		}
	}
	return out
}

/* ---------------- 状态存取 ---------------- */

type cerState struct {
	Step, Batch, BatchSize int
	Message                string
	Rev                    string
}

func (s *Server) loadCerState(cid string) cerState {
	st := cerState{BatchSize: 6}
	_ = s.Store.DB.QueryRow(`SELECT resolver_step, award_batch, batch_size, message_json, rev FROM ceremony_state WHERE contest_id = ?`, cid).Scan(&st.Step, &st.Batch, &st.BatchSize, &st.Message, &st.Rev)
	if st.BatchSize < 1 {
		st.BatchSize = 6
	}
	return st
}

func (s *Server) saveCerState(cid string, st cerState) string {
	rev := fmt.Sprintf("%d", time.Now().UnixNano())
	now := s.NTP.Now().Format(time.RFC3339)
	_, _ = s.Store.DB.Exec(`INSERT INTO ceremony_state (contest_id, resolver_step, award_batch, batch_size, message_json, rev, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(contest_id) DO UPDATE SET resolver_step = excluded.resolver_step, award_batch = excluded.award_batch, batch_size = excluded.batch_size,
		message_json = excluded.message_json, rev = excluded.rev, updated_at = excluded.updated_at`, cid, st.Step, st.Batch, st.BatchSize, st.Message, rev, now)
	s.Bus.PublishSystem(bus.SystemEvent{ContestID: cid, Topic: "screen", Payload: map[string]interface{}{"ceremony_rev": rev}})
	return rev
}

func (s *Server) teamAwardMap(cid string) (map[string][]string, map[string]string) {
	cits, tier := map[string][]string{}, map[string]string{}
	rank := map[string]int{"champion": 0, "runner_up": 0, "third_place": 0, "t1": 1, "t2": 2, "t3": 3, "hm": 4}
	for _, a := range s.loadAwardsTable(cid) {
		g := awardTierGroup[a.Tier]
		for _, t := range a.TeamIDs {
			cits[t] = append(cits[t], a.Citation)
			if g != "" && g != "champion" && g != "runner_up" && g != "third_place" {
				if cur, ok := tier[t]; !ok || rank[g] < rank[cur] {
					tier[t] = g
				}
			}
		}
	}
	return cits, tier
}

/* ---------------- 接口 ---------------- */

type resolverSummary struct {
	Step     int                      `json:"step"`
	Total    int                      `json:"total"`
	Finished bool                     `json:"finished"`
	HasFreez bool                     `json:"has_freeze"`
	Pending  int                      `json:"pending_cells"`
	Teams    int                      `json:"team_count"`
	Current  map[string]interface{}   `json:"current"`
	Last     map[string]interface{}   `json:"last"`
	Queue    []map[string]interface{} `json:"queue"`
	Zones    []map[string]interface{} `json:"zones"`
}

func (s *Server) resolverSummary(cid string, plan *resolverPlan, step int, cits map[string][]string, tier map[string]string) resolverSummary {
	sum := resolverSummary{Step: step, Total: len(plan.ops), Finished: step >= len(plan.ops), HasFreez: plan.hasFreez, Pending: plan.pending, Teams: len(plan.initial), Queue: []map[string]interface{}{}, Zones: []map[string]interface{}{}}
	rows := plan.rows(step)
	if step < len(plan.ops) {
		op := plan.ops[step]
		r := rows[op.Pos]
		sum.Current = map[string]interface{}{"pos": op.Pos, "rank": r.Rank, "team_id": r.TeamID, "name": r.Name, "org": r.Org, "awards": cits[r.TeamID], "kind": op.Kind}
		if op.Kind == "reveal" {
			sum.Current["problem"] = plan.problems[op.Prob].Label
		}
	}
	if step > 0 && step <= len(plan.ops) {
		op := plan.ops[step-1]
		t := plan.teams[op.Team]
		sum.Last = map[string]interface{}{"kind": op.Kind, "team_id": op.Team, "name": t.Name, "awards": cits[op.Team]}
		if op.Kind == "reveal" {
			sum.Last["problem"] = plan.problems[op.Prob].Label
			sum.Last["solved"] = t.fin[op.Prob].Solved
		}
	}
	// 接下来：后续步骤中依次出现的队伍及其待揭晓题数
	seen := map[string]bool{}
	for i := step; i < len(plan.ops) && len(sum.Queue) < 4; i++ {
		op := plan.ops[i]
		if seen[op.Team] {
			continue
		}
		seen[op.Team] = true
		left := 0
		for j := i; j < len(plan.ops); j++ {
			if plan.ops[j].Team == op.Team && plan.ops[j].Kind == "reveal" {
				left++
			}
			if plan.ops[j].Team == op.Team && plan.ops[j].Kind == "settle" {
				break
			}
		}
		t := plan.teams[op.Team]
		sum.Queue = append(sum.Queue, map[string]interface{}{"team_id": op.Team, "name": t.Name, "org": t.Org, "pos": op.Pos, "reveals": left})
	}
	// 奖区：最终排名中该奖项最后一名所在位置，光标首次到达该位置的步数
	final := plan.rows(len(plan.ops))
	for _, g := range []string{"hm", "t3", "t2", "t1"} {
		last := -1
		label := ""
		for i, r := range final {
			if tier[r.TeamID] == g {
				last = i
				for _, c := range cits[r.TeamID] {
					label = c
					break
				}
			}
		}
		if last < 0 {
			continue
		}
		for i, op := range plan.ops {
			if op.Pos <= last {
				sum.Zones = append(sum.Zones, map[string]interface{}{"tier": g, "label": label, "step": i, "rank": final[last].Rank})
				break
			}
		}
	}
	return sum
}

// handleCeremonyState GET /contests/{cid}/ceremony/state —— 控制台播控状态。
func (s *Server) handleCeremonyState(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	plan, err := s.buildResolverPlan(cid)
	if err != nil {
		respondJSON(w, http.StatusNotFound, map[string]string{"error": "赛事不存在"})
		return
	}
	st := s.loadCerState(cid)
	if st.Step > len(plan.ops) {
		st.Step = len(plan.ops)
	}
	cits, tier := s.teamAwardMap(cid)
	finalRank := map[string]int{}
	for _, r := range plan.rows(len(plan.ops)) {
		finalRank[r.TeamID] = r.Rank
	}
	batches := s.buildCeremonyBatches(cid, st.BatchSize, finalRank)
	if st.Batch >= len(batches) {
		st.Batch = len(batches) - 1
	}
	if st.Batch < 0 {
		st.Batch = 0
	}
	// 获奖队伍照片
	missing := []map[string]string{}
	need := 0
	seen := map[string]bool{}
	for _, b := range batches {
		for _, t := range b.Teams {
			if seen[t.TeamID] {
				continue
			}
			seen[t.TeamID] = true
			need++
			if t.PhotoURL == "" {
				missing = append(missing, map[string]string{"team_id": t.TeamID, "name": t.Name, "seat_code": t.SeatCode})
			}
		}
	}
	var effects, visual string
	_ = s.Store.DB.QueryRow(`SELECT COALESCE(screen_effects,'{}'), COALESCE(resolver_visual_mode,'BADGE_AND_PHOTO') FROM contests WHERE id = ?`, cid).Scan(&effects, &visual)
	var msg interface{}
	if st.Message != "" {
		msg = json.RawMessage(st.Message)
	}
	respondJSON(w, http.StatusOK, map[string]interface{}{
		"resolver":    s.resolverSummary(cid, plan, st.Step, cits, tier),
		"batches":     batches,
		"batch":       st.Batch,
		"batch_size":  st.BatchSize,
		"published":   len(s.loadAwardsTable(cid)) > 0,
		"effects":     json.RawMessage(effects),
		"visual_mode": visual,
		"photos":      map[string]interface{}{"need": need, "done": need - len(missing), "missing": missing},
		"message":     msg,
	})
}

// handleCeremonyResolver POST /contests/{cid}/ceremony/resolver {action: next|prev|reset|goto|finish, step}
func (s *Server) handleCeremonyResolver(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	var req struct {
		Action string `json:"action"`
		Step   int    `json:"step"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	plan, err := s.buildResolverPlan(cid)
	if err != nil {
		respondJSON(w, http.StatusNotFound, map[string]string{"error": "赛事不存在"})
		return
	}
	st := s.loadCerState(cid)
	total := len(plan.ops)
	switch req.Action {
	case "next":
		st.Step++
	case "prev":
		st.Step--
	case "reset":
		st.Step = 0
	case "goto":
		st.Step = req.Step
	case "finish":
		st.Step = total
	default:
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "未知操作"})
		return
	}
	if st.Step < 0 {
		st.Step = 0
	}
	if st.Step > total {
		st.Step = total
	}
	s.saveCerState(cid, st)
	if req.Action == "reset" || req.Action == "goto" || req.Action == "finish" {
		s.auditFromReq(r, cid, "滚榜跳转", "ceremony", cid, fmt.Sprintf("%s → 第 %d / %d 步", req.Action, st.Step, total), "low")
	}
	cits, tier := s.teamAwardMap(cid)
	respondJSON(w, http.StatusOK, s.resolverSummary(cid, plan, st.Step, cits, tier))
}

// handleCeremonyAwards POST /contests/{cid}/ceremony/awards {action: next|prev|goto|size, batch, batch_size}
func (s *Server) handleCeremonyAwards(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	var req struct {
		Action    string `json:"action"`
		Batch     int    `json:"batch"`
		BatchSize int    `json:"batch_size"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	st := s.loadCerState(cid)
	switch req.Action {
	case "next":
		st.Batch++
	case "prev":
		st.Batch--
	case "goto":
		st.Batch = req.Batch
	case "size":
		if req.BatchSize < 1 || req.BatchSize > 12 {
			respondJSON(w, http.StatusBadRequest, map[string]string{"error": "每批 1–12 队"})
			return
		}
		st.BatchSize, st.Batch = req.BatchSize, 0
	default:
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "未知操作"})
		return
	}
	if st.Batch < 0 {
		st.Batch = 0
	}
	s.saveCerState(cid, st)
	respondJSON(w, http.StatusOK, map[string]int{"batch": st.Batch, "batch_size": st.BatchSize})
}

// handleCeremonyEffects PUT /contests/{cid}/ceremony/effects
func (s *Server) handleCeremonyEffects(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	var req map[string]bool
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "请求格式错误"})
		return
	}
	var raw string
	_ = s.Store.DB.QueryRow(`SELECT COALESCE(screen_effects,'{}') FROM contests WHERE id = ?`, cid).Scan(&raw)
	cur := map[string]bool{}
	_ = json.Unmarshal([]byte(raw), &cur)
	for _, k := range []string{"particles", "first_blood", "flip_num", "medal_sweep"} {
		if v, ok := req[k]; ok {
			cur[k] = v
		}
	}
	b, _ := json.Marshal(cur)
	_, _ = s.Store.DB.Exec(`UPDATE contests SET screen_effects = ? WHERE id = ?`, string(b), cid)
	s.saveCerState(cid, s.loadCerState(cid))
	respondJSON(w, http.StatusOK, json.RawMessage(b))
}

// handleCeremonyMessage POST /contests/{cid}/ceremony/message {title, content, seconds} —— 只发到大屏的插播；content 为空表示撤下。
func (s *Server) handleCeremonyMessage(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	var req struct {
		Title   string `json:"title"`
		Content string `json:"content"`
		Seconds int    `json:"seconds"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	st := s.loadCerState(cid)
	if strings.TrimSpace(req.Content) == "" {
		st.Message = ""
	} else {
		if req.Seconds <= 0 || req.Seconds > 3600 {
			req.Seconds = 30
		}
		until := s.NTP.Now().Add(time.Duration(req.Seconds) * time.Second).Format(time.RFC3339)
		b, _ := json.Marshal(map[string]string{"id": fmt.Sprintf("msg_%d", time.Now().UnixNano()), "title": strings.TrimSpace(req.Title), "content": strings.TrimSpace(req.Content), "until": until})
		st.Message = string(b)
		s.auditFromReq(r, cid, "大屏插播", "screen", cid, req.Content, "low")
	}
	s.saveCerState(cid, st)
	respondJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// activeScreenMessage 返回未过期的大屏插播。
func (s *Server) activeScreenMessage(cid string) interface{} {
	st := s.loadCerState(cid)
	if st.Message == "" {
		return nil
	}
	var m map[string]string
	if json.Unmarshal([]byte(st.Message), &m) != nil {
		return nil
	}
	if t, err := time.Parse(time.RFC3339, m["until"]); err == nil && s.NTP.Now().After(t) {
		return nil
	}
	return m
}

// handleScreenResolver GET /contests/{cid}/screen/resolver —— 大屏渲染当前步的榜单（只包含已揭晓的结果）。
func (s *Server) handleScreenResolver(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	plan, err := s.buildResolverPlan(cid)
	if err != nil {
		respondJSON(w, http.StatusNotFound, map[string]string{"error": "赛事不存在"})
		return
	}
	st := s.loadCerState(cid)
	step := st.Step
	if step > len(plan.ops) {
		step = len(plan.ops)
	}
	out := map[string]interface{}{"step": step, "total": len(plan.ops), "finished": step >= len(plan.ops), "problems": plan.problems, "rows": plan.rows(step), "cursor": -1, "rev": st.Rev}
	if step < len(plan.ops) {
		out["cursor"] = plan.ops[step].Pos
	}
	if step > 0 {
		op := plan.ops[step-1]
		last := map[string]interface{}{"kind": op.Kind, "team_id": op.Team}
		if op.Kind == "reveal" {
			last["prob"] = op.Prob
			last["solved"] = plan.teams[op.Team].fin[op.Prob].Solved
		} else {
			cits, tier := s.teamAwardMap(cid)
			if len(cits[op.Team]) > 0 {
				card := s.teamCard(cid, op.Team, 0)
				for _, rw := range plan.rows(step) {
					if rw.TeamID == op.Team {
						card.Rank = rw.Rank
					}
				}
				last["award"] = map[string]interface{}{"citations": cits[op.Team], "tier": tier[op.Team], "team": card}
			}
		}
		out["last"] = last
	}
	respondJSON(w, http.StatusOK, out)
}

// handleScreenCeremony GET /contests/{cid}/screen/ceremony —— 大屏渲染当前颁奖批次。
func (s *Server) handleScreenCeremony(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	st := s.loadCerState(cid)
	finalRank := map[string]int{}
	if plan, err := s.buildResolverPlan(cid); err == nil {
		for _, rw := range plan.rows(len(plan.ops)) {
			finalRank[rw.TeamID] = rw.Rank
		}
	}
	batches := s.buildCeremonyBatches(cid, st.BatchSize, finalRank)
	var visual string
	_ = s.Store.DB.QueryRow(`SELECT COALESCE(resolver_visual_mode,'BADGE_AND_PHOTO') FROM contests WHERE id = ?`, cid).Scan(&visual)
	out := map[string]interface{}{"count": len(batches), "index": st.Batch, "visual_mode": visual, "rev": st.Rev}
	if len(batches) > 0 {
		i := st.Batch
		if i >= len(batches) {
			i = len(batches) - 1
		}
		out["index"] = i
		out["batch"] = batches[i]
	}
	respondJSON(w, http.StatusOK, out)
}
