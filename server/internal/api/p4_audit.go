package api

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
)

// 05 §22 操作日志：按人、对象类型、时间范围、风险和结果筛选，分页；format=csv 导出当前筛选结果。

func (s *Server) handleListAuditV2(w http.ResponseWriter, r *http.Request) {
	qv := r.URL.Query()
	cid := strings.TrimSpace(qv.Get("contest_id"))
	actor := strings.TrimSpace(qv.Get("actor"))
	targetType := strings.TrimSpace(qv.Get("target_type"))
	from := strings.TrimSpace(qv.Get("from"))
	to := strings.TrimSpace(qv.Get("to"))
	risk := strings.TrimSpace(qv.Get("risk"))
	result := strings.TrimSpace(qv.Get("result"))
	kw := strings.TrimSpace(qv.Get("q"))
	if len(to) == 10 { // 只给日期时包含当天全天
		to += "T23:59:59~"
	}
	where := `WHERE (? = '' OR contest_id = ? OR contest_id = '')
		AND (? = '' OR actor_username = ?)
		AND (? = '' OR target_type = ?)
		AND (? = '' OR created_at >= ?)
		AND (? = '' OR created_at <= ?)
		AND (? = '' OR risk_level = ?)
		AND (? = '' OR COALESCE(result,'ok') = ?)
		AND (? = '' OR action LIKE ? OR detail LIKE ? OR target_id LIKE ? OR actor_name LIKE ?)`
	like := "%" + kw + "%"
	args := []any{cid, cid, actor, actor, targetType, targetType, from, from, to, to, risk, risk, result, result, kw, like, like, like, like}

	limit, _ := strconv.Atoi(qv.Get("limit"))
	offset, _ := strconv.Atoi(qv.Get("offset"))
	csvMode := qv.Get("format") == "csv"
	if csvMode {
		limit, offset = 50000, 0
	} else if limit <= 0 || limit > 200 {
		limit = 50
	}
	if offset < 0 {
		offset = 0
	}
	var total int
	_ = s.Store.DB.QueryRow(`SELECT COUNT(*) FROM audit_logs `+where, args...).Scan(&total)

	items := []map[string]string{}
	rows, err := s.Store.DB.Query(`SELECT id, contest_id, actor_username, actor_name, actor_roles, action, target_type, target_id, detail, risk_level, COALESCE(result,'ok'), ip_addr, created_at
		FROM audit_logs `+where+fmt.Sprintf(` ORDER BY created_at DESC LIMIT %d OFFSET %d`, limit, offset), args...)
	if err == nil {
		for rows.Next() {
			var id, rcid, au, an, ar, act, tt, tid, det, rk, res, ip, cat string
			if rows.Scan(&id, &rcid, &au, &an, &ar, &act, &tt, &tid, &det, &rk, &res, &ip, &cat) == nil {
				items = append(items, map[string]string{"id": id, "contest_id": rcid, "actor_username": au, "actor_name": an, "actor_roles": ar,
					"action": act, "target_type": tt, "target_id": tid, "detail": det, "risk_level": rk, "result": res, "ip_addr": ip, "created_at": cat})
			}
		}
		rows.Close()
	}
	if csvMode {
		out := [][]string{}
		for _, it := range items {
			res := "成功"
			if it["result"] == "denied" {
				res = "被拒绝"
			}
			out = append(out, []string{it["created_at"], it["actor_name"], it["actor_username"], it["actor_roles"], it["action"], it["target_type"], it["target_id"], it["detail"], lbl(lblRisk, it["risk_level"]), res, it["ip_addr"]})
		}
		s.auditFromReq(r, cid, "导出操作日志", "export", "audit", fmt.Sprintf("%d 条", len(out)), "medium")
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		w.Header().Set("Content-Disposition", attachName("操作日志.csv"))
		_, _ = w.Write(csvBytes([]string{"时间", "操作人", "账号", "角色", "操作", "对象类型", "对象", "详情", "风险", "结果", "来源 IP"}, out))
		return
	}
	// 筛选项：出现过的对象类型与操作人
	distinct := func(sql string) [][2]string {
		out := [][2]string{}
		rs, err := s.Store.DB.Query(sql, cid, cid)
		if err != nil {
			return out
		}
		defer rs.Close()
		for rs.Next() {
			var a, b string
			if rs.Scan(&a, &b) == nil && a != "" {
				out = append(out, [2]string{a, b})
			}
		}
		return out
	}
	types := []string{}
	for _, x := range distinct(`SELECT DISTINCT target_type, '' FROM audit_logs WHERE (? = '' OR contest_id = ? OR contest_id = '') ORDER BY target_type`) {
		types = append(types, x[0])
	}
	actors := []map[string]string{}
	for _, x := range distinct(`SELECT actor_username, MAX(actor_name) FROM audit_logs WHERE (? = '' OR contest_id = ? OR contest_id = '') GROUP BY actor_username ORDER BY actor_username`) {
		actors = append(actors, map[string]string{"username": x[0], "name": x[1]})
	}
	respondJSON(w, http.StatusOK, map[string]any{"items": items, "total": total, "target_types": types, "actors": actors})
}
