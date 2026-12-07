package cds

import (
	"bytes"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"xcpc-hub/server/internal/bus"
	"xcpc-hub/server/internal/storage"
)

var DefaultBalloonPalette = []struct {
	Label string
	RGB   string
	Name  string
}{
	{"A", "#EF4444", "红色"},
	{"B", "#3B82F6", "蓝色"},
	{"C", "#10B981", "绿色"},
	{"D", "#F59E0B", "黄色"},
	{"E", "#8B5CF6", "紫色"},
	{"F", "#EC4899", "粉色"},
	{"G", "#F97316", "橙色"},
	{"H", "#06B6D4", "青色"},
	{"I", "#FFFFFF", "白色"},
	{"J", "#111827", "黑色"},
	{"K", "#84CC16", "草绿"},
	{"L", "#D946EF", "洋红"},
	{"M", "#FACC15", "金色"},
}

type OnACCallback func(contestID, submissionID, teamID, problemID string, isFirstBlood bool)
type OnSubmissionAuditCallback func(contestID, submissionID, teamID, clientIP string)

type Engine struct {
	Store      *storage.Store
	Bus        *bus.EventBus
	OnAC       OnACCallback
	OnSubAudit OnSubmissionAuditCallback

	feedBootstrapMu sync.Mutex
}

func NewEngine(store *storage.Store, evBus *bus.EventBus) *Engine {
	return &Engine{Store: store, Bus: evBus}
}

func IsPrivilegedRole(role string) bool {
	switch role {
	case "admin", "staff", "judge", "balloon", "analyst", "presAdmin", "proctor",
		"sys_admin", "director", "tech_support", "registrar", "balloon_coord",
		"broadcast_dir", "observer", "photographer", "runner", "multi":
		return true
	default:
		return false
	}
}

func (e *Engine) ResolveCaller(r *http.Request) (username, role string) {
	resolveByToken := func(tok string) (string, string, bool) {
		if tok == "" {
			return "", "", false
		}
		var u, rl, st string
		if err := e.Store.DB.QueryRow(`SELECT username, role, COALESCE(status,'active') FROM portal_users WHERE api_token = ?`, tok).Scan(&u, &rl, &st); err == nil {
			if st == "disabled" {
				return "", "", false
			}
			return u, rl, true
		}
		// Check hashed api_tokens table
		th := storage.HashPassword(tok)
		var uid, rev, exp string
		if err := e.Store.DB.QueryRow(`SELECT user_id, COALESCE(revoked_at,''), COALESCE(expires_at,'') FROM api_tokens WHERE token_hash = ?`, th).Scan(&uid, &rev, &exp); err == nil && rev == "" {
			if exp == "" || exp > time.Now().Format(time.RFC3339) {
				if err2 := e.Store.DB.QueryRow(`SELECT username, role FROM portal_users WHERE id = ? AND COALESCE(status,'active') != 'disabled'`, uid).Scan(&u, &rl); err2 == nil {
					_, _ = e.Store.DB.Exec(`UPDATE api_tokens SET last_used_at = ? WHERE token_hash = ?`, time.Now().Format(time.RFC3339), th)
					return u, rl, true
				}
			}
		}
		// Check external tool_accounts table
		var tu, tscope, texp string
		if err := e.Store.DB.QueryRow(`SELECT username, role_scope, COALESCE(expires_at,'') FROM tool_accounts WHERE api_token = ?`, tok).Scan(&tu, &tscope, &texp); err == nil {
			if texp != "" && texp <= time.Now().Format(time.RFC3339) {
				e.LogToolEvent(tu, "expired", requestIP(r), "账号已过期")
			}
			if (texp == "" || texp > time.Now().Format(time.RFC3339)) && e.toolAuthCheck(r, tu) {
				_, _ = e.Store.DB.Exec(`UPDATE tool_accounts SET last_connected_at = ? WHERE api_token = ?`, time.Now().Format(time.RFC3339), tok)
				mapped := "public"
				switch tscope {
				case "admin", "manage":
					mapped = "presAdmin"
				case "presentation":
					mapped = "presentation"
				case "balloon":
					mapped = "balloon"
				case "analyst", "live":
					mapped = "analyst"
				}
				return tu, mapped, true
			}
		}
		return "", "", false
	}

	// 1. Bearer token
	auth := r.Header.Get("Authorization")
	if strings.HasPrefix(auth, "Bearer ") {
		tok := strings.TrimSpace(strings.TrimPrefix(auth, "Bearer "))
		if u, rl, ok := resolveByToken(tok); ok {
			return u, rl
		}
	}
	// 2. Basic Auth (CDSAuth & external tool accounts compatible)
	if strings.HasPrefix(auth, "Basic ") {
		raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(auth, "Basic "))
		if err == nil {
			parts := strings.SplitN(string(raw), ":", 2)
			if len(parts) == 2 {
				var rl, st string
				err := e.Store.DB.QueryRow(`SELECT role, COALESCE(status,'active') FROM portal_users WHERE username = ? AND password_hash = ?`,
					parts[0], storage.HashPassword(parts[1])).Scan(&rl, &st)
				if err == nil && st != "disabled" {
					return parts[0], rl
				}
				var tscope, texp string
				if err2 := e.Store.DB.QueryRow(`SELECT role_scope, COALESCE(expires_at,'') FROM tool_accounts WHERE username = ? AND password_hash = ?`,
					parts[0], storage.HashPassword(parts[1])).Scan(&tscope, &texp); err2 != nil {
					e.LogToolEvent(parts[0], "auth_failed", requestIP(r), "密码错误")
				} else if texp != "" && texp <= time.Now().Format(time.RFC3339) {
					e.LogToolEvent(parts[0], "expired", requestIP(r), "账号已过期")
				} else if e.toolAuthCheck(r, parts[0]) {
					{
						_, _ = e.Store.DB.Exec(`UPDATE tool_accounts SET last_connected_at = ? WHERE username = ?`, time.Now().Format(time.RFC3339), parts[0])
						switch tscope {
						case "admin", "manage":
							return parts[0], "presAdmin"
						case "presentation":
							return parts[0], "presentation"
						case "balloon":
							return parts[0], "balloon"
						case "analyst", "live":
							return parts[0], "analyst"
						default:
							return parts[0], "public"
						}
					}
				}
			}
		}
	}
	// 3. Query token fallback (?token=...)
	if qtok := r.URL.Query().Get("token"); qtok != "" {
		if u, rl, ok := resolveByToken(qtok); ok {
			return u, rl
		}
	}
	return "anonymous", "public"
}

func (e *Engine) AppendEvent(contestID, evType string, entityID *string, data interface{}, isFrozen bool) (bus.FeedEvent, error) {
	raw, err := json.Marshal(data)
	if err != nil {
		return bus.FeedEvent{}, err
	}
	frozenInt := 0
	if isFrozen {
		frozenInt = 1
	}
	now := time.Now().Format(time.RFC3339)
	res, err := e.Store.DB.Exec(`
		INSERT INTO clics_events (contest_id, token, event_type, entity_id, data_json, is_frozen, created_at)
		VALUES (?, '', ?, ?, ?, ?, ?)
	`, contestID, evType, entityID, string(raw), frozenInt, now)
	if err != nil {
		return bus.FeedEvent{}, err
	}
	seq, _ := res.LastInsertId()
	tok := fmt.Sprintf("cds%d", seq)
	_, _ = e.Store.DB.Exec(`UPDATE clics_events SET token = ? WHERE seq = ?`, tok, seq)

	fe := bus.FeedEvent{
		Seq:       seq,
		ContestID: contestID,
		Token:     tok,
		Type:      evType,
		ID:        entityID,
		Data:      raw,
		IsFrozen:  isFrozen,
	}
	e.Bus.PublishFeed(fe)
	return fe, nil
}

// SanitizeEventForRole applies CDS freeze policy dynamically without mutating stored raw events.
func (e *Engine) SanitizeEventForRole(contestID string, ev bus.FeedEvent, role string, contestFrozen bool) bus.FeedEvent {
	// Legacy Hub snapshots used the same timestamp for finalized and end_of_updates.
	if ev.Type == "state" {
		var state map[string]json.RawMessage
		if json.Unmarshal(ev.Data, &state) == nil && len(state["finalized"]) > 0 &&
			string(state["finalized"]) != "null" && bytes.Equal(state["finalized"], state["end_of_updates"]) {
			delete(state, "end_of_updates")
			ev.Data, _ = json.Marshal(state)
		}
	}
	if IsPrivilegedRole(role) {
		return ev
	}
	if ev.Type == "teams" {
		var team map[string]json.RawMessage
		if json.Unmarshal(ev.Data, &team) == nil && team["desktop"] != nil {
			delete(team, "desktop")
			ev.Data, _ = json.Marshal(team)
		}
	}
	if contestFrozen && ev.Type == "judgements" && ev.IsFrozen {
		var m map[string]interface{}
		if json.Unmarshal(ev.Data, &m) == nil {
			masked := map[string]interface{}{
				"id":                 m["id"],
				"submission_id":      m["submission_id"],
				"start_time":         m["start_time"],
				"start_contest_time": m["start_contest_time"],
			}
			raw, _ := json.Marshal(masked)
			ev.Data = raw
		}
	}
	return ev
}

func (e *Engine) IsContestFrozenForPublic(contestID string) bool {
	var frozenAt, thawedAt sql.NullString
	err := e.Store.DB.QueryRow(`SELECT frozen_at, thawed_at FROM contests WHERE id = ?`, contestID).Scan(&frozenAt, &thawedAt)
	if err != nil {
		return false
	}
	return frozenAt.Valid && frozenAt.String != "" && (!thawedAt.Valid || thawedAt.String == "")
}

// ThawFrozenJudgements unfreezes all frozen judgements for a contest and appends fresh unmasked
// judgement events to clics_events so already-connected public event-feed consumers receive them.
func (e *Engine) ThawFrozenJudgements(contestID string) int {
	rows, err := e.Store.DB.Query(`
		SELECT id, submission_id, judgement_type_id, start_time, start_contest_time, end_time, end_contest_time
		FROM judgements WHERE contest_id = ? AND is_frozen = 1
		ORDER BY start_contest_time ASC, id ASC
	`, contestID)
	if err != nil {
		return 0
	}
	type thawedRow struct {
		id, subID, jtype, st, sct, et, ect string
	}
	var list []thawedRow
	for rows.Next() {
		var tr thawedRow
		if rows.Scan(&tr.id, &tr.subID, &tr.jtype, &tr.st, &tr.sct, &tr.et, &tr.ect) == nil {
			list = append(list, tr)
		}
	}
	rows.Close()

	_, _ = e.Store.DB.Exec(`UPDATE judgements SET is_frozen = 0 WHERE contest_id = ? AND is_frozen = 1`, contestID)
	emitted := 0
	for _, tr := range list {
		idCopy := tr.id
		payload := map[string]interface{}{
			"id":                 tr.id,
			"submission_id":      tr.subID,
			"judgement_type_id":  tr.jtype,
			"start_time":         tr.st,
			"start_contest_time": tr.sct,
			"end_time":           tr.et,
			"end_contest_time":   tr.ect,
		}
		if _, err := e.AppendEvent(contestID, "judgements", &idCopy, payload, false); err == nil {
			emitted++
		}
	}
	return emitted
}

// BuildGraftedTeams outputs CLICS-compliant teams enriched with seat labels, room 3D coordinates, org mapping, and desktop HLS stream links.
func (e *Engine) BuildGraftedTeams(contestID string, privileged bool) ([]map[string]interface{}, error) {
	var mode string
	_ = e.Store.DB.QueryRow(`SELECT mode FROM contests WHERE id = ?`, contestID).Scan(&mode)

	// 组织名先读完再查队伍：两个结果集同时打开会占用两个连接，高并发时连接池互相等待导致整个服务卡死。
	orgNames := map[string]string{}
	if orgRows, err := e.Store.DB.Query(`SELECT id, name FROM organizations WHERE contest_id = ?`, contestID); err == nil {
		for orgRows.Next() {
			var oid, oname string
			if orgRows.Scan(&oid, &oname) == nil {
				orgNames[oid] = oname
			}
		}
		orgRows.Close()
	}

	rows, err := e.Store.DB.Query(`
		SELECT t.id, t.icpc_id, t.org_id, t.name, t.display_name, t.department_name, t.class_name,
		       t.group_ids, t.is_star, t.hidden, t.disqualified, t.avatar_url, t.photo_url,
		       COALESCE(s.seat_code, ''), COALESCE(s.pos_x, 0), COALESCE(s.pos_y, 0), COALESCE(r.floor_z, 1),
		       COALESCE(r.name, ''), COALESCE(d.hls_stream_url, '')
		FROM teams t
		LEFT JOIN seat_assignments sa ON sa.contest_id = t.contest_id AND sa.team_id = t.id
		LEFT JOIN seats s ON s.id = sa.seat_id
		LEFT JOIN rooms r ON r.id = s.room_id
		LEFT JOIN devices d ON d.seat_id = s.id AND d.status = 'online'
		WHERE t.contest_id = ?
		ORDER BY t.id
	`, contestID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []map[string]interface{}
	seqIdx := 0
	for rows.Next() {
		seqIdx++
		var id, icpcID, orgID, name, dispName, dept, cls, groupsRaw, avatarURL, photoURL, seatCode, roomName, hlsURL string
		var isStar, hidden, disq, floorZ int
		var posX, posY float64
		if err := rows.Scan(&id, &icpcID, &orgID, &name, &dispName, &dept, &cls, &groupsRaw, &isStar, &hidden, &disq, &avatarURL, &photoURL,
			&seatCode, &posX, &posY, &floorZ, &roomName, &hlsURL); err != nil {
			continue
		}

		// Normalize label: prefer physical seat_code; never leak 19-digit snowflake IDs as display label
		label := seatCode
		if label == "" {
			if len(id) <= 6 {
				label = id
			} else {
				label = fmt.Sprintf("T%03d", seqIdx)
			}
		}

		// Localization display_name template
		actualDisplay := dispName
		if actualDisplay == "" {
			if mode == "school" && cls != "" {
				actualDisplay = fmt.Sprintf("%s %s", cls, name)
			} else if orgName := orgNames[orgID]; orgName != "" && mode == "multi_school" {
				actualDisplay = fmt.Sprintf("%s: %s", orgName, name)
			} else {
				actualDisplay = name
			}
		}

		var groupIDs []string
		_ = json.Unmarshal([]byte(groupsRaw), &groupIDs)
		if len(groupIDs) == 0 {
			groupIDs = []string{"participants"}
		}

		item := map[string]interface{}{
			"id":           id,
			"icpc_id":      icpcID,
			"label":        label,
			"name":         name,
			"display_name": actualDisplay,
			"group_ids":    groupIDs,
			"hidden":       hidden == 1,
		}
		if orgID != "" {
			item["organization_id"] = orgID
		}
		effectivePhoto := photoURL
		if effectivePhoto == "" {
			effectivePhoto = avatarURL
		}
		if effectivePhoto != "" {
			item["photo"] = []map[string]interface{}{
				{"href": effectivePhoto, "filename": "photo.jpg", "mime": "image/jpeg"},
			}
		}
		if avatarURL != "" {
			item["avatar_url"] = avatarURL
		}
		if photoURL != "" {
			item["site_photo_url"] = photoURL
		}
		if seatCode != "" {
			item["location"] = map[string]interface{}{
				"x":           posX,
				"y":           posY,
				"z":           floorZ,
				"description": fmt.Sprintf("%s %s", roomName, seatCode),
			}
		}
		if privileged && hlsURL != "" {
			item["desktop"] = []map[string]interface{}{
				{
					"href":     fmt.Sprintf("/stream/%s/teams/%s/desktop/live.m3u8", contestID, id),
					"filename": "live.m3u8",
					"mime":     "application/vnd.apple.mpegurl",
				},
			}
		}
		out = append(out, item)
	}
	return out, nil
}

type ScoreboardRow struct {
	Rank     int                    `json:"rank"`
	TeamID   string                 `json:"team_id"`
	Score    map[string]interface{} `json:"score"`
	Problems []map[string]interface{} `json:"problems"`
}

func (e *Engine) ComputeScoreboard(contestID string, privileged bool) (map[string]interface{}, error) {
	return e.ComputeScoreboardWithMode(contestID, privileged, "standard")
}

// ComputeScoreboardWithMode computes standard, optimistic (all pending frozen solved),
// or projected (pending frozen solved when historical problem AC rate >= 40%) standings.
func (e *Engine) ComputeScoreboardWithMode(contestID string, privileged bool, mode string) (map[string]interface{}, error) {
	var penaltyMin int
	err := e.Store.DB.QueryRow(`SELECT penalty_minutes FROM contests WHERE id = ?`, contestID).Scan(&penaltyMin)
	if err != nil {
		penaltyMin = 20
	}
	hideFrozen := e.IsContestFrozenForPublic(contestID) && !privileged

	type probDef struct {
		ID      string
		Label   string
		Ordinal int
	}
	var probs []probDef
	pRows, err := e.Store.DB.Query(`SELECT id, label, ordinal FROM problems WHERE contest_id = ? ORDER BY ordinal, label`, contestID)
	if err != nil {
		return nil, err
	}
	for pRows.Next() {
		var p probDef
		if pRows.Scan(&p.ID, &p.Label, &p.Ordinal) == nil {
			probs = append(probs, p)
		}
	}
	pRows.Close()

	type teamMeta struct {
		ID     string
		IsStar bool
		Hidden bool
		Disq   bool
	}
	var teams []teamMeta
	tRows, err := e.Store.DB.Query(`SELECT id, is_star, hidden, disqualified FROM teams WHERE contest_id = ? ORDER BY id`, contestID)
	if err != nil {
		return nil, err
	}
	for tRows.Next() {
		var tm teamMeta
		var st, hd, dq int
		if tRows.Scan(&tm.ID, &st, &hd, &dq) == nil {
			tm.IsStar = st == 1
			tm.Hidden = hd == 1
			tm.Disq = dq == 1
			if !tm.Hidden || privileged {
				teams = append(teams, tm)
			}
		}
	}
	tRows.Close()

	type subRec struct {
		ID          string
		TeamID      string
		ProbID      string
		ContestTime string
		Verdict     string
		IsFrozen    bool
	}
	sRows, err := e.Store.DB.Query(`
		SELECT s.id, s.team_id, s.problem_id, s.contest_time,
		       COALESCE(j.judgement_type_id, ''), COALESCE(j.is_frozen, 0)
		FROM submissions s
		LEFT JOIN judgements j ON j.contest_id = s.contest_id AND j.submission_id = s.id
		WHERE s.contest_id = ?
		ORDER BY s.contest_time ASC, s.id ASC
	`, contestID)
	if err != nil {
		return nil, err
	}
	var subs []subRec
	for sRows.Next() {
		var r subRec
		var frz int
		if sRows.Scan(&r.ID, &r.TeamID, &r.ProbID, &r.ContestTime, &r.Verdict, &frz) == nil {
			r.IsFrozen = frz == 1
			subs = append(subs, r)
		}
	}
	sRows.Close()

	type cellStat struct {
		judged    int
		pending   int
		solved    bool
		solveMin  int
		solveSec  float64
		firstToSolve bool
	}

	grid := make(map[string]map[string]*cellStat, len(teams))
	for _, tm := range teams {
		m := make(map[string]*cellStat, len(probs))
		for _, p := range probs {
			m[p.ID] = &cellStat{}
		}
		grid[tm.ID] = m
	}

	// Pre-compute visible problem AC rates for projected scoreboard mode
	probVisibleTotal := make(map[string]int)
	probVisibleAC := make(map[string]int)
	if mode == "projected" {
		for _, s := range subs {
			if s.Verdict != "" && !(hideFrozen && s.IsFrozen) && s.Verdict != "CE" {
				probVisibleTotal[s.ProbID]++
				if s.Verdict == "AC" {
					probVisibleAC[s.ProbID]++
				}
			}
		}
	}

	firstSolveSec := make(map[string]float64)
	for _, s := range subs {
		tmMap, ok := grid[s.TeamID]
		if !ok {
			continue
		}
		cell, ok := tmMap[s.ProbID]
		if !ok || cell.solved {
			continue
		}
		if s.Verdict == "" || (hideFrozen && s.IsFrozen) {
			if mode == "optimistic" {
				sec := parseRelTimeSec(s.ContestTime)
				cell.judged++
				cell.solved = true
				cell.solveMin = int(sec) / 60
				cell.solveSec = sec
				continue
			}
			if mode == "projected" && probVisibleTotal[s.ProbID] > 0 && float64(probVisibleAC[s.ProbID])/float64(probVisibleTotal[s.ProbID]) >= 0.4 {
				sec := parseRelTimeSec(s.ContestTime)
				cell.judged++
				cell.solved = true
				cell.solveMin = int(sec) / 60
				cell.solveSec = sec
				continue
			}
			cell.pending++
			continue
		}
		if s.Verdict == "CE" {
			// Compile error carries no penalty in standard ICPC rules
			continue
		}
		sec := parseRelTimeSec(s.ContestTime)
		if s.Verdict == "AC" {
			cell.judged++
			cell.solved = true
			cell.solveMin = int(sec) / 60
			cell.solveSec = sec
			if prev, exists := firstSolveSec[s.ProbID]; !exists || sec < prev {
				firstSolveSec[s.ProbID] = sec
			}
		} else {
			cell.judged++
		}
	}

	// Mark first_to_solve
	for _, tm := range teams {
		if tm.Disq {
			continue
		}
		for _, p := range probs {
			c := grid[tm.ID][p.ID]
			if c.solved {
				if best, ok := firstSolveSec[p.ID]; ok && c.solveSec == best {
					c.firstToSolve = true
				}
			}
		}
	}

	type teamScore struct {
		meta      teamMeta
		solved    int
		totalTime int
		lastSolve int
		cells     []map[string]interface{}
	}
	var ranked []teamScore
	for _, tm := range teams {
		ts := teamScore{meta: tm}
		for _, p := range probs {
			c := grid[tm.ID][p.ID]
			entry := map[string]interface{}{
				"problem_id":  p.ID,
				"num_judged":  c.judged,
				"num_pending": c.pending,
				"solved":      c.solved && !tm.Disq,
			}
			if c.solved && !tm.Disq {
				entry["time"] = c.solveMin
				entry["first_to_solve"] = c.firstToSolve
				ts.solved++
				ts.totalTime += c.solveMin + (c.judged-1)*penaltyMin
				if c.solveMin > ts.lastSolve {
					ts.lastSolve = c.solveMin
				}
			}
			ts.cells = append(ts.cells, entry)
		}
		ranked = append(ranked, ts)
	}

	sort.Slice(ranked, func(i, j int) bool {
		if ranked[i].meta.Disq != ranked[j].meta.Disq {
			return !ranked[i].meta.Disq
		}
		if ranked[i].solved != ranked[j].solved {
			return ranked[i].solved > ranked[j].solved
		}
		if ranked[i].totalTime != ranked[j].totalTime {
			return ranked[i].totalTime < ranked[j].totalTime
		}
		if ranked[i].lastSolve != ranked[j].lastSolve {
			return ranked[i].lastSolve < ranked[j].lastSolve
		}
		return ranked[i].meta.ID < ranked[j].meta.ID
	})

	rowsOut := make([]ScoreboardRow, 0, len(ranked))
	curRank := 0
	for i, r := range ranked {
		if i == 0 || r.solved != ranked[i-1].solved || r.totalTime != ranked[i-1].totalTime {
			curRank = i + 1
		}
		rowsOut = append(rowsOut, ScoreboardRow{
			Rank:   curRank,
			TeamID: r.meta.ID,
			Score: map[string]interface{}{
				"num_solved": r.solved,
				"total_time": r.totalTime,
			},
			Problems: r.cells,
		})
	}

	stateObj, _ := e.GetContestState(contestID)
	return map[string]interface{}{
		"time":            time.Now().Format(time.RFC3339),
		"contest_time":    "0:00:00.000",
		"state":           stateObj,
		"rows":            rowsOut,
	}, nil
}

func (e *Engine) GetContestState(contestID string) (map[string]interface{}, error) {
	var started, frozen, ended, thawed, finalized, endOfUpdates sql.NullString
	err := e.Store.DB.QueryRow(`
		SELECT started_at, frozen_at, ended_at, thawed_at, finalized_at, end_of_updates_at
		FROM contests WHERE id = ?
	`, contestID).Scan(&started, &frozen, &ended, &thawed, &finalized, &endOfUpdates)
	if err != nil {
		return nil, err
	}
	nullOrStr := func(ns sql.NullString) interface{} {
		if ns.Valid && ns.String != "" {
			return ns.String
		}
		return nil
	}
	return map[string]interface{}{
		"started":        nullOrStr(started),
		"frozen":         nullOrStr(frozen),
		"ended":          nullOrStr(ended),
		"thawed":         nullOrStr(thawed),
		"finalized":      nullOrStr(finalized),
		"end_of_updates": nullOrStr(endOfUpdates),
	}, nil
}

// ParseProblemTestDataCount validates the integer used by the Contest API.
func ParseProblemTestDataCount(value interface{}) (int64, bool) {
	count, ok := value.(float64)
	if !ok || count < 0 || count > math.MaxInt32 || count != math.Trunc(count) {
		return 0, false
	}
	return int64(count), true
}

// IngestUpstreamEvent normalizes and persists a CLICS event, triggering balloon AC & anti-cheat IP callbacks.
func (e *Engine) IngestUpstreamEvent(contestID, evType string, entityID *string, rawData json.RawMessage) error {
	var contestStart, freezeDurSec int
	var startStr string
	var frozenAt sql.NullString
	_ = e.Store.DB.QueryRow(`SELECT start_time, duration_sec, freeze_duration_sec, frozen_at FROM contests WHERE id = ?`,
		contestID).Scan(&startStr, &contestStart, &freezeDurSec, &frozenAt)

	isFrozen := frozenAt.Valid && frozenAt.String != ""

	switch evType {
	case "contest":
		var m map[string]interface{}
		if json.Unmarshal(rawData, &m) == nil {
			name, _ := m["name"].(string)
			st, _ := m["start_time"].(string)
			dur := int(parseRelTimeSec(fmt.Sprint(m["duration"])))
			frz := int(parseRelTimeSec(fmt.Sprint(m["scoreboard_freeze_duration"])))
			pen := 20
			if pv, ok := m["penalty_time"].(float64); ok {
				pen = int(pv)
			}
			if dur <= 0 {
				dur = 14400
			}
			_, _ = e.Store.DB.Exec(`
				INSERT INTO contests (id, short_code, name, formal_name, start_time, duration_sec, freeze_duration_sec, penalty_minutes, created_at)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
				ON CONFLICT(id) DO UPDATE SET
					name=CASE WHEN excluded.name != '' THEN excluded.name ELSE contests.name END,
					start_time=CASE WHEN excluded.start_time != '' THEN excluded.start_time ELSE contests.start_time END,
					duration_sec=excluded.duration_sec,
					freeze_duration_sec=excluded.freeze_duration_sec,
					penalty_minutes=excluded.penalty_minutes
			`, contestID, contestID[maxInt(0, len(contestID)-4):], name, name, st, dur, frz, pen, time.Now().Format(time.RFC3339))
		}

	case "problems":
		var m map[string]interface{}
		if json.Unmarshal(rawData, &m) == nil {
			pid := fmt.Sprint(m["id"])
			lbl := fmt.Sprint(m["label"])
			pname := fmt.Sprint(m["name"])
			ord := 0
			if ov, ok := m["ordinal"].(float64); ok {
				ord = int(ov)
			}
			rgb, _ := m["rgb"].(string)
			cname, _ := m["color"].(string)
			// 创建赛事时预置的同题号题目（id 与上游不同）由上游题目接管，保留本地设置的气球颜色，避免同一题出现两条
			var localID, localRGB, localColor string
			if e.Store.DB.QueryRow(`SELECT id, rgb, color_name FROM problems WHERE contest_id = ? AND label = ? AND id != ? LIMIT 1`, contestID, lbl, pid).Scan(&localID, &localRGB, &localColor) == nil {
				var exists int
				_ = e.Store.DB.QueryRow(`SELECT COUNT(*) FROM problems WHERE contest_id = ? AND id = ?`, contestID, pid).Scan(&exists)
				if exists == 0 {
					_, _ = e.Store.DB.Exec(`UPDATE problems SET id = ? WHERE contest_id = ? AND id = ?`, pid, contestID, localID)
					_, _ = e.Store.DB.Exec(`UPDATE balloon_tasks SET problem_id = ? WHERE contest_id = ? AND problem_id = ?`, pid, contestID, localID)
				} else {
					_, _ = e.Store.DB.Exec(`DELETE FROM problems WHERE contest_id = ? AND id = ? AND NOT EXISTS (SELECT 1 FROM submissions s WHERE s.contest_id = ? AND s.problem_id = ?)`, contestID, localID, contestID, localID)
				}
				if rgb == "" && localRGB != "" {
					rgb, cname = localRGB, localColor
				}
			}
			if rgb == "" {
				pal := DefaultBalloonPalette[ord%len(DefaultBalloonPalette)]
				rgb = pal.RGB
				cname = pal.Name
			}
			count, hasCount := ParseProblemTestDataCount(m["test_data_count"])
			var countValue interface{}
			if hasCount {
				countValue = count
			}
			if _, err := e.Store.DB.Exec(`
				INSERT INTO problems (id, contest_id, label, name, ordinal, rgb, color_name, test_data_count)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?)
				ON CONFLICT(contest_id, id) DO UPDATE SET
					label=excluded.label, name=excluded.name, ordinal=excluded.ordinal,
					test_data_count=COALESCE(excluded.test_data_count, problems.test_data_count)
			`, pid, contestID, lbl, pname, ord, rgb, cname, countValue); err != nil {
				return err
			}
			if !hasCount {
				delete(m, "test_data_count")
				var saved sql.NullInt64
				if err := e.Store.DB.QueryRow(`SELECT test_data_count FROM problems WHERE contest_id=? AND id=?`, contestID, pid).Scan(&saved); err == nil && saved.Valid {
					m["test_data_count"] = saved.Int64
				}
			}
			m["rgb"] = rgb
			m["color"] = cname
			rawData, _ = json.Marshal(m)
			entityID = &pid
		}

	case "organizations":
		var m map[string]interface{}
		if json.Unmarshal(rawData, &m) == nil {
			oid := fmt.Sprint(m["id"])
			oname := fmt.Sprint(m["name"])
			fname, _ := m["formal_name"].(string)
			if fname == "" {
				fname = oname
			}
			_, _ = e.Store.DB.Exec(`
				INSERT INTO organizations (id, contest_id, icpc_id, name, formal_name)
				VALUES (?, ?, ?, ?, ?)
				ON CONFLICT(contest_id, id) DO UPDATE SET name=excluded.name, formal_name=excluded.formal_name
			`, oid, contestID, oid, oname, fname)
			entityID = &oid
		}

	case "teams":
		var m map[string]interface{}
		if json.Unmarshal(rawData, &m) == nil {
			tid := fmt.Sprint(m["id"])
			tname := fmt.Sprint(m["name"])
			hidden := 0
			if hv, ok := m["hidden"].(bool); ok && hv {
				hidden = 1
			}
			isStar := hidden
			if strings.HasSuffix(tname, "*") {
				isStar = 1
			}
			orgName, _ := m["organization_name"].(string)
			orgID, _ := m["organization_id"].(string)
			if orgID == "" && orgName != "" {
				orgID = "org_" + orgName
				_, _ = e.Store.DB.Exec(`INSERT OR IGNORE INTO organizations (id, contest_id, icpc_id, name, formal_name) VALUES (?, ?, ?, ?, ?)`,
					orgID, contestID, orgID, orgName, orgName)
			}
			dept, _ := m["department_name"].(string)
			cls, _ := m["class_name"].(string)
			_, _ = e.Store.DB.Exec(`
				INSERT INTO teams (id, contest_id, icpc_id, org_id, name, department_name, class_name, is_star, hidden)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
				ON CONFLICT(contest_id, id) DO UPDATE SET
					name=excluded.name,
					org_id=CASE WHEN excluded.org_id != '' THEN excluded.org_id ELSE teams.org_id END,
					hidden=excluded.hidden
			`, tid, contestID, tid, orgID, tname, dept, cls, isStar, hidden)

			// If upstream team already carries a short numeric seat label (like ZJYYCOJ's 1..161), auto-bind if seat exists
			if lbl, ok := m["label"].(string); ok && len(lbl) > 0 && len(lbl) <= 8 {
				var seatID string
				if err := e.Store.DB.QueryRow(`SELECT id FROM seats WHERE seat_code = ?`, lbl).Scan(&seatID); err == nil {
					_, _ = e.Store.DB.Exec(`INSERT OR IGNORE INTO seat_assignments (contest_id, seat_id, team_id, assigned_at) VALUES (?, ?, ?, ?)`,
						contestID, seatID, tid, time.Now().Format(time.RFC3339))
				}
			}
			entityID = &tid
		}

	case "submissions":
		var m map[string]interface{}
		if json.Unmarshal(rawData, &m) == nil {
			sid := fmt.Sprint(m["id"])
			tid := fmt.Sprint(m["team_id"])
			pid := fmt.Sprint(m["problem_id"])
			lid := fmt.Sprint(m["language_id"])
			stime, _ := m["time"].(string)
			ctime, _ := m["contest_time"].(string)
			cip, _ := m["x_client_ip"].(string)
			_, _ = e.Store.DB.Exec(`
				INSERT OR REPLACE INTO submissions (id, contest_id, team_id, problem_id, language_id, submit_time, contest_time, client_ip)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?)
			`, sid, contestID, tid, pid, lid, stime, ctime, cip)
			if cip != "" && e.OnSubAudit != nil {
				e.OnSubAudit(contestID, sid, tid, cip)
			}
			entityID = &sid
		}

	case "judgements":
		var m map[string]interface{}
		if json.Unmarshal(rawData, &m) == nil {
			jid := fmt.Sprint(m["id"])
			sid := fmt.Sprint(m["submission_id"])
			verdict, _ := m["judgement_type_id"].(string)
			st, _ := m["start_time"].(string)
			sct, _ := m["start_contest_time"].(string)
			et, _ := m["end_time"].(string)
			ect, _ := m["end_contest_time"].(string)

			// Check if submission happened in freeze window (e.g. contest duration - freeze_duration)
			if !isFrozen && contestStart > 0 && freezeDurSec > 0 && sct != "" {
				subSec := int(parseRelTimeSec(sct))
				if subSec >= (contestStart - freezeDurSec) {
					isFrozen = true
				}
			}
			frzInt := 0
			if isFrozen {
				frzInt = 1
			}
			_, _ = e.Store.DB.Exec(`
				INSERT OR REPLACE INTO judgements (id, contest_id, submission_id, judgement_type_id, start_time, start_contest_time, end_time, end_contest_time, is_frozen)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
			`, jid, contestID, sid, verdict, st, sct, et, ect, frzInt)

			if verdict == "AC" && e.OnAC != nil {
				var tid, pid string
				if err := e.Store.DB.QueryRow(`SELECT team_id, problem_id FROM submissions WHERE contest_id=? AND id=?`, contestID, sid).Scan(&tid, &pid); err == nil {
					var existingAC int
					_ = e.Store.DB.QueryRow(`
						SELECT COUNT(*) FROM judgements j
						JOIN submissions s ON s.contest_id=j.contest_id AND s.id=j.submission_id
						WHERE j.contest_id=? AND s.problem_id=? AND j.judgement_type_id='AC' AND j.id != ?
					`, contestID, pid, jid).Scan(&existingAC)
					e.OnAC(contestID, sid, tid, pid, existingAC == 0)
				}
			}
			entityID = &jid
		}

	case "state":
		var m map[string]interface{}
		if json.Unmarshal(rawData, &m) == nil {
			strPtr := func(k string) interface{} {
				if v, ok := m[k].(string); ok && v != "" {
					return v
				}
				return nil
			}
			_, _ = e.Store.DB.Exec(`
				UPDATE contests SET started_at=COALESCE(?, started_at), frozen_at=?, ended_at=COALESCE(?, ended_at),
					thawed_at=?, finalized_at=?, end_of_updates_at=?
				WHERE id=?
			`, strPtr("started"), strPtr("frozen"), strPtr("ended"), strPtr("thawed"), strPtr("finalized"), strPtr("end_of_updates"), contestID)
		}
	}

	_, err := e.AppendEvent(contestID, evType, entityID, json.RawMessage(rawData), isFrozen)
	return err
}

func parseRelTimeSec(rel string) float64 {
	rel = strings.TrimSpace(rel)
	if rel == "" || rel == "<nil>" {
		return 0
	}
	neg := false
	if strings.HasPrefix(rel, "-") {
		neg = true
		rel = rel[1:]
	}
	parts := strings.Split(rel, ":")
	if len(parts) != 3 {
		v, _ := strconv.ParseFloat(rel, 64)
		return v
	}
	h, _ := strconv.ParseFloat(parts[0], 64)
	m, _ := strconv.ParseFloat(parts[1], 64)
	s, _ := strconv.ParseFloat(parts[2], 64)
	tot := h*3600 + m*60 + s
	if neg {
		return -tot
	}
	return tot
}

func formatSecRelTime(sec int) string {
	h := sec / 3600
	m := (sec % 3600) / 60
	s := sec % 60
	return fmt.Sprintf("%d:%02d:%02d.000", h, m, s)
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
