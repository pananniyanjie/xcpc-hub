package api

import (
	"encoding/json"
	"net/http"
	"strings"
)

// 大屏数据来源筛选：按“分组与标签”页的分组值（线下 / 线上 / 正式 / 打星 / 女队 …）或范围（线下正式队 …）
// 只显示其中的队伍。事件计算方式：
//   separate 单独计算 —— 排名、一血、自动事件只在筛选出的队伍之间计算（如“线下赛区第 1 名”“线下一血”）；
//   merged   合并计算 —— 按全部队伍计算，大屏只显示筛选出的队伍（排名为全场名次，一血只在全场一血属于这些队伍时出现）。
// 数据来源写法：空 = 全部；group:<分组值 id>；scope:<范围 id>。

// groupValueExpr 内置分组值对应队伍字段，自定义分组值按 team_groups 判断
func groupValueExpr(gid string) scopeExpr {
	c := scopeCondition{Field: "group_id", Op: "eq", Value: gid}
	switch gid {
	case "grp_offline":
		c = scopeCondition{Field: "way", Op: "eq", Value: "offline"}
	case "grp_online":
		c = scopeCondition{Field: "way", Op: "eq", Value: "online"}
	case "grp_star":
		c = scopeCondition{Field: "star", Op: "eq", Value: "true"}
	case "grp_official":
		c = scopeCondition{Field: "star", Op: "eq", Value: "false"}
	case "grp_girl":
		c = scopeCondition{Field: "girl", Op: "eq", Value: "true"}
	case "grp_freshman":
		c = scopeCondition{Field: "freshman", Op: "eq", Value: "true"}
	}
	return scopeExpr{Logic: "AND", Conditions: []scopeCondition{c}}
}

func splitVenueSource(src string) (kind, id string) {
	src = strings.TrimSpace(src)
	if i := strings.IndexByte(src, ':'); i > 0 {
		return src[:i], src[i+1:]
	}
	return "", ""
}

// venueSourceExpr 解析数据来源；ok=false 表示来源不存在
func (s *Server) venueSourceExpr(cid, src string) (expr scopeExpr, name string, ok bool) {
	kind, id := splitVenueSource(src)
	switch kind {
	case "group":
		if s.Store.DB.QueryRow(`SELECT name FROM groups WHERE contest_id = ? AND id = ?`, cid, id).Scan(&name) != nil {
			return expr, "", false
		}
		return groupValueExpr(id), name, true
	case "scope":
		var raw string
		if s.Store.DB.QueryRow(`SELECT name, expr_json FROM team_scopes WHERE contest_id = ? AND id = ?`, cid, id).Scan(&name, &raw) != nil {
			return expr, "", false
		}
		_ = json.Unmarshal([]byte(raw), &expr)
		return expr, name, true
	}
	return expr, "", false
}

func (s *Server) validVenueSource(cid, src string) bool {
	if strings.TrimSpace(src) == "" {
		return true
	}
	_, _, ok := s.venueSourceExpr(cid, src)
	return ok
}

func (s *Server) venueSourceName(cid, src string) string {
	if strings.TrimSpace(src) == "" {
		return "全部"
	}
	if _, name, ok := s.venueSourceExpr(cid, src); ok {
		return name
	}
	return "全部"
}

// venueTeamFilter 返回筛选出的队伍集合；nil 表示不过滤（全部，或来源已被删除）
func (s *Server) venueTeamFilter(cid, src string) (map[string]bool, string) {
	if strings.TrimSpace(src) == "" {
		return nil, "全部"
	}
	expr, name, ok := s.venueSourceExpr(cid, src)
	if !ok {
		return nil, "全部"
	}
	set := map[string]bool{}
	for _, t := range s.evaluateTeamScope(cid, expr) {
		if id, _ := t["id"].(string); id != "" {
			set[id] = true
		}
	}
	return set, name
}

// handleVenueSources GET /api/v1/contests/{cid}/screen/sources —— 播控页的数据来源选项（来自“分组与标签”）
func (s *Server) handleVenueSources(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	s.ensureBuiltinDimensionsAndScopes(cid)
	type opt struct {
		Value string `json:"value"`
		Label string `json:"label"`
		Group string `json:"group"`
		Count int    `json:"count"`
	}
	out := []opt{{Value: "", Label: "全部", Group: ""}}
	count := func(e scopeExpr) int { return len(s.evaluateTeamScope(cid, e)) }
	if rows, err := s.Store.DB.Query(`
		SELECT g.id, g.name, COALESCE(d.name,'')
		FROM groups g JOIN group_dimensions d ON d.contest_id = g.contest_id AND d.id = g.dimension_id
		WHERE g.contest_id = ? ORDER BY d.sort_order, g.sort_order, g.id`, cid); err == nil {
		type gv struct{ id, name, dim string }
		list := []gv{}
		for rows.Next() {
			var x gv
			if rows.Scan(&x.id, &x.name, &x.dim) == nil {
				list = append(list, x)
			}
		}
		rows.Close()
		for _, x := range list {
			out = append(out, opt{Value: "group:" + x.id, Label: x.name, Group: x.dim, Count: count(groupValueExpr(x.id))})
		}
	}
	if rows, err := s.Store.DB.Query(`SELECT id, name, expr_json FROM team_scopes WHERE contest_id = ? ORDER BY created_at, id`, cid); err == nil {
		type sc struct{ id, name, raw string }
		list := []sc{}
		for rows.Next() {
			var x sc
			if rows.Scan(&x.id, &x.name, &x.raw) == nil {
				list = append(list, x)
			}
		}
		rows.Close()
		for _, x := range list {
			var e scopeExpr
			_ = json.Unmarshal([]byte(x.raw), &e)
			if len(e.Conditions) == 0 {
				continue // “全部队伍”与“全部”重复
			}
			out = append(out, opt{Value: "scope:" + x.id, Label: x.name, Group: "范围", Count: count(e)})
		}
	}
	respondJSON(w, http.StatusOK, out)
}

// rerankSubset 在筛选出的行内重新排名：原名次相同的仍并列，其余按原顺序依次递增
func rerankSubset(origRanks []int) []int {
	out := make([]int, len(origRanks))
	for i := range origRanks {
		if i > 0 && origRanks[i] == origRanks[i-1] {
			out[i] = out[i-1]
		} else {
			out[i] = i + 1
		}
	}
	return out
}
