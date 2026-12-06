package storage

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"slices"
	"strings"
	"time"
)

type BuiltinRoleSpec struct {
	ID          string
	Code        string
	Name        string
	Description string
	Priority    int
	DefaultHome string
	Permissions []string
}

var AllPermissionDefinitions = []struct {
	Resource string `json:"resource"`
	Code     string `json:"code"`
	Name     string `json:"name"`
}{
	{"赛事", "contest.view", "查看赛事"},
	{"赛事", "contest.edit", "编辑赛事设置"},
	{"赛事", "contest.create", "创建赛事"},
	{"赛程", "schedule.view", "查看赛程"},
	{"赛程", "schedule.control", "推进阶段"},
	{"赛程", "schedule.emergency", "全场暂停与恢复"},
	{"广播", "broadcast.send.room", "向负责机房广播"},
	{"广播", "broadcast.send.all", "全场广播"},
	{"队伍", "team.view", "查看队伍"},
	{"队伍", "team.edit", "编辑队伍与学校"},
	{"队伍", "team.import", "导入队伍"},
	{"队伍", "team.approve", "审核报名"},
	{"队伍档案", "dossier.view", "查看队伍档案"},
	{"队伍档案", "dossier.video", "查看画面与回放"},
	{"机房", "room.view", "查看机房"},
	{"机房", "room.edit", "编辑平面图"},
	{"机房", "seat.assign", "排座"},
	{"机房", "seat.swap", "换座"},
	{"监考", "proctor.wall", "机位墙"},
	{"监考", "proctor.live", "实时画面"},
	{"监考", "proctor.checkin", "检录放行"},
	{"告警", "alert.view", "查看告警"},
	{"告警", "alert.triage", "初判（关注、忽略）"},
	{"告警", "alert.verdict", "终判（确认违规）"},
	{"工单", "ticket.view", "查看工单"},
	{"工单", "ticket.handle", "接单与办结"},
	{"设备", "device.view", "查看设备"},
	{"设备", "device.command.basic", "下发常规指令"},
	{"设备", "device.command.danger", "下发高危指令（重启、关机、解绑）"},
	{"策略", "policy.view", "查看考试端策略"},
	{"策略", "policy.edit", "编辑考试端策略"},
	{"气球", "balloon.view", "查看气球任务"},
	{"气球", "balloon.deliver", "领取与核销气球"},
	{"气球", "balloon.manage", "打印站与模板管理"},
	{"打印", "print.view", "查看打印队列"},
	{"打印", "print.manage", "管理打印队列"},
	{"摄影", "photo.upload", "上传现场照片"},
	{"摄影", "photo.review", "审核照片、选主图、管理相册"},
	{"档案", "archive.publish", "发布竞赛档案、处理撤图申请"},
	{"外部工具", "integration.manage", "管理转播与外部工具账号、网页播控"},
	{"播控", "screen.control", "切换大屏场景、滚榜、颁奖"},
	{"评奖", "award.view", "查看评奖"},
	{"评奖", "award.edit", "编辑评奖"},
	{"评奖", "award.publish", "发布评奖"},
	{"评奖", "cert.issue", "签发与作废证书"},
	{"导出", "export.data", "导出数据"},
	{"账号", "account.view", "查看账号与角色"},
	{"账号", "account.edit", "管理账号与角色"},
	{"系统", "system.view", "查看系统状态"},
	{"系统", "system.edit", "编辑系统设置"},
	{"系统", "audit.view", "查看操作日志"},
	{"系统", "distribution.manage", "客户端分发管理"},
	{"教练", "coach.view", "教练视图"},
	{"教练", "coach.live", "教练查看画面"},
	{"总览", "overview.view", "只读总览"},
}

var BuiltinRoles = []BuiltinRoleSpec{
	{
		ID: "role_sys_admin", Code: "sys_admin", Name: "系统管理员",
		Description: "全局管理账号、系统设置、客户端分发、审计及全部赛事权限",
		Priority:    10, DefaultHome: "/console",
		Permissions: []string{"*"},
	},
	{
		ID: "role_director", Code: "director", Name: "赛事主管",
		Description: "赛事配置、赛程推进、全场广播、最终裁定、评奖与证书发布",
		Priority:    20, DefaultHome: "/console",
		Permissions: []string{
			"overview.view", "contest.view", "contest.edit", "contest.create",
			"schedule.view", "schedule.control", "schedule.emergency",
			"broadcast.send.room", "broadcast.send.all",
			"team.view", "team.edit", "team.import", "team.approve",
			"dossier.view", "dossier.video",
			"room.view", "room.edit", "seat.assign", "seat.swap",
			"proctor.wall", "proctor.live", "proctor.checkin",
			"alert.view", "alert.triage", "alert.verdict",
			"ticket.view", "ticket.handle",
			"device.view", "device.command.basic",
			"policy.view", "policy.edit",
			"balloon.view", "balloon.deliver", "balloon.manage",
			"print.view", "print.manage",
			"photo.upload", "photo.review", "archive.publish",
			"integration.manage", "screen.control",
			"award.view", "award.edit", "award.publish", "cert.issue",
			"export.data", "audit.view", "system.view",
		},
	},
	{
		ID: "role_tech_support", Code: "tech_support", Name: "技术支持",
		Description: "设备管理、远程指令、机房编辑、考试端策略与热换座",
		Priority:    30, DefaultHome: "/console/devices",
		Permissions: []string{
			"overview.view", "contest.view", "schedule.view",
			"broadcast.send.room",
			"team.view", "dossier.view", "dossier.video",
			"room.view", "room.edit", "seat.assign", "seat.swap",
			"proctor.wall", "proctor.live",
			"alert.view", "alert.triage",
			"ticket.view", "ticket.handle",
			"device.view", "device.command.basic", "device.command.danger",
			"policy.view", "policy.edit",
			"integration.manage", "distribution.manage", "system.view",
		},
	},
	{
		ID: "role_judge", Code: "judge", Name: "纪律裁判",
		Description: "队伍档案、行为时间线回放、告警终判（确认违规）",
		Priority:    40, DefaultHome: "/console/alerts",
		Permissions: []string{
			"overview.view", "contest.view", "schedule.view",
			"team.view", "dossier.view", "dossier.video",
			"proctor.wall", "proctor.live",
			"alert.view", "alert.triage", "alert.verdict",
			"ticket.view", "export.data",
		},
	},
	{
		ID: "role_proctor", Code: "proctor", Name: "监考员",
		Description: "负责机房机位墙巡视、4 路实时画面、求助工单、告警初判与检录放行",
		Priority:    50, DefaultHome: "/console/proctor",
		Permissions: []string{
			"overview.view", "contest.view", "schedule.view",
			"broadcast.send.room",
			"team.view", "dossier.view", "dossier.video",
			"room.view", "seat.swap",
			"proctor.wall", "proctor.live", "proctor.checkin",
			"alert.view", "alert.triage",
			"ticket.view", "ticket.handle",
			"device.view", "device.command.basic",
		},
	},
	{
		ID: "role_registrar", Code: "registrar", Name: "赛务专员",
		Description: "队伍与报名审核、学校单位维护、排座、物料打印与签到",
		Priority:    60, DefaultHome: "/console/teams",
		Permissions: []string{
			"overview.view", "contest.view",
			"team.view", "team.edit", "team.import", "team.approve",
			"room.view", "room.edit", "seat.assign",
			"export.data",
		},
	},
	{
		ID: "role_balloon_coord", Code: "balloon_coord", Name: "气球协调员",
		Description: "气球派送总览、打印站启停、小票模板、代码打印队列与任务改派",
		Priority:    70, DefaultHome: "/console/balloons",
		Permissions: []string{
			"overview.view", "contest.view", "room.view",
			"balloon.view", "balloon.deliver", "balloon.manage",
			"print.view", "print.manage", "export.data",
		},
	},
	{
		ID: "role_broadcast_dir", Code: "broadcast_dir", Name: "播控导演",
		Description: "大屏场景切换、滚榜、颁奖控制、照片审核与外部转播工具播控",
		Priority:    80, DefaultHome: "/console/ceremony",
		Permissions: []string{
			"overview.view", "contest.view",
			"photo.upload", "photo.review",
			"integration.manage", "screen.control",
			"award.view",
		},
	},
	{
		ID: "role_observer", Code: "observer", Name: "观察员",
		Description: "只读查看赛况总览与大屏",
		Priority:    90, DefaultHome: "/console",
		Permissions: []string{"overview.view", "contest.view", "schedule.view"},
	},
	{
		ID: "role_photographer", Code: "photographer", Name: "摄影师",
		Description: "查看冲奖拍摄清单并在移动端拍照上传",
		Priority:    100, DefaultHome: "/m/photo",
		Permissions: []string{"contest.view", "photo.upload"},
	},
	{
		ID: "role_runner", Code: "runner", Name: "派送志愿者",
		Description: "移动端扫码领取气球或打印任务、机位导航与送达核销",
		Priority:    110, DefaultHome: "/m/runner",
		Permissions: []string{"contest.view", "room.view", "balloon.view", "balloon.deliver", "print.view"},
	},
	{
		ID: "role_coach", Code: "coach", Name: "教练",
		Description: "查看指导队伍的检录、成绩与现场照片；主办方开放时查看指导队伍画面",
		Priority:    120, DefaultHome: "/m/coach",
		Permissions: []string{"contest.view", "coach.view", "coach.live"},
	},
}

type permissionBinding struct {
	permissions, rooms, orgs, teams []string
	contest                         string
}

type ResolvedSubject struct {
	bindings    []permissionBinding
	UserID      string          `json:"user_id"`
	Username    string          `json:"username"`
	DisplayName string          `json:"display_name"`
	LegacyRole  string          `json:"legacy_role"`
	RoleCodes   []string        `json:"role_codes"`
	RoleNames   []string        `json:"role_names"`
	Permissions []string        `json:"permissions"`
	RoomScopes  []string        `json:"room_scopes"`
	OrgScopes   []string        `json:"org_scopes"`
	TeamScopes  []string        `json:"team_scopes"`
	DefaultHome string          `json:"default_home"`
	HasWildcard bool            `json:"has_wildcard"`
	PermSet     map[string]bool `json:"-"`
}

func NewToolSubject(username, role, contest string, perms []string) *ResolvedSubject {
	pset := map[string]bool{}
	for _, p := range perms {
		pset[p] = true
	}
	return &ResolvedSubject{UserID: "tool_" + username, Username: username, DisplayName: username, LegacyRole: role, RoleCodes: []string{role}, RoleNames: []string{"外部工具账号"}, Permissions: perms, PermSet: pset, DefaultHome: "/console", bindings: []permissionBinding{{permissions: perms, contest: contest}}}
}

func (rs *ResolvedSubject) HasPerm(code string) bool {
	if rs == nil {
		return false
	}
	if rs.HasWildcard || rs.PermSet["*"] || rs.PermSet[code] {
		return true
	}
	parts := strings.Split(code, ".")
	if len(parts) >= 2 && rs.PermSet[parts[0]+".*"] {
		return true
	}
	return false
}

// AllowsTarget requires one binding to cover the permission and every target dimension.
func (rs *ResolvedSubject) AllowsTarget(perm, contest, room, org, team string) bool {
	return rs.matchesTarget(perm, contest, room, org, team, nil)
}

// GuidesTeam requires a stable coach account link or an explicit team in the same binding.
func (rs *ResolvedSubject) GuidesTeam(perm, contest, room, org, team, coachID string) bool {
	return rs.matchesTarget(perm, contest, room, org, team, func(b permissionBinding) bool {
		return (coachID != "" && coachID == rs.UserID) || slices.Contains(b.teams, team)
	})
}

// ViewsCoachOrg checks the explicit organization assignment used by the optional school roster.
func (rs *ResolvedSubject) ViewsCoachOrg(contest, room, org, team string) bool {
	return org != "" && rs.matchesTarget("coach.view", contest, room, org, team, func(b permissionBinding) bool {
		return slices.Contains(b.orgs, org)
	})
}

func (rs *ResolvedSubject) matchesTarget(perm, contest, room, org, team string, relation func(permissionBinding) bool) bool {
	if rs == nil {
		return false
	}
	module, _, _ := strings.Cut(perm, ".")
	matches := func(scope []string, value string) bool {
		return len(scope) == 0 || slices.Contains(scope, "*") || (value != "" && slices.Contains(scope, value))
	}
	for _, b := range rs.bindings {
		if b.contest != "" && b.contest != "*" && b.contest != contest {
			continue
		}
		if !slices.Contains(b.permissions, perm) && !slices.Contains(b.permissions, "*") && !slices.Contains(b.permissions, module+".*") {
			continue
		}
		if matches(b.rooms, room) && matches(b.orgs, org) && matches(b.teams, team) && (relation == nil || relation(b)) {
			return true
		}
	}
	return false
}

func (rs *ResolvedSubject) AllowsRoom(roomID string) bool {
	if roomID == "" || rs == nil || rs.HasWildcard || len(rs.RoomScopes) == 0 {
		return true
	}
	for _, r := range rs.RoomScopes {
		if r == "*" || r == roomID {
			return true
		}
	}
	return false
}

func (rs *ResolvedSubject) AllowsOrg(orgID string) bool {
	if orgID == "" || rs == nil || rs.HasWildcard || len(rs.OrgScopes) == 0 {
		return true
	}
	for _, o := range rs.OrgScopes {
		if o == "*" || o == orgID {
			return true
		}
	}
	return false
}

func (rs *ResolvedSubject) AllowsTeam(teamID string) bool {
	if teamID == "" || rs == nil || rs.HasWildcard || len(rs.TeamScopes) == 0 {
		return true
	}
	for _, t := range rs.TeamScopes {
		if t == "*" || t == teamID {
			return true
		}
	}
	return false
}

func (s *Store) seedBuiltinRolesAndMigrateUsers() error {
	now := time.Now().Format(time.RFC3339)
	for _, r := range BuiltinRoles {
		permsJSON, _ := json.Marshal(r.Permissions)
		q := TranslateQueryForDriver(s.Driver, `
			INSERT OR IGNORE INTO roles (id, code, name, description, is_builtin, permissions, priority, default_home, created_at)
			VALUES (?, ?, ?, ?, 1, ?, ?, ?, ?)
		`)
		if _, err := s.DB.Exec(q, r.ID, r.Code, r.Name, r.Description, string(permsJSON), r.Priority, r.DefaultHome, now); err != nil {
			return err
		}
		// Keep builtin permissions up to date on upgrade
		_, _ = s.DB.Exec(TranslateQueryForDriver(s.Driver, `
			UPDATE roles SET name = ?, description = ?, permissions = ?, priority = ?, default_home = ? WHERE id = ? AND is_builtin = 1
		`), r.Name, r.Description, string(permsJSON), r.Priority, r.DefaultHome, r.ID)
	}

	// Migrate existing portal_users without role bindings (02 §5 & F-AC-05)
	rows, err := s.DB.Query(`
		SELECT id, role, COALESCE(contest_id,''), COALESCE(org_id,''), COALESCE(team_id,''), COALESCE(room_scopes,'[]')
		FROM portal_users
	`)
	if err != nil {
		return nil
	}
	type uRow struct {
		id, role, cid, orgID, teamID, rooms string
	}
	var users []uRow
	for rows.Next() {
		var u uRow
		if rows.Scan(&u.id, &u.role, &u.cid, &u.orgID, &u.teamID, &u.rooms) == nil {
			users = append(users, u)
		}
	}
	rows.Close()

	for _, u := range users {
		var cnt int
		_ = s.DB.QueryRow(TranslateQueryForDriver(s.Driver, `SELECT COUNT(*) FROM user_role_bindings WHERE user_id = ?`), u.id).Scan(&cnt)
		if cnt > 0 {
			continue
		}
		roleIDs := mapLegacyRoleToRoleIDs(u.role)
		if len(roleIDs) == 0 {
			continue
		}
		orgJSON := "[]"
		if u.orgID != "" {
			b, _ := json.Marshal([]string{u.orgID})
			orgJSON = string(b)
		}
		teamJSON := "[]"
		if u.teamID != "" {
			b, _ := json.Marshal([]string{u.teamID})
			teamJSON = string(b)
		}
		roomsJSON := u.rooms
		if roomsJSON == "" {
			roomsJSON = "[]"
		}
		for _, rid := range roleIDs {
			bid := "urb_" + u.id + "_" + rid
			_, _ = s.DB.Exec(TranslateQueryForDriver(s.Driver, `
				INSERT OR IGNORE INTO user_role_bindings (id, user_id, role_id, contest_id, room_ids, org_ids, team_ids, created_by, created_at)
				VALUES (?, ?, ?, ?, ?, ?, ?, 'migration', ?)
			`), bid, u.id, rid, u.cid, roomsJSON, orgJSON, teamJSON, now)
		}
	}
	return nil
}

func mapLegacyRoleToRoleIDs(legacy string) []string {
	switch legacy {
	case "admin":
		return []string{"role_sys_admin"}
	case "staff":
		return []string{"role_director"}
	case "proctor":
		return []string{"role_proctor"}
	case "judge":
		return []string{"role_judge"}
	case "coach":
		return []string{"role_coach"}
	case "balloon":
		return []string{"role_balloon_coord", "role_runner"}
	case "presAdmin":
		return []string{"role_broadcast_dir", "role_photographer"}
	case "presentation", "analyst":
		return []string{"role_observer"}
	default:
		return nil
	}
}

func (s *Store) ResolveSubject(username, contestID string) *ResolvedSubject {
	if username == "" || username == "anonymous" {
		return nil
	}
	var uid, legacyRole, dname, uOrg, uTeam, uRooms, customHome, status string
	err := s.DB.QueryRow(TranslateQueryForDriver(s.Driver, `
		SELECT id, role, COALESCE(display_name,''), COALESCE(org_id,''), COALESCE(team_id,''),
		       COALESCE(room_scopes,'[]'), COALESCE(default_home,''), COALESCE(status,'active')
		FROM portal_users WHERE username = ?
	`), username).Scan(&uid, &legacyRole, &dname, &uOrg, &uTeam, &uRooms, &customHome, &status)
	if err != nil || status == "disabled" {
		return nil
	}

	subj := &ResolvedSubject{
		UserID:      uid,
		Username:    username,
		DisplayName: dname,
		LegacyRole:  legacyRole,
		DefaultHome: "/console",
		PermSet:     make(map[string]bool),
	}
	if subj.DisplayName == "" {
		subj.DisplayName = username
	}

	rows, err := s.DB.Query(TranslateQueryForDriver(s.Driver, `
		SELECT r.code, r.name, r.permissions, r.priority, r.default_home,
		       b.contest_id, b.room_ids, b.org_ids, b.team_ids
		FROM user_role_bindings b
		JOIN roles r ON r.id = b.role_id
		WHERE b.user_id = ?
		ORDER BY r.priority ASC
	`), uid)

	boundCount := 0
	bestPrio := 999999
	roomSet := map[string]bool{}
	orgSet := map[string]bool{}
	teamSet := map[string]bool{}
	unrestrictedRoom := false
	unrestrictedOrg := false
	unrestrictedTeam := false

	if err == nil {
		for rows.Next() {
			var code, rname, permsRaw, rhome, bCid, bRooms, bOrgs, bTeams string
			var prio int
			if rows.Scan(&code, &rname, &permsRaw, &prio, &rhome, &bCid, &bRooms, &bOrgs, &bTeams) != nil {
				continue
			}
			if bCid != "" && bCid != "*" && contestID != "" && bCid != contestID {
				continue
			}
			boundCount++
			subj.RoleCodes = appendUnique(subj.RoleCodes, code)
			subj.RoleNames = appendUnique(subj.RoleNames, rname)
			if prio < bestPrio {
				bestPrio = prio
				subj.DefaultHome = rhome
			}
			var pList []string
			_ = json.Unmarshal([]byte(permsRaw), &pList)
			for _, p := range pList {
				if p == "*" {
					subj.HasWildcard = true
				}
				subj.PermSet[p] = true
			}
			var rList []string
			roomErr := json.Unmarshal([]byte(bRooms), &rList)
			if len(rList) == 0 {
				unrestrictedRoom = true
			} else {
				for _, x := range rList {
					roomSet[x] = true
				}
			}
			var oList []string
			orgErr := json.Unmarshal([]byte(bOrgs), &oList)
			if len(oList) == 0 {
				unrestrictedOrg = true
			} else {
				for _, x := range oList {
					orgSet[x] = true
				}
			}
			var tList []string
			teamErr := json.Unmarshal([]byte(bTeams), &tList)
			if roomErr == nil && orgErr == nil && teamErr == nil {
				subj.bindings = append(subj.bindings, permissionBinding{pList, rList, oList, tList, bCid})
			}
			if len(tList) == 0 {
				unrestrictedTeam = true
			} else {
				for _, x := range tList {
					teamSet[x] = true
				}
			}
		}
		rows.Close()
	}

	if customHome != "" {
		subj.DefaultHome = customHome
	}
	for p := range subj.PermSet {
		subj.Permissions = append(subj.Permissions, p)
	}
	if !unrestrictedRoom {
		for r := range roomSet {
			subj.RoomScopes = append(subj.RoomScopes, r)
		}
	}
	if !unrestrictedOrg {
		for o := range orgSet {
			subj.OrgScopes = append(subj.OrgScopes, o)
		}
	}
	if !unrestrictedTeam {
		for t := range teamSet {
			subj.TeamScopes = append(subj.TeamScopes, t)
		}
	}
	return subj
}

func (s *Store) RecordAudit(contestID, actorUsername, actorName, actorRoles, action, targetType, targetID, detail, riskLevel, ipAddr string) {
	s.RecordAuditResult(contestID, actorUsername, actorName, actorRoles, action, targetType, targetID, detail, riskLevel, ipAddr, "ok")
}

// RecordAuditResult 同 RecordAudit，result 为 ok 或 denied（越权被拒绝）。
func (s *Store) RecordAuditResult(contestID, actorUsername, actorName, actorRoles, action, targetType, targetID, detail, riskLevel, ipAddr, result string) {
	_ = s.SaveAuditResult("", contestID, actorUsername, actorName, actorRoles, action, targetType, targetID, detail, riskLevel, ipAddr, result)
}

// SaveAuditResult accepts a stable ID when the same observation may be delivered again.
func (s *Store) SaveAuditResult(id, contestID, actorUsername, actorName, actorRoles, action, targetType, targetID, detail, riskLevel, ipAddr, result string) error {
	insert := "INSERT OR IGNORE INTO"
	if id == "" {
		b := make([]byte, 8)
		_, _ = rand.Read(b)
		id = "aud_" + hex.EncodeToString(b)
		insert = "INSERT INTO"
	}
	if riskLevel == "" {
		riskLevel = "low"
	}
	now := time.Now().Format(time.RFC3339)
	_, err := s.DB.Exec(TranslateQueryForDriver(s.Driver, insert+` audit_logs (id, contest_id, actor_username, actor_name, actor_roles, action, target_type, target_id, detail, risk_level, ip_addr, created_at, result)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`), id, contestID, actorUsername, actorName, actorRoles, action, targetType, targetID, detail, riskLevel, ipAddr, now, result)
	return err
}

func appendUnique(slice []string, item string) []string {
	for _, s := range slice {
		if s == item {
			return slice
		}
	}
	return append(slice, item)
}

// NarrowTo 返回只保留“授予 perms 中任一权限、且属于 contest 的绑定”时的范围（B-08）。
// 多角色账号的机房 / 院校 / 队伍范围不再合并成一个集合：监考员（302）+ 摄影师的账号，
// 在监考接口上只有 302 的范围；摄影师角色的“不限机房”不会扩大监考范围。
func (rs *ResolvedSubject) NarrowTo(perms []string, contest string) *ResolvedSubject {
	if rs == nil || len(rs.bindings) == 0 {
		return rs
	}
	grants := func(b permissionBinding) bool {
		for _, p := range perms {
			module, _, _ := strings.Cut(p, ".")
			if slices.Contains(b.permissions, p) || slices.Contains(b.permissions, "*") || slices.Contains(b.permissions, module+".*") {
				return true
			}
		}
		return false
	}
	out := *rs
	out.RoomScopes, out.OrgScopes, out.TeamScopes = nil, nil, nil
	var anyRel, freeRoom, freeOrg, freeTeam bool
	rooms, orgs, teams := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, b := range rs.bindings {
		if contest != "" && b.contest != "" && b.contest != "*" && b.contest != contest {
			continue
		}
		if !grants(b) {
			continue
		}
		anyRel = true
		collect := func(src []string, set map[string]bool, free *bool) {
			if len(src) == 0 || slices.Contains(src, "*") {
				*free = true
			}
			for _, x := range src {
				set[x] = true
			}
		}
		collect(b.rooms, rooms, &freeRoom)
		collect(b.orgs, orgs, &freeOrg)
		collect(b.teams, teams, &freeTeam)
	}
	if !anyRel {
		return rs
	}
	if !freeRoom {
		for x := range rooms {
			out.RoomScopes = append(out.RoomScopes, x)
		}
	}
	if !freeOrg {
		for x := range orgs {
			out.OrgScopes = append(out.OrgScopes, x)
		}
	}
	if !freeTeam {
		for x := range teams {
			out.TeamScopes = append(out.TeamScopes, x)
		}
	}
	return &out
}
