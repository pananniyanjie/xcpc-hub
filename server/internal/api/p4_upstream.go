package api

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"xcpc-hub/server/internal/adapter"
)

// 05 §15 评测系统对接：状态卡、连接设置（口令只能重置不能查看）、测试连接、队伍映射（自动匹配 / 手动指定）、历史回放。
// 对接走评测系统公开的 CLICS 标准接口（event-feed、teams）。

type upstreamCfg struct {
	BaseURL    string `json:"base_url"`
	ExtContest string `json:"ext_contest_id"`
	Username   string `json:"username"`
	Password   string `json:"password"`
	IntervalMs int    `json:"interval_ms"`
	Enabled    bool   `json:"enabled"`
}

func (s *Server) loadUpstreamCfg(cid string) (string, upstreamCfg) {
	var typ, raw string
	_ = s.Store.DB.QueryRow(`SELECT COALESCE(upstream_type,'manual'), COALESCE(upstream_config,'{}') FROM contests WHERE id = ?`, cid).Scan(&typ, &raw)
	cfg := upstreamCfg{IntervalMs: 2000}
	_ = json.Unmarshal([]byte(raw), &cfg)
	if cfg.IntervalMs <= 0 {
		cfg.IntervalMs = 2000
	}
	return typ, cfg
}

func (c upstreamCfg) feedBase(cid string) string {
	base := strings.TrimRight(c.BaseURL, "/")
	if strings.Contains(base, "/contests/") {
		return base
	}
	ext := c.ExtContest
	if ext == "" {
		ext = cid
	}
	return base + "/contests/" + ext
}

func (s *Server) startUpstream(cid string) {
	typ, cfg := s.loadUpstreamCfg(cid)
	if cfg.BaseURL == "" {
		return
	}
	// 把外部赛事编号拼进地址，Runner 只认 /contests/ 路径
	s.Adapter.StartCLICSOrZJYYCOJ(cid, typ, cfg.feedBase(cid), cfg.Username, cfg.Password, time.Duration(cfg.IntervalMs)*time.Millisecond)
}

// autostartUpstreams 服务启动时恢复已开启的同步。
func (s *Server) autostartUpstreams() {
	rows, err := s.Store.DB.Query(`SELECT id FROM contests WHERE COALESCE(upstream_config,'') LIKE '%"enabled":true%'`)
	if err != nil {
		return
	}
	var ids []string
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			ids = append(ids, id)
		}
	}
	rows.Close()
	for _, id := range ids {
		s.startUpstream(id)
	}
}

func (s *Server) loadTeamMap(cid string) map[string]string {
	m := map[string]string{}
	rows, err := s.Store.DB.Query(`SELECT upstream_id, team_id FROM upstream_team_map WHERE contest_id = ? AND team_id != ''`, cid)
	if err != nil {
		return m
	}
	defer rows.Close()
	for rows.Next() {
		var u, t string
		if rows.Scan(&u, &t) == nil {
			m[u] = t
		}
	}
	return m
}

func (s *Server) handleUpstreamState(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	typ, cfg := s.loadUpstreamCfg(cid)
	var st *adapter.SyncStatus
	for _, x := range s.Adapter.AllStatuses() {
		if x.ContestID == cid {
			xx := x
			st = &xx
		}
	}
	state := "off"
	age := -1.0
	if st != nil {
		if !st.LastSyncAt.IsZero() {
			age = time.Since(st.LastSyncAt).Seconds()
		}
		switch {
		case !st.Running && st.UpstreamType == "replay":
			state = "off"
		case !st.Running:
			if cfg.Enabled {
				state = "down"
			}
		case st.LastError != "":
			state = "down"
		case st.FeedMode == adapter.FeedModeStream && age >= 0:
			// The stream reader detects disconnects and timeouts independently of the polling interval.
			state = "ok"
		case age < 0 || age > 30:
			state = "lag"
			if age > 120 || age < 0 {
				state = "down"
			}
		case age > float64(cfg.IntervalMs)/1000*3+2:
			state = "lag"
		default:
			state = "ok"
		}
	} else if cfg.Enabled {
		state = "down"
	}
	var subs, judged int
	_ = s.Store.DB.QueryRow(`SELECT COUNT(*) FROM submissions WHERE contest_id = ?`, cid).Scan(&subs)
	_ = s.Store.DB.QueryRow(`SELECT COUNT(DISTINCT submission_id) FROM judgements WHERE contest_id = ? AND COALESCE(judgement_type_id,'') != ''`, cid).Scan(&judged)
	safe := map[string]any{"base_url": cfg.BaseURL, "ext_contest_id": cfg.ExtContest, "username": cfg.Username, "has_password": cfg.Password != "", "interval_ms": cfg.IntervalMs, "enabled": cfg.Enabled}

	// 队伍映射
	type mapRow struct {
		TeamID     string `json:"team_id"`
		TeamName   string `json:"team_name"`
		Org        string `json:"org"`
		SeatCode   string `json:"seat_code"`
		OJUsername string `json:"oj_username"`
		UpstreamID string `json:"upstream_id"`
		UpName     string `json:"upstream_name"`
		Matched    bool   `json:"matched"`
		Subs       int    `json:"submissions"`
	}
	upNames := map[string]string{}
	mapped := map[string]string{} // local -> upstream
	if rows, err := s.Store.DB.Query(`SELECT upstream_id, upstream_name, team_id FROM upstream_team_map WHERE contest_id = ?`, cid); err == nil {
		for rows.Next() {
			var u, n, t string
			if rows.Scan(&u, &n, &t) == nil {
				upNames[u] = n
				if t != "" {
					mapped[t] = u
				}
			}
		}
		rows.Close()
	}
	subCount := map[string]int{}
	if rows, err := s.Store.DB.Query(`SELECT team_id, COUNT(*) FROM submissions WHERE contest_id = ? GROUP BY team_id`, cid); err == nil {
		for rows.Next() {
			var t string
			var n int
			if rows.Scan(&t, &n) == nil {
				subCount[t] = n
			}
		}
		rows.Close()
	}
	teams := []mapRow{}
	if rows, err := s.Store.DB.Query(`SELECT t.id, t.name, COALESCE(o.name,''), COALESCE(st.seat_code,''), COALESCE(t.oj_username,'')
		FROM teams t LEFT JOIN organizations o ON o.contest_id = t.contest_id AND o.id = t.org_id
		LEFT JOIN seat_assignments sa ON sa.contest_id = t.contest_id AND sa.team_id = t.id LEFT JOIN seats st ON st.id = sa.seat_id
		WHERE t.contest_id = ? AND COALESCE(t.registration_status,'approved') = 'approved' ORDER BY st.seat_code, t.id`, cid); err == nil {
		for rows.Next() {
			var m mapRow
			if rows.Scan(&m.TeamID, &m.TeamName, &m.Org, &m.SeatCode, &m.OJUsername) != nil {
				continue
			}
			if u, ok := mapped[m.TeamID]; ok {
				m.UpstreamID, m.UpName, m.Matched = u, upNames[u], true
			} else if _, ok := upNames[m.TeamID]; ok {
				// 编号一致：上游队伍直接对应本地队伍
				m.UpstreamID, m.UpName, m.Matched = m.TeamID, upNames[m.TeamID], true
			} else if subCount[m.TeamID] > 0 {
				m.UpstreamID, m.Matched = m.TeamID, true
			}
			m.Subs = subCount[m.TeamID]
			teams = append(teams, m)
		}
		rows.Close()
	}
	// 尚未对应到本地队伍的上游账号
	used := map[string]bool{}
	for _, t := range teams {
		if t.UpstreamID != "" {
			used[t.UpstreamID] = true
		}
	}
	unmatchedUp := []map[string]string{}
	for u, n := range upNames {
		if !used[u] {
			unmatchedUp = append(unmatchedUp, map[string]string{"id": u, "name": n})
		}
	}
	respondJSON(w, http.StatusOK, map[string]any{
		"type": typ, "config": safe, "state": state, "status": st, "last_sync_age_sec": age,
		"submissions": subs, "judged": judged, "teams": teams, "upstream_unmatched": unmatchedUp, "upstream_team_count": len(upNames),
	})
}

func (s *Server) handleSaveUpstream(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	var req struct {
		Type       string  `json:"type"`
		BaseURL    string  `json:"base_url"`
		ExtContest string  `json:"ext_contest_id"`
		Username   string  `json:"username"`
		Password   *string `json:"password"`
		IntervalMs int     `json:"interval_ms"`
		Enabled    bool    `json:"enabled"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "请求格式错误"})
		return
	}
	if req.Type != "zjyycoj" && req.Type != "domjudge" {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "请选择评测系统类型"})
		return
	}
	req.BaseURL = strings.TrimSpace(req.BaseURL)
	if req.Enabled && !strings.HasPrefix(req.BaseURL, "http://") && !strings.HasPrefix(req.BaseURL, "https://") {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "地址需以 http:// 或 https:// 开头"})
		return
	}
	if req.IntervalMs != 1000 && req.IntervalMs != 2000 && req.IntervalMs != 5000 {
		req.IntervalMs = 2000
	}
	_, old := s.loadUpstreamCfg(cid)
	cfg := upstreamCfg{BaseURL: req.BaseURL, ExtContest: strings.TrimSpace(req.ExtContest), Username: strings.TrimSpace(req.Username), Password: old.Password, IntervalMs: req.IntervalMs, Enabled: req.Enabled}
	if req.Password != nil {
		cfg.Password = *req.Password
	}
	b, _ := json.Marshal(cfg)
	_, _ = s.Store.DB.Exec(`UPDATE contests SET upstream_type = ?, upstream_config = ? WHERE id = ?`, req.Type, string(b), cid)
	if cfg.Enabled {
		s.startUpstream(cid)
	} else {
		s.Adapter.Stop(cid)
	}
	detail := fmt.Sprintf("%s %s 同步:%v", req.Type, cfg.BaseURL, cfg.Enabled)
	if req.Password != nil {
		detail += "（已重置口令）"
	}
	s.auditFromReq(r, cid, "修改评测系统对接", "contest", cid, detail, "medium")
	respondJSON(w, http.StatusOK, map[string]bool{"saved": true})
}

func (s *Server) upstreamGet(cfg upstreamCfg, url string) (*http.Response, time.Duration, error) {
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return nil, 0, err
	}
	if cfg.Username != "" {
		req.Header.Set("Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte(cfg.Username+":"+cfg.Password)))
	}
	req.Header.Set("Accept", "application/json")
	t0 := time.Now()
	resp, err := (&http.Client{Timeout: 8 * time.Second}).Do(req)
	return resp, time.Since(t0), err
}

// handleTestUpstream POST /upstream/test —— 可带未保存的表单值；口令留空则用已保存的口令。
func (s *Server) handleTestUpstream(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	_, cfg := s.loadUpstreamCfg(cid)
	var req struct {
		BaseURL    string  `json:"base_url"`
		ExtContest string  `json:"ext_contest_id"`
		Username   string  `json:"username"`
		Password   *string `json:"password"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	if req.BaseURL != "" {
		cfg.BaseURL, cfg.ExtContest, cfg.Username = strings.TrimSpace(req.BaseURL), strings.TrimSpace(req.ExtContest), strings.TrimSpace(req.Username)
	}
	if req.Password != nil {
		cfg.Password = *req.Password
	}
	if cfg.BaseURL == "" {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "请填写地址"})
		return
	}
	resp, d, err := s.upstreamGet(cfg, cfg.feedBase(cid))
	if err != nil {
		respondJSON(w, http.StatusOK, map[string]any{"ok": false, "message": "无法连接：" + err.Error()})
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode == 401 || resp.StatusCode == 403 {
		respondJSON(w, http.StatusOK, map[string]any{"ok": false, "message": "账号或口令不正确（HTTP " + strconv.Itoa(resp.StatusCode) + "）", "latency_ms": d.Milliseconds()})
		return
	}
	if resp.StatusCode != 200 {
		respondJSON(w, http.StatusOK, map[string]any{"ok": false, "message": fmt.Sprintf("评测系统返回 HTTP %d，请检查地址和外部赛事编号", resp.StatusCode), "latency_ms": d.Milliseconds()})
		return
	}
	var c struct {
		Name      string `json:"name"`
		FormalNam string `json:"formal_name"`
		StartTime string `json:"start_time"`
	}
	_ = json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&c)
	name := c.FormalNam
	if name == "" {
		name = c.Name
	}
	respondJSON(w, http.StatusOK, map[string]any{"ok": true, "message": "连接成功", "contest_name": name, "start_time": c.StartTime, "latency_ms": d.Milliseconds()})
}

// handleAutoMatchTeams POST /upstream/teams/auto-match —— 拉取评测系统队伍列表，按编号、评测账号、队名依次匹配。
func (s *Server) handleAutoMatchTeams(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	_, cfg := s.loadUpstreamCfg(cid)
	if cfg.BaseURL == "" {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "请先保存连接设置"})
		return
	}
	resp, _, err := s.upstreamGet(cfg, cfg.feedBase(cid)+"/teams")
	if err != nil {
		respondJSON(w, http.StatusBadGateway, map[string]string{"error": "无法连接评测系统：" + err.Error()})
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		respondJSON(w, http.StatusBadGateway, map[string]string{"error": fmt.Sprintf("读取评测系统队伍失败（HTTP %d）", resp.StatusCode)})
		return
	}
	var up []struct {
		ID    string `json:"id"`
		Name  string `json:"name"`
		Label string `json:"label"`
		ICPC  string `json:"icpc_id"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 32<<20)).Decode(&up); err != nil {
		respondJSON(w, http.StatusBadGateway, map[string]string{"error": "评测系统返回的队伍列表格式无法识别"})
		return
	}
	type local struct{ id, icpc, user, name string }
	var locals []local
	if rows, err := s.Store.DB.Query(`SELECT id, COALESCE(icpc_id,''), COALESCE(oj_username,''), name FROM teams WHERE contest_id = ?`, cid); err == nil {
		for rows.Next() {
			var l local
			if rows.Scan(&l.id, &l.icpc, &l.user, &l.name) == nil {
				locals = append(locals, l)
			}
		}
		rows.Close()
	}
	// 手动指定的保留
	manual := map[string]string{}
	if rows, err := s.Store.DB.Query(`SELECT upstream_id, team_id FROM upstream_team_map WHERE contest_id = ? AND manual = 1`, cid); err == nil {
		for rows.Next() {
			var u, t string
			if rows.Scan(&u, &t) == nil {
				manual[u] = t
			}
		}
		rows.Close()
	}
	taken := map[string]bool{}
	for _, t := range manual {
		taken[t] = true
	}
	matched := 0
	tx, err := s.Store.DB.Begin()
	if err != nil {
		respondJSON(w, http.StatusInternalServerError, map[string]string{"error": "保存失败"})
		return
	}
	_, _ = tx.Exec(`DELETE FROM upstream_team_map WHERE contest_id = ? AND manual = 0`, cid)
	for _, u := range up {
		if u.ID == "" {
			continue
		}
		if _, ok := manual[u.ID]; ok {
			_, _ = tx.Exec(`UPDATE upstream_team_map SET upstream_name = ? WHERE contest_id = ? AND upstream_id = ?`, u.Name, cid, u.ID)
			matched++
			continue
		}
		found := ""
		for _, pick := range []func(l local) bool{
			func(l local) bool { return l.id == u.ID },
			func(l local) bool { return l.icpc != "" && (l.icpc == u.ID || l.icpc == u.ICPC) },
			func(l local) bool { return l.user != "" && (l.user == u.ID || l.user == u.Label || l.user == u.Name) },
			func(l local) bool {
				return l.name != "" && strings.TrimSuffix(l.name, "*") == strings.TrimSuffix(u.Name, "*")
			},
		} {
			for _, l := range locals {
				if !taken[l.id] && pick(l) {
					found = l.id
					break
				}
			}
			if found != "" {
				break
			}
		}
		if found != "" {
			taken[found] = true
			matched++
		}
		_, _ = tx.Exec(`INSERT INTO upstream_team_map (contest_id, upstream_id, upstream_name, team_id, manual) VALUES (?, ?, ?, ?, 0)`, cid, u.ID, u.Name, found)
	}
	if err := tx.Commit(); err != nil {
		respondJSON(w, http.StatusInternalServerError, map[string]string{"error": "保存失败"})
		return
	}
	adapter.InvalidateTeamMap(cid)
	s.auditFromReq(r, cid, "自动匹配评测队伍", "contest", cid, fmt.Sprintf("上游 %d 队，匹配 %d 队", len(up), matched), "low")
	respondJSON(w, http.StatusOK, map[string]int{"upstream": len(up), "matched": matched})
}

// handleSetTeamMap PUT /upstream/teams/{tid} {upstream_id} —— 手动指定；upstream_id 为空表示取消映射。
func (s *Server) handleSetTeamMap(w http.ResponseWriter, r *http.Request) {
	cid, tid := r.PathValue("cid"), r.PathValue("tid")
	var req struct {
		UpstreamID string `json:"upstream_id"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	req.UpstreamID = strings.TrimSpace(req.UpstreamID)
	var n int
	_ = s.Store.DB.QueryRow(`SELECT COUNT(*) FROM teams WHERE contest_id = ? AND id = ?`, cid, tid).Scan(&n)
	if n == 0 {
		respondJSON(w, http.StatusNotFound, map[string]string{"error": "队伍不存在"})
		return
	}
	_, _ = s.Store.DB.Exec(`UPDATE upstream_team_map SET team_id = '', manual = 0 WHERE contest_id = ? AND team_id = ?`, cid, tid)
	if req.UpstreamID != "" {
		var other string
		_ = s.Store.DB.QueryRow(`SELECT team_id FROM upstream_team_map WHERE contest_id = ? AND upstream_id = ? AND manual = 1`, cid, req.UpstreamID).Scan(&other)
		if other != "" && other != tid {
			respondJSON(w, http.StatusConflict, map[string]string{"error": "该评测账号已手动指定给其他队伍"})
			return
		}
		res, _ := s.Store.DB.Exec(`UPDATE upstream_team_map SET team_id = ?, manual = 1 WHERE contest_id = ? AND upstream_id = ?`, tid, cid, req.UpstreamID)
		if c, _ := res.RowsAffected(); c == 0 {
			_, _ = s.Store.DB.Exec(`INSERT INTO upstream_team_map (contest_id, upstream_id, upstream_name, team_id, manual) VALUES (?, ?, '', ?, 1)`, cid, req.UpstreamID, tid)
		}
	}
	adapter.InvalidateTeamMap(cid)
	s.auditFromReq(r, cid, "指定评测队伍映射", "team", tid, req.UpstreamID, "low")
	respondJSON(w, http.StatusOK, map[string]bool{"saved": true})
}

// handleReplayUpload POST /upstream/replay（multipart：file、speed）—— 演练用：回放历史事件文件。
func (s *Server) handleReplayUpload(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	if err := r.ParseMultipartForm(64 << 20); err != nil {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "文件过大或格式错误"})
		return
	}
	speed, _ := strconv.ParseFloat(r.FormValue("speed"), 64)
	if speed != 1 && speed != 10 && speed != 20 && speed != 100 {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "倍速只能是 1×、10×、20×、100×"})
		return
	}
	f, fh, err := r.FormFile("file")
	if err != nil {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "请选择事件文件"})
		return
	}
	defer f.Close()
	dir := filepath.Join(s.Cfg.DataDir, "replay", safeSegment(cid))
	_ = os.MkdirAll(dir, 0755)
	path := filepath.Join(dir, "event-feed.ndjson")
	out, err := os.Create(path)
	if err != nil {
		respondJSON(w, http.StatusInternalServerError, map[string]string{"error": "保存失败"})
		return
	}
	_, _ = io.Copy(out, f)
	out.Close()
	if _, err := s.Adapter.ReplayNDJSONFile(cid, path, speed); err != nil {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	s.auditFromReq(r, cid, "开始演练回放", "contest", cid, fmt.Sprintf("%s %.0f×", fh.Filename, speed), "high")
	respondJSON(w, http.StatusOK, map[string]string{"status": "replay_started"})
}

// handleStopUpstream POST /upstream/stop —— 停止回放或同步。
func (s *Server) handleStopUpstream(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	wasReplay := false
	for _, x := range s.Adapter.AllStatuses() {
		if x.ContestID == cid && x.Running && x.UpstreamType == "replay" {
			wasReplay = true
		}
	}
	s.Adapter.Stop(cid)
	resumed := false
	if _, cfg := s.loadUpstreamCfg(cid); wasReplay && cfg.Enabled {
		// 回放结束后恢复正式同步
		s.startUpstream(cid)
		resumed = true
	}
	s.auditFromReq(r, cid, "停止评测同步 / 回放", "contest", cid, "", "medium")
	respondJSON(w, http.StatusOK, map[string]bool{"stopped": true, "resumed": resumed})
}
