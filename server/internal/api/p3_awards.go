package api

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"sort"
	"strings"
	"time"

	"xcpc-hub/server/internal/cds"
	"xcpc-hub/server/internal/storage"
)

// 原型 console-awards.html：设置规则 → 预览结果 → 人工调整 → 发布（30 分钟内可撤回）+ 历史版本。
// 草稿保存在 award_pools（每个奖项池一条：范围 + 规则 + 人工调整）；发布时才写入 awards 表与 CLICS 事件流。

type customAwardRule struct {
	ID            string   `json:"id"`
	Enabled       bool     `json:"enabled"`
	Kind          string   `json:"kind"`           // champion | runner_up | third_place | tier_medal | tier_prize | best_girl | best_freshman | most_ac | last_ac | first_blood | solve_threshold | manual
	Citation      string   `json:"citation"`       // 奖项显示名称
	AwardTier     string   `json:"award_tier"`     // CHAMPION | RUNNER_UP | THIRD_PLACE | GOLD | SILVER | BRONZE | FIRST_PRIZE | SECOND_PRIZE | THIRD_PRIZE | HONORABLE | FIRST_BLOOD | GROUP_BEST | TENACITY | SOLVE_AWARD | SPECIAL
	DisplayMode   string   `json:"display_mode"`   // DETAIL | LIST
	SubTier       string   `json:"sub_tier"`       // t1 | t2 | t3 | hm (for tier_medal / tier_prize)
	QuotaMode     string   `json:"quota_mode"`     // fixed | ratio
	QuotaValue    float64  `json:"quota_value"`    // 名额或百分比
	MinSolved     int      `json:"min_solved"`     // 解题奖门槛 AC >= MinSolved
	MaxSolved     int      `json:"max_solved"`     // 解题奖上限（0 不限）
	ExcludeTiered bool     `json:"exclude_tiered"` // 仅授予未获主档位等级奖/奖牌的队伍
	PerProblem    bool     `json:"per_problem"`    // first_blood: true=按题一血，false=全场一血
	TeamIDs       []string `json:"team_ids"`       // manual: 指定队伍/选手 ID
}

type awardRuleV2 struct {
	Scheme      string             `json:"scheme"` // MEDAL | PRIZE | HYBRID
	Mode        string             `json:"mode"`   // ratio | fixed
	Quotas      map[string]float64 `json:"quotas"` // t1 t2 t3 hm：ratio 时为百分数，fixed 时为队数
	RequireAC   bool               `json:"require_ac"`
	ExcludeStar bool               `json:"exclude_star"`
	OrgCapT1    int                `json:"org_cap_t1"` // 同校获得一档奖（金牌 / 一等奖）的队伍上限，0 不限
	Specials    struct {
		FirstSolve   string `json:"first_solve"` // off | per_problem | overall
		BestGirl     bool   `json:"best_girl"`
		BestFreshman bool   `json:"best_freshman"`
		Tenacity     string `json:"tenacity"` // off | last_ac | most_submissions
		Champion     bool   `json:"champion"`
		RunnerUp     bool   `json:"runner_up"`
		ThirdPlace   bool   `json:"third_place"`
		MostAC       bool   `json:"most_ac"`
	} `json:"specials"`
	CustomItems []customAwardRule `json:"custom_items,omitempty"`
}

type awardAdjust struct {
	TeamID string `json:"team_id"`
	Tier   string `json:"tier"` // t1 t2 t3 hm none
	Reason string `json:"reason"`
	Actor  string `json:"actor"`
	At     string `json:"at"`
}

func defaultAwardRule() awardRuleV2 {
	r := awardRuleV2{Scheme: "MEDAL", Mode: "ratio", Quotas: map[string]float64{"t1": 10, "t2": 20, "t3": 30, "hm": 0}, RequireAC: true, ExcludeStar: true}
	r.Specials.FirstSolve = "off"
	r.Specials.Tenacity = "off"
	return r
}

func parseAwardRule(raw string) awardRuleV2 {
	r := defaultAwardRule()
	if strings.TrimSpace(raw) == "" || raw == "{}" {
		return r
	}
	_ = json.Unmarshal([]byte(raw), &r)
	if r.Quotas == nil {
		r.Quotas = map[string]float64{}
	}
	if r.Scheme != "PRIZE" && r.Scheme != "HYBRID" {
		r.Scheme = "MEDAL"
	}
	if r.Mode != "fixed" {
		r.Mode = "ratio"
	}
	return r
}

var tierOrder = []string{"t1", "t2", "t3", "hm"}

func tierName(scheme, tier string) string {
	m := map[string]string{"t1": "金牌", "t2": "银牌", "t3": "铜牌", "hm": "优胜奖"}
	if scheme == "PRIZE" {
		m = map[string]string{"t1": "一等奖", "t2": "二等奖", "t3": "三等奖", "hm": "优胜奖"}
	}
	return m[tier]
}

func tierCLICS(scheme, tier string) (id, tierCode string) {
	if scheme == "PRIZE" {
		return map[string]string{"t1": "honors-first", "t2": "honors-second", "t3": "honors-third", "hm": "honors-mention"}[tier],
			map[string]string{"t1": "FIRST_PRIZE", "t2": "SECOND_PRIZE", "t3": "THIRD_PRIZE", "hm": "HONORABLE"}[tier]
	}
	return map[string]string{"t1": "gold-medal", "t2": "silver-medal", "t3": "bronze-medal", "hm": "honors-mention"}[tier],
		map[string]string{"t1": "GOLD", "t2": "SILVER", "t3": "BRONZE", "hm": "HONORABLE"}[tier]
}

type awardRow struct {
	Rank      int      `json:"rank"`
	TeamID    string   `json:"team_id"`
	Name      string   `json:"name"`
	Org       string   `json:"org"`
	OrgID     string   `json:"org_id"`
	Solved    int      `json:"solved"`
	Penalty   int      `json:"penalty"`
	Status    string   `json:"status"` // ok | star | dq | no_ac
	DQReason  string   `json:"dq_reason,omitempty"`
	AutoTier  string   `json:"auto_tier"`
	Tier      string   `json:"tier"`
	Adjusted  bool     `json:"adjusted"`
	Reason    string   `json:"reason,omitempty"`
	AdjActor  string   `json:"adj_actor,omitempty"`
	Specials  []string `json:"specials"`
	TiedAbove bool     `json:"tied_above"`
}

type awardSpecial struct {
	Key      string   `json:"key"`
	Citation string   `json:"citation"`
	Tier     string   `json:"tier,omitempty"`
	Mode     string   `json:"mode,omitempty"`
	TeamIDs  []string `json:"team_ids"`
}

type awardResult struct {
	PoolID    string         `json:"pool_id"`
	PoolName  string         `json:"pool_name"`
	Scheme    string         `json:"scheme"`
	Total     int            `json:"total"`
	Eligible  int            `json:"eligible"`
	Excluded  map[string]int `json:"excluded"`
	Counts    map[string]int `json:"counts"`  // 按规则算出的名额（含末位并列）
	Final     map[string]int `json:"final"`   // 人工调整后的实际数量
	Targets   map[string]int `json:"targets"` // 规则名额（未计并列）
	Rows      []awardRow     `json:"rows"`
	Specials  []awardSpecial `json:"specials"`
	Adjusted  int            `json:"adjusted"`
	Finalized bool           `json:"finalized"`
}

// computeAwardPool 按规则计算一个奖项池的结果（不落库）。
func (s *Server) computeAwardPool(cid, poolID, poolName, scopeID string, rule awardRuleV2, adjs []awardAdjust) (*awardResult, error) {
	sb, err := s.CDS.ComputeScoreboard(cid, true)
	if err != nil {
		return nil, err
	}
	sbRows, _ := sb["rows"].([]cds.ScoreboardRow)

	inScope := map[string]bool{}
	scoped := false
	if scopeID != "" {
		var exprRaw string
		if s.Store.DB.QueryRow(`SELECT expr_json FROM team_scopes WHERE id = ? AND contest_id = ?`, scopeID, cid).Scan(&exprRaw) == nil {
			var expr scopeExpr
			_ = json.Unmarshal([]byte(exprRaw), &expr)
			scoped = true
			for _, tm := range s.evaluateTeamScope(cid, expr) {
				inScope[fmt.Sprint(tm["id"])] = true
			}
		}
	}

	type tinfo struct {
		name, org, orgID, reason string
		star, girl, fresh, dq    bool
	}
	info := map[string]tinfo{}
	rows, err := s.Store.DB.Query(`SELECT t.id, t.name, COALESCE(o.name, t.department_name, ''), COALESCE(t.org_id,''), t.is_star, t.is_girl_team, t.is_freshman,
			CASE WHEN t.disqualified=1 OR COALESCE(t.verdict_status,'')='no_award' THEN 1 ELSE 0 END, COALESCE(t.verdict_reason,'')
		FROM teams t LEFT JOIN organizations o ON o.contest_id = t.contest_id AND o.id = t.org_id WHERE t.contest_id = ? AND t.hidden = 0`, cid)
	if err == nil {
		for rows.Next() {
			var id string
			var ti tinfo
			var st, gl, fr, dq int
			if rows.Scan(&id, &ti.name, &ti.org, &ti.orgID, &st, &gl, &fr, &dq, &ti.reason) == nil {
				ti.star, ti.girl, ti.fresh, ti.dq = st == 1, gl == 1, fr == 1, dq == 1
				info[id] = ti
			}
		}
		rows.Close()
	}

	res := &awardResult{PoolID: poolID, PoolName: poolName, Scheme: rule.Scheme, Excluded: map[string]int{"star": 0, "dq": 0, "no_ac": 0},
		Counts: map[string]int{}, Final: map[string]int{}, Targets: map[string]int{}, Rows: []awardRow{}, Specials: []awardSpecial{}}
	var thawed string
	_ = s.Store.DB.QueryRow(`SELECT COALESCE(thawed_at,'') FROM contests WHERE id = ?`, cid).Scan(&thawed)
	res.Finalized = thawed != ""

	eligibleIdx := []int{}
	for _, r := range sbRows {
		ti, ok := info[r.TeamID]
		if !ok || (scoped && !inScope[r.TeamID]) {
			continue
		}
		solved, _ := r.Score["num_solved"].(int)
		pen, _ := r.Score["total_time"].(int)
		row := awardRow{Rank: r.Rank, TeamID: r.TeamID, Name: ti.name, Org: ti.org, OrgID: ti.orgID, Solved: solved, Penalty: pen, Status: "ok", Tier: "none", AutoTier: "none", Specials: []string{}}
		switch {
		case ti.dq:
			row.Status, row.DQReason = "dq", ti.reason
			res.Excluded["dq"]++
		case ti.star && rule.ExcludeStar:
			row.Status = "star"
			res.Excluded["star"]++
		case rule.RequireAC && solved <= 0:
			row.Status = "no_ac"
			res.Excluded["no_ac"]++
		default:
			eligibleIdx = append(eligibleIdx, len(res.Rows))
		}
		res.Rows = append(res.Rows, row)
	}
	res.Total = len(res.Rows)
	res.Eligible = len(eligibleIdx)

	// 名额：按比例向上取整，或固定数量
	for _, t := range tierOrder {
		q := rule.Quotas[t]
		n := 0
		if q > 0 {
			if rule.Mode == "ratio" {
				n = int(math.Ceil(float64(res.Eligible)*q/100 - 1e-9))
			} else {
				n = int(q)
			}
		}
		res.Targets[t] = n
	}
	// 依次分配；末位同题同罚时并列获奖；一档奖受同校上限限制，超出的队伍顺延参与下一档
	taken := map[int]bool{}
	orgT1 := map[string]int{}
	for _, t := range tierOrder {
		target := res.Targets[t]
		cnt := 0
		lastRank := -1
		for _, i := range eligibleIdx {
			if taken[i] {
				continue
			}
			row := &res.Rows[i]
			if cnt >= target && !(cnt > 0 && row.Rank == lastRank) {
				break
			}
			if t == "t1" && rule.OrgCapT1 > 0 {
				key := row.OrgID
				if key == "" {
					key = row.TeamID
				}
				if orgT1[key] >= rule.OrgCapT1 {
					continue
				}
				orgT1[key]++
			}
			if cnt >= target {
				row.TiedAbove = true
			}
			row.AutoTier, row.Tier = t, t
			taken[i] = true
			cnt++
			lastRank = row.Rank
		}
		res.Counts[t] = cnt
	}

	// 人工调整（取消资格的队伍不能在这里调整）
	adjMap := map[string]awardAdjust{}
	for _, a := range adjs {
		adjMap[a.TeamID] = a
	}
	for i := range res.Rows {
		row := &res.Rows[i]
		if a, ok := adjMap[row.TeamID]; ok && row.Status != "dq" {
			row.Tier, row.Adjusted, row.Reason, row.AdjActor = a.Tier, true, a.Reason, a.Actor
			res.Adjusted++
		}
		if row.Tier != "none" {
			res.Final[row.Tier]++
		}
	}

	// 特别奖：只在可获奖的队伍中评
	canSpecial := map[string]bool{}
	ordered := []string{}
	for _, row := range res.Rows {
		if row.Status == "ok" || row.Status == "no_ac" {
			canSpecial[row.TeamID] = true
			ordered = append(ordered, row.TeamID)
		}
	}
	addSpecialWithMeta := func(key, citation, tier, mode string, tids ...string) {
		clean := make([]string, 0, len(tids))
		seenT := map[string]bool{}
		for _, t := range tids {
			if t != "" && !seenT[t] {
				seenT[t] = true
				clean = append(clean, t)
			}
		}
		if len(clean) == 0 {
			return
		}
		res.Specials = append(res.Specials, awardSpecial{Key: key, Citation: citation, Tier: tier, Mode: mode, TeamIDs: clean})
		for i := range res.Rows {
			for _, t := range clean {
				if res.Rows[i].TeamID == t {
					res.Rows[i].Specials = append(res.Rows[i].Specials, citation)
				}
			}
		}
	}
	addSpecial := func(key, citation string, tids ...string) {
		addSpecialWithMeta(key, citation, "", "DETAIL", tids...)
	}

	// 预设冠 / 亚 / 季军与最多 AC 勾选项
	eligibleOrdered := []awardRow{}
	for _, row := range res.Rows {
		if row.Status == "ok" && row.Solved > 0 {
			eligibleOrdered = append(eligibleOrdered, row)
		}
	}
	nthPlaceTeams := func(place int) []string {
		if len(eligibleOrdered) == 0 {
			return nil
		}
		// 按不重复排名的名次段或顺位取冠(1)、亚(2)、季(3)
		distinctIdx := 0
		prevRank := -1
		out := []string{}
		for _, r := range eligibleOrdered {
			if r.Rank != prevRank {
				distinctIdx++
				prevRank = r.Rank
			}
			if distinctIdx == place {
				out = append(out, r.TeamID)
			} else if distinctIdx > place {
				break
			}
		}
		return out
	}
	if rule.Specials.Champion {
		addSpecialWithMeta("podium_champion", "冠军", "CHAMPION", "DETAIL", nthPlaceTeams(1)...)
	}
	if rule.Specials.RunnerUp {
		addSpecialWithMeta("podium_runner_up", "亚军", "RUNNER_UP", "DETAIL", nthPlaceTeams(2)...)
	}
	if rule.Specials.ThirdPlace {
		addSpecialWithMeta("podium_third_place", "季军", "THIRD_PLACE", "DETAIL", nthPlaceTeams(3)...)
	}
	if rule.Specials.MostAC && len(eligibleOrdered) > 0 {
		maxSolved := eligibleOrdered[0].Solved
		topAC := []string{}
		for _, r := range eligibleOrdered {
			if r.Solved == maxSolved {
				topAC = append(topAC, r.TeamID)
			}
		}
		addSpecialWithMeta("most_ac", fmt.Sprintf("最多解题奖（%d 题）", maxSolved), "SOLVE_AWARD", "DETAIL", topAC...)
	}
	if rule.Specials.FirstSolve == "per_problem" || rule.Specials.FirstSolve == "overall" {
		labels := map[string]string{}
		order := []string{}
		if pr, err := s.Store.DB.Query(`SELECT id, label FROM problems WHERE contest_id = ? ORDER BY ordinal, label`, cid); err == nil {
			for pr.Next() {
				var id, l string
				if pr.Scan(&id, &l) == nil {
					labels[id] = l
					order = append(order, id)
				}
			}
			pr.Close()
		}
		first := map[string]string{}
		overall := ""
		if ac, err := s.Store.DB.Query(`SELECT s.team_id, s.problem_id FROM judgements j JOIN submissions s ON s.contest_id = j.contest_id AND s.id = j.submission_id
			WHERE j.contest_id = ? AND j.judgement_type_id = 'AC' ORDER BY length(s.contest_time), s.contest_time`, cid); err == nil {
			for ac.Next() {
				var tid, pid string
				if ac.Scan(&tid, &pid) == nil && canSpecial[tid] {
					if overall == "" {
						overall = tid
					}
					if _, ok := first[pid]; !ok {
						first[pid] = tid
					}
				}
			}
			ac.Close()
		}
		if rule.Specials.FirstSolve == "overall" && overall != "" {
			addSpecial("first_solve", "全场最快解题", overall)
		} else {
			for _, pid := range order {
				if tid, ok := first[pid]; ok {
					addSpecial("first_solve_"+pid, fmt.Sprintf("最快解题 %s", labels[pid]), tid)
				}
			}
		}
	}
	if rule.Specials.BestGirl {
		for _, tid := range ordered {
			if info[tid].girl {
				addSpecial("best_girl", "最佳女队", tid)
				break
			}
		}
	}
	if rule.Specials.BestFreshman {
		for _, tid := range ordered {
			if info[tid].fresh {
				addSpecial("best_freshman", "最佳新生队", tid)
				break
			}
		}
	}
	switch rule.Specials.Tenacity {
	case "last_ac":
		if ac, err := s.Store.DB.Query(`SELECT s.team_id FROM judgements j JOIN submissions s ON s.contest_id = j.contest_id AND s.id = j.submission_id
			WHERE j.contest_id = ? AND j.judgement_type_id = 'AC' ORDER BY length(s.contest_time) DESC, s.contest_time DESC`, cid); err == nil {
			found := ""
			for ac.Next() {
				var tid string
				if ac.Scan(&tid) == nil && canSpecial[tid] {
					found = tid
					break
				}
			}
			ac.Close()
			if found != "" {
				addSpecial("tenacity", "顽强拼搏奖", found)
			}
		}
	case "most_submissions":
		if sr, err := s.Store.DB.Query(`SELECT team_id, COUNT(*) c FROM submissions WHERE contest_id = ? GROUP BY team_id ORDER BY c DESC`, cid); err == nil {
			found := ""
			for sr.Next() {
				var tid string
				var c int
				if sr.Scan(&tid, &c) == nil && canSpecial[tid] {
					found = tid
					break
				}
			}
			sr.Close()
			if found != "" {
				addSpecial("tenacity", "顽强拼搏奖", found)
			}
		}
	}

	// ---- 自定义混合发奖规则（CustomItems） ----
	if len(rule.CustomItems) > 0 {
		// 预先加载题目顺序与一血，供自定义一血复用
		probOrder := []string{}
		probLabels := map[string]string{}
		if pr, err := s.Store.DB.Query(`SELECT id, label FROM problems WHERE contest_id = ? ORDER BY ordinal, label`, cid); err == nil {
			for pr.Next() {
				var pid, lbl string
				if pr.Scan(&pid, &lbl) == nil {
					probOrder = append(probOrder, pid)
					probLabels[pid] = lbl
				}
			}
			pr.Close()
		}
		// 记录已被自定义等级奖占用的名次（让混合模式中多个自定义等级奖可以按顺位递进分配）
		customTierTaken := map[string]bool{}
		for ci, item := range rule.CustomItems {
			if !item.Enabled {
				continue
			}
			keyBase := item.ID
			if strings.TrimSpace(keyBase) == "" {
				keyBase = fmt.Sprintf("custom_%d", ci+1)
			}
			cit := strings.TrimSpace(item.Citation)
			dmode := item.DisplayMode
			if dmode != "LIST" {
				dmode = "DETAIL"
			}
			switch item.Kind {
			case "champion":
				if cit == "" {
					cit = "冠军"
				}
				addSpecialWithMeta(keyBase, cit, "CHAMPION", dmode, nthPlaceTeams(1)...)
			case "runner_up":
				if cit == "" {
					cit = "亚军"
				}
				addSpecialWithMeta(keyBase, cit, "RUNNER_UP", dmode, nthPlaceTeams(2)...)
			case "third_place":
				if cit == "" {
					cit = "季军"
				}
				addSpecialWithMeta(keyBase, cit, "THIRD_PLACE", dmode, nthPlaceTeams(3)...)
			case "tier_medal", "tier_prize":
				scheme := "MEDAL"
				if item.Kind == "tier_prize" {
					scheme = "PRIZE"
				}
				sub := item.SubTier
				if sub != "t1" && sub != "t2" && sub != "t3" && sub != "hm" {
					sub = "t1"
				}
				if cit == "" {
					cit = tierName(scheme, sub)
				}
				_, defCode := tierCLICS(scheme, sub)
				tierCode := item.AwardTier
				if tierCode == "" {
					tierCode = defCode
				}
				target := 0
				if item.QuotaValue > 0 {
					if item.QuotaMode == "ratio" {
						target = int(math.Ceil(float64(res.Eligible)*item.QuotaValue/100 - 1e-9))
					} else {
						target = int(item.QuotaValue)
					}
				}
				if target > 0 {
					picked := []string{}
					lastRk := -1
					for _, i := range eligibleIdx {
						rw := res.Rows[i]
						if customTierTaken[rw.TeamID] {
							continue
						}
						if len(picked) >= target && !(len(picked) > 0 && rw.Rank == lastRk) {
							break
						}
						picked = append(picked, rw.TeamID)
						customTierTaken[rw.TeamID] = true
						lastRk = rw.Rank
					}
					addSpecialWithMeta(keyBase, cit, tierCode, dmode, picked...)
				}
			case "best_girl":
				if cit == "" {
					cit = "最佳女队"
				}
				limit := int(item.QuotaValue)
				if limit <= 0 {
					limit = 1
				}
				picked := []string{}
				for _, tid := range ordered {
					if info[tid].girl {
						picked = append(picked, tid)
						if len(picked) >= limit {
							break
						}
					}
				}
				addSpecialWithMeta(keyBase, cit, "GROUP_BEST", dmode, picked...)
			case "best_freshman":
				if cit == "" {
					cit = "最佳新生奖"
				}
				limit := int(item.QuotaValue)
				if limit <= 0 {
					limit = 1
				}
				picked := []string{}
				for _, tid := range ordered {
					if info[tid].fresh {
						picked = append(picked, tid)
						if len(picked) >= limit {
							break
						}
					}
				}
				addSpecialWithMeta(keyBase, cit, "GROUP_BEST", dmode, picked...)
			case "most_ac":
				if len(eligibleOrdered) > 0 {
					maxS := eligibleOrdered[0].Solved
					if cit == "" {
						cit = fmt.Sprintf("最多解题奖（%d 题）", maxS)
					}
					picked := []string{}
					onlyFirst := int(item.QuotaValue) == 1
					for _, rw := range eligibleOrdered {
						if rw.Solved == maxS {
							picked = append(picked, rw.TeamID)
							if onlyFirst {
								break
							}
						}
					}
					addSpecialWithMeta(keyBase, cit, "SOLVE_AWARD", dmode, picked...)
				}
			case "last_ac":
				if cit == "" {
					cit = "最后解题奖"
				}
				if ac, err := s.Store.DB.Query(`SELECT s.team_id FROM judgements j JOIN submissions s ON s.contest_id = j.contest_id AND s.id = j.submission_id
					WHERE j.contest_id = ? AND j.judgement_type_id = 'AC' ORDER BY length(s.contest_time) DESC, s.contest_time DESC`, cid); err == nil {
					found := ""
					for ac.Next() {
						var tid string
						if ac.Scan(&tid) == nil && canSpecial[tid] {
							found = tid
							break
						}
					}
					ac.Close()
					if found != "" {
						addSpecialWithMeta(keyBase, cit, "TENACITY", dmode, found)
					}
				}
			case "first_blood":
				first := map[string]string{}
				overall := ""
				if ac, err := s.Store.DB.Query(`SELECT s.team_id, s.problem_id FROM judgements j JOIN submissions s ON s.contest_id = j.contest_id AND s.id = j.submission_id
					WHERE j.contest_id = ? AND j.judgement_type_id = 'AC' ORDER BY length(s.contest_time), s.contest_time`, cid); err == nil {
					for ac.Next() {
						var tid, pid string
						if ac.Scan(&tid, &pid) == nil && canSpecial[tid] {
							if overall == "" {
								overall = tid
							}
							if _, ok := first[pid]; !ok {
								first[pid] = tid
							}
						}
					}
					ac.Close()
				}
				if !item.PerProblem {
					if cit == "" {
						cit = "全场一血奖"
					}
					if overall != "" {
						addSpecialWithMeta(keyBase, cit, "FIRST_BLOOD", dmode, overall)
					}
				} else {
					baseCit := cit
					if baseCit == "" {
						baseCit = "一血奖"
					}
					for _, pid := range probOrder {
						if tid, ok := first[pid]; ok {
							addSpecialWithMeta(keyBase+"_"+pid, fmt.Sprintf("%s · %s 题", baseCit, probLabels[pid]), "FIRST_BLOOD", dmode, tid)
						}
					}
				}
			case "solve_threshold":
				minS := item.MinSolved
				if minS <= 0 {
					minS = 1
				}
				if cit == "" {
					if item.MaxSolved > 0 {
						cit = fmt.Sprintf("解题奖（解出 %d–%d 题）", minS, item.MaxSolved)
					} else {
						cit = fmt.Sprintf("解题奖（解出 ≥%d 题）", minS)
					}
				}
				picked := []string{}
				for _, rw := range res.Rows {
					if rw.Status == "dq" || (rule.ExcludeStar && rw.Status == "star") {
						continue
					}
					if item.ExcludeTiered && rw.Tier != "none" && rw.Tier != "" {
						continue
					}
					if rw.Solved >= minS && (item.MaxSolved <= 0 || rw.Solved <= item.MaxSolved) {
						picked = append(picked, rw.TeamID)
					}
				}
				mode := item.DisplayMode
				if mode == "" {
					mode = "LIST"
				}
				addSpecialWithMeta(keyBase, cit, "SOLVE_AWARD", mode, picked...)
			case "manual":
				if cit == "" {
					cit = "特别指定奖"
				}
				valid := []string{}
				for _, tid := range item.TeamIDs {
					ti, ok := info[tid]
					if ok && !ti.dq {
						valid = append(valid, tid)
					}
				}
				tierCode := item.AwardTier
				if tierCode == "" {
					tierCode = "SPECIAL"
				}
				addSpecialWithMeta(keyBase, cit, tierCode, dmode, valid...)
			}
		}
	}
	return res, nil
}

type awardPoolRow struct {
	ID, Name, ScopeID, Status, PublishedAt string
	Rule                                   awardRuleV2
	Adjs                                   []awardAdjust
}

func (s *Server) loadAwardPools(cid string) []awardPoolRow {
	out := []awardPoolRow{}
	rows, err := s.Store.DB.Query(`SELECT id, name, scope_id, rule_json, adjustments_json, status, published_at FROM award_pools WHERE contest_id = ? ORDER BY sort_order, id`, cid)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var p awardPoolRow
		var rr, ar string
		if rows.Scan(&p.ID, &p.Name, &p.ScopeID, &rr, &ar, &p.Status, &p.PublishedAt) == nil {
			p.Rule = parseAwardRule(rr)
			_ = json.Unmarshal([]byte(ar), &p.Adjs)
			out = append(out, p)
		}
	}
	return out
}

// handleAwardState GET /contests/{cid}/awards/state —— 奖项池草稿 + 发布状态 + 全部范围选项。
func (s *Server) handleAwardState(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	s.ensureBuiltinDimensionsAndScopes(cid)
	pools := s.loadAwardPools(cid)
	if len(pools) == 0 {
		pools = append(pools, awardPoolRow{ID: "pool_main_" + cid, Name: "全部队伍", Status: "draft", Rule: defaultAwardRule()})
	}
	list := []map[string]interface{}{}
	published := false
	pubAt := ""
	for _, p := range pools {
		if p.Adjs == nil {
			p.Adjs = []awardAdjust{}
		}
		list = append(list, map[string]interface{}{"id": p.ID, "name": p.Name, "scope_id": p.ScopeID, "rule": p.Rule, "adjustments": p.Adjs, "status": p.Status, "published_at": p.PublishedAt})
		if p.Status == "published" {
			published = true
			if p.PublishedAt > pubAt {
				pubAt = p.PublishedAt
			}
		}
	}
	var certs int
	_ = s.Store.DB.QueryRow(`SELECT COUNT(*) FROM certificates WHERE contest_id = ? AND COALESCE(status,'valid') = 'valid'`, cid).Scan(&certs)
	respondJSON(w, http.StatusOK, map[string]interface{}{
		"pools": list, "published": published, "published_at": pubAt, "valid_certificates": certs,
		"revoke_window_min": 30, "server_time": s.NTP.Now().Format(time.RFC3339),
	})
}

// handleAwardPreview POST /contests/{cid}/awards/preview {pool_id, name, scope_id, rule, adjustments}
func (s *Server) handleAwardPreview(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	var req struct {
		PoolID      string          `json:"pool_id"`
		Name        string          `json:"name"`
		ScopeID     string          `json:"scope_id"`
		Rule        json.RawMessage `json:"rule"`
		Adjustments []awardAdjust   `json:"adjustments"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "请求格式不正确"})
		return
	}
	res, err := s.computeAwardPool(cid, req.PoolID, req.Name, req.ScopeID, parseAwardRule(string(req.Rule)), req.Adjustments)
	if err != nil {
		respondJSON(w, http.StatusInternalServerError, map[string]string{"error": "计算失败：" + err.Error()})
		return
	}
	respondJSON(w, http.StatusOK, res)
}

type awardPoolReq struct {
	ID          string          `json:"id"`
	Name        string          `json:"name"`
	ScopeID     string          `json:"scope_id"`
	Rule        json.RawMessage `json:"rule"`
	Adjustments []awardAdjust   `json:"adjustments"`
}

// saveAwardDraft 保存奖项池草稿（不改变发布状态）。同一队伍不能同时出现在两个奖项池。
func (s *Server) saveAwardDraft(r *http.Request, cid string, pools []awardPoolReq) (int, map[string]interface{}) {
	if len(pools) == 0 {
		return http.StatusBadRequest, map[string]interface{}{"error": "至少需要一个奖项池"}
	}
	seen := map[string]string{}
	conflicts := []map[string]string{}
	for _, p := range pools {
		if strings.TrimSpace(p.Name) == "" {
			return http.StatusBadRequest, map[string]interface{}{"error": "奖项池名称不能为空"}
		}
		for _, a := range p.Adjustments {
			if strings.TrimSpace(a.Reason) == "" {
				return http.StatusBadRequest, map[string]interface{}{"error": "人工调整必须填写理由"}
			}
		}
		var ids []string
		if p.ScopeID == "" {
			rows, _ := s.Store.DB.Query(`SELECT id FROM teams WHERE contest_id = ?`, cid)
			for rows != nil && rows.Next() {
				var id string
				if rows.Scan(&id) == nil {
					ids = append(ids, id)
				}
			}
			if rows != nil {
				rows.Close()
			}
		} else {
			var exprRaw string
			if s.Store.DB.QueryRow(`SELECT expr_json FROM team_scopes WHERE id = ?`, p.ScopeID).Scan(&exprRaw) == nil {
				var expr scopeExpr
				_ = json.Unmarshal([]byte(exprRaw), &expr)
				for _, tm := range s.evaluateTeamScope(cid, expr) {
					ids = append(ids, fmt.Sprint(tm["id"]))
				}
			}
		}
		for _, id := range ids {
			if prev, ok := seen[id]; ok && len(conflicts) < 20 {
				conflicts = append(conflicts, map[string]string{"team_id": id, "pool_a": prev, "pool_b": p.Name})
			}
			seen[id] = p.Name
		}
	}
	if len(conflicts) > 0 {
		return http.StatusBadRequest, map[string]interface{}{"error": "奖项池的范围有重叠，同一队伍只能进入一个奖项池", "conflicts": conflicts}
	}
	keep := []string{}
	actor := s.actorName(r)
	now := s.NTP.Now().Format(time.RFC3339)
	for i, p := range pools {
		if p.ID == "" {
			p.ID = cds.UniqID("pool")
		}
		keep = append(keep, p.ID)
		rule := parseAwardRule(string(p.Rule))
		rj, _ := json.Marshal(rule)
		for j := range p.Adjustments {
			if p.Adjustments[j].Actor == "" {
				p.Adjustments[j].Actor = actor
			}
			if p.Adjustments[j].At == "" {
				p.Adjustments[j].At = now
			}
		}
		if p.Adjustments == nil {
			p.Adjustments = []awardAdjust{}
		}
		aj, _ := json.Marshal(p.Adjustments)
		_, _ = s.Store.DB.Exec(storage.TranslateQueryForDriver(s.Store.Driver, `
			INSERT INTO award_pools (id, contest_id, name, scope_id, rule_json, adjustments_json, status, published_at, sort_order)
			VALUES (?, ?, ?, ?, ?, ?, 'draft', '', ?)
			ON CONFLICT(id) DO UPDATE SET name=excluded.name, scope_id=excluded.scope_id, rule_json=excluded.rule_json,
				adjustments_json=excluded.adjustments_json, sort_order=excluded.sort_order`), p.ID, cid, strings.TrimSpace(p.Name), p.ScopeID, string(rj), string(aj), i)
	}
	// 删除不再存在的奖项池
	ph := strings.TrimRight(strings.Repeat("?,", len(keep)), ",")
	args := []interface{}{cid}
	for _, k := range keep {
		args = append(args, k)
	}
	_, _ = s.Store.DB.Exec(`DELETE FROM award_pools WHERE contest_id = ? AND id NOT IN (`+ph+`)`, args...)
	return http.StatusOK, map[string]interface{}{"saved": true, "ids": keep}
}

func (s *Server) recordAwardHistory(r *http.Request, cid, action, summary string, snapshot interface{}) {
	snap, _ := json.Marshal(snapshot)
	_, _ = s.Store.DB.Exec(`INSERT INTO award_history (id, contest_id, action, summary, snapshot_json, actor, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		cds.UniqID("ah"), cid, action, summary, string(snap), s.actorName(r), s.NTP.Now().Format(time.RFC3339))
}

// handleAwardDraft PUT /contests/{cid}/awards/draft {pools}
func (s *Server) handleAwardDraft(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	var req struct {
		Pools []awardPoolReq `json:"pools"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "请求格式不正确"})
		return
	}
	code, body := s.saveAwardDraft(r, cid, req.Pools)
	if code == http.StatusOK {
		s.recordAwardHistory(r, cid, "draft", fmt.Sprintf("保存草稿（%d 个奖项池）", len(req.Pools)), req.Pools)
	}
	respondJSON(w, code, body)
}

// handleAwardPublish POST /contests/{cid}/awards/publish {pools, confirm:"发布"}
func (s *Server) handleAwardPublish(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	var req struct {
		Pools   []awardPoolReq `json:"pools"`
		Confirm string         `json:"confirm"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "请求格式不正确"})
		return
	}
	if strings.TrimSpace(req.Confirm) != "发布" {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "请输入“发布”以确认"})
		return
	}
	if code, body := s.saveAwardDraft(r, cid, req.Pools); code != http.StatusOK {
		respondJSON(w, code, body)
		return
	}
	pools := s.loadAwardPools(cid)
	type outAward struct {
		ID, Citation, Tier, Mode string
		Order                    int
		TeamIDs                  []string
	}
	awards := []outAward{}
	summary := []string{}
	multi := len(pools) > 1
	for pi, p := range pools {
		res, err := s.computeAwardPool(cid, p.ID, p.Name, p.ScopeID, p.Rule, p.Adjs)
		if err != nil {
			respondJSON(w, http.StatusInternalServerError, map[string]string{"error": "计算失败：" + err.Error()})
			return
		}
		prefixID, prefixName := "", ""
		if multi {
			prefixID, prefixName = fmt.Sprintf("p%d-", pi+1), p.Name+" "
		}
		byTier := map[string][]string{}
		champion := ""
		for _, row := range res.Rows {
			if row.Tier != "none" && row.Tier != "" {
				byTier[row.Tier] = append(byTier[row.Tier], row.TeamID)
				if champion == "" && row.Tier == "t1" {
					champion = row.TeamID
				}
			}
		}
		hasExplicitChampion := p.Rule.Specials.Champion
		for _, ci := range p.Rule.CustomItems {
			if ci.Enabled && ci.Kind == "champion" {
				hasExplicitChampion = true
			}
		}
		if champion != "" && !hasExplicitChampion {
			awards = append(awards, outAward{prefixID + "winner", prefixName + "冠军", "CHAMPION", "DETAIL", pi*100 + 0, []string{champion}})
		}
		parts := []string{}
		for ti, t := range tierOrder {
			if len(byTier[t]) == 0 {
				continue
			}
			scheme := p.Rule.Scheme
			if scheme == "HYBRID" {
				scheme = "MEDAL"
			}
			id, code := tierCLICS(scheme, t)
			mode := "DETAIL"
			if t == "hm" {
				mode = "LIST"
			}
			awards = append(awards, outAward{prefixID + id, prefixName + tierName(scheme, t), code, mode, pi*100 + ti + 1, byTier[t]})
			parts = append(parts, fmt.Sprintf("%s %d", tierName(scheme, t), len(byTier[t])))
		}
		for si, sp := range res.Specials {
			tier := sp.Tier
			if tier == "" {
				tier = "GROUP_BEST"
				if strings.HasPrefix(sp.Key, "first_solve") {
					tier = "FIRST_BLOOD"
				} else if sp.Key == "tenacity" {
					tier = "TENACITY"
				}
			}
			mode := sp.Mode
			if mode != "LIST" {
				mode = "DETAIL"
			}
			awards = append(awards, outAward{prefixID + strings.ReplaceAll(sp.Key, "_", "-"), prefixName + sp.Citation, tier, mode, pi*100 + 20 + si, sp.TeamIDs})
		}
		if len(res.Specials) > 0 {
			parts = append(parts, fmt.Sprintf("特别奖 %d 项", len(res.Specials)))
		}
		if res.Adjusted > 0 {
			parts = append(parts, fmt.Sprintf("人工调整 %d 处", res.Adjusted))
		}
		summary = append(summary, p.Name+"："+strings.Join(parts, "、"))
	}

	// 替换 awards 表，并向事件流写入删除 / 新增
	old := map[string]bool{}
	if rows, err := s.Store.DB.Query(`SELECT id FROM awards WHERE contest_id = ?`, cid); err == nil {
		for rows.Next() {
			var id string
			if rows.Scan(&id) == nil {
				old[id] = true
			}
		}
		rows.Close()
	}
	_, _ = s.Store.DB.Exec(`DELETE FROM awards WHERE contest_id = ?`, cid)
	for _, a := range awards {
		delete(old, a.ID)
		tj, _ := json.Marshal(a.TeamIDs)
		_, _ = s.Store.DB.Exec(`INSERT INTO awards (id, contest_id, citation, award_tier, display_mode, sort_order, team_ids_json) VALUES (?, ?, ?, ?, ?, ?, ?)`,
			a.ID, cid, a.Citation, a.Tier, a.Mode, a.Order, string(tj))
		aid := a.ID
		_, _ = s.CDS.AppendEvent(cid, "awards", &aid, map[string]interface{}{"id": a.ID, "citation": a.Citation, "team_ids": a.TeamIDs, "award_tier": a.Tier, "display_mode": strings.ToLower(a.Mode)}, false)
	}
	for id := range old {
		aid := id
		_, _ = s.CDS.AppendEvent(cid, "awards", &aid, nil, false)
	}
	now := s.NTP.Now().Format(time.RFC3339)
	_, _ = s.Store.DB.Exec(`UPDATE award_pools SET status = 'published', published_at = ? WHERE contest_id = ?`, now, cid)
	text := strings.Join(summary, "；")
	s.recordAwardHistory(r, cid, "publish", text, req.Pools)
	s.auditFromReq(r, cid, "发布评奖结果", "award", cid, text, "high")
	respondJSON(w, http.StatusOK, map[string]interface{}{"published": true, "published_at": now, "awards": len(awards), "summary": text})
}

// handleAwardRevoke POST /contests/{cid}/awards/revoke —— 发布后 30 分钟内可撤回；之后须先作废已签发的证书。
func (s *Server) handleAwardRevoke(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	var pubAt string
	_ = s.Store.DB.QueryRow(`SELECT COALESCE(MAX(published_at),'') FROM award_pools WHERE contest_id = ? AND status = 'published'`, cid).Scan(&pubAt)
	if pubAt == "" {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "评奖结果尚未发布"})
		return
	}
	var certs int
	_ = s.Store.DB.QueryRow(`SELECT COUNT(*) FROM certificates WHERE contest_id = ? AND COALESCE(status,'valid') = 'valid'`, cid).Scan(&certs)
	t, _ := time.Parse(time.RFC3339, pubAt)
	if s.NTP.Now().Sub(t) > 30*time.Minute && certs > 0 {
		respondJSON(w, http.StatusConflict, map[string]interface{}{"error": fmt.Sprintf("已超过 30 分钟撤回期，且有 %d 张有效证书，请先在证书页作废后再撤回", certs), "valid_certificates": certs})
		return
	}
	if rows, err := s.Store.DB.Query(`SELECT id FROM awards WHERE contest_id = ?`, cid); err == nil {
		ids := []string{}
		for rows.Next() {
			var id string
			if rows.Scan(&id) == nil {
				ids = append(ids, id)
			}
		}
		rows.Close()
		for _, id := range ids {
			aid := id
			_, _ = s.CDS.AppendEvent(cid, "awards", &aid, nil, false)
		}
	}
	_, _ = s.Store.DB.Exec(`DELETE FROM awards WHERE contest_id = ?`, cid)
	_, _ = s.Store.DB.Exec(`UPDATE award_pools SET status = 'draft', published_at = '' WHERE contest_id = ?`, cid)
	s.recordAwardHistory(r, cid, "revoke", "撤回已发布的评奖结果", nil)
	s.auditFromReq(r, cid, "撤回评奖结果", "award", cid, "", "high")
	respondJSON(w, http.StatusOK, map[string]bool{"revoked": true})
}

// handleAwardHistory GET /contests/{cid}/awards/history；?id= 返回该版本的草稿内容
func (s *Server) handleAwardHistory(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	if id := r.URL.Query().Get("id"); id != "" {
		var snap string
		if s.Store.DB.QueryRow(`SELECT snapshot_json FROM award_history WHERE id = ? AND contest_id = ?`, id, cid).Scan(&snap) != nil {
			respondJSON(w, http.StatusNotFound, map[string]string{"error": "版本不存在"})
			return
		}
		respondJSON(w, http.StatusOK, map[string]json.RawMessage{"pools": json.RawMessage(snap)})
		return
	}
	rows, err := s.Store.DB.Query(`SELECT id, action, summary, actor, created_at, CASE WHEN snapshot_json IN ('', 'null') THEN 0 ELSE 1 END FROM award_history WHERE contest_id = ? ORDER BY created_at DESC, id DESC LIMIT 100`, cid)
	out := []map[string]interface{}{}
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var id, act, sum, actor, at string
			var has int
			if rows.Scan(&id, &act, &sum, &actor, &at, &has) == nil {
				out = append(out, map[string]interface{}{"id": id, "action": act, "summary": sum, "actor": actor, "created_at": at, "restorable": has == 1})
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i]["created_at"].(string) > out[j]["created_at"].(string) })
	respondJSON(w, http.StatusOK, out)
}
