package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
)

// 原型 console-groups.html：维度/取值 → 队伍范围 → 被各模块规则引用；被引用的取值与范围不能删除。

type scopeRef struct {
	Module string `json:"module"` // 模块名，如“评奖”
	Name   string `json:"name"`   // 引用处名称，如奖项池名
	Path   string `json:"path"`   // 前端跳转路径
}

// teamScopeRefs 汇总各模块对队伍范围的真实引用：奖项池、气球派送范围。
func (s *Server) teamScopeRefs(cid string) map[string][]scopeRef {
	out := map[string][]scopeRef{}
	if rows, err := s.Store.DB.Query(`SELECT name, COALESCE(scope_id,'') FROM award_pools WHERE contest_id = ? ORDER BY sort_order`, cid); err == nil {
		for rows.Next() {
			var name, sid string
			if rows.Scan(&name, &sid) == nil && sid != "" {
				out[sid] = append(out[sid], scopeRef{Module: "评奖", Name: name, Path: "/console/awards"})
			}
		}
		rows.Close()
	}
	var raw string
	_ = s.Store.DB.QueryRow(`SELECT COALESCE(balloon_config,'{}') FROM contests WHERE id = ?`, cid).Scan(&raw)
	var bc map[string]interface{}
	if json.Unmarshal([]byte(raw), &bc) == nil {
		if sid, _ := bc["scope_id"].(string); sid != "" {
			out[sid] = append(out[sid], scopeRef{Module: "气球派送", Name: "派送范围", Path: "/console/balloons"})
		}
	}
	return out
}

// builtinGroupCond 预置取值对应的队伍字段条件。
var builtinGroupCond = map[string]scopeCondition{
	"grp_offline":  {Field: "way", Op: "eq", Value: "offline"},
	"grp_online":   {Field: "way", Op: "eq", Value: "online"},
	"grp_official": {Field: "star", Op: "eq", Value: "false"},
	"grp_star":     {Field: "star", Op: "eq", Value: "true"},
	"grp_girl":     {Field: "girl", Op: "eq", Value: "true"},
	"grp_freshman": {Field: "freshman", Op: "eq", Value: "true"},
}

func scopeUsesGroup(expr scopeExpr, gid string) bool {
	bc, builtin := builtinGroupCond[gid]
	for _, c := range expr.Conditions {
		if c.Field == "group_id" && c.Value == gid {
			return true
		}
		if builtin && c.Field == bc.Field && c.Value == bc.Value {
			return true
		}
	}
	return false
}

type blockingScope struct {
	Scope string     `json:"scope"`
	Refs  []scopeRef `json:"refs"`
}

// scopesUsingGroup 返回引用了某取值的范围（含其被引用情况）。
func (s *Server) scopesUsingGroup(cid, gid string) []blockingScope {
	refs := s.teamScopeRefs(cid)
	out := []blockingScope{}
	rows, err := s.Store.DB.Query(`SELECT id, name, expr_json FROM team_scopes WHERE contest_id = ?`, cid)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var id, name, raw string
		if rows.Scan(&id, &name, &raw) != nil {
			continue
		}
		var expr scopeExpr
		_ = json.Unmarshal([]byte(raw), &expr)
		if scopeUsesGroup(expr, gid) {
			out = append(out, blockingScope{Scope: name, Refs: append([]scopeRef{}, refs[id]...)})
		}
	}
	return out
}

func isBuiltinGroup(gid string) bool {
	switch gid {
	case "grp_offline", "grp_online", "grp_official", "grp_star", "grp_girl", "grp_freshman", "grp_guest":
		return true
	}
	return false
}

// deleteGroupValue DELETE /group-dimensions?group_id= 的实现：预置取值不可删；被范围引用时返回 409 与引用明细。
func (s *Server) deleteGroupValue(w http.ResponseWriter, r *http.Request, cid, gid string) {
	if isBuiltinGroup(gid) {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "预置取值不能删除"})
		return
	}
	if blk := s.scopesUsingGroup(cid, gid); len(blk) > 0 {
		respondJSON(w, http.StatusConflict, map[string]interface{}{"error": fmt.Sprintf("该取值已被队伍范围“%s”引用，请先修改对应范围", blk[0].Scope), "blocking": blk})
		return
	}
	var name string
	_ = s.Store.DB.QueryRow(`SELECT name FROM groups WHERE contest_id = ? AND id = ?`, cid, gid).Scan(&name)
	_, _ = s.Store.DB.Exec(`DELETE FROM team_groups WHERE contest_id = ? AND group_id = ?`, cid, gid)
	_, _ = s.Store.DB.Exec(`DELETE FROM groups WHERE contest_id = ? AND id = ?`, cid, gid)
	s.auditFromReq(r, cid, "删除分组取值", "group", gid, name, "low")
	respondJSON(w, http.StatusOK, map[string]bool{"deleted": true})
}

// deleteDimension DELETE /group-dimensions?dimension_id= ：删除自定义维度及其全部取值。
func (s *Server) deleteDimension(w http.ResponseWriter, r *http.Request, cid, did string) {
	var builtin int
	var name string
	if s.Store.DB.QueryRow(`SELECT is_builtin, name FROM group_dimensions WHERE contest_id = ? AND id = ?`, cid, did).Scan(&builtin, &name) != nil {
		respondJSON(w, http.StatusNotFound, map[string]string{"error": "维度不存在"})
		return
	}
	if builtin == 1 {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "预置维度不能删除"})
		return
	}
	var gids []string
	if rows, err := s.Store.DB.Query(`SELECT id FROM groups WHERE contest_id = ? AND dimension_id = ?`, cid, did); err == nil {
		for rows.Next() {
			var g string
			if rows.Scan(&g) == nil {
				gids = append(gids, g)
			}
		}
		rows.Close()
	}
	all := []blockingScope{}
	for _, g := range gids {
		all = append(all, s.scopesUsingGroup(cid, g)...)
	}
	if len(all) > 0 {
		respondJSON(w, http.StatusConflict, map[string]interface{}{"error": fmt.Sprintf("维度中的取值已被队伍范围“%s”引用", all[0].Scope), "blocking": all})
		return
	}
	for _, g := range gids {
		_, _ = s.Store.DB.Exec(`DELETE FROM team_groups WHERE contest_id = ? AND group_id = ?`, cid, g)
	}
	_, _ = s.Store.DB.Exec(`DELETE FROM groups WHERE contest_id = ? AND dimension_id = ?`, cid, did)
	_, _ = s.Store.DB.Exec(`DELETE FROM group_dimensions WHERE contest_id = ? AND id = ?`, cid, did)
	s.auditFromReq(r, cid, "删除分组维度", "group", did, name, "low")
	respondJSON(w, http.StatusOK, map[string]bool{"deleted": true})
}

// handleDeleteTeamScope DELETE /api/v1/contests/{cid}/team-scopes/{sid} —— 被引用的范围不能删除。
func (s *Server) handleDeleteTeamScope(w http.ResponseWriter, r *http.Request) {
	cid, sid := r.PathValue("cid"), r.PathValue("sid")
	if strings.HasPrefix(sid, "scp_all_") {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "“全部队伍”范围不能删除"})
		return
	}
	if refs := s.teamScopeRefs(cid)[sid]; len(refs) > 0 {
		respondJSON(w, http.StatusConflict, map[string]interface{}{"error": fmt.Sprintf("该范围正被“%s · %s”使用", refs[0].Module, refs[0].Name), "refs": refs})
		return
	}
	var name string
	_ = s.Store.DB.QueryRow(`SELECT name FROM team_scopes WHERE contest_id = ? AND id = ?`, cid, sid).Scan(&name)
	_, _ = s.Store.DB.Exec(`DELETE FROM team_scopes WHERE contest_id = ? AND id = ?`, cid, sid)
	s.auditFromReq(r, cid, "删除队伍范围", "scope", sid, name, "low")
	respondJSON(w, http.StatusOK, map[string]bool{"deleted": true})
}

// singleDimensionSiblings 若取值属于单选维度，返回同维度的其他取值（批量设置时需先移除）。
func (s *Server) singleDimensionSiblings(cid, gid string) []string {
	var kind, did string
	if s.Store.DB.QueryRow(`SELECT d.kind, d.id FROM groups g JOIN group_dimensions d ON d.id = g.dimension_id AND d.contest_id = g.contest_id WHERE g.contest_id = ? AND g.id = ?`, cid, gid).Scan(&kind, &did) != nil || kind != "single" {
		return nil
	}
	var out []string
	if rows, err := s.Store.DB.Query(`SELECT id FROM groups WHERE contest_id = ? AND dimension_id = ? AND id != ?`, cid, did, gid); err == nil {
		for rows.Next() {
			var g string
			if rows.Scan(&g) == nil {
				out = append(out, g)
			}
		}
		rows.Close()
	}
	return out
}
