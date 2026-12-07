package api

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"xcpc-hub/server/internal/bus"
	"xcpc-hub/server/internal/cds"
)

// 原型 console-screens.html（大屏播控）：屏组按赛程阶段自动执行节目单；导播预览后“切出”进入手动，可一键回到自动。
// 当前播放项由服务端按“阶段 + 墙上时钟”计算，同一屏组的大屏无需互相通信即可同步轮播；大屏通过轮询拿到结果。
// 优先级：紧急广播 > 插播 > 手动切出 > 节目单。公开屏组不能显示内部内容（目前只有“指挥大屏”属于内部内容）。

type rdItem struct {
	Scene   string `json:"scene"`
	AssetID string `json:"asset_id,omitempty"`
	Dur     int    `json:"dur"` // 秒；0 表示持续（单项）或视频播完
}

type screenGroup struct {
	ID          string              `json:"id"`
	Name        string              `json:"name"`
	Visibility  string              `json:"visibility"`
	Mode        string              `json:"mode"`
	ManualScene string              `json:"manual_scene"`
	ManualAsset string              `json:"manual_asset"`
	Paused      bool                `json:"paused"`
	PausedIdx   int                 `json:"paused_idx"`
	RotEpoch    int64               `json:"-"`
	Rundown     map[string][]rdItem `json:"rundown"`
	Events      map[string]bool     `json:"events"`
	Insert      map[string]any      `json:"insert"`
	SortOrder   int                 `json:"sort_order"`
	DataSource  string              `json:"data_source"` // 空=全部 | group:<分组值> | scope:<范围>
	EventCalc   string              `json:"event_calc"`  // separate 在筛选范围内单独计算 | merged 全部队伍合并计算
	ThemeStyle  string              `json:"theme_style"` // classic | icpc_live
	Replay      map[string]any      `json:"replay,omitempty"`
}

type screenAsset struct {
	ID          string `json:"id"`
	Kind        string `json:"kind"` // kv | poster | sponsor | video | notice
	Name        string `json:"name"`
	URL         string `json:"url"`
	Text        string `json:"text"`
	Size        int64  `json:"size"`
	Duration    int    `json:"duration"`
	SponsorTier string `json:"sponsor_tier"`
	CreatedAt   string `json:"created_at"`
}

var rdStages = []string{"idle", "checkin", "countdown", "running", "frozen", "ended"}

var venueScenes = map[string]bool{"seat_map": true, "balloon_map": true, "countdown": true, "scoreboard": true, "frozen": true, "fb_wall": true, "stats": true, "notice": true, "sponsor": true, "asset": true, "resolver": true, "ceremony": true}

func defaultRundown() map[string][]rdItem {
	return map[string][]rdItem{
		"idle":      {{Scene: "countdown"}},
		"checkin":   {{Scene: "seat_map", Dur: 30}, {Scene: "countdown", Dur: 15}},
		"countdown": {{Scene: "countdown"}},
		"running":   {{Scene: "scoreboard", Dur: 60}, {Scene: "fb_wall", Dur: 15}, {Scene: "stats", Dur: 20}},
		"frozen":    {{Scene: "frozen", Dur: 60}, {Scene: "stats", Dur: 20}},
		"ended":     {{Scene: "scoreboard"}},
	}
}

func defaultEvents() map[string]bool {
	return map[string]bool{"first_blood": true, "freeze_warn": true, "start_end": true, "broadcast": true}
}

func (s *Server) loadScreenGroups(cid string) []*screenGroup {
	out := []*screenGroup{}
	rows, err := s.Store.DB.Query(`SELECT id, name, visibility, mode, manual_scene, manual_asset, paused, paused_idx, rot_epoch, rundown_json, events_json, insert_json, sort_order,
		COALESCE(data_source,''), COALESCE(event_calc,'separate'), COALESCE(theme_style,'classic'), COALESCE(replay_json,'')
		FROM screen_groups WHERE contest_id = ? ORDER BY sort_order, created_at`, cid)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		g := &screenGroup{}
		var paused int
		var rd, ev, ins, rpl string
		if rows.Scan(&g.ID, &g.Name, &g.Visibility, &g.Mode, &g.ManualScene, &g.ManualAsset, &paused, &g.PausedIdx, &g.RotEpoch, &rd, &ev, &ins, &g.SortOrder, &g.DataSource, &g.EventCalc, &g.ThemeStyle, &rpl) != nil {
			continue
		}
		if g.ThemeStyle != "icpc_live" {
			g.ThemeStyle = "classic"
		}
		g.Paused = paused == 1
		if json.Unmarshal([]byte(rd), &g.Rundown) != nil || g.Rundown == nil {
			g.Rundown = defaultRundown()
		}
		g.Events = defaultEvents()
		_ = json.Unmarshal([]byte(ev), &g.Events)
		_ = json.Unmarshal([]byte(ins), &g.Insert)
		if rpl != "" {
			_ = json.Unmarshal([]byte(rpl), &g.Replay)
		}
		out = append(out, g)
	}
	return out
}

func (s *Server) loadScreenGroup(cid, gid string) *screenGroup {
	for _, g := range s.loadScreenGroups(cid) {
		if g.ID == gid {
			return g
		}
	}
	return nil
}

func (s *Server) loadScreenAssets(cid string) []screenAsset {
	out := []screenAsset{}
	rows, err := s.Store.DB.Query(`SELECT id, kind, name, url, text, size, duration, sponsor_tier, created_at FROM screen_assets WHERE contest_id = ? ORDER BY created_at`, cid)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var a screenAsset
		if rows.Scan(&a.ID, &a.Kind, &a.Name, &a.URL, &a.Text, &a.Size, &a.Duration, &a.SponsorTier, &a.CreatedAt) == nil {
			out = append(out, a)
		}
	}
	return out
}

// contestStageKey 把赛程状态映射为节目单阶段。
func (s *Server) contestStageKey(cid string) string {
	var stage, start string
	var dur int
	var frozenAt, thawedAt, endedAt sql.NullString
	if s.Store.DB.QueryRow(`SELECT exam_stage, start_time, duration_sec, frozen_at, thawed_at, ended_at FROM contests WHERE id = ?`, cid).Scan(&stage, &start, &dur, &frozenAt, &thawedAt, &endedAt) != nil {
		return "idle"
	}
	now := s.NTP.Now()
	st, err := time.Parse(time.RFC3339, start)
	switch stage {
	case "SEAT_REGISTRATION", "ARRIVAL_CHECKIN", "NOTICE_READING", "IDENTITY_VERIFY":
		if err == nil && st.Sub(now) <= 10*time.Minute && st.After(now) {
			return "countdown"
		}
		return "checkin"
	case "COUNTDOWN_LOCKED":
		return "countdown"
	case "ENDED_LOCKED":
		return "ended"
	case "RUNNING", "PAUSED_LOCKED":
		if err == nil && now.After(st.Add(time.Duration(dur)*time.Second)) {
			return "ended"
		}
		if frozenAt.Valid && frozenAt.String != "" && (!thawedAt.Valid || thawedAt.String == "") {
			return "frozen"
		}
		return "running"
	}
	if err == nil && st.After(now) && st.Sub(now) <= 10*time.Minute {
		return "countdown"
	}
	return "idle"
}

type showing struct {
	Scene string       `json:"scene"`
	Asset *screenAsset `json:"asset,omitempty"`
	Idx   int          `json:"idx"`
	Total int          `json:"total"`
	Until int64        `json:"until"` // 当前项结束的 Unix 秒；0 表示持续
}

func itemDur(it rdItem, assets map[string]screenAsset) int {
	if it.Dur > 0 {
		return it.Dur
	}
	if a, ok := assets[it.AssetID]; ok && a.Kind == "video" && a.Duration > 0 {
		return a.Duration
	}
	return 30
}

func (s *Server) groupShowing(g *screenGroup, stage string, assets map[string]screenAsset) showing {
	withAsset := func(sh showing, id string) showing {
		if a, ok := assets[id]; ok {
			sh.Asset = &a
		}
		return sh
	}
	if g.Mode == "manual" && g.ManualScene != "" {
		return withAsset(showing{Scene: g.ManualScene, Total: 1}, g.ManualAsset)
	}
	items := g.Rundown[stage]
	if len(items) == 0 {
		items = defaultRundown()[stage]
	}
	if len(items) == 0 {
		return showing{Scene: "scoreboard", Total: 1}
	}
	if len(items) == 1 || g.Paused {
		i := 0
		if g.Paused && g.PausedIdx < len(items) {
			i = g.PausedIdx
		}
		return withAsset(showing{Scene: items[i].Scene, Idx: i, Total: len(items)}, items[i].AssetID)
	}
	cycle := 0
	for _, it := range items {
		cycle += itemDur(it, assets)
	}
	now := s.NTP.Now().Unix()
	off := (now - g.RotEpoch) % int64(cycle)
	if off < 0 {
		off += int64(cycle)
	}
	acc := int64(0)
	for i, it := range items {
		d := int64(itemDur(it, assets))
		if off < acc+d {
			return withAsset(showing{Scene: it.Scene, Idx: i, Total: len(items), Until: now + (acc + d - off)}, it.AssetID)
		}
		acc += d
	}
	return withAsset(showing{Scene: items[0].Scene, Total: len(items)}, items[0].AssetID)
}

func assetMap(list []screenAsset) map[string]screenAsset {
	m := map[string]screenAsset{}
	for _, a := range list {
		m[a.ID] = a
	}
	return m
}

func (s *Server) activeInsert(g *screenGroup, assets map[string]screenAsset) map[string]any {
	if g.Insert == nil {
		return nil
	}
	if u, _ := g.Insert["until"].(float64); u > 0 && float64(s.NTP.Now().Unix()) > u {
		return nil
	}
	id, _ := g.Insert["asset_id"].(string)
	a, ok := assets[id]
	if !ok {
		return nil
	}
	return map[string]any{"mode": g.Insert["mode"], "until": g.Insert["until"], "asset": a}
}

func (s *Server) activeReplay(g *screenGroup) map[string]any {
	if g == nil || g.Replay == nil {
		return nil
	}
	if u, _ := g.Replay["until"].(float64); u > 0 && float64(s.NTP.Now().Unix()) > u {
		return nil
	}
	if id, _ := g.Replay["replay_id"].(string); id == "" {
		return nil
	}
	return g.Replay
}

func (s *Server) screenEmergency(cid string) string {
	var t string
	_ = s.Store.DB.QueryRow(`SELECT COALESCE(screen_emergency,'') FROM contests WHERE id = ?`, cid).Scan(&t)
	return t
}

// screenPollExtras 给已加入屏组的大屏计算有效画面；返回 nil 表示未分组（沿用单屏场景）。
func (s *Server) screenPollExtras(cid, sid string) map[string]any {
	var gid, cur string
	_ = s.Store.DB.QueryRow(`SELECT COALESCE(group_id,''), current_scene FROM paired_screens WHERE id = ?`, sid).Scan(&gid, &cur)
	pin, _ := s.getGlobalMaintenancePin(cid)
	out := map[string]any{
		"emergency":              s.screenEmergency(cid),
		"maintenance_pin_sha256": HashMaintenancePin(pin),
	}
	if gid == "" {
		return out
	}
	g := s.loadScreenGroup(cid, gid)
	if g == nil {
		return out
	}
	list := s.loadScreenAssets(cid)
	assets := assetMap(list)
	sh := s.groupShowing(g, s.contestStageKey(cid), assets)
	// “滚榜与颁奖”页对单块屏下发的滚榜 / 颁奖场景优先于节目单，回到自动时清除
	if cur == "resolver" || cur == "ceremony" {
		sh = showing{Scene: cur, Total: 1}
	}
	out["group"] = map[string]any{"id": g.ID, "name": g.Name, "visibility": g.Visibility, "events": g.Events,
		"data_source": g.DataSource, "event_calc": g.EventCalc, "theme_style": g.ThemeStyle}
	out["showing"] = sh
	out["insert"] = s.activeInsert(g, assets)
	out["replay"] = s.activeReplay(g)
	if g.Visibility != "public" {
		out["emergency"] = ""
	}
	if sh.Scene == "sponsor" {
		sp := []screenAsset{}
		for _, a := range list {
			if a.Kind == "sponsor" {
				sp = append(sp, a)
			}
		}
		out["sponsors"] = sp
	}
	return out
}

/* ---------------- 接口 ---------------- */

func (s *Server) ensureDefaultGroup(cid string) {
	var n int
	_ = s.Store.DB.QueryRow(`SELECT COUNT(*) FROM screen_groups WHERE contest_id = ?`, cid).Scan(&n)
	if n > 0 {
		return
	}
	rd, _ := json.Marshal(defaultRundown())
	ev, _ := json.Marshal(defaultEvents())
	gid := cds.UniqID("sg")
	_, _ = s.Store.DB.Exec(`INSERT INTO screen_groups (id, contest_id, name, visibility, mode, rundown_json, events_json, rot_epoch, sort_order, created_at) VALUES (?, ?, '赛场主屏', 'public', 'auto', ?, ?, ?, 0, ?)`,
		gid, cid, string(rd), string(ev), s.NTP.Now().Unix(), s.NTP.Now().Format(time.RFC3339))
}

// handleScreenControl GET /contests/{cid}/screen-control
func (s *Server) handleScreenControl(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	s.ensureDefaultGroup(cid)
	stage := s.contestStageKey(cid)
	assetsList := s.loadScreenAssets(cid)
	assets := assetMap(assetsList)
	type scr struct {
		ID, Name, Type, GroupID, Scene, Resolution, LastSeen string
		Online                                               bool
	}
	screens := []map[string]any{}
	counts := map[string][2]int{}
	if rows, err := s.Store.DB.Query(`SELECT id, name, screen_type, COALESCE(group_id,''), current_scene, COALESCE(resolution,''), last_seen_at FROM paired_screens WHERE contest_id = ? AND paired_at != '' ORDER BY paired_at`, cid); err == nil {
		now := s.NTP.Now()
		for rows.Next() {
			var x scr
			if rows.Scan(&x.ID, &x.Name, &x.Type, &x.GroupID, &x.Scene, &x.Resolution, &x.LastSeen) != nil {
				continue
			}
			if t, err := time.Parse(time.RFC3339, x.LastSeen); err == nil {
				x.Online = now.Sub(t) <= 30*time.Second
			}
			c := counts[x.GroupID]
			c[0]++
			if x.Online {
				c[1]++
			}
			counts[x.GroupID] = c
			screens = append(screens, map[string]any{"id": x.ID, "name": x.Name, "screen_type": x.Type, "group_id": x.GroupID, "current_scene": x.Scene, "resolution": x.Resolution, "last_seen_at": x.LastSeen, "online": x.Online})
		}
		rows.Close()
	}
	groups := []map[string]any{}
	for _, g := range s.loadScreenGroups(cid) {
		c := counts[g.ID]
		groups = append(groups, map[string]any{"id": g.ID, "name": g.Name, "visibility": g.Visibility, "mode": g.Mode, "paused": g.Paused, "rundown": g.Rundown, "events": g.Events,
			"data_source": g.DataSource, "event_calc": g.EventCalc, "theme_style": g.ThemeStyle, "source_name": s.venueSourceName(cid, g.DataSource),
			"showing": s.groupShowing(g, stage, assets), "insert": s.activeInsert(g, assets), "replay": s.activeReplay(g), "screens": c[0], "online": c[1]})
	}
	// 未分组大屏按单屏场景显示；分组大屏按屏组节目单（滚榜 / 颁奖场景优先）
	byID := map[string]map[string]any{}
	for _, g := range groups {
		byID[g["id"].(string)] = g
	}
	for _, sc := range screens {
		cur := fmt.Sprint(sc["current_scene"])
		g, ok := byID[fmt.Sprint(sc["group_id"])]
		if !ok || cur == "resolver" || cur == "ceremony" {
			sc["showing"] = showing{Scene: cur, Total: 1}
			if !ok {
				sc["group_id"] = ""
			}
		} else {
			sc["showing"] = g["showing"]
		}
	}
	highlights := s.listContestHighlights(cid, true)
	respondJSON(w, http.StatusOK, map[string]any{"stage": stage, "groups": groups, "screens": screens, "assets": assetsList, "highlights": highlights, "emergency": s.screenEmergency(cid)})
}

func (s *Server) touchScreens(cid string) {
	s.saveCerState(cid, s.loadCerState(cid))
}

func validRundown(rd map[string][]rdItem, visibility string, assets map[string]screenAsset) string {
	for _, st := range rdStages {
		for _, it := range rd[st] {
			if !venueScenes[it.Scene] || it.Scene == "resolver" || it.Scene == "ceremony" {
				return "节目单包含不支持的场景：" + it.Scene
			}
			if it.Scene == "asset" {
				if _, ok := assets[it.AssetID]; !ok {
					return "节目单引用的素材不存在"
				}
			}
			if it.Dur < 0 || it.Dur > 3600 {
				return "停留时长应在 0–3600 秒"
			}
		}
		if len(rd[st]) > 1 {
			for _, it := range rd[st] {
				if it.Dur == 0 && !(it.Scene == "asset" && assets[it.AssetID].Kind == "video") {
					return "多项轮播时每项都需要设置停留时长（视频可选“播完”）"
				}
			}
		}
	}
	_ = visibility
	return ""
}

// handleSaveScreenGroup POST /contests/{cid}/screen-groups ，PUT /contests/{cid}/screen-groups/{gid}
func (s *Server) handleSaveScreenGroup(w http.ResponseWriter, r *http.Request) {
	cid, gid := r.PathValue("cid"), r.PathValue("gid")
	var req struct {
		Name       *string             `json:"name"`
		Visibility *string             `json:"visibility"`
		Rundown    map[string][]rdItem `json:"rundown"`
		Events     map[string]bool     `json:"events"`
		DataSource *string             `json:"data_source"`
		EventCalc  *string             `json:"event_calc"`
		ThemeStyle *string             `json:"theme_style"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "请求格式错误"})
		return
	}
	if req.Visibility != nil && *req.Visibility != "public" && *req.Visibility != "internal" {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "可见级别无效"})
		return
	}
	if req.Name != nil && strings.TrimSpace(*req.Name) == "" {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "请填写屏组名称"})
		return
	}
	if req.DataSource != nil && !s.validVenueSource(cid, *req.DataSource) {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "数据来源不存在，请在“分组与标签”中确认"})
		return
	}
	if req.EventCalc != nil && *req.EventCalc != "separate" && *req.EventCalc != "merged" {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "事件计算方式无效"})
		return
	}
	if req.ThemeStyle != nil && *req.ThemeStyle != "classic" && *req.ThemeStyle != "icpc_live" {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "大屏样式无效"})
		return
	}
	if req.Rundown != nil {
		if msg := validRundown(req.Rundown, "", assetMap(s.loadScreenAssets(cid))); msg != "" {
			respondJSON(w, http.StatusBadRequest, map[string]string{"error": msg})
			return
		}
	}
	now := s.NTP.Now()
	if gid == "" {
		name := "新屏组"
		if req.Name != nil {
			name = strings.TrimSpace(*req.Name)
		}
		vis := "public"
		if req.Visibility != nil {
			vis = *req.Visibility
		}
		rd, _ := json.Marshal(defaultRundown())
		ev, _ := json.Marshal(defaultEvents())
		gid = cds.UniqID("sg")
		var maxOrder int
		_ = s.Store.DB.QueryRow(`SELECT COALESCE(MAX(sort_order),0) FROM screen_groups WHERE contest_id = ?`, cid).Scan(&maxOrder)
		_, _ = s.Store.DB.Exec(`INSERT INTO screen_groups (id, contest_id, name, visibility, mode, rundown_json, events_json, rot_epoch, sort_order, created_at) VALUES (?, ?, ?, ?, 'auto', ?, ?, ?, ?, ?)`,
			gid, cid, name, vis, string(rd), string(ev), now.Unix(), maxOrder+1, now.Format(time.RFC3339))
		s.auditFromReq(r, cid, "新建屏组", "screen_group", gid, name, "low")
		respondJSON(w, http.StatusOK, map[string]string{"id": gid})
		return
	}
	g := s.loadScreenGroup(cid, gid)
	if g == nil {
		respondJSON(w, http.StatusNotFound, map[string]string{"error": "屏组不存在"})
		return
	}
	if req.Name != nil {
		_, _ = s.Store.DB.Exec(`UPDATE screen_groups SET name = ? WHERE id = ?`, strings.TrimSpace(*req.Name), gid)
	}
	if req.Visibility != nil {
		if *req.Visibility == "public" {
			var cmdN int
			_ = s.Store.DB.QueryRow(`SELECT COUNT(*) FROM paired_screens WHERE group_id = ? AND screen_type = 'command'`, gid).Scan(&cmdN)
			if cmdN > 0 {
				respondJSON(w, http.StatusConflict, map[string]string{"error": "屏组内有指挥大屏，不能改为公开屏组（16 §5）"})
				return
			}
			if g.Mode == "manual" && (g.ManualScene == "resolver" || g.ManualScene == "ceremony") && !s.awardsPublished(cid) {
				respondJSON(w, http.StatusConflict, map[string]string{"error": "屏组正在显示滚榜或颁奖，奖项发布前不能改为公开屏组"})
				return
			}
		}
		_, _ = s.Store.DB.Exec(`UPDATE screen_groups SET visibility = ? WHERE id = ?`, *req.Visibility, gid)
	}
	if req.Rundown != nil {
		b, _ := json.Marshal(req.Rundown)
		_, _ = s.Store.DB.Exec(`UPDATE screen_groups SET rundown_json = ?, rot_epoch = ?, paused_idx = 0 WHERE id = ?`, string(b), now.Unix(), gid)
		s.auditFromReq(r, cid, "修改节目单", "screen_group", gid, g.Name, "low")
	}
	if req.Events != nil {
		for k, v := range req.Events {
			g.Events[k] = v
		}
		b, _ := json.Marshal(g.Events)
		_, _ = s.Store.DB.Exec(`UPDATE screen_groups SET events_json = ? WHERE id = ?`, string(b), gid)
	}
	if req.DataSource != nil || req.EventCalc != nil {
		src, calc := g.DataSource, g.EventCalc
		if req.DataSource != nil {
			src = *req.DataSource
		}
		if req.EventCalc != nil {
			calc = *req.EventCalc
		}
		_, _ = s.Store.DB.Exec(`UPDATE screen_groups SET data_source = ?, event_calc = ? WHERE id = ?`, src, calc, gid)
		s.auditFromReq(r, cid, "修改大屏数据来源", "screen_group", gid,
			fmt.Sprintf("%s · %s", s.venueSourceName(cid, src), map[string]string{"separate": "单独计算", "merged": "合并计算"}[calc]), "low")
	}
	if req.ThemeStyle != nil {
		_, _ = s.Store.DB.Exec(`UPDATE screen_groups SET theme_style = ? WHERE id = ?`, *req.ThemeStyle, gid)
		s.Bus.PublishSystem(bus.SystemEvent{ContestID: cid, Topic: "screen", Payload: map[string]any{"group_id": gid, "theme_style": *req.ThemeStyle}})
		s.auditFromReq(r, cid, "修改大屏样式", "screen_group", gid, *req.ThemeStyle, "low")
	}
	s.touchScreens(cid)
	respondJSON(w, http.StatusOK, map[string]string{"id": gid})
}

// handleDeleteScreenGroup DELETE /contests/{cid}/screen-groups/{gid} —— 组内大屏变为未分组，沿用单屏场景。
func (s *Server) handleDeleteScreenGroup(w http.ResponseWriter, r *http.Request) {
	cid, gid := r.PathValue("cid"), r.PathValue("gid")
	_, _ = s.Store.DB.Exec(`UPDATE paired_screens SET group_id = '' WHERE contest_id = ? AND group_id = ?`, cid, gid)
	_, _ = s.Store.DB.Exec(`DELETE FROM screen_groups WHERE contest_id = ? AND id = ?`, cid, gid)
	s.auditFromReq(r, cid, "删除屏组", "screen_group", gid, "", "low")
	s.touchScreens(cid)
	respondJSON(w, http.StatusOK, map[string]bool{"deleted": true})
}

// handleScreenGroupAction POST /contests/{cid}/screen-groups/action
// {group_ids, action: take|auto|pause|resume|next|insert|clear_insert, scene, asset_id, mode, seconds}
func (s *Server) handleScreenGroupAction(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	var req struct {
		GroupIDs    []string       `json:"group_ids"`
		Action      string         `json:"action"`
		Scene       string         `json:"scene"`
		AssetID     string         `json:"asset_id"`
		Mode        string         `json:"mode"`
		Seconds     int            `json:"seconds"`
		HighlightID string         `json:"highlight_id"`
		Highlight   map[string]any `json:"highlight"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "请求格式错误"})
		return
	}
	all := s.loadScreenGroups(cid)
	targets := []*screenGroup{}
	for _, g := range all {
		if len(req.GroupIDs) == 0 && req.Action == "auto" {
			targets = append(targets, g)
			continue
		}
		for _, id := range req.GroupIDs {
			if id == g.ID {
				targets = append(targets, g)
			}
		}
	}
	if len(targets) == 0 {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "请选择屏组"})
		return
	}
	assets := assetMap(s.loadScreenAssets(cid))
	stage := s.contestStageKey(cid)
	now := s.NTP.Now().Unix()
	switch req.Action {
	case "take":
		if !venueScenes[req.Scene] {
			respondJSON(w, http.StatusBadRequest, map[string]string{"error": "不支持的场景"})
			return
		}
		if req.Scene == "asset" {
			if _, ok := assets[req.AssetID]; !ok {
				respondJSON(w, http.StatusBadRequest, map[string]string{"error": "素材不存在"})
				return
			}
		}
		for _, g := range targets {
			if why := s.sceneBlocked(cid, req.Scene, g.Visibility, "venue"); why != "" {
				respondJSON(w, http.StatusConflict, map[string]string{"error": g.Name + "：" + why})
				return
			}
		}
		for _, g := range targets {
			_, _ = s.Store.DB.Exec(`UPDATE screen_groups SET mode = 'manual', manual_scene = ?, manual_asset = ? WHERE id = ?`, req.Scene, req.AssetID, g.ID)
			_, _ = s.Store.DB.Exec(`UPDATE paired_screens SET current_scene = ? WHERE contest_id = ? AND group_id = ?`, req.Scene, cid, g.ID)
		}
		s.auditFromReq(r, cid, "大屏切出", "screen_group", strings.Join(req.GroupIDs, ","), req.Scene, "low")
	case "auto":
		for _, g := range targets {
			_, _ = s.Store.DB.Exec(`UPDATE screen_groups SET mode = 'auto', manual_scene = '', manual_asset = '', paused = 0 WHERE id = ?`, g.ID)
			_, _ = s.Store.DB.Exec(`UPDATE paired_screens SET current_scene = 'scoreboard' WHERE contest_id = ? AND group_id = ? AND current_scene IN ('resolver','ceremony')`, cid, g.ID)
		}
	case "pause", "resume", "next":
		for _, g := range targets {
			sh := s.groupShowing(g, stage, assets)
			switch req.Action {
			case "pause":
				_, _ = s.Store.DB.Exec(`UPDATE screen_groups SET paused = 1, paused_idx = ? WHERE id = ?`, sh.Idx, g.ID)
			case "resume", "next":
				items := g.Rundown[stage]
				if len(items) == 0 {
					items = defaultRundown()[stage]
				}
				idx := sh.Idx
				if req.Action == "next" && len(items) > 0 {
					idx = (idx + 1) % len(items)
				}
				// 让第 idx 项从现在开始播放
				acc := int64(0)
				for i := 0; i < idx && i < len(items); i++ {
					acc += int64(itemDur(items[i], assets))
				}
				paused := 0
				if g.Paused && req.Action == "next" {
					paused = 1
				}
				_, _ = s.Store.DB.Exec(`UPDATE screen_groups SET paused = ?, paused_idx = ?, rot_epoch = ? WHERE id = ?`, paused, idx, now-acc, g.ID)
			}
		}
	case "insert":
		a, ok := assets[req.AssetID]
		if !ok {
			respondJSON(w, http.StatusBadRequest, map[string]string{"error": "素材不存在"})
			return
		}
		if req.Mode != "full" && req.Mode != "pip" && req.Mode != "ticker" {
			req.Mode = "full"
		}
		if req.Mode == "ticker" && a.Kind != "notice" {
			respondJSON(w, http.StatusBadRequest, map[string]string{"error": "底部横幅只能插播文字公告"})
			return
		}
		secs := req.Seconds
		if secs <= 0 {
			secs = 30
			if a.Kind == "video" && a.Duration > 0 {
				secs = a.Duration
			}
		}
		b, _ := json.Marshal(map[string]any{"asset_id": a.ID, "mode": req.Mode, "until": now + int64(secs)})
		for _, g := range targets {
			_, _ = s.Store.DB.Exec(`UPDATE screen_groups SET insert_json = ? WHERE id = ?`, string(b), g.ID)
		}
		s.auditFromReq(r, cid, "大屏插播", "screen_group", strings.Join(req.GroupIDs, ","), a.Name, "low")
	case "clear_insert":
		for _, g := range targets {
			_, _ = s.Store.DB.Exec(`UPDATE screen_groups SET insert_json = '' WHERE id = ?`, g.ID)
		}
	case "replay_event":
		var hlPayload any
		if strings.TrimSpace(req.HighlightID) != "" {
			anyPublic := false
			for _, g := range targets {
				if g.Visibility != "internal" {
					anyPublic = true
				}
			}
			for _, h := range s.listContestHighlights(cid, anyPublic) {
				if h.ID == req.HighlightID {
					hlPayload = h
					break
				}
			}
		}
		if hlPayload == nil && len(req.Highlight) > 0 {
			hlPayload = req.Highlight
		}
		if hlPayload == nil {
			respondJSON(w, http.StatusBadRequest, map[string]string{"error": "未找到要重播的高光事件"})
			return
		}
		rpl := map[string]any{
			"replay_id": cds.UniqID("rpl"),
			"highlight": hlPayload,
			"until":     now + 20,
		}
		b, _ := json.Marshal(rpl)
		for _, g := range targets {
			_, _ = s.Store.DB.Exec(`UPDATE screen_groups SET replay_json = ? WHERE id = ?`, string(b), g.ID)
		}
		s.Bus.PublishSystem(bus.SystemEvent{ContestID: cid, Topic: "screen", Payload: map[string]any{"group_ids": req.GroupIDs, "replay": rpl}})
		s.auditFromReq(r, cid, "高光事件重播", "screen_group", strings.Join(req.GroupIDs, ","), req.HighlightID, "low")
	default:
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "未知操作"})
		return
	}
	s.touchScreens(cid)
	respondJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// handleScreenEmergency PUT /contests/{cid}/screen-emergency {text} —— 覆盖全部公开屏组；空文本表示撤下。
func (s *Server) handleScreenEmergency(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	var req struct {
		Text string `json:"text"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	t := strings.TrimSpace(req.Text)
	_, _ = s.Store.DB.Exec(`UPDATE contests SET screen_emergency = ? WHERE id = ?`, t, cid)
	if t != "" {
		s.auditFromReq(r, cid, "大屏紧急广播", "screen", cid, t, "high")
	} else {
		s.auditFromReq(r, cid, "撤下大屏紧急广播", "screen", cid, "", "medium")
	}
	s.touchScreens(cid)
	respondJSON(w, http.StatusOK, map[string]string{"text": t})
}

// handleUpdateScreen PUT /contests/{cid}/screens/{id} {name, group_id}
func (s *Server) handleUpdateScreen(w http.ResponseWriter, r *http.Request) {
	cid, sid := r.PathValue("cid"), r.PathValue("id")
	var req struct {
		Name    *string `json:"name"`
		GroupID *string `json:"group_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "请求格式错误"})
		return
	}
	var n int
	_ = s.Store.DB.QueryRow(`SELECT COUNT(*) FROM paired_screens WHERE id = ? AND contest_id = ?`, sid, cid).Scan(&n)
	if n == 0 {
		respondJSON(w, http.StatusNotFound, map[string]string{"error": "大屏不存在"})
		return
	}
	if req.Name != nil && strings.TrimSpace(*req.Name) != "" {
		_, _ = s.Store.DB.Exec(`UPDATE paired_screens SET name = ? WHERE id = ?`, strings.TrimSpace(*req.Name), sid)
	}
	if req.GroupID != nil {
		var g *screenGroup
		if *req.GroupID != "" {
			if g = s.loadScreenGroup(cid, *req.GroupID); g == nil {
				respondJSON(w, http.StatusBadRequest, map[string]string{"error": "屏组不存在"})
				return
			}
		}
		var stype string
		_ = s.Store.DB.QueryRow(`SELECT screen_type FROM paired_screens WHERE id = ?`, sid).Scan(&stype)
		if g != nil && stype == "command" && g.Visibility == "public" {
			respondJSON(w, http.StatusConflict, map[string]string{"error": "该屏组为公开屏组，不能显示内部内容（指挥大屏只能加入内部屏组）"})
			return
		}
		_, _ = s.Store.DB.Exec(`UPDATE paired_screens SET group_id = ? WHERE id = ?`, *req.GroupID, sid)
	}
	s.touchScreens(cid)
	respondJSON(w, http.StatusOK, map[string]bool{"updated": true})
}

var assetKinds = map[string]bool{"kv": true, "poster": true, "sponsor": true, "video": true, "notice": true}

// handleUploadScreenAsset POST /contests/{cid}/screen-assets
// multipart：file、kind、name、duration（视频秒数，由浏览器读取），或 JSON：{kind:"notice", name, text} / {kind:"sponsor", name, sponsor_tier}
func (s *Server) handleUploadScreenAsset(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	a := screenAsset{ID: cds.UniqID("sa"), CreatedAt: s.NTP.Now().Format(time.RFC3339)}
	if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/") {
		if err := r.ParseMultipartForm(32 << 20); err != nil {
			respondJSON(w, http.StatusBadRequest, map[string]string{"error": "文件过大或格式错误"})
			return
		}
		a.Kind, a.Name, a.SponsorTier = r.FormValue("kind"), strings.TrimSpace(r.FormValue("name")), r.FormValue("sponsor_tier")
		a.Duration, _ = strconv.Atoi(r.FormValue("duration"))
		f, fh, err := r.FormFile("file")
		if err != nil {
			respondJSON(w, http.StatusBadRequest, map[string]string{"error": "请选择文件"})
			return
		}
		defer f.Close()
		ext := strings.ToLower(filepath.Ext(fh.Filename))
		img := map[string]bool{".png": true, ".jpg": true, ".jpeg": true, ".webp": true, ".svg": true}
		if a.Kind == "video" {
			if ext != ".mp4" && ext != ".webm" {
				respondJSON(w, http.StatusBadRequest, map[string]string{"error": "视频仅支持 MP4、WEBM"})
				return
			}
			if fh.Size > 200<<20 {
				respondJSON(w, http.StatusBadRequest, map[string]string{"error": "视频不能超过 200 MB"})
				return
			}
		} else if !img[ext] {
			respondJSON(w, http.StatusBadRequest, map[string]string{"error": "图片仅支持 PNG、JPG、WEBP、SVG"})
			return
		} else if fh.Size > 20<<20 {
			respondJSON(w, http.StatusBadRequest, map[string]string{"error": "图片不能超过 20 MB"})
			return
		}
		dir := filepath.Join(s.Cfg.DataDir, "assets", "contest", safeSegment(cid), "screen")
		_ = os.MkdirAll(dir, 0755)
		name := a.ID + ext
		out, err := os.Create(filepath.Join(dir, name))
		if err != nil {
			respondJSON(w, http.StatusInternalServerError, map[string]string{"error": "保存失败"})
			return
		}
		a.Size, _ = io.Copy(out, f)
		out.Close()
		a.URL = fmt.Sprintf("/assets/contest/%s/screen/%s", safeSegment(cid), name)
		if a.Name == "" {
			a.Name = strings.TrimSuffix(fh.Filename, ext)
		}
	} else {
		var req struct {
			Kind, Name, Text, SponsorTier string
		}
		var raw map[string]string
		if err := json.NewDecoder(r.Body).Decode(&raw); err != nil {
			respondJSON(w, http.StatusBadRequest, map[string]string{"error": "请求格式错误"})
			return
		}
		req.Kind, req.Name, req.Text, req.SponsorTier = raw["kind"], strings.TrimSpace(raw["name"]), strings.TrimSpace(raw["text"]), raw["sponsor_tier"]
		if req.Kind != "notice" && req.Kind != "sponsor" {
			respondJSON(w, http.StatusBadRequest, map[string]string{"error": "该类素材需要上传文件"})
			return
		}
		if req.Kind == "notice" && req.Text == "" {
			respondJSON(w, http.StatusBadRequest, map[string]string{"error": "请填写公告内容"})
			return
		}
		a.Kind, a.Name, a.Text, a.SponsorTier = req.Kind, req.Name, req.Text, req.SponsorTier
		if a.Name == "" {
			a.Name = firstRunes(a.Text, 12)
		}
	}
	if !assetKinds[a.Kind] {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "素材类型无效"})
		return
	}
	if a.Kind == "sponsor" && a.SponsorTier != "title" && a.SponsorTier != "gold" && a.SponsorTier != "silver" {
		a.SponsorTier = "silver"
	}
	if a.Name == "" {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "请填写名称"})
		return
	}
	_, err := s.Store.DB.Exec(`INSERT INTO screen_assets (id, contest_id, kind, name, url, text, size, duration, sponsor_tier, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		a.ID, cid, a.Kind, a.Name, a.URL, a.Text, a.Size, a.Duration, a.SponsorTier, a.CreatedAt)
	if err != nil {
		respondJSON(w, http.StatusInternalServerError, map[string]string{"error": "保存失败"})
		return
	}
	s.auditFromReq(r, cid, "上传大屏素材", "screen_asset", a.ID, a.Name, "low")
	respondJSON(w, http.StatusOK, a)
}

func firstRunes(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n]) + "…"
	}
	return string(r)
}

// handleUpdateScreenAsset PUT /contests/{cid}/screen-assets/{aid} {name, text, sponsor_tier}
func (s *Server) handleUpdateScreenAsset(w http.ResponseWriter, r *http.Request) {
	cid, aid := r.PathValue("cid"), r.PathValue("aid")
	var req map[string]string
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "请求格式错误"})
		return
	}
	if v, ok := req["name"]; ok && strings.TrimSpace(v) != "" {
		_, _ = s.Store.DB.Exec(`UPDATE screen_assets SET name = ? WHERE id = ? AND contest_id = ?`, strings.TrimSpace(v), aid, cid)
	}
	if v, ok := req["text"]; ok {
		_, _ = s.Store.DB.Exec(`UPDATE screen_assets SET text = ? WHERE id = ? AND contest_id = ? AND kind = 'notice'`, strings.TrimSpace(v), aid, cid)
	}
	if v, ok := req["sponsor_tier"]; ok && (v == "title" || v == "gold" || v == "silver") {
		_, _ = s.Store.DB.Exec(`UPDATE screen_assets SET sponsor_tier = ? WHERE id = ? AND contest_id = ?`, v, aid, cid)
	}
	s.touchScreens(cid)
	respondJSON(w, http.StatusOK, map[string]bool{"updated": true})
}

// handleDeleteScreenAsset DELETE /contests/{cid}/screen-assets/{aid} —— 节目单或插播正在使用时拒绝删除。
func (s *Server) handleDeleteScreenAsset(w http.ResponseWriter, r *http.Request) {
	cid, aid := r.PathValue("cid"), r.PathValue("aid")
	for _, g := range s.loadScreenGroups(cid) {
		for _, st := range rdStages {
			for _, it := range g.Rundown[st] {
				if it.AssetID == aid {
					respondJSON(w, http.StatusConflict, map[string]string{"error": fmt.Sprintf("“%s”的节目单正在使用该素材，请先移除", g.Name)})
					return
				}
			}
		}
		if g.ManualAsset == aid && g.Mode == "manual" {
			respondJSON(w, http.StatusConflict, map[string]string{"error": fmt.Sprintf("“%s”正在手动播放该素材", g.Name)})
			return
		}
	}
	var url string
	_ = s.Store.DB.QueryRow(`SELECT url FROM screen_assets WHERE id = ? AND contest_id = ?`, aid, cid).Scan(&url)
	_, _ = s.Store.DB.Exec(`DELETE FROM screen_assets WHERE id = ? AND contest_id = ?`, aid, cid)
	if prefix := fmt.Sprintf("/assets/contest/%s/screen/", safeSegment(cid)); strings.HasPrefix(url, prefix) {
		_ = os.Remove(filepath.Join(s.Cfg.DataDir, "assets", "contest", safeSegment(cid), "screen", filepath.Base(url)))
	}
	s.auditFromReq(r, cid, "删除大屏素材", "screen_asset", aid, url, "low")
	respondJSON(w, http.StatusOK, map[string]bool{"deleted": true})
}
