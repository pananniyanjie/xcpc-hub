package api

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/jung-kurt/gofpdf"
	qrcode "github.com/skip2/go-qrcode"
	"xcpc-hub/server/internal/pdfutil"
	"xcpc-hub/server/internal/storage"
)

type narrowedSubjectKey struct{}

func (s *Server) resolveRequestSubject(r *http.Request) *storage.ResolvedSubject {
	// 经过权限中间件的请求：返回已按本接口所需权限收窄范围的账号（B-08）
	if v, ok := r.Context().Value(narrowedSubjectKey{}).(*storage.ResolvedSubject); ok && v != nil {
		return v
	}
	username, role := s.CDS.ResolveCaller(r)
	if username == "anonymous" && role == "public" {
		return nil
	}
	cid := strings.TrimSpace(r.PathValue("cid"))
	if cid == "" {
		cid = strings.TrimSpace(r.URL.Query().Get("contest_id"))
	}
	subj := s.Store.ResolveSubject(username, cid)
	if subj != nil {
		return subj
	}
	// Tool account fallback
	if role != "public" {
		perms := []string{"contest.view", "overview.view"}
		switch role {
		case "presAdmin":
			perms = append(perms, "screen.control", "integration.manage", "photo.review", "award.view")
		case "balloon":
			perms = append(perms, "balloon.view", "balloon.deliver", "print.view")
		}
		var toolContest string
		if err := s.Store.DB.QueryRow(`SELECT contest_id FROM tool_accounts WHERE username=?`, username).Scan(&toolContest); err != nil || (cid != "" && toolContest != cid) {
			return nil
		}
		return storage.NewToolSubject(username, role, toolContest, perms)
	}
	return nil
}

// requirePermission enforces fine-grained RBAC permission code + room/org scope (Doc 02 & S1-02).
// requirePermission guards a handler with one permission code (02 §4) plus room/org scope checks.
func (s *Server) requirePermission(permCode string, next http.HandlerFunc) http.HandlerFunc {
	return s.requireAnyPermission([]string{permCode}, next)
}

// requireAnyPermission guards a handler that may be used by holders of any of the given permissions.
// The handler itself must enforce finer rules (e.g. broadcast scope, command risk level).
func (s *Server) requireAnyPermission(permCodes []string, next http.HandlerFunc) http.HandlerFunc {
	s.notePendingPermissions(permCodes)
	return func(w http.ResponseWriter, r *http.Request) {
		subj := s.resolveRequestSubject(r)
		if subj == nil {
			respondJSON(w, http.StatusUnauthorized, map[string]string{"error": "登录已过期或未登录，请重新登录"})
			return
		}
		allowed := false
		for _, p := range permCodes {
			if subj.HasPerm(p) {
				allowed = true
				break
			}
		}
		if !allowed {
			if r.Method != http.MethodGet && r.Method != http.MethodHead {
				ip := r.RemoteAddr
				if xff := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); xff != "" {
					ip = strings.Split(xff, ",")[0]
				}
				s.Store.RecordAuditResult(strings.TrimSpace(r.PathValue("cid")), subj.Username, subj.DisplayName, strings.Join(subj.RoleNames, " · "),
					"无权限的操作被拒绝", "api", r.Method+" "+r.URL.Path, "需要权限："+strings.Join(permCodes, " | "), "medium", ip, "denied")
			}
			respondJSON(w, http.StatusForbidden, map[string]string{
				"error":      "你没有执行此操作的权限",
				"permission": strings.Join(permCodes, " | "),
			})
			return
		}
		cidForScope := strings.TrimSpace(r.PathValue("cid"))
		if cidForScope == "" {
			cidForScope = strings.TrimSpace(r.URL.Query().Get("contest_id"))
		}
		var granted []string
		for _, p := range permCodes {
			if subj.HasPerm(p) {
				granted = append(granted, p)
			}
		}
		subj = subj.NarrowTo(granted, cidForScope)
		r = r.WithContext(context.WithValue(r.Context(), narrowedSubjectKey{}, subj))
		targetRoom := strings.TrimSpace(r.PathValue("rid"))
		if targetRoom == "" {
			targetRoom = strings.TrimSpace(r.URL.Query().Get("room_id"))
		}
		if targetRoom == "" {
			targetRoom = strings.TrimSpace(r.Header.Get("X-Room-ID"))
		}
		if targetRoom != "" && !subj.AllowsRoom(targetRoom) {
			respondJSON(w, http.StatusForbidden, map[string]string{
				"error":       "你没有该机房的访问权限",
				"target_room": targetRoom,
			})
			return
		}
		targetOrg := strings.TrimSpace(r.PathValue("orgId"))
		if targetOrg == "" {
			targetOrg = strings.TrimSpace(r.URL.Query().Get("org_id"))
		}
		if targetOrg != "" && targetOrg != "all" && !(targetOrg == "mine" && strings.HasPrefix(r.URL.Path, "/api/v1/views/coach/")) && len(subj.OrgScopes) > 0 && !subj.AllowsOrg(targetOrg) {
			respondJSON(w, http.StatusForbidden, map[string]string{
				"error":      "你没有该院校的访问权限",
				"target_org": targetOrg,
			})
			return
		}
		next(w, r)
	}
}

func (s *Server) auditFromReq(r *http.Request, contestID, action, targetType, targetID, detail, riskLevel string) {
	subj := s.resolveRequestSubject(r)
	actorUser := "system"
	actorName := "系统"
	actorRoles := ""
	if subj != nil {
		actorUser = subj.Username
		actorName = subj.DisplayName
		actorRoles = strings.Join(subj.RoleNames, " · ")
	}
	if contestID == "" {
		contestID = strings.TrimSpace(r.PathValue("cid"))
	}
	ip := r.RemoteAddr
	if xff := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); xff != "" {
		ip = strings.Split(xff, ",")[0]
	}
	s.Store.RecordAudit(contestID, actorUser, actorName, actorRoles, action, targetType, targetID, detail, riskLevel, ip)
}

func (s *Server) isDemoModeEnabled() bool {
	return storage.DemoModeEnabled()
}

func (s *Server) handleDemoStatus(w http.ResponseWriter, _ *http.Request) {
	enabled := s.isDemoModeEnabled()
	resp := map[string]interface{}{
		"demo_enabled": enabled,
		"accounts":     []map[string]string{},
	}
	if enabled {
		resp["accounts"] = []map[string]string{
			{"username": s.Cfg.DefaultAdminUser, "password": s.Cfg.DefaultAdminPass, "label": "系统管理员"},
			{"username": "proctor", "password": "proctor123", "label": "监考员"},
			{"username": "balloon", "password": "balloon123", "label": "派送志愿者"},
			{"username": "presadmin", "password": "presadmin123", "label": "播控导演 · 摄影师"},
			{"username": "coach", "password": "coach123", "label": "高校教练"},
		}
	}
	respondJSON(w, http.StatusOK, resp)
}

func (s *Server) handleGetMe(w http.ResponseWriter, r *http.Request) {
	subj := s.resolveRequestSubject(r)
	if subj == nil {
		respondJSON(w, http.StatusUnauthorized, map[string]string{"error": "未登录"})
		return
	}
	// Load detailed role bindings for UI display
	rows, _ := s.Store.DB.Query(`
		SELECT b.id, b.role_id, r.code, r.name, b.contest_id, b.room_ids, b.org_ids, b.team_ids
		FROM user_role_bindings b
		JOIN roles r ON r.id = b.role_id
		WHERE b.user_id = ?
		ORDER BY r.priority ASC
	`, subj.UserID)
	var bindings []map[string]interface{}
	if rows != nil {
		for rows.Next() {
			var bid, rid, rcode, rname, bcid, brooms, borgs, bteams string
			if rows.Scan(&bid, &rid, &rcode, &rname, &bcid, &brooms, &borgs, &bteams) == nil {
				bindings = append(bindings, map[string]interface{}{
					"id":         bid,
					"role_id":    rid,
					"role_code":  rcode,
					"role_name":  rname,
					"contest_id": bcid,
					"room_ids":   parseJSONStringSlice(brooms),
					"org_ids":    parseJSONStringSlice(borgs),
					"team_ids":   parseJSONStringSlice(bteams),
				})
			}
		}
		rows.Close()
	}
	respondJSON(w, http.StatusOK, map[string]interface{}{
		"user_id":      subj.UserID,
		"username":     subj.Username,
		"display_name": subj.DisplayName,
		"role":         subj.LegacyRole,
		"role_codes":   subj.RoleCodes,
		"role_names":   subj.RoleNames,
		"permissions":  subj.Permissions,
		"has_wildcard": subj.HasWildcard,
		"room_scopes":  subj.RoomScopes,
		"org_scopes":   subj.OrgScopes,
		"team_scopes":  subj.TeamScopes,
		"default_home": subj.DefaultHome,
		"bindings":     bindings,
	})
}

func (s *Server) handleUpdateMyPreferences(w http.ResponseWriter, r *http.Request) {
	subj := s.resolveRequestSubject(r)
	if subj == nil {
		respondJSON(w, http.StatusUnauthorized, map[string]string{"error": "未登录"})
		return
	}
	var req struct {
		DefaultHome string `json:"default_home"`
		DisplayName string `json:"display_name"`
		Password    string `json:"password"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	if req.DefaultHome != "" {
		_, _ = s.Store.DB.Exec(`UPDATE portal_users SET default_home = ? WHERE id = ?`, req.DefaultHome, subj.UserID)
	}
	if req.DisplayName != "" {
		_, _ = s.Store.DB.Exec(`UPDATE portal_users SET display_name = ? WHERE id = ?`, req.DisplayName, subj.UserID)
	}
	if req.Password != "" {
		_, _ = s.Store.DB.Exec(`UPDATE portal_users SET password_hash = ? WHERE id = ?`, storage.HashPassword(req.Password), subj.UserID)
	}
	respondJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleQRLogin(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Token   string `json:"token"`
		QRToken string `json:"qr_token"` // 前端登录页沿用的字段名
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	qtok := strings.TrimSpace(req.Token)
	if qtok == "" {
		qtok = strings.TrimSpace(req.QRToken)
	}
	if strings.HasPrefix(qtok, "XCPC1:LOGIN:") {
		parts := strings.Split(qtok, ":")
		if len(parts) >= 3 {
			qtok = parts[2]
		}
	}
	if qtok == "" {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "无效的登录二维码"})
		return
	}
	var uid, exp string
	err := s.Store.DB.QueryRow(`SELECT user_id, expires_at FROM qr_login_tokens WHERE token = ?`, qtok).Scan(&uid, &exp)
	if err != nil || (exp != "" && exp < time.Now().Format(time.RFC3339)) {
		respondJSON(w, http.StatusUnauthorized, map[string]string{"error": "登录卡二维码已过期或无效，请联系协调员重新打印"})
		return
	}
	var username, role, apiTok, dname string
	err = s.Store.DB.QueryRow(`SELECT username, role, api_token, display_name FROM portal_users WHERE id = ? AND COALESCE(status,'active') != 'disabled'`, uid).Scan(&username, &role, &apiTok, &dname)
	if err != nil {
		respondJSON(w, http.StatusUnauthorized, map[string]string{"error": "账号已停用"})
		return
	}
	now := time.Now().Format(time.RFC3339)
	_, _ = s.Store.DB.Exec(`UPDATE qr_login_tokens SET used_at = ? WHERE token = ?`, now, qtok)
	_, _ = s.Store.DB.Exec(`UPDATE portal_users SET last_login_at = ? WHERE id = ?`, now, uid)
	subj := s.Store.ResolveSubject(username, "")
	defaultHome := "/m"
	if subj != nil && subj.DefaultHome != "" {
		defaultHome = subj.DefaultHome
	}
	respondJSON(w, http.StatusOK, map[string]interface{}{
		"id":           uid,
		"username":     username,
		"role":         role,
		"display_name": dname,
		"token":        apiTok,
		"default_home": defaultHome,
		"role_names":   subj.RoleNames,
		"permissions":  subj.Permissions,
	})
}

func (s *Server) handleListPermissions(w http.ResponseWriter, _ *http.Request) {
	respondJSON(w, http.StatusOK, storage.AllPermissionDefinitions)
}

func (s *Server) handleListRoles(w http.ResponseWriter, _ *http.Request) {
	rows, err := s.Store.DB.Query(`
		SELECT id, code, name, description, is_builtin, permissions, priority, default_home, created_at,
		       (SELECT COUNT(DISTINCT b.user_id) FROM user_role_bindings b WHERE b.role_id = roles.id)
		FROM roles ORDER BY priority ASC, created_at ASC
	`)
	if err != nil {
		respondJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	defer rows.Close()
	out := []map[string]interface{}{}
	for rows.Next() {
		var id, code, name, desc, permsRaw, home, cat string
		var builtin, prio, userCnt int
		if rows.Scan(&id, &code, &name, &desc, &builtin, &permsRaw, &prio, &home, &cat, &userCnt) == nil {
			out = append(out, map[string]interface{}{
				"id":           id,
				"code":         code,
				"name":         name,
				"description":  desc,
				"is_builtin":   builtin == 1,
				"permissions":  parseJSONStringSlice(permsRaw),
				"priority":     prio,
				"default_home": home,
				"user_count":   userCnt,
				"created_at":   cat,
			})
		}
	}
	respondJSON(w, http.StatusOK, out)
}

func (s *Server) handleUpsertRole(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID          string   `json:"id"`
		Code        string   `json:"code"`
		Name        string   `json:"name"`
		Description string   `json:"description"`
		Permissions []string `json:"permissions"`
		DefaultHome string   `json:"default_home"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.Name) == "" {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "请填写角色名称"})
		return
	}
	rid := strings.TrimSpace(req.ID)
	if rid == "" {
		rid = strings.TrimSpace(r.PathValue("rid"))
	}
	if rid != "" {
		var builtin int
		if s.Store.DB.QueryRow(`SELECT is_builtin FROM roles WHERE id = ?`, rid).Scan(&builtin) == nil && builtin == 1 {
			respondJSON(w, http.StatusBadRequest, map[string]string{"error": "系统预置角色不可修改，请复制后创建自定义角色"})
			return
		}
	} else {
		b := make([]byte, 4)
		_, _ = rand.Read(b)
		rid = "role_custom_" + hex.EncodeToString(b)
	}
	code := strings.TrimSpace(req.Code)
	if code == "" {
		code = rid
	}
	home := strings.TrimSpace(req.DefaultHome)
	if home == "" {
		home = "/console"
	}
	permsJSON, _ := json.Marshal(req.Permissions)
	now := time.Now().Format(time.RFC3339)
	_, err := s.Store.DB.Exec(storage.TranslateQueryForDriver(s.Store.Driver, `
		INSERT INTO roles (id, code, name, description, is_builtin, permissions, priority, default_home, created_at)
		VALUES (?, ?, ?, ?, 0, ?, 85, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			name=excluded.name, description=excluded.description, permissions=excluded.permissions, default_home=excluded.default_home
	`), rid, code, req.Name, req.Description, string(permsJSON), home, now)
	if err != nil {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "角色标识已存在，请更换名称"})
		return
	}
	s.auditFromReq(r, "", "保存自定义角色", "role", rid, req.Name, "medium")
	respondJSON(w, http.StatusOK, map[string]interface{}{"id": rid, "code": code, "name": req.Name})
}

func (s *Server) handleDeleteRole(w http.ResponseWriter, r *http.Request) {
	rid := r.PathValue("rid")
	var builtin int
	var rname string
	if err := s.Store.DB.QueryRow(`SELECT is_builtin, name FROM roles WHERE id = ?`, rid).Scan(&builtin, &rname); err != nil {
		respondJSON(w, http.StatusNotFound, map[string]string{"error": "角色不存在"})
		return
	}
	if builtin == 1 {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "系统预置角色不可删除"})
		return
	}
	_, _ = s.Store.DB.Exec(`DELETE FROM user_role_bindings WHERE role_id = ?`, rid)
	_, _ = s.Store.DB.Exec(`DELETE FROM roles WHERE id = ?`, rid)
	s.auditFromReq(r, "", "删除自定义角色", "role", rid, rname, "medium")
	respondJSON(w, http.StatusOK, map[string]bool{"deleted": true})
}

type RoleBindingInput struct {
	RoleID    string   `json:"role_id"`
	RoleCode  string   `json:"role_code"`
	ContestID string   `json:"contest_id"` // "" or "*" = all contests
	RoomIDs   []string `json:"room_ids"`
	OrgIDs    []string `json:"org_ids"`
	TeamIDs   []string `json:"team_ids"`
}

// normalizeRoleBindings resolves role_code to role_id, rejects unknown roles and turns "*"
// into the empty "all contests" marker. Returns a user-facing error message or "".
func (s *Server) normalizeRoleBindings(bindings []RoleBindingInput) string {
	for i := range bindings {
		b := &bindings[i]
		b.RoleID = strings.TrimSpace(b.RoleID)
		b.RoleCode = strings.TrimSpace(b.RoleCode)
		var id string
		var err error
		if b.RoleID != "" {
			err = s.Store.DB.QueryRow(`SELECT id FROM roles WHERE id = ?`, b.RoleID).Scan(&id)
		} else if b.RoleCode != "" {
			err = s.Store.DB.QueryRow(`SELECT id FROM roles WHERE code = ?`, b.RoleCode).Scan(&id)
		} else {
			return "角色绑定缺少角色"
		}
		if err != nil || id == "" {
			return "角色不存在：" + b.RoleID + b.RoleCode
		}
		b.RoleID = id
		if strings.TrimSpace(b.ContestID) == "*" {
			b.ContestID = ""
		}
	}
	return ""
}

func (s *Server) handleListAccounts(w http.ResponseWriter, r *http.Request) {
	qFilter := strings.TrimSpace(r.URL.Query().Get("q"))
	roleFilter := strings.TrimSpace(r.URL.Query().Get("role_id"))
	statusFilter := strings.TrimSpace(r.URL.Query().Get("status"))

	rows, err := s.Store.DB.Query(`
		SELECT id, username, role, COALESCE(display_name,''), COALESCE(phone,''),
		       COALESCE(status,'active'), COALESCE(default_home,''), COALESCE(last_login_at,''), created_at
		FROM portal_users
		WHERE role != 'team'
		ORDER BY created_at DESC
	`)
	if err != nil {
		respondJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	type uItem struct {
		id, username, role, dname, phone, status, home, lastLogin, createdAt string
	}
	var rawUsers []uItem
	for rows.Next() {
		var u uItem
		if rows.Scan(&u.id, &u.username, &u.role, &u.dname, &u.phone, &u.status, &u.home, &u.lastLogin, &u.createdAt) == nil {
			rawUsers = append(rawUsers, u)
		}
	}
	rows.Close()

	out := []map[string]interface{}{}
	for _, u := range rawUsers {
		if statusFilter != "" && u.status != statusFilter {
			continue
		}
		if qFilter != "" && !strings.Contains(strings.ToLower(u.username+" "+u.dname+" "+u.phone), strings.ToLower(qFilter)) {
			continue
		}
		bRows, _ := s.Store.DB.Query(`
			SELECT b.id, b.role_id, r.code, r.name, b.contest_id, b.room_ids, b.org_ids, b.team_ids
			FROM user_role_bindings b
			JOIN roles r ON r.id = b.role_id
			WHERE b.user_id = ?
			ORDER BY r.priority ASC
		`, u.id)
		bindings := []map[string]interface{}{}
		matchedRole := roleFilter == ""
		if bRows != nil {
			for bRows.Next() {
				var bid, rid, rcode, rname, bcid, brooms, borgs, bteams string
				if bRows.Scan(&bid, &rid, &rcode, &rname, &bcid, &brooms, &borgs, &bteams) == nil {
					if rid == roleFilter || rcode == roleFilter {
						matchedRole = true
					}
					bindings = append(bindings, map[string]interface{}{
						"id":         bid,
						"role_id":    rid,
						"role_code":  rcode,
						"role_name":  rname,
						"contest_id": bcid,
						"room_ids":   parseJSONStringSlice(brooms),
						"org_ids":    parseJSONStringSlice(borgs),
						"team_ids":   parseJSONStringSlice(bteams),
					})
				}
			}
			bRows.Close()
		}
		if !matchedRole {
			continue
		}
		subj := s.Store.ResolveSubject(u.username, "")
		defHome := u.home
		if defHome == "" && subj != nil {
			defHome = subj.DefaultHome
		}
		// Security requirement 12 §3.3: NEVER expose api_token in account list!
		out = append(out, map[string]interface{}{
			"id":            u.id,
			"username":      u.username,
			"display_name":  u.dname,
			"phone":         u.phone,
			"status":        u.status,
			"default_home":  defHome,
			"last_login_at": u.lastLogin,
			"created_at":    u.createdAt,
			"bindings":      bindings,
		})
	}
	respondJSON(w, http.StatusOK, out)
}

func (s *Server) handleSaveAccount(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID           string             `json:"id"`
		Username     string             `json:"username"`
		DisplayName  string             `json:"display_name"`
		Phone        string             `json:"phone"`
		Password     string             `json:"password"`
		AutoPassword bool               `json:"auto_password"`
		Status       string             `json:"status"`
		DefaultHome  string             `json:"default_home"`
		Bindings     []RoleBindingInput `json:"bindings"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "请求格式错误"})
		return
	}
	uid := strings.TrimSpace(r.PathValue("uid"))
	if uid == "" {
		uid = strings.TrimSpace(req.ID)
	}
	isNew := uid == ""
	if isNew && strings.TrimSpace(req.Username) == "" {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "请填写登录账号"})
		return
	}
	if len(req.Bindings) == 0 {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "请至少选择一个角色"})
		return
	}
	if msg := s.normalizeRoleBindings(req.Bindings); msg != "" {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": msg})
		return
	}

	generatedPass := ""
	if req.AutoPassword || (isNew && req.Password == "") {
		generatedPass = generateReadablePassword(10)
		req.Password = generatedPass
	}
	if req.Status == "" {
		req.Status = "active"
	}

	// Derive legacy_role & primary room_scopes/org_id for compatibility with legacy checks
	legacyRole := deriveLegacyRoleFromBindings(s.Store, req.Bindings)
	allRooms := []string{}
	firstOrg := ""
	firstTeam := ""
	firstContest := ""
	for _, b := range req.Bindings {
		if firstContest == "" && b.ContestID != "" {
			firstContest = b.ContestID
		}
		for _, rm := range b.RoomIDs {
			allRooms = appendUniqueStr(allRooms, rm)
		}
		if firstOrg == "" && len(b.OrgIDs) > 0 {
			firstOrg = b.OrgIDs[0]
		}
		if firstTeam == "" && len(b.TeamIDs) > 0 {
			firstTeam = b.TeamIDs[0]
		}
	}
	roomsJSON, _ := json.Marshal(allRooms)
	now := time.Now().Format(time.RFC3339)

	if isNew {
		b := make([]byte, 5)
		_, _ = rand.Read(b)
		uid = "usr_" + hex.EncodeToString(b)
		tok := storage.GenerateSecureToken()
		_, err := s.Store.DB.Exec(`
			INSERT INTO portal_users (id, username, password_hash, role, contest_id, org_id, team_id, room_scopes, api_token, display_name, phone, status, default_home, created_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		`, uid, strings.TrimSpace(req.Username), storage.HashPassword(req.Password), legacyRole, firstContest, firstOrg, firstTeam, string(roomsJSON), tok, req.DisplayName, req.Phone, req.Status, req.DefaultHome, now)
		if err != nil {
			respondJSON(w, http.StatusBadRequest, map[string]string{"error": fmt.Sprintf("账号“%s”已存在，请换一个账号名", req.Username)})
			return
		}
	} else {
		_, err := s.Store.DB.Exec(`
			UPDATE portal_users SET
				display_name = ?, phone = ?, status = ?, default_home = ?,
				role = ?, contest_id = ?, org_id = ?, team_id = ?, room_scopes = ?
			WHERE id = ?
		`, req.DisplayName, req.Phone, req.Status, req.DefaultHome, legacyRole, firstContest, firstOrg, firstTeam, string(roomsJSON), uid)
		if err != nil {
			respondJSON(w, http.StatusInternalServerError, map[string]string{"error": "更新账号失败"})
			return
		}
		if req.Password != "" {
			_, _ = s.Store.DB.Exec(`UPDATE portal_users SET password_hash = ? WHERE id = ?`, storage.HashPassword(req.Password), uid)
		}
	}

	// Replace role bindings
	_, _ = s.Store.DB.Exec(`DELETE FROM user_role_bindings WHERE user_id = ?`, uid)
	actor := "admin"
	if subj := s.resolveRequestSubject(r); subj != nil {
		actor = subj.Username
	}
	for i, b := range req.Bindings {
		bid := fmt.Sprintf("urb_%s_%d", uid, i+1)
		rj, _ := json.Marshal(b.RoomIDs)
		oj, _ := json.Marshal(b.OrgIDs)
		tj, _ := json.Marshal(b.TeamIDs)
		_, _ = s.Store.DB.Exec(`
			INSERT INTO user_role_bindings (id, user_id, role_id, contest_id, room_ids, org_ids, team_ids, created_by, created_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
		`, bid, uid, b.RoleID, b.ContestID, string(rj), string(oj), string(tj), actor, now)
	}

	actionLabel := "编辑账号"
	if isNew {
		actionLabel = "新建账号"
	}
	s.auditFromReq(r, firstContest, actionLabel, "account", uid, req.DisplayName+" ("+req.Username+")", "medium")

	resp := map[string]interface{}{
		"id":           uid,
		"username":     req.Username,
		"display_name": req.DisplayName,
	}
	// One-time password returned ONLY on creation/reset when auto-generated (F-AC-03)
	if generatedPass != "" {
		resp["one_time_password"] = generatedPass
	}
	respondJSON(w, http.StatusOK, resp)
}

func (s *Server) handleDeleteAccount(w http.ResponseWriter, r *http.Request) {
	uid := r.PathValue("uid")
	if uid == "usr_admin" {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "初始系统管理员账号不可删除"})
		return
	}
	if subj := s.resolveRequestSubject(r); subj != nil && subj.UserID == uid {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "不能删除当前登录的账号"})
		return
	}
	var uname string
	if err := s.Store.DB.QueryRow(`SELECT username FROM portal_users WHERE id = ?`, uid).Scan(&uname); err != nil {
		respondJSON(w, http.StatusNotFound, map[string]string{"error": "账号不存在"})
		return
	}
	_, _ = s.Store.DB.Exec(`DELETE FROM user_role_bindings WHERE user_id = ?`, uid)
	_, _ = s.Store.DB.Exec(`DELETE FROM api_tokens WHERE user_id = ?`, uid)
	_, _ = s.Store.DB.Exec(`DELETE FROM qr_login_tokens WHERE user_id = ?`, uid)
	_, _ = s.Store.DB.Exec(`DELETE FROM portal_users WHERE id = ?`, uid)
	s.auditFromReq(r, "", "删除账号", "account", uid, uname, "high")
	respondJSON(w, http.StatusOK, map[string]bool{"deleted": true})
}

func (s *Server) handleBatchIssueVolunteers(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ContestID string   `json:"contest_id"`
		RoleID    string   `json:"role_id"`
		RoleCode  string   `json:"role_code"`
		RoomIDs   []string `json:"room_ids"`
		Count     int      `json:"count"`
		Prefix    string   `json:"prefix"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Count <= 0 || req.Count > 200 {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "发号数量需在 1 到 200 之间"})
		return
	}
	if req.RoleID == "" && req.RoleCode == "" {
		req.RoleID = "role_runner"
	}
	vb := []RoleBindingInput{{RoleID: req.RoleID, RoleCode: req.RoleCode, ContestID: req.ContestID}}
	if msg := s.normalizeRoleBindings(vb); msg != "" {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": msg})
		return
	}
	req.RoleID, req.ContestID = vb[0].RoleID, vb[0].ContestID
	if req.Prefix == "" {
		req.Prefix = "vol"
	}
	legacyRole := deriveLegacyRoleFromBindings(s.Store, []RoleBindingInput{{RoleID: req.RoleID}})
	roomsJSON, _ := json.Marshal(req.RoomIDs)
	now := time.Now().Format(time.RFC3339)
	exp := time.Now().Add(72 * time.Hour).Format(time.RFC3339)
	batchID := fmt.Sprintf("b%d", time.Now().Unix()%100000)

	var created []map[string]interface{}
	for i := 1; i <= req.Count; i++ {
		rb := make([]byte, 3)
		_, _ = rand.Read(rb)
		suffix := hex.EncodeToString(rb)
		uid := fmt.Sprintf("usr_%s_%s_%02d", req.Prefix, batchID, i)
		uname := fmt.Sprintf("%s_%s_%02d", req.Prefix, suffix[:4], i)
		dname := fmt.Sprintf("志愿者 %02d", i)
		pass := generateReadablePassword(8)
		apiTok := storage.GenerateSecureToken()
		qrTok := "qrl_" + hex.EncodeToString(rb) + fmt.Sprintf("%02d%d", i, time.Now().UnixNano()%1000)

		_, err := s.Store.DB.Exec(`
			INSERT INTO portal_users (id, username, password_hash, role, contest_id, room_scopes, api_token, display_name, status, created_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, 'active', ?)
		`, uid, uname, storage.HashPassword(pass), legacyRole, req.ContestID, string(roomsJSON), apiTok, dname, now)
		if err != nil {
			continue
		}
		_, _ = s.Store.DB.Exec(`
			INSERT INTO user_role_bindings (id, user_id, role_id, contest_id, room_ids, org_ids, team_ids, created_by, created_at)
			VALUES (?, ?, ?, ?, ?, '[]', '[]', 'batch', ?)
		`, "urb_"+uid, uid, req.RoleID, req.ContestID, string(roomsJSON), now)
		_, _ = s.Store.DB.Exec(`
			INSERT INTO qr_login_tokens (token, user_id, expires_at, created_at)
			VALUES (?, ?, ?, ?)
		`, qrTok, uid, exp, now)

		created = append(created, map[string]interface{}{
			"id":           uid,
			"username":     uname,
			"display_name": dname,
			"password":     pass,
			"qr_payload":   "XCPC1:LOGIN:" + qrTok,
			"room_ids":     req.RoomIDs,
		})
	}
	s.auditFromReq(r, req.ContestID, "批量发放临时账号", "account", batchID, fmt.Sprintf("共生成 %d 个账号", len(created)), "medium")
	respondJSON(w, http.StatusOK, map[string]interface{}{
		"batch_id": batchID,
		"count":    len(created),
		"accounts": created,
	})
}

func (s *Server) handleRenderVolunteerCardsPDF(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ContestName string `json:"contest_name"`
		RoleName    string `json:"role_name"`
		Cards       []struct {
			DisplayName string   `json:"display_name"`
			Username    string   `json:"username"`
			Password    string   `json:"password"`
			QRPayload   string   `json:"qr_payload"`
			RoomIDs     []string `json:"room_ids"`
		} `json:"cards"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || len(req.Cards) == 0 {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "缺少登录卡数据"})
		return
	}
	pdf := gofpdf.New("P", "mm", "A4", "")
	fontName, _ := pdfutil.BindCJKFont(pdf)
	pdf.SetAutoPageBreak(false, 10)

	perPage := 8 // 2 cols x 4 rows
	for idx, card := range req.Cards {
		if idx%perPage == 0 {
			pdf.AddPage()
		}
		slot := idx % perPage
		col := slot % 2
		row := slot / 2
		x := 12.0 + float64(col)*95.0
		y := 14.0 + float64(row)*66.0

		pdf.SetDrawColor(210, 216, 226)
		pdf.RoundedRect(x, y, 91, 60, 3, "1234", "D")
		pdf.SetFont(fontName, "", 10)
		pdf.SetTextColor(102, 112, 133)
		pdf.SetXY(x+5, y+5)
		title := req.ContestName
		if title == "" {
			title = "XCPC Hub 现场工作证"
		}
		pdf.CellFormat(55, 6, title, "", 0, "L", false, 0, "")

		pdf.SetFont(fontName, "", 14)
		pdf.SetTextColor(16, 24, 40)
		pdf.SetXY(x+5, y+13)
		pdf.CellFormat(55, 8, card.DisplayName, "", 0, "L", false, 0, "")

		pdf.SetFont(fontName, "", 10)
		pdf.SetTextColor(51, 112, 255)
		pdf.SetXY(x+5, y+22)
		rLabel := req.RoleName
		if rLabel == "" {
			rLabel = "派送志愿者"
		}
		if len(card.RoomIDs) > 0 {
			rLabel += " · " + strings.Join(card.RoomIDs, ",")
		}
		pdf.CellFormat(55, 6, rLabel, "", 0, "L", false, 0, "")

		pdf.SetTextColor(71, 84, 103)
		pdf.SetFont(fontName, "", 9)
		pdf.SetXY(x+5, y+34)
		pdf.CellFormat(55, 5, "账号: "+card.Username, "", 0, "L", false, 0, "")
		pdf.SetXY(x+5, y+40)
		pdf.CellFormat(55, 5, "口令: "+card.Password, "", 0, "L", false, 0, "")
		pdf.SetXY(x+5, y+49)
		pdf.SetTextColor(152, 162, 179)
		pdf.CellFormat(55, 5, "手机打开 /m 扫码免输登录", "", 0, "L", false, 0, "")

		if pngBytes, err := qrcode.Encode(card.QRPayload, qrcode.Medium, 160); err == nil {
			imgName := fmt.Sprintf("qr_%d", idx)
			pdf.RegisterImageOptionsReader(imgName, gofpdf.ImageOptions{ImageType: "PNG"}, bytes.NewReader(pngBytes))
			pdf.ImageOptions(imgName, x+60, y+15, 26, 26, false, gofpdf.ImageOptions{ImageType: "PNG"}, 0, "")
		}
	}

	var out bytes.Buffer
	if err := pdf.Output(&out); err != nil {
		respondJSON(w, http.StatusInternalServerError, map[string]string{"error": "生成登录卡 PDF 失败"})
		return
	}
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", `attachment; filename="volunteer-login-cards.pdf"`)
	_, _ = w.Write(out.Bytes())
}

func (s *Server) handleListUserAPITokens(w http.ResponseWriter, r *http.Request) {
	uid := r.PathValue("uid")
	rows, err := s.Store.DB.Query(`
		SELECT id, name, scopes, last_used_at, expires_at, revoked_at, created_at
		FROM api_tokens WHERE user_id = ? ORDER BY created_at DESC
	`, uid)
	if err != nil {
		respondJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	defer rows.Close()
	out := []map[string]interface{}{}
	for rows.Next() {
		var id, name, scopes, lastUsed, exp, rev, cat string
		if rows.Scan(&id, &name, &scopes, &lastUsed, &exp, &rev, &cat) == nil {
			out = append(out, map[string]interface{}{
				"id":           id,
				"name":         name,
				"scopes":       parseJSONStringSlice(scopes),
				"last_used_at": lastUsed,
				"expires_at":   exp,
				"revoked":      rev != "",
				"created_at":   cat,
			})
		}
	}
	respondJSON(w, http.StatusOK, out)
}

func (s *Server) handleCreateUserAPIToken(w http.ResponseWriter, r *http.Request) {
	uid := r.PathValue("uid")
	var req struct {
		Name      string   `json:"name"`
		Scopes    []string `json:"scopes"`
		ExpiresIn int      `json:"expires_in_days"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.Name) == "" {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "请填写访问令牌名称"})
		return
	}
	rawTok := storage.GenerateSecureToken()
	th := storage.HashPassword(rawTok)
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	tid := "atok_" + hex.EncodeToString(b)
	now := time.Now()
	exp := ""
	if req.ExpiresIn > 0 {
		exp = now.Add(time.Duration(req.ExpiresIn) * 24 * time.Hour).Format(time.RFC3339)
	}
	scopesJSON, _ := json.Marshal(req.Scopes)
	_, err := s.Store.DB.Exec(`
		INSERT INTO api_tokens (id, user_id, name, token_hash, scopes, expires_at, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)
	`, tid, uid, req.Name, th, string(scopesJSON), exp, now.Format(time.RFC3339))
	if err != nil {
		respondJSON(w, http.StatusInternalServerError, map[string]string{"error": "签发令牌失败"})
		return
	}
	s.auditFromReq(r, "", "签发 API 访问令牌", "api_token", tid, req.Name, "medium")
	// Shown ONCE on creation (02 §6)
	respondJSON(w, http.StatusOK, map[string]interface{}{
		"id":         tid,
		"name":       req.Name,
		"token_once": rawTok,
		"expires_at": exp,
	})
}

func (s *Server) handleRevokeUserAPIToken(w http.ResponseWriter, r *http.Request) {
	tid := r.PathValue("tid")
	_, _ = s.Store.DB.Exec(`UPDATE api_tokens SET revoked_at = ? WHERE id = ?`, time.Now().Format(time.RFC3339), tid)
	s.auditFromReq(r, "", "吊销 API 访问令牌", "api_token", tid, "", "medium")
	respondJSON(w, http.StatusOK, map[string]bool{"revoked": true})
}

func parseJSONStringSlice(raw string) []string {
	var out []string
	if raw != "" {
		_ = json.Unmarshal([]byte(raw), &out)
	}
	if out == nil {
		out = []string{}
	}
	return out
}

func appendUniqueStr(slice []string, item string) []string {
	for _, x := range slice {
		if x == item {
			return slice
		}
	}
	return append(slice, item)
}

func generateReadablePassword(n int) string {
	const alphabet = "ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz23456789"
	b := make([]byte, n)
	_, _ = rand.Read(b)
	out := make([]byte, n)
	for i := range b {
		out[i] = alphabet[int(b[i])%len(alphabet)]
	}
	return string(out)
}

// deriveLegacyRoleFromBindings fills portal_users.role, which the CLICS layer still uses to decide
// whether a caller may see unfrozen data. It never grants permissions inside the console (those come
// only from user_role_bindings). Unknown or custom roles map to "public" (least privilege).
func deriveLegacyRoleFromBindings(st *storage.Store, bindings []RoleBindingInput) string {
	bestRole := "public"
	bestPrio := 999999
	for _, b := range bindings {
		var code string
		var prio int
		if st.DB.QueryRow(`SELECT code, priority FROM roles WHERE id = ?`, b.RoleID).Scan(&code, &prio) == nil {
			if prio < bestPrio {
				bestPrio = prio
				switch code {
				case "sys_admin":
					bestRole = "admin"
				case "director", "tech_support", "registrar", "observer":
					bestRole = "staff"
				case "judge":
					bestRole = "judge"
				case "proctor":
					bestRole = "proctor"
				case "balloon_coord", "runner":
					bestRole = "balloon"
				case "broadcast_dir", "photographer":
					bestRole = "presAdmin"
				case "coach":
					bestRole = "coach"
				default:
					bestRole = "public"
				}
			}
		}
	}
	return bestRole
}
