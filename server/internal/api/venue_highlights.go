package api

import (
	"fmt"
	"sort"
)

// 赛场大屏自动事件（验收问题 #6）
//
//	first_blood  某题全场第一个通过（一血）
//	first_solve  队伍的第一道通过（首杀 / 破零）
//	multi_kill   连续通过 3/4/5 道新题且中间没有错误提交（三杀 / 四杀 / 五杀）
//	ak           通过全部题目
//	persist      同一题提交到第 10/20/30/40/50 次及以上才首次通过（坚持不懈）
//	take_lead    超过原第一名登顶（遥遥领先）
//
// 只基于公开数据计算：调用方需事先剔除隐藏队伍和公众不可见（封榜后）的评测。

type hlSub struct {
	ID, Team, Prob string
	Sec            float64
	Verdict        string // 空表示未评测
}

type highlight struct {
	ID         string  `json:"id"`
	Kind       string  `json:"kind"`
	TeamID     string  `json:"team_id"`
	ProblemID  string  `json:"problem_id,omitempty"`
	Count      int     `json:"count,omitempty"` // 连杀数 / 提交次数 / 通过题数
	PrevTeamID string  `json:"prev_team_id,omitempty"`
	Sec        float64 `json:"sec"`
	Minute     int     `json:"minute"`
}

type hlTeam struct {
	solved  map[string]bool
	tries   map[string]int // 每题提交次数（含编译错误）
	pen     map[string]int // 每题计罚时的错误次数
	nSolved int
	penalty int
	lastAC  float64
	streak  int
}

func betterTeam(a, b *hlTeam) bool {
	if a.nSolved != b.nSolved {
		return a.nSolved > b.nSolved
	}
	if a.penalty != b.penalty {
		return a.penalty < b.penalty
	}
	return a.lastAC < b.lastAC
}

// computeHighlights 按时间顺序回放提交，生成自动事件（按发生时间升序）
func computeHighlights(subs []hlSub, nProblems, penaltyMin int) []highlight {
	sorted := append([]hlSub(nil), subs...)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].Sec < sorted[j].Sec })

	teams := map[string]*hlTeam{}
	fbDone := map[string]bool{}
	leader := ""
	out := []highlight{}
	add := func(h highlight) {
		h.Minute = int(h.Sec) / 60
		h.ID = fmt.Sprintf("%s:%s:%s:%d", h.Kind, h.TeamID, h.ProblemID, h.Count)
		out = append(out, h)
	}
	for _, s := range sorted {
		if s.Verdict == "" {
			continue
		}
		t := teams[s.Team]
		if t == nil {
			t = &hlTeam{solved: map[string]bool{}, tries: map[string]int{}, pen: map[string]int{}}
			teams[s.Team] = t
		}
		if t.solved[s.Prob] {
			continue // 已通过题目的后续提交不影响
		}
		t.tries[s.Prob]++
		if s.Verdict != "AC" {
			if s.Verdict != "CE" {
				t.pen[s.Prob]++
				t.streak = 0
			}
			continue
		}
		t.solved[s.Prob] = true
		t.nSolved++
		t.penalty += int(s.Sec)/60 + t.pen[s.Prob]*penaltyMin
		t.lastAC = s.Sec
		t.streak++

		if !fbDone[s.Prob] {
			fbDone[s.Prob] = true
			add(highlight{Kind: "first_blood", TeamID: s.Team, ProblemID: s.Prob, Sec: s.Sec})
		}
		if t.nSolved == 1 {
			add(highlight{Kind: "first_solve", TeamID: s.Team, ProblemID: s.Prob, Sec: s.Sec})
		}
		if t.streak >= 3 && t.streak <= 5 {
			add(highlight{Kind: "multi_kill", TeamID: s.Team, ProblemID: s.Prob, Count: t.streak, Sec: s.Sec})
		}
		if n := t.tries[s.Prob]; n >= 10 {
			b := n / 10 * 10
			if b > 50 {
				b = 50
			}
			add(highlight{Kind: "persist", TeamID: s.Team, ProblemID: s.Prob, Count: b, Sec: s.Sec})
		}
		if nProblems > 0 && t.nSolved == nProblems {
			add(highlight{Kind: "ak", TeamID: s.Team, Count: nProblems, Sec: s.Sec})
		}
		// 只有本队成绩变好，所以只需与当前第一名比较
		if leader != s.Team {
			if leader == "" {
				leader = s.Team
			} else if betterTeam(t, teams[leader]) {
				add(highlight{Kind: "take_lead", TeamID: s.Team, PrevTeamID: leader, Count: t.nSolved, Sec: s.Sec})
				leader = s.Team
			}
		}
	}
	return out
}
