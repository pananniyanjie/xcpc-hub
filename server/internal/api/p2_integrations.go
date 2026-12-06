package api

import (
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/xuri/excelize/v2"

	"xcpc-hub/server/internal/presws"
	"xcpc-hub/server/internal/storage"
)

// 原型 console-integrations.html：接口地址、工具账号、播控、滚榜数据、直播素材、连接日志。

var toolTypeCN = map[string]string{
	"icpc_live": "ICPC Live v3", "presentation": "Presentation Client", "resolver": "ICPC Resolver",
	"balloon_util": "Balloon Utility", "coach_view": "Coach View", "xcpc_tools": "xcpc-tools", "clics_client": "其他 CLICS 客户端",
}

func validateCIDRList(list []string) string {
	for _, c := range list {
		c = strings.TrimSpace(c)
		if c == "" {
			continue
		}
		if strings.Contains(c, "/") {
			if _, _, err := net.ParseCIDR(c); err != nil {
				return "允许来源格式不正确：" + c
			}
		} else if net.ParseIP(c) == nil {
			return "允许来源格式不正确：" + c
		}
	}
	return ""
}

func requestOrigin(r *http.Request) string {
	host := r.Host
	if host == "" {
		host = "127.0.0.1:8080"
	}
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	return scheme + "://" + host
}

// toolSnippets 生成各工具的连接配置片段。ICPC 工具（Resolver / Balloon Utility / Coach View）沿用“地址 账号 密码”的启动参数约定。
func toolSnippets(r *http.Request, cid, toolType, name, user, pass string) map[string]string {
	origin := requestOrigin(r)
	api := fmt.Sprintf("%s/api/contests/%s", origin, cid)
	ws := strings.Replace(strings.Replace(origin, "https://", "wss://", 1), "http://", "ws://", 1) + "/presentation/ws"
	out := map[string]string{}
	switch toolType {
	case "icpc_live":
		out["settings.json"] = fmt.Sprintf("{\n  \"type\": \"clics\",\n  \"url\": \"%s\",\n  \"contestId\": \"%s\"\n}", api, cid)
		out["creds.json"] = fmt.Sprintf("{\n  \"clics\": {\n    \"login\": \"%s\",\n    \"password\": \"%s\"\n  }\n}", user, pass)
	case "presentation":
		out["启动参数"] = fmt.Sprintf("# Presentation Client\n地址：%s\n账号：%s\n密码：%s\n名称：%s", ws, user, pass, name)
	case "resolver":
		out["启动参数"] = fmt.Sprintf("# ICPC Resolver\nresolver.bat %s %s %s", api, user, pass)
	case "balloon_util":
		out["启动参数"] = fmt.Sprintf("# Balloon Utility\nballoonUtil.bat %s %s %s", api, user, pass)
	case "coach_view":
		out["启动参数"] = fmt.Sprintf("# Coach View\ncoachview.bat %s %s %s", api, user, pass)
	default:
		out["接口"] = fmt.Sprintf("# 标准 CLICS 接口（HTTP Basic 认证）\nGET %s/scoreboard\n账号：%s\n密码：%s", api, user, pass)
	}
	return out
}

// handleIntegrationOverview GET /contests/{cid}/integrations/overview
func (s *Server) handleIntegrationOverview(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	origin := requestOrigin(r)
	ws := strings.Replace(strings.Replace(origin, "https://", "wss://", 1), "http://", "ws://", 1)
	out := map[string]interface{}{
		"clics_version":  "2023-06",
		"contest_url":    fmt.Sprintf("%s/api/contests/%s", origin, cid),
		"event_feed_url": fmt.Sprintf("%s/api/contests/%s/event-feed", origin, cid),
		"pres_ws_url":    ws + "/presentation/ws",
		"server_time":    s.NTP.Now().Format(time.RFC3339),
	}
	var evCnt int
	var lastEv string
	_ = s.Store.DB.QueryRow(`SELECT COUNT(*), COALESCE(MAX(created_at),'') FROM clics_events WHERE contest_id = ?`, cid).Scan(&evCnt, &lastEv)
	out["event_count"], out["last_event_at"] = evCnt, lastEv

	clients := []map[string]interface{}{}
	for _, c := range s.PresHub.ListDisplayClients() {
		clients = append(clients, map[string]interface{}{
			"uid": c.UIDHex, "name": c.Name, "user": c.User, "presentation": c.Presentation,
			"width": c.Width, "height": c.Height, "version": c.Version,
		})
	}
	out["pres_clients"] = clients
	out["pres_admins"] = s.PresHub.AdminCount()
	out["presets"] = presets()

	accounts := []map[string]interface{}{}
	tools := map[string]map[string]interface{}{}
	rows, err := s.Store.DB.Query(`SELECT id, tool_type, name, username, role_scope, allowed_cidrs, verified, expires_at, last_connected_at, created_at, COALESCE(disabled,0)
		FROM tool_accounts WHERE contest_id = ? ORDER BY created_at DESC`, cid)
	if err == nil {
		now := time.Now()
		for rows.Next() {
			var id, tt, name, un, rs, cidrs, exp, lc, cat string
			var ver, dis int
			if rows.Scan(&id, &tt, &name, &un, &rs, &cidrs, &ver, &exp, &lc, &cat, &dis) != nil {
				continue
			}
			recent := false
			if t, e := time.Parse(time.RFC3339, lc); e == nil && now.Sub(t) < 2*time.Minute {
				recent = true
			}
			expired := exp != "" && exp <= now.Format(time.RFC3339)
			accounts = append(accounts, map[string]interface{}{
				"id": id, "tool_type": tt, "name": name, "username": un, "role_scope": rs,
				"allowed_cidrs": parseJSONStringSlice(cidrs), "verified": ver == 1, "expires_at": exp,
				"last_connected_at": lc, "created_at": cat, "disabled": dis == 1, "expired": expired, "recent": recent,
			})
			t := tools[tt]
			if t == nil {
				t = map[string]interface{}{"accounts": 0, "recent": 0, "verified": false, "last_connected_at": ""}
				tools[tt] = t
			}
			t["accounts"] = t["accounts"].(int) + 1
			if recent {
				t["recent"] = t["recent"].(int) + 1
			}
			if ver == 1 {
				t["verified"] = true
			}
			if lc > t["last_connected_at"].(string) {
				t["last_connected_at"] = lc
			}
		}
		rows.Close()
	}
	out["accounts"], out["tools"] = accounts, tools

	// 桌面画面：已排座队伍中，考试机在线且有画面流的数量（随 CLICS teams.desktop 输出）
	var assigned, desktop int
	_ = s.Store.DB.QueryRow(`SELECT COUNT(DISTINCT sa.team_id) FROM seat_assignments sa WHERE sa.contest_id = ?`, cid).Scan(&assigned)
	_ = s.Store.DB.QueryRow(`SELECT COUNT(DISTINCT sa.team_id) FROM seat_assignments sa JOIN devices d ON d.seat_id = sa.seat_id
		WHERE sa.contest_id = ? AND d.status = 'online' AND COALESCE(d.hls_stream_url,'') != ''`, cid).Scan(&desktop)
	out["desktop"] = map[string]int{"assigned": assigned, "available": desktop}
	respondJSON(w, http.StatusOK, out)
}

func presets() []map[string]string { return presws.Presets() }

// handleUpdateToolAccount PUT /contests/{cid}/integrations/accounts/{aid}
func (s *Server) handleUpdateToolAccount(w http.ResponseWriter, r *http.Request) {
	cid, aid := r.PathValue("cid"), r.PathValue("aid")
	var req struct {
		Name         *string   `json:"name"`
		AllowedCIDRs *[]string `json:"allowed_cidrs"`
		ExpiresAt    *string   `json:"expires_at"`
		Verified     *bool     `json:"verified"`
		Disabled     *bool     `json:"disabled"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "请求格式不正确"})
		return
	}
	var name string
	if s.Store.DB.QueryRow(`SELECT name FROM tool_accounts WHERE id = ? AND contest_id = ?`, aid, cid).Scan(&name) != nil {
		respondJSON(w, http.StatusNotFound, map[string]string{"error": "账号不存在"})
		return
	}
	changes := []string{}
	if req.Name != nil && strings.TrimSpace(*req.Name) != "" {
		_, _ = s.Store.DB.Exec(`UPDATE tool_accounts SET name = ? WHERE id = ?`, strings.TrimSpace(*req.Name), aid)
		changes = append(changes, "名称")
	}
	if req.AllowedCIDRs != nil {
		if msg := validateCIDRList(*req.AllowedCIDRs); msg != "" {
			respondJSON(w, http.StatusBadRequest, map[string]string{"error": msg})
			return
		}
		b, _ := json.Marshal(*req.AllowedCIDRs)
		_, _ = s.Store.DB.Exec(`UPDATE tool_accounts SET allowed_cidrs = ? WHERE id = ?`, string(b), aid)
		changes = append(changes, "允许来源")
	}
	if req.ExpiresAt != nil {
		exp := ""
		if *req.ExpiresAt != "" {
			t, err := time.Parse(time.RFC3339, *req.ExpiresAt)
			if err != nil {
				respondJSON(w, http.StatusBadRequest, map[string]string{"error": "有效期格式不正确"})
				return
			}
			exp = t.Format(time.RFC3339)
		}
		_, _ = s.Store.DB.Exec(`UPDATE tool_accounts SET expires_at = ? WHERE id = ?`, exp, aid)
		changes = append(changes, "有效期")
	}
	if req.Verified != nil {
		_, _ = s.Store.DB.Exec(`UPDATE tool_accounts SET verified = ? WHERE id = ?`, boolInt(*req.Verified), aid)
		changes = append(changes, "联调状态")
	}
	if req.Disabled != nil {
		_, _ = s.Store.DB.Exec(`UPDATE tool_accounts SET disabled = ? WHERE id = ?`, boolInt(*req.Disabled), aid)
		if *req.Disabled {
			changes = append(changes, "停用")
		} else {
			changes = append(changes, "启用")
		}
	}
	s.auditFromReq(r, cid, "修改外部工具账号", "tool_account", aid, name+"："+strings.Join(changes, "、"), "medium")
	respondJSON(w, http.StatusOK, map[string]bool{"updated": true})
}

// handleResetToolAccount POST /contests/{cid}/integrations/accounts/{aid}/reset —— 重置密码与令牌，旧凭据立即失效。
func (s *Server) handleResetToolAccount(w http.ResponseWriter, r *http.Request) {
	cid, aid := r.PathValue("cid"), r.PathValue("aid")
	var tt, name, uname string
	if s.Store.DB.QueryRow(`SELECT tool_type, name, username FROM tool_accounts WHERE id = ? AND contest_id = ?`, aid, cid).Scan(&tt, &name, &uname) != nil {
		respondJSON(w, http.StatusNotFound, map[string]string{"error": "账号不存在"})
		return
	}
	pass := generateReadablePassword(12)
	tok := storage.GenerateSecureToken()
	_, _ = s.Store.DB.Exec(`UPDATE tool_accounts SET password_hash = ?, api_token = ? WHERE id = ?`, storage.HashPassword(pass), tok, aid)
	s.auditFromReq(r, cid, "重置外部工具账号密码", "tool_account", aid, name, "high")
	respondJSON(w, http.StatusOK, map[string]interface{}{
		"id": aid, "username": uname, "password_once": pass, "token_once": tok,
		"snippets": toolSnippets(r, cid, tt, name, uname, pass),
	})
}

// handleIntegrationLogs GET /contests/{cid}/integrations/logs
func (s *Server) handleIntegrationLogs(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	rows, err := s.Store.DB.Query(`SELECT id, tool_type, account_name, event_kind, ip_addr, detail, created_at FROM integration_logs WHERE contest_id = ? ORDER BY created_at DESC, id DESC LIMIT 300`, cid)
	out := []map[string]interface{}{}
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var id, tt, an, kind, ip, detail, at string
			if rows.Scan(&id, &tt, &an, &kind, &ip, &detail, &at) == nil {
				out = append(out, map[string]interface{}{
					"id": id, "tool_type": tt, "tool_name": toolTypeCN[tt], "account_name": an, "event_kind": kind,
					"ip_addr": ip, "detail": detail, "created_at": at,
				})
			}
		}
	}
	respondJSON(w, http.StatusOK, out)
}

// handlePresentationPush POST /contests/{cid}/integrations/presentation {uids, presentation}
func (s *Server) handlePresentationPush(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	var req struct {
		UIDs         []string `json:"uids"`
		Presentation string   `json:"presentation"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || len(req.UIDs) == 0 {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "请先选择展示客户端"})
		return
	}
	valid := false
	presName := req.Presentation
	for _, p := range presets() {
		if p["id"] == req.Presentation {
			valid, presName = true, p["name"]
		}
	}
	if !valid {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "不支持的展示内容"})
		return
	}
	uids := []uint32{}
	for _, h := range req.UIDs {
		if v, err := strconv.ParseUint(h, 16, 32); err == nil {
			uids = append(uids, uint32(v))
		}
	}
	n := s.PresHub.SetProperties(uids, map[string]string{"presentation": req.Presentation})
	s.auditFromReq(r, cid, "播控推送", "presentation", req.Presentation, fmt.Sprintf("%s → %d 个客户端", presName, n), "low")
	respondJSON(w, http.StatusOK, map[string]int{"updated_clients": n})
}

// handleCommentaryPack GET /contests/{cid}/integrations/commentary-pack —— 解说资料包（Excel）：队伍、学校、队员、机位。
func (s *Server) handleCommentaryPack(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	f := excelize.NewFile()
	defer f.Close()
	sheet := "队伍"
	f.SetSheetName("Sheet1", sheet)
	head := []interface{}{"队伍编号", "队名", "学校", "学校英文名", "队员", "教练", "机位", "标签"}
	_ = f.SetSheetRow(sheet, "A1", &head)
	rows, err := s.Store.DB.Query(`SELECT t.id, t.icpc_id, t.name, COALESCE(o.formal_name, o.name, t.department_name, ''), COALESCE(o.name_en,''), COALESCE(t.coach_name,''),
			COALESCE(st.seat_code,''), t.is_star, t.is_girl_team, t.is_freshman
		FROM teams t
		LEFT JOIN organizations o ON o.contest_id = t.contest_id AND o.id = t.org_id
		LEFT JOIN seat_assignments sa ON sa.contest_id = t.contest_id AND sa.team_id = t.id
		LEFT JOIN seats st ON st.id = sa.seat_id
		WHERE t.contest_id = ? AND t.hidden = 0 ORDER BY t.icpc_id, t.id`, cid)
	if err != nil {
		respondJSON(w, http.StatusInternalServerError, map[string]string{"error": "读取队伍失败"})
		return
	}
	type rec struct {
		id   string
		cols []interface{}
	}
	list := []rec{}
	for rows.Next() {
		var id, icpc, name, org, orgEn, coach, seat string
		var star, girl, fresh int
		if rows.Scan(&id, &icpc, &name, &org, &orgEn, &coach, &seat, &star, &girl, &fresh) != nil {
			continue
		}
		tags := []string{}
		if star == 1 {
			tags = append(tags, "打星")
		}
		if girl == 1 {
			tags = append(tags, "女队")
		}
		if fresh == 1 {
			tags = append(tags, "新生")
		}
		label := icpc
		if label == "" {
			label = id
		}
		list = append(list, rec{id, []interface{}{label, name, org, orgEn, "", coach, seat, strings.Join(tags, "、")}})
	}
	rows.Close()
	for i, t := range list {
		members := []string{}
		if mr, err := s.Store.DB.Query(`SELECT name FROM persons WHERE contest_id = ? AND team_id = ? AND role != 'coach' ORDER BY id`, cid, t.id); err == nil {
			for mr.Next() {
				var n string
				if mr.Scan(&n) == nil {
					members = append(members, n)
				}
			}
			mr.Close()
		}
		t.cols[4] = strings.Join(members, "、")
		cell, _ := excelize.CoordinatesToCellName(1, i+2)
		_ = f.SetSheetRow(sheet, cell, &t.cols)
	}
	_ = f.SetColWidth(sheet, "A", "H", 18)
	s.auditFromReq(r, cid, "下载解说资料包", "contest", cid, fmt.Sprintf("%d 支队伍", len(list)), "low")
	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	w.Header().Set("Content-Disposition", `attachment; filename="commentary.xlsx"`)
	_ = f.Write(w)
}
