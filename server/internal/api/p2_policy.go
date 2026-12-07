package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"xcpc-hub/server/internal/cds"
	"xcpc-hub/server/internal/control"
	"xcpc-hub/server/internal/domain/proctor"
)

// 原型 console-policy.html：网络访问 / 行为监控 / 考试端界面 / 环境学习 + 版本记录。

func policyProfileID(cid, rid string) string { return "prof_" + cid + "_" + rid }

// recordPolicyHistory 写入一条策略变更记录（kind: network | rules | ui | learning）。
func (s *Server) recordPolicyHistory(r *http.Request, cid, rid, kind string, version int, summary string, snapshot interface{}) {
	snap, _ := json.Marshal(snapshot)
	id := cds.UniqID("ph")
	_, _ = s.Store.DB.Exec(`INSERT INTO policy_history (id, contest_id, room_id, kind, version, summary, snapshot_json, actor, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`, id, cid, rid, kind, version, summary, string(snap), s.actorName(r), time.Now().Format(time.RFC3339))
}

func (s *Server) networkSaved(cid, rid string) bool {
	var v int
	_ = s.Store.DB.QueryRow(`SELECT COALESCE(network_saved,0) FROM policy_profiles WHERE id = ?`, policyProfileID(cid, rid)).Scan(&v)
	return v == 1
}

func diffCount(prev, next []string) (added, removed int) {
	ps, ns := map[string]bool{}, map[string]bool{}
	for _, v := range prev {
		ps[v] = true
	}
	for _, v := range next {
		ns[v] = true
		if !ps[v] {
			added++
		}
	}
	for _, v := range prev {
		if !ns[v] {
			removed++
		}
	}
	return
}

var enforceModeCN = map[string]string{"MANDATORY": "严格白名单", "AUDIT_ONLY": "仅记录", "DISABLED": "不限制"}

// handleSaveNetworkPolicyP2 PUT /contests/{cid}/network-policy —— 保存、推送并记录版本。
func (s *Server) handleSaveNetworkPolicyP2(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	var req proctor.NetworkPolicy
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "请求格式不正确"})
		return
	}
	rid := strings.TrimSpace(req.RoomID)
	prev := s.Proctor.GetNetworkPolicy(cid, rid)
	saved, delivered, err := s.Proctor.SaveAndBroadcastNetworkPolicy(cid, rid, req, s.actorName(r))
	if err != nil {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	_, _ = s.Store.DB.Exec(`UPDATE policy_profiles SET network_saved = 1 WHERE id = ?`, policyProfileID(cid, rid))
	parts := []string{}
	if prev.EnforceMode != saved.EnforceMode {
		parts = append(parts, fmt.Sprintf("执行方式改为%s", enforceModeCN[saved.EnforceMode]))
	}
	for _, it := range []struct {
		label      string
		prev, next []string
	}{{"网站", prev.AllowedDomains, saved.AllowedDomains}, {"路径", prev.AllowedURLs, saved.AllowedURLs}, {"内网地址", prev.AllowedCIDRs, saved.AllowedCIDRs}} {
		a, d := diffCount(it.prev, it.next)
		if a > 0 {
			parts = append(parts, fmt.Sprintf("新增%s %d 项", it.label, a))
		}
		if d > 0 {
			parts = append(parts, fmt.Sprintf("移除%s %d 项", it.label, d))
		}
	}
	if len(parts) == 0 {
		parts = append(parts, "重新推送（内容未变）")
	}
	summary := strings.Join(parts, "，")
	s.recordPolicyHistory(r, cid, rid, "network", saved.PolicyVersion, summary, saved)
	s.auditFromReq(r, cid, "推送网络访问策略", "policy", policyProfileID(cid, rid), fmt.Sprintf("v%d：%s", saved.PolicyVersion, summary), "medium")
	respondJSON(w, http.StatusOK, map[string]interface{}{"policy": saved, "delivered_devices": delivered})
}

// handleDeleteRoomNetworkPolicy DELETE /contests/{cid}/network-policy?room_id= —— 指定机房恢复使用全部机房策略。
func (s *Server) handleDeleteRoomNetworkPolicy(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	rid := strings.TrimSpace(r.URL.Query().Get("room_id"))
	if rid == "" {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "请指定机房"})
		return
	}
	_, _ = s.Store.DB.Exec(`UPDATE policy_profiles SET network_saved = 0 WHERE id = ?`, policyProfileID(cid, rid))
	pol := s.Proctor.GetNetworkPolicy(cid, rid)
	pol.RoomID = rid
	_, delivered := s.CtrlHub.DispatchCommand(cid, control.Scope{Type: "ROOM", Target: rid}, "UPDATE_NETWORK_POLICY", pol, s.actorName(r))
	s.recordPolicyHistory(r, cid, rid, "network", pol.PolicyVersion, "取消机房单独设置，恢复使用全部机房策略", pol)
	s.auditFromReq(r, cid, "取消机房网络策略", "policy", policyProfileID(cid, rid), rid, "medium")
	respondJSON(w, http.StatusOK, map[string]interface{}{"policy": pol, "delivered_devices": delivered})
}

// handlePolicyOverview GET /contests/{cid}/policy/overview?room_id=
func (s *Server) handlePolicyOverview(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	rid := strings.TrimSpace(r.URL.Query().Get("room_id"))
	pol := s.Proctor.GetNetworkPolicy(cid, rid)
	out := map[string]interface{}{
		"network":       pol,
		"network_saved": s.networkSaved(cid, ""),
		"room_override": rid != "" && s.networkSaved(cid, rid),
	}
	overrides := []string{}
	if rows, err := s.Store.DB.Query(`SELECT room_id FROM policy_profiles WHERE contest_id = ? AND room_id != '' AND COALESCE(network_saved,0) = 1`, cid); err == nil {
		for rows.Next() {
			var x string
			if rows.Scan(&x) == nil {
				overrides = append(overrides, x)
			}
		}
		rows.Close()
	}
	out["override_rooms"] = overrides

	// 最近一次推送
	var hv int
	var hs, ha, hat string
	if s.Store.DB.QueryRow(`SELECT version, summary, actor, created_at FROM policy_history WHERE contest_id = ? AND kind = 'network' AND room_id = ? ORDER BY created_at DESC, id DESC LIMIT 1`, cid, rid).Scan(&hv, &hs, &ha, &hat) == nil {
		out["last_push"] = map[string]interface{}{"version": hv, "summary": hs, "actor": ha, "at": hat}
	}

	// 逐台生效情况（与设备管理页同一口径）
	devs, _ := s.queryDevices(r, cid)
	push := map[string]int{"total": 0, "applied": 0, "stale": 0, "off": 0, "unknown": 0}
	failing := []map[string]interface{}{}
	learningDevices := 0
	for _, d := range devs {
		if d.ClientType != "exam" || (rid != "" && d.RoomID != rid) {
			continue
		}
		push["total"]++
		push[d.PolicyState]++
		if d.Online {
			var lt struct {
				Learning bool `json:"self_learning_active"`
			}
			if json.Unmarshal(d.Telemetry, &lt) == nil && lt.Learning {
				learningDevices++
			}
		}
		if d.PolicyState != "applied" && len(failing) < 50 {
			failing = append(failing, map[string]interface{}{
				"client_id": d.ClientID, "seat_code": d.SeatCode, "room_name": d.RoomName,
				"state": d.PolicyState, "online": d.Online, "policy_version": d.PolicyVersion,
				"guard_backend": d.GuardBackend,
			})
		}
	}
	out["push"] = push
	out["failing"] = failing
	out["learning_active_devices"] = learningDevices

	var rules, pending, processed int
	_ = s.Store.DB.QueryRow(`SELECT COUNT(*) FROM policy_rules r JOIN policy_profiles p ON p.id = r.profile_id WHERE p.contest_id = ?`, cid).Scan(&rules)
	_ = s.Store.DB.QueryRow(`SELECT COALESCE(SUM(CASE WHEN tag_status='UNTAGGED' THEN 1 ELSE 0 END),0), COALESCE(SUM(CASE WHEN tag_status!='UNTAGGED' THEN 1 ELSE 0 END),0) FROM learning_samples WHERE contest_id = ?`, cid).Scan(&pending, &processed)
	out["rule_count"], out["pending_samples"], out["processed_samples"] = rules, pending, processed
	respondJSON(w, http.StatusOK, out)
}

type policyRuleReq struct {
	RoomID    string `json:"room_id"`
	Category  string `json:"category"`
	Pattern   string `json:"pattern"`
	MatchType string `json:"match_type"`
	Action    string `json:"action"`
	Severity  string `json:"severity"`
	Note      string `json:"note"`
}

func (q *policyRuleReq) normalize() string {
	q.Category = strings.ToUpper(strings.TrimSpace(q.Category))
	q.Pattern = strings.TrimSpace(q.Pattern)
	q.MatchType = strings.ToLower(strings.TrimSpace(q.MatchType))
	q.Action = strings.ToUpper(strings.TrimSpace(q.Action))
	q.Severity = strings.ToLower(strings.TrimSpace(q.Severity))
	q.Note = strings.TrimSpace(q.Note)
	q.RoomID = strings.TrimSpace(q.RoomID)
	if q.Category != "PROCESS" && q.Category != "WEB" && q.Category != "FILE" {
		return "类型必须是程序、网站或文件"
	}
	if q.Pattern == "" {
		return "请填写匹配内容"
	}
	if q.MatchType == "" {
		q.MatchType = "exact"
	}
	if q.MatchType != "exact" && q.MatchType != "prefix" && q.MatchType != "contains" {
		return "匹配方式必须是完全相同、开头相同或包含"
	}
	if q.Action != "IGNORE" && q.Action != "WATCH" && q.Action != "BLOCK" {
		return "处理方式必须是忽略、关注或阻止"
	}
	if q.Severity != "" && q.Severity != "high" && q.Severity != "medium" && q.Severity != "low" {
		return "告警级别不正确"
	}
	if q.Action == "IGNORE" {
		q.Severity = ""
	}
	return ""
}

func (s *Server) pushSecurityRules(cid, rid, actor string) int {
	scope := control.Scope{Type: "CONTEST", Target: cid}
	if rid != "" {
		scope = control.Scope{Type: "ROOM", Target: rid}
	}
	_, n := s.CtrlHub.DispatchCommand(cid, scope, "UPDATE_SECURITY_POLICY", s.Proctor.GetRoomPolicyBundle(cid, rid), actor)
	return n
}

// handleListPolicyRules GET /contests/{cid}/policy/rules
func (s *Server) handleListPolicyRules(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	rows, err := s.Store.DB.Query(`SELECT r.id, p.room_id, r.category, r.pattern, r.match_type, r.action, r.note, COALESCE(r.severity,''), r.updated_at,
			COALESCE((SELECT MAX(ls.device_count) FROM learning_samples ls WHERE ls.contest_id = p.contest_id AND ls.category = r.category AND ls.fingerprint = r.pattern), 0)
		FROM policy_rules r JOIN policy_profiles p ON p.id = r.profile_id
		WHERE p.contest_id = ? ORDER BY CASE r.action WHEN 'BLOCK' THEN 0 WHEN 'WATCH' THEN 1 ELSE 2 END, r.updated_at DESC`, cid)
	out := []map[string]interface{}{}
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var id, rid, cat, pat, mt, act, note, sev, at string
			var seen int
			if rows.Scan(&id, &rid, &cat, &pat, &mt, &act, &note, &sev, &at, &seen) == nil {
				out = append(out, map[string]interface{}{
					"id": id, "room_id": rid, "category": cat, "pattern": pat, "match_type": mt, "action": act,
					"note": note, "severity": sev, "updated_at": at, "seen_devices": seen,
				})
			}
		}
	}
	respondJSON(w, http.StatusOK, out)
}

// handleControlSelfLearning POST /contests/{cid}/learning/control —— 控制中心统一开启/结束环境学习（客户端不再预留自启入口）。
func (s *Server) handleControlSelfLearning(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	var req struct {
		Action string `json:"action"` // start | stop
		RoomID string `json:"room_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "请求格式不正确"})
		return
	}
	act := strings.ToLower(strings.TrimSpace(req.Action))
	if act != "start" && act != "stop" {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "action 必须是 start 或 stop"})
		return
	}
	rid := strings.TrimSpace(req.RoomID)
	scope := control.Scope{Type: "CONTEST", Target: cid}
	if rid != "" {
		scope = control.Scope{Type: "ROOM", Target: rid}
	}
	cmdAction := "START_SELF_LEARNING"
	summary := "控制中心统一开启考试端环境学习"
	if act == "stop" {
		cmdAction = "STOP_SELF_LEARNING"
		summary = "控制中心统一结束考试端环境学习并回收样本"
	}
	actor := s.actorName(r)
	cmdID, delivered := s.CtrlHub.DispatchCommand(cid, scope, cmdAction, map[string]interface{}{
		"contest_id": cid,
		"room_id":    rid,
		"issued_by":  actor,
	}, actor)
	s.recordPolicyHistory(r, cid, rid, "learning", 0, summary, map[string]interface{}{"action": act, "room_id": rid, "delivered": delivered})
	s.auditFromReq(r, cid, summary, "learning", cid, fmt.Sprintf("范围=%s 触达=%d", rid, delivered), "medium")
	respondJSON(w, http.StatusOK, map[string]interface{}{
		"ok":                true,
		"action":            act,
		"command_id":        cmdID,
		"delivered_devices": delivered,
	})
}

type exportedPolicyBundle struct {
	Schema         string                 `json:"schema"`
	ExportedAt     string                 `json:"exported_at"`
	ContestID      string                 `json:"contest_id"`
	RoomID         string                 `json:"room_id"`
	NetworkPolicy  proctor.NetworkPolicy  `json:"network_policy"`
	Rules          []policyRuleReq        `json:"rules"`
	ClientUIConfig map[string]interface{} `json:"client_ui_config"`
}

// handleExportExamPolicy GET /contests/{cid}/policy/export?room_id=
func (s *Server) handleExportExamPolicy(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	rid := strings.TrimSpace(r.URL.Query().Get("room_id"))
	pol := s.Proctor.GetNetworkPolicy(cid, rid)
	rules := []policyRuleReq{}
	rows, err := s.Store.DB.Query(`
		SELECT p.room_id, r.category, r.pattern, r.match_type, r.action, COALESCE(r.severity,''), COALESCE(r.note,'')
		FROM policy_rules r
		JOIN policy_profiles p ON p.id = r.profile_id
		WHERE p.contest_id = ? AND (? = '' OR p.room_id = ? OR p.room_id = '')
		ORDER BY p.room_id, r.category, r.pattern
	`, cid, rid, rid)
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var it policyRuleReq
			if rows.Scan(&it.RoomID, &it.Category, &it.Pattern, &it.MatchType, &it.Action, &it.Severity, &it.Note) == nil {
				rules = append(rules, it)
			}
		}
	}
	var localeRaw string
	_ = s.Store.DB.QueryRow(`SELECT COALESCE(locale_template, '{}') FROM contests WHERE id = ?`, cid).Scan(&localeRaw)
	bundle := exportedPolicyBundle{
		Schema:         "xcpc_exam_policy_v1",
		ExportedAt:     time.Now().Format(time.RFC3339),
		ContestID:      cid,
		RoomID:         rid,
		NetworkPolicy:  pol,
		Rules:          rules,
		ClientUIConfig: parseClientUIConfig(localeRaw),
	}
	respondJSON(w, http.StatusOK, bundle)
}

// handleImportExamPolicy POST /contests/{cid}/policy/import
func (s *Server) handleImportExamPolicy(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	var req struct {
		RoomID         *string                `json:"room_id"`
		ReplaceRules   bool                   `json:"replace_rules"`
		NetworkPolicy  *proctor.NetworkPolicy `json:"network_policy"`
		Rules          []policyRuleReq        `json:"rules"`
		ClientUIConfig map[string]interface{} `json:"client_ui_config"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "导入 JSON 格式不正确"})
		return
	}
	actor := s.actorName(r)
	targetRoom := ""
	if req.RoomID != nil {
		targetRoom = strings.TrimSpace(*req.RoomID)
	} else if req.NetworkPolicy != nil {
		targetRoom = strings.TrimSpace(req.NetworkPolicy.RoomID)
	}

	delivered := 0
	var savedNet *proctor.NetworkPolicy
	if req.NetworkPolicy != nil {
		np := *req.NetworkPolicy
		np.ContestID = cid
		np.RoomID = targetRoom
		saved, n, err := s.Proctor.SaveAndBroadcastNetworkPolicy(cid, targetRoom, np, actor)
		if err != nil {
			respondJSON(w, http.StatusBadRequest, map[string]string{"error": "导入网络策略失败：" + err.Error()})
			return
		}
		savedNet = &saved
		delivered += n
	}

	importedRules := 0
	now := time.Now().Format(time.RFC3339)
	if req.ReplaceRules {
		if targetRoom == "" {
			_, _ = s.Store.DB.Exec(`DELETE FROM policy_rules WHERE profile_id IN (SELECT id FROM policy_profiles WHERE contest_id = ?)`, cid)
		} else {
			_, _ = s.Store.DB.Exec(`DELETE FROM policy_rules WHERE profile_id = ?`, policyProfileID(cid, targetRoom))
		}
	}
	touchedRooms := map[string]bool{}
	for _, item := range req.Rules {
		if req.RoomID != nil {
			item.RoomID = targetRoom
		}
		if msg := item.normalize(); msg != "" {
			continue
		}
		pid := policyProfileID(cid, item.RoomID)
		_, _ = s.Store.DB.Exec(`INSERT OR IGNORE INTO policy_profiles (id, contest_id, room_id, name, updated_at) VALUES (?, ?, ?, '行为监控规则', ?)`, pid, cid, item.RoomID, now)
		var existingID string
		_ = s.Store.DB.QueryRow(`SELECT id FROM policy_rules WHERE profile_id = ? AND category = ? AND pattern = ? AND match_type = ?`,
			pid, item.Category, item.Pattern, item.MatchType).Scan(&existingID)
		if existingID != "" {
			_, _ = s.Store.DB.Exec(`UPDATE policy_rules SET action = ?, note = ?, severity = ?, updated_at = ? WHERE id = ?`,
				item.Action, item.Note, item.Severity, now, existingID)
		} else {
			_, _ = s.Store.DB.Exec(`INSERT INTO policy_rules (id, profile_id, category, pattern, match_type, action, note, severity, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
				cds.UniqID("rul_m"), pid, item.Category, item.Pattern, item.MatchType, item.Action, item.Note, item.Severity, now)
		}
		importedRules++
		touchedRooms[item.RoomID] = true
	}
	for rm := range touchedRooms {
		delivered += s.pushSecurityRules(cid, rm, actor)
	}

	if len(req.ClientUIConfig) > 0 {
		var raw string
		_ = s.Store.DB.QueryRow(`SELECT COALESCE(locale_template, '{}') FROM contests WHERE id=?`, cid).Scan(&raw)
		doc := map[string]interface{}{}
		_ = json.Unmarshal([]byte(raw), &doc)
		full := parseClientUIConfig(raw)
		for k, v := range req.ClientUIConfig {
			full[k] = v
		}
		doc["client_ui_config"] = full
		merged, _ := json.Marshal(doc)
		_, _ = s.Store.DB.Exec(`UPDATE contests SET locale_template=? WHERE id=?`, string(merged), cid)
		_, n := s.CtrlHub.DispatchCommand(cid, control.Scope{Type: "CONTEST", Target: cid}, "UPDATE_CLIENT_UI_CONFIG", full, actor)
		delivered += n
	}

	summary := fmt.Sprintf("导入考试端策略包（监控规则 %d 条）", importedRules)
	s.recordPolicyHistory(r, cid, targetRoom, "network", 0, summary, map[string]interface{}{"imported_rules": importedRules})
	s.auditFromReq(r, cid, "导入考试端策略", "policy", cid, summary, "medium")
	respondJSON(w, http.StatusOK, map[string]interface{}{
		"ok":                true,
		"network_policy":    savedNet,
		"imported_rules":    importedRules,
		"delivered_devices": delivered,
	})
}

var ruleActionCN = map[string]string{"IGNORE": "忽略", "WATCH": "关注", "BLOCK": "阻止"}

// handleSavePolicyRule POST /contests/{cid}/policy/rules 与 PUT /contests/{cid}/policy/rules/{rid}
func (s *Server) handleSavePolicyRule(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	ruleID := r.PathValue("rid")
	var req policyRuleReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "请求格式不正确"})
		return
	}
	if msg := req.normalize(); msg != "" {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": msg})
		return
	}
	now := time.Now().Format(time.RFC3339)
	oldRoom := ""
	if ruleID != "" {
		if s.Store.DB.QueryRow(`SELECT p.room_id FROM policy_rules r JOIN policy_profiles p ON p.id = r.profile_id WHERE r.id = ? AND p.contest_id = ?`, ruleID, cid).Scan(&oldRoom) != nil {
			respondJSON(w, http.StatusNotFound, map[string]string{"error": "规则不存在"})
			return
		}
	}
	var dup string
	_ = s.Store.DB.QueryRow(`SELECT r.id FROM policy_rules r JOIN policy_profiles p ON p.id = r.profile_id
		WHERE p.contest_id = ? AND p.room_id = ? AND r.category = ? AND r.pattern = ? AND r.match_type = ? AND r.id != ?`,
		cid, req.RoomID, req.Category, req.Pattern, req.MatchType, ruleID).Scan(&dup)
	if dup != "" {
		respondJSON(w, http.StatusConflict, map[string]string{"error": "同一范围内已有相同的规则"})
		return
	}
	pid := policyProfileID(cid, req.RoomID)
	_, _ = s.Store.DB.Exec(`INSERT OR IGNORE INTO policy_profiles (id, contest_id, room_id, name, updated_at) VALUES (?, ?, ?, '行为监控规则', ?)`, pid, cid, req.RoomID, now)
	verb := "修改"
	if ruleID == "" {
		verb = "新建"
		ruleID = cds.UniqID("rul_m")
		_, err := s.Store.DB.Exec(`INSERT INTO policy_rules (id, profile_id, category, pattern, match_type, action, note, severity, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			ruleID, pid, req.Category, req.Pattern, req.MatchType, req.Action, req.Note, req.Severity, now)
		if err != nil {
			respondJSON(w, http.StatusInternalServerError, map[string]string{"error": "保存失败"})
			return
		}
	} else {
		_, _ = s.Store.DB.Exec(`UPDATE policy_rules SET profile_id=?, category=?, pattern=?, match_type=?, action=?, note=?, severity=?, updated_at=? WHERE id=?`,
			pid, req.Category, req.Pattern, req.MatchType, req.Action, req.Note, req.Severity, now, ruleID)
	}
	actor := s.actorName(r)
	delivered := s.pushSecurityRules(cid, req.RoomID, actor)
	if oldRoom != req.RoomID {
		delivered += s.pushSecurityRules(cid, oldRoom, actor)
	}
	label := req.Note
	if label == "" {
		label = req.Pattern
	}
	summary := fmt.Sprintf("%s规则「%s」：%s", verb, label, ruleActionCN[req.Action])
	s.recordPolicyHistory(r, cid, req.RoomID, "rules", 0, summary, req)
	s.auditFromReq(r, cid, verb+"监控规则", "policy_rule", ruleID, summary, "medium")
	respondJSON(w, http.StatusOK, map[string]interface{}{"id": ruleID, "delivered_devices": delivered})
}

// handleDeletePolicyRule DELETE /contests/{cid}/policy/rules/{rid}
func (s *Server) handleDeletePolicyRule(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	ruleID := r.PathValue("rid")
	var room, pat, note string
	if s.Store.DB.QueryRow(`SELECT p.room_id, r.pattern, r.note FROM policy_rules r JOIN policy_profiles p ON p.id = r.profile_id WHERE r.id = ? AND p.contest_id = ?`, ruleID, cid).Scan(&room, &pat, &note) != nil {
		respondJSON(w, http.StatusNotFound, map[string]string{"error": "规则不存在"})
		return
	}
	_, _ = s.Store.DB.Exec(`DELETE FROM policy_rules WHERE id = ?`, ruleID)
	delivered := s.pushSecurityRules(cid, room, s.actorName(r))
	if note == "" {
		note = pat
	}
	s.recordPolicyHistory(r, cid, room, "rules", 0, fmt.Sprintf("删除规则「%s」", note), map[string]string{"id": ruleID, "pattern": pat})
	s.auditFromReq(r, cid, "删除监控规则", "policy_rule", ruleID, note, "medium")
	respondJSON(w, http.StatusOK, map[string]interface{}{"deleted": true, "delivered_devices": delivered})
}

// handleTagLearningSamplesP2 POST /contests/{cid}/learning/tag —— 标注并记录版本。
func (s *Server) handleTagLearningSamplesP2(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	var req struct {
		RoomID    string   `json:"room_id"`
		SampleIDs []string `json:"sample_ids"`
		SampleID  string   `json:"sample_id"`
		Action    string   `json:"action"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	if req.SampleID != "" {
		req.SampleIDs = append(req.SampleIDs, req.SampleID)
	}
	if len(req.SampleIDs) == 0 {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "请选择要处理的项目"})
		return
	}
	// 按样本所在机房分组，规则写入对应机房
	byRoom := map[string][]string{}
	for _, id := range req.SampleIDs {
		var rid string
		if s.Store.DB.QueryRow(`SELECT room_id FROM learning_samples WHERE id = ? AND contest_id = ?`, id, cid).Scan(&rid) == nil {
			byRoom[rid] = append(byRoom[rid], id)
		}
	}
	total := 0
	for rid, ids := range byRoom {
		// 同一样本改标注时先清掉旧的规则，避免同一内容同时存在“忽略”和“阻止”
		for _, id := range ids {
			_, _ = s.Store.DB.Exec(`DELETE FROM policy_rules WHERE id LIKE ?`, "rul_"+id+"_%")
		}
		n, err := s.Proctor.TagLearningSamples(cid, rid, ids, strings.ToUpper(req.Action))
		if err != nil {
			respondJSON(w, http.StatusBadRequest, map[string]string{"error": "处理方式必须是忽略、关注或阻止"})
			return
		}
		total += n
	}
	if total > 0 {
		s.recordPolicyHistory(r, cid, "", "learning", 0, fmt.Sprintf("环境学习：%d 项设为%s", total, ruleActionCN[strings.ToUpper(req.Action)]), req.SampleIDs)
	}
	respondJSON(w, http.StatusOK, map[string]interface{}{"tagged": total, "action": req.Action})
}

// handlePolicyHistory GET /contests/{cid}/policy/history
func (s *Server) handlePolicyHistory(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	rows, err := s.Store.DB.Query(`SELECT h.id, h.room_id, COALESCE(rm.name, h.room_id), h.kind, h.version, h.summary, h.actor, h.created_at
		FROM policy_history h LEFT JOIN rooms rm ON rm.id = h.room_id
		WHERE h.contest_id = ? ORDER BY h.created_at DESC, h.id DESC LIMIT 200`, cid)
	out := []map[string]interface{}{}
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var id, rid, rname, kind, summary, actor, at string
			var ver int
			if rows.Scan(&id, &rid, &rname, &kind, &ver, &summary, &actor, &at) == nil {
				out = append(out, map[string]interface{}{
					"id": id, "room_id": rid, "room_name": rname, "kind": kind, "version": ver,
					"summary": summary, "actor": actor, "created_at": at,
				})
			}
		}
	}
	respondJSON(w, http.StatusOK, out)
}
