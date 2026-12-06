package cds

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"xcpc-hub/server/internal/bus"
)

var standardJudgementTypes = []map[string]interface{}{
	{"id": "AC", "name": "Accepted", "penalty": false, "solved": true},
	{"id": "WA", "name": "Wrong Answer", "penalty": true, "solved": false},
	{"id": "TLE", "name": "Time Limit Exceeded", "penalty": true, "solved": false},
	{"id": "MLE", "name": "Memory Limit Exceeded", "penalty": true, "solved": false},
	{"id": "RTE", "name": "Run-Time Error", "penalty": true, "solved": false},
	{"id": "RE", "name": "Runtime Error", "penalty": true, "solved": false},
	{"id": "OLE", "name": "Output Limit Exceeded", "penalty": true, "solved": false},
	{"id": "PE", "name": "Presentation Error", "penalty": true, "solved": false},
	{"id": "CE", "name": "Compile Error", "penalty": false, "solved": false},
}

var standardLanguages = []map[string]interface{}{
	{"id": "1", "name": "C", "entry_point_required": false, "extensions": []string{"c"}},
	{"id": "2", "name": "C++", "entry_point_required": false, "extensions": []string{"cpp", "cc", "cxx"}},
	{"id": "3", "name": "Java", "entry_point_required": true, "extensions": []string{"java"}},
	{"id": "4", "name": "Python 2", "entry_point_required": false, "extensions": []string{"py"}},
	{"id": "5", "name": "Python 3", "entry_point_required": false, "extensions": []string{"py"}},
	{"id": "6", "name": "Kotlin", "entry_point_required": true, "extensions": []string{"kt"}},
	{"id": "cpp", "name": "C++", "entry_point_required": false, "extensions": []string{"cpp"}},
}

func (e *Engine) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api", e.handleAPIRoot)
	mux.HandleFunc("GET /api/", e.handleAPIRoot)
	mux.HandleFunc("GET /api/contests", e.handleListContests)
	mux.HandleFunc("GET /api/contests/{cid}", e.handleGetContest)
	mux.HandleFunc("GET /api/contests/{cid}/state", e.handleState)
	mux.HandleFunc("GET /api/contests/{cid}/access", e.handleAccess)
	mux.HandleFunc("GET /api/contests/{cid}/account", e.handleAccount)
	mux.HandleFunc("GET /api/contests/{cid}/accounts", e.handleAccounts)
	mux.HandleFunc("GET /api/contests/{cid}/judgement-types", e.handleJudgementTypes)
	mux.HandleFunc("GET /api/contests/{cid}/judgement-types/{id}", e.handleJudgementTypeByID)
	mux.HandleFunc("GET /api/contests/{cid}/languages", e.handleLanguages)
	mux.HandleFunc("GET /api/contests/{cid}/languages/{id}", e.handleLanguageByID)
	mux.HandleFunc("GET /api/contests/{cid}/problems", e.handleProblems)
	mux.HandleFunc("GET /api/contests/{cid}/problems/{id}", e.handleProblemByID)
	mux.HandleFunc("GET /api/contests/{cid}/groups", e.handleGroups)
	mux.HandleFunc("GET /api/contests/{cid}/groups/{id}", e.handleGroupByID)
	mux.HandleFunc("GET /api/contests/{cid}/organizations", e.handleOrganizations)
	mux.HandleFunc("GET /api/contests/{cid}/organizations/{id}", e.handleOrganizationByID)
	mux.HandleFunc("GET /api/contests/{cid}/teams", e.handleTeams)
	mux.HandleFunc("GET /api/contests/{cid}/teams/{id}", e.handleTeamByID)
	mux.HandleFunc("GET /api/contests/{cid}/persons", e.handlePersons)
	mux.HandleFunc("GET /api/contests/{cid}/team-members", e.handlePersons)
	mux.HandleFunc("GET /api/contests/{cid}/submissions", e.handleSubmissions)
	mux.HandleFunc("GET /api/contests/{cid}/submissions/{id}", e.handleSubmissionByID)
	mux.HandleFunc("GET /api/contests/{cid}/judgements", e.handleJudgements)
	mux.HandleFunc("GET /api/contests/{cid}/judgements/{id}", e.handleJudgementByID)
	mux.HandleFunc("GET /api/contests/{cid}/runs", e.handleEmptyArray)
	mux.HandleFunc("GET /api/contests/{cid}/clarifications", e.handleClarifications)
	mux.HandleFunc("GET /api/contests/{cid}/commentaries", e.handleEmptyArray)
	mux.HandleFunc("GET /api/contests/{cid}/awards", e.handleAwards)
	mux.HandleFunc("GET /api/contests/{cid}/awards/{id}", e.handleAwardByID)
	mux.HandleFunc("GET /api/contests/{cid}/scoreboard", e.handleScoreboard)
	mux.HandleFunc("GET /api/contests/{cid}/optimisticScoreboard", e.handleOptimisticScoreboard)
	mux.HandleFunc("GET /api/contests/{cid}/projectedScoreboard", e.handleProjectedScoreboard)
	mux.HandleFunc("GET /api/contests/{cid}/event-feed", e.handleEventFeed)
}

func (e *Engine) handleAPIRoot(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/api" && r.URL.Path != "/api/" {
		http.NotFound(w, r)
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"version":     "2023-06",
		"version_url": "https://ccs-specs.icpc.io/2023-06/contest_api",
		"name":        "XCPC-Hub Enhanced Contest Data Server",
		"provider": map[string]interface{}{
			"name":    "XCPC-Hub",
			"version": "2.0.0",
		},
	})
}

func (e *Engine) buildContestObject(cid string) (map[string]interface{}, error) {
	var name, formalName, startTime, bannerURL string
	var durSec, frzSec, penMin int
	err := e.Store.DB.QueryRow(`
		SELECT name, formal_name, start_time, duration_sec, freeze_duration_sec, penalty_minutes, banner_url
		FROM contests WHERE id = ?
	`, cid).Scan(&name, &formalName, &startTime, &durSec, &frzSec, &penMin, &bannerURL)
	if err != nil {
		return nil, err
	}
	if formalName == "" {
		formalName = name
	}
	if startTime == "" {
		startTime = time.Now().Add(1 * time.Hour).Format("2006-01-02T15:04:05.000-07:00")
	}
	obj := map[string]interface{}{
		"id":                         cid,
		"name":                       name,
		"formal_name":                formalName,
		"start_time":                 startTime,
		"duration":                   formatSecRelTime(durSec),
		"scoreboard_freeze_duration": formatSecRelTime(frzSec),
		"scoreboard_type":            "pass-fail",
		"penalty_time":               penMin,
	}
	if bannerURL != "" {
		obj["banner"] = []map[string]interface{}{
			{"href": bannerURL, "filename": "banner.png", "mime": "image/png"},
		}
	}
	return obj, nil
}

func (e *Engine) handleListContests(w http.ResponseWriter, r *http.Request) {
	rows, err := e.Store.DB.Query(`SELECT id FROM contests ORDER BY created_at DESC`)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	// 先读完赛事编号再逐个构建，避免结果集未关闭时再占用连接
	var ids []string
	for rows.Next() {
		var cid string
		if rows.Scan(&cid) == nil {
			ids = append(ids, cid)
		}
	}
	rows.Close()
	list := make([]map[string]interface{}, 0)
	for _, cid := range ids {
		if obj, err := e.buildContestObject(cid); err == nil {
			list = append(list, obj)
		}
	}
	writeJSON(w, http.StatusOK, list)
}

func (e *Engine) handleGetContest(w http.ResponseWriter, r *http.Request) {
	obj, err := e.buildContestObject(r.PathValue("cid"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	writeJSON(w, http.StatusOK, obj)
}

func (e *Engine) handleState(w http.ResponseWriter, r *http.Request) {
	st, err := e.GetContestState(r.PathValue("cid"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (e *Engine) handleAccess(w http.ResponseWriter, r *http.Request) {
	_, role := e.ResolveCaller(r)
	caps := []string{}
	if role == "admin" {
		caps = []string{"contest_start", "admin_submit", "admin_clar", "commentary_submit"}
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"capabilities": caps,
		"endpoints": []map[string]interface{}{
			{"type": "contest", "properties": []string{"id", "name", "formal_name", "start_time", "duration", "scoreboard_freeze_duration", "penalty_time"}},
			{"type": "teams", "properties": []string{"id", "icpc_id", "label", "name", "display_name", "organization_id", "group_ids", "location", "desktop"}},
			{"type": "problems", "properties": []string{"id", "label", "name", "ordinal", "rgb", "color"}},
			{"type": "organizations", "properties": []string{"id", "icpc_id", "name", "formal_name", "logo"}},
			{"type": "submissions", "properties": []string{"id", "team_id", "problem_id", "language_id", "time", "contest_time"}},
			{"type": "judgements", "properties": []string{"id", "submission_id", "judgement_type_id", "start_time", "start_contest_time", "end_time", "end_contest_time"}},
			{"type": "awards", "properties": []string{"id", "citation", "team_ids"}},
		},
	})
}

func (e *Engine) handleAccount(w http.ResponseWriter, r *http.Request) {
	user, role := e.ResolveCaller(r)
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"id":       user,
		"username": user,
		"type":     role,
	})
}

func (e *Engine) handleAccounts(w http.ResponseWriter, r *http.Request) {
	_, role := e.ResolveCaller(r)
	if !IsPrivilegedRole(role) {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	rows, _ := e.Store.DB.Query(`SELECT id, username, role, team_id FROM portal_users`)
	defer func() {
		if rows != nil {
			rows.Close()
		}
	}()
	out := []map[string]interface{}{}
	for rows != nil && rows.Next() {
		var id, u, rl, tid string
		if rows.Scan(&id, &u, &rl, &tid) == nil {
			m := map[string]interface{}{"id": id, "username": u, "type": rl}
			if tid != "" {
				m["team_id"] = tid
			}
			out = append(out, m)
		}
	}
	writeJSON(w, http.StatusOK, out)
}

func (e *Engine) handleJudgementTypes(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, standardJudgementTypes)
}

func (e *Engine) handleJudgementTypeByID(w http.ResponseWriter, r *http.Request) {
	target := r.PathValue("id")
	for _, jt := range standardJudgementTypes {
		if jt["id"] == target {
			writeJSON(w, http.StatusOK, jt)
			return
		}
	}
	http.NotFound(w, r)
}

func (e *Engine) handleLanguages(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, standardLanguages)
}

func (e *Engine) handleLanguageByID(w http.ResponseWriter, r *http.Request) {
	target := r.PathValue("id")
	for _, l := range standardLanguages {
		if l["id"] == target {
			writeJSON(w, http.StatusOK, l)
			return
		}
	}
	http.NotFound(w, r)
}

func (e *Engine) listProblems(cid string) ([]map[string]interface{}, error) {
	rows, err := e.Store.DB.Query(`SELECT id, label, name, ordinal, rgb, color_name, time_limit_ms FROM problems WHERE contest_id = ? ORDER BY ordinal, label`, cid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []map[string]interface{}{}
	for rows.Next() {
		var id, lbl, name, rgb, cname string
		var ord, tl int
		if rows.Scan(&id, &lbl, &name, &ord, &rgb, &cname, &tl) == nil {
			out = append(out, map[string]interface{}{
				"id":         id,
				"label":      lbl,
				"name":       name,
				"ordinal":    ord,
				"rgb":        rgb,
				"color":      cname,
				"time_limit": float64(tl) / 1000.0,
			})
		}
	}
	return out, nil
}

func (e *Engine) handleProblems(w http.ResponseWriter, r *http.Request) {
	list, _ := e.listProblems(r.PathValue("cid"))
	writeJSON(w, http.StatusOK, applyCLICSListQuery(r, list))
}

func (e *Engine) handleProblemByID(w http.ResponseWriter, r *http.Request) {
	list, _ := e.listProblems(r.PathValue("cid"))
	id := r.PathValue("id")
	for _, p := range list {
		if p["id"] == id {
			writeJSON(w, http.StatusOK, applyCLICSItemOutput(r, p))
			return
		}
	}
	http.NotFound(w, r)
}

func (e *Engine) listGroups(cid string) []map[string]interface{} {
	rows, err := e.Store.DB.Query(`SELECT id, icpc_id, name, is_hidden FROM groups WHERE contest_id = ? ORDER BY sort_order, id`, cid)
	out := []map[string]interface{}{}
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var id, icpcID, name string
			var hidden int
			if rows.Scan(&id, &icpcID, &name, &hidden) == nil {
				out = append(out, map[string]interface{}{
					"id":      id,
					"icpc_id": icpcID,
					"name":    name,
					"hidden":  hidden == 1,
				})
			}
		}
	}
	if len(out) == 0 {
		out = append(out,
			map[string]interface{}{"id": "participants", "name": "正式参赛队", "hidden": false},
			map[string]interface{}{"id": "observers", "name": "打星邀请队", "hidden": true},
			map[string]interface{}{"id": "girls", "name": "女队赛道", "hidden": false},
		)
	}
	return out
}

func (e *Engine) handleGroups(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, applyCLICSListQuery(r, e.listGroups(r.PathValue("cid"))))
}

func (e *Engine) handleGroupByID(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	for _, g := range e.listGroups(r.PathValue("cid")) {
		if g["id"] == id {
			writeJSON(w, http.StatusOK, applyCLICSItemOutput(r, g))
			return
		}
	}
	http.NotFound(w, r)
}

func (e *Engine) listOrganizations(cid string) []map[string]interface{} {
	// 榜单显示名称：full 全称 / display 显示名称（默认）/ short 简称（学校与单位页设置，存于 locale_template.org_display）
	boardName := "display"
	var localeRaw string
	_ = e.Store.DB.QueryRow(`SELECT COALESCE(locale_template,'{}') FROM contests WHERE id = ?`, cid).Scan(&localeRaw)
	var doc struct {
		OrgDisplay struct {
			BoardName string `json:"board_name"`
		} `json:"org_display"`
	}
	if json.Unmarshal([]byte(localeRaw), &doc) == nil && doc.OrgDisplay.BoardName != "" {
		boardName = doc.OrgDisplay.BoardName
	}
	rows, err := e.Store.DB.Query(`SELECT id, icpc_id, name, formal_name, country, logo_url, COALESCE(display_name,''), COALESCE(short_name,''), COALESCE(name_en,''), COALESCE(short_name_en,''), COALESCE(logo_dark,''), COALESCE(brand_color,'') FROM organizations WHERE contest_id = ? ORDER BY id`, cid)
	out := []map[string]interface{}{}
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var id, icpcID, name, fname, country, logo, disp, short, nameEn, shortEn, logoDark, brand string
		if rows.Scan(&id, &icpcID, &name, &fname, &country, &logo, &disp, &short, &nameEn, &shortEn, &logoDark, &brand) == nil {
			if fname == "" {
				fname = name
			}
			if disp == "" {
				disp = name
			}
			switch boardName {
			case "full":
				name = fname
			case "short":
				if short != "" {
					name = short
				} else {
					name = disp
				}
			default:
				name = disp
			}
			if logo == "" {
				logo = fmt.Sprintf("/api/v1/media/badge/%s/%s.svg", cid, id)
			}
			m := map[string]interface{}{
				"id":          id,
				"icpc_id":     icpcID,
				"name":        name,
				"formal_name": fname,
				"logo": []map[string]interface{}{
					{"href": logo, "filename": "logo.svg", "mime": "image/svg+xml", "width": 128, "height": 128},
				},
			}
			if country != "" {
				m["country"] = country
			}
			// 扩展字段：大屏中英文与滚榜光效使用
			m["short_name"] = short
			m["name_en"] = nameEn
			m["short_name_en"] = shortEn
			if logoDark != "" {
				m["logo_dark"] = logoDark
			}
			if brand != "" {
				m["brand_color"] = brand
			}
			out = append(out, m)
		}
	}
	return out
}

func (e *Engine) handleOrganizations(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, applyCLICSListQuery(r, e.listOrganizations(r.PathValue("cid"))))
}

func (e *Engine) handleOrganizationByID(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	for _, o := range e.listOrganizations(r.PathValue("cid")) {
		if o["id"] == id {
			writeJSON(w, http.StatusOK, applyCLICSItemOutput(r, o))
			return
		}
	}
	http.NotFound(w, r)
}

func (e *Engine) handleTeams(w http.ResponseWriter, r *http.Request) {
	_, role := e.ResolveCaller(r)
	list, _ := e.BuildGraftedTeams(r.PathValue("cid"), IsPrivilegedRole(role))
	if list == nil {
		list = []map[string]interface{}{}
	}
	writeJSON(w, http.StatusOK, applyCLICSListQuery(r, list))
}

func (e *Engine) handleTeamByID(w http.ResponseWriter, r *http.Request) {
	_, role := e.ResolveCaller(r)
	list, _ := e.BuildGraftedTeams(r.PathValue("cid"), IsPrivilegedRole(role))
	id := r.PathValue("id")
	for _, t := range list {
		if t["id"] == id {
			writeJSON(w, http.StatusOK, applyCLICSItemOutput(r, t))
			return
		}
	}
	http.NotFound(w, r)
}

func (e *Engine) handlePersons(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	rows, err := e.Store.DB.Query(`SELECT id, team_id, name, role FROM persons WHERE contest_id = ?`, cid)
	out := []map[string]interface{}{}
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var id, tid, name, role string
			if rows.Scan(&id, &tid, &name, &role) == nil {
				out = append(out, map[string]interface{}{
					"id":       id,
					"name":     name,
					"role":     role,
					"team_id":  tid,
					"team_ids": []string{tid},
				})
			}
		}
	}
	writeJSON(w, http.StatusOK, out)
}

func (e *Engine) listSubmissions(cid, filterTeam string) []map[string]interface{} {
	q := `SELECT id, team_id, problem_id, language_id, submit_time, contest_time FROM submissions WHERE contest_id = ?`
	args := []interface{}{cid}
	if filterTeam != "" {
		q += ` AND team_id = ?`
		args = append(args, filterTeam)
	}
	q += ` ORDER BY contest_time ASC, id ASC`
	rows, err := e.Store.DB.Query(q, args...)
	out := []map[string]interface{}{}
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var id, tid, pid, lid, st, ct string
		if rows.Scan(&id, &tid, &pid, &lid, &st, &ct) == nil {
			out = append(out, map[string]interface{}{
				"id":           id,
				"team_id":      tid,
				"problem_id":   pid,
				"language_id":  lid,
				"time":         st,
				"contest_time": ct,
			})
		}
	}
	return out
}

func (e *Engine) handleSubmissions(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, e.listSubmissions(r.PathValue("cid"), r.URL.Query().Get("team_id")))
}

func (e *Engine) handleSubmissionByID(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	for _, s := range e.listSubmissions(r.PathValue("cid"), "") {
		if s["id"] == id {
			writeJSON(w, http.StatusOK, s)
			return
		}
	}
	http.NotFound(w, r)
}

func (e *Engine) listJudgements(cid, role string) []map[string]interface{} {
	hideFrozen := e.IsContestFrozenForPublic(cid) && !IsPrivilegedRole(role)
	rows, err := e.Store.DB.Query(`
		SELECT id, submission_id, judgement_type_id, start_time, start_contest_time, end_time, end_contest_time, is_frozen
		FROM judgements WHERE contest_id = ? ORDER BY start_contest_time ASC, id ASC
	`, cid)
	out := []map[string]interface{}{}
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var id, sid, jtid, st, sct, et, ect string
		var frz int
		if rows.Scan(&id, &sid, &jtid, &st, &sct, &et, &ect, &frz) == nil {
			m := map[string]interface{}{
				"id":                 id,
				"submission_id":      sid,
				"start_time":         st,
				"start_contest_time": sct,
			}
			if !(hideFrozen && frz == 1) && jtid != "" {
				m["judgement_type_id"] = jtid
				m["end_time"] = et
				m["end_contest_time"] = ect
			}
			out = append(out, m)
		}
	}
	return out
}

func (e *Engine) handleJudgements(w http.ResponseWriter, r *http.Request) {
	_, role := e.ResolveCaller(r)
	writeJSON(w, http.StatusOK, e.listJudgements(r.PathValue("cid"), role))
}

func (e *Engine) handleJudgementByID(w http.ResponseWriter, r *http.Request) {
	_, role := e.ResolveCaller(r)
	id := r.PathValue("id")
	for _, j := range e.listJudgements(r.PathValue("cid"), role) {
		if j["id"] == id {
			writeJSON(w, http.StatusOK, j)
			return
		}
	}
	http.NotFound(w, r)
}

func (e *Engine) handleClarifications(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	rows, err := e.Store.DB.Query(`SELECT id, title, content, created_at FROM broadcasts WHERE contest_id = ? AND COALESCE(room_id,'') = '' AND COALESCE(target_rooms,'[]') IN ('[]','') AND COALESCE(target_teams,'[]') IN ('[]','') ORDER BY created_at ASC`, cid)
	out := []map[string]interface{}{}
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var id, title, content, cat string
			if rows.Scan(&id, &title, &content, &cat) == nil {
				out = append(out, map[string]interface{}{
					"id":           id,
					"text":         fmt.Sprintf("[%s] %s", title, content),
					"time":         cat,
					"contest_time": "0:00:00.000",
				})
			}
		}
	}
	writeJSON(w, http.StatusOK, out)
}

func (e *Engine) listAwards(cid string) []map[string]interface{} {
	rows, err := e.Store.DB.Query(`SELECT id, citation, display_mode, team_ids_json FROM awards WHERE contest_id = ? ORDER BY sort_order, id`, cid)
	out := []map[string]interface{}{}
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var id, cit, dmode, tidsRaw string
		if rows.Scan(&id, &cit, &dmode, &tidsRaw) == nil {
			var tids []string
			_ = json.Unmarshal([]byte(tidsRaw), &tids)
			if tids == nil {
				tids = []string{}
			}
			out = append(out, map[string]interface{}{
				"id":           id,
				"citation":     cit,
				"display_mode": strings.ToLower(dmode),
				"team_ids":     tids,
			})
		}
	}
	return out
}

func (e *Engine) handleAwards(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, e.listAwards(r.PathValue("cid")))
}

func (e *Engine) handleAwardByID(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	for _, a := range e.listAwards(r.PathValue("cid")) {
		if a["id"] == id {
			writeJSON(w, http.StatusOK, a)
			return
		}
	}
	http.NotFound(w, r)
}

func (e *Engine) handleScoreboard(w http.ResponseWriter, r *http.Request) {
	_, role := e.ResolveCaller(r)
	sb, err := e.ComputeScoreboard(r.PathValue("cid"), IsPrivilegedRole(role))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	writeJSON(w, http.StatusOK, sb)
}

func (e *Engine) handleOptimisticScoreboard(w http.ResponseWriter, r *http.Request) {
	_, role := e.ResolveCaller(r)
	sb, err := e.ComputeScoreboardWithMode(r.PathValue("cid"), IsPrivilegedRole(role), "optimistic")
	if err != nil {
		http.NotFound(w, r)
		return
	}
	writeJSON(w, http.StatusOK, sb)
}

func (e *Engine) handleProjectedScoreboard(w http.ResponseWriter, r *http.Request) {
	_, role := e.ResolveCaller(r)
	sb, err := e.ComputeScoreboardWithMode(r.PathValue("cid"), IsPrivilegedRole(role), "projected")
	if err != nil {
		http.NotFound(w, r)
		return
	}
	writeJSON(w, http.StatusOK, sb)
}

func (e *Engine) handleEmptyArray(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, []interface{}{})
}

// handleEventFeed serves CLICS 2023-06 NDJSON event-feed with topological bootstrap, since_token resume, role freeze filtering, and 15s keepalive newlines.
func (e *Engine) handleEventFeed(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	_, role := e.ResolveCaller(r)
	stream := r.URL.Query().Get("stream") != "false"

	sinceSeq := int64(0)
	tokParam := r.URL.Query().Get("since_token")
	if tokParam == "" {
		tokParam = r.URL.Query().Get("since_id")
	}
	if tokParam != "" {
		numStr := strings.TrimPrefix(tokParam, "cds")
		if seq, err := strconv.ParseInt(numStr, 10, 64); err == nil {
			sinceSeq = seq
		}
	}

	w.Header().Set("Content-Type", "application/x-ndjson; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Accel-Buffering", "no")
	w.Header().Set("Access-Control-Allow-Origin", "*")

	flusher, _ := w.(http.Flusher)

	// Subscribe BEFORE reading backlog so zero events are missed in the gap
	var subID uint64
	var liveCh <-chan bus.FeedEvent
	if stream {
		subID, liveCh = e.Bus.SubscribeFeed(cid, 1024)
		defer e.Bus.UnsubscribeFeed(subID)
	}

	// If no clics_events exist yet for this contest, emit synthetic initial metadata snapshot
	var totalStored int
	_ = e.Store.DB.QueryRow(`SELECT COUNT(*) FROM clics_events WHERE contest_id = ?`, cid).Scan(&totalStored)
	if totalStored == 0 && sinceSeq == 0 {
		e.seedInitialContestFeedEvents(cid)
	}

	contestFrozen := e.IsContestFrozenForPublic(cid)
	lastSentSeq := sinceSeq

	sendDBBatch := func(afterSeq int64) int64 {
		rows, err := e.Store.DB.Query(`
			SELECT seq, token, event_type, entity_id, data_json, is_frozen
			FROM clics_events WHERE contest_id = ? AND seq > ? ORDER BY seq ASC
		`, cid, afterSeq)
		if err != nil {
			return afterSeq
		}
		defer rows.Close()
		cur := afterSeq
		for rows.Next() {
			var seq int64
			var tok, evType, dataRaw string
			var entID sql.NullString
			var frz int
			if rows.Scan(&seq, &tok, &evType, &entID, &dataRaw, &frz) == nil {
				var idPtr *string
				if entID.Valid {
					s := entID.String
					idPtr = &s
				}
				ev := e.SanitizeEventForRole(cid, bus.FeedEvent{
					Seq: seq, ContestID: cid, Token: tok, Type: evType, ID: idPtr,
					Data: json.RawMessage(dataRaw), IsFrozen: frz == 1,
				}, role, contestFrozen)
				line, _ := json.Marshal(ev)
				_, _ = w.Write(line)
				_, _ = w.Write([]byte("\n"))
				cur = seq
			}
		}
		if flusher != nil {
			flusher.Flush()
		}
		return cur
	}

	lastSentSeq = sendDBBatch(lastSentSeq)
	if !stream {
		return
	}

	keepalive := time.NewTicker(15 * time.Second)
	defer keepalive.Stop()
	ctx := r.Context()

	for {
		select {
		case <-ctx.Done():
			return
		case ev, ok := <-liveCh:
			if !ok {
				return
			}
			if ev.Seq <= lastSentSeq {
				continue
			}
			contestFrozen = e.IsContestFrozenForPublic(cid)
			sanitized := e.SanitizeEventForRole(cid, ev, role, contestFrozen)
			line, _ := json.Marshal(sanitized)
			if _, err := w.Write(line); err != nil {
				return
			}
			_, _ = w.Write([]byte("\n"))
			if flusher != nil {
				flusher.Flush()
			}
			lastSentSeq = ev.Seq
		case <-keepalive.C:
			// Catch up in case channel dropped under extreme burst, then send newline heartbeat
			lastSentSeq = sendDBBatch(lastSentSeq)
			if _, err := w.Write([]byte("\n")); err != nil {
				return
			}
			if flusher != nil {
				flusher.Flush()
			}
		}
	}
}

func (e *Engine) seedInitialContestFeedEvents(cid string) {
	if st, err := e.GetContestState(cid); err == nil {
		_, _ = e.AppendEvent(cid, "state", nil, st, false)
	}
	if cObj, err := e.buildContestObject(cid); err == nil {
		_, _ = e.AppendEvent(cid, "contest", &cid, cObj, false)
	}
	for _, jt := range standardJudgementTypes {
		id := jt["id"].(string)
		_, _ = e.AppendEvent(cid, "judgement-types", &id, jt, false)
	}
	for _, lang := range standardLanguages {
		id := lang["id"].(string)
		_, _ = e.AppendEvent(cid, "languages", &id, lang, false)
	}
	for _, g := range e.listGroups(cid) {
		id := g["id"].(string)
		_, _ = e.AppendEvent(cid, "groups", &id, g, false)
	}
	for _, o := range e.listOrganizations(cid) {
		id := o["id"].(string)
		_, _ = e.AppendEvent(cid, "organizations", &id, o, false)
	}
	if probs, err := e.listProblems(cid); err == nil {
		for _, p := range probs {
			id := p["id"].(string)
			_, _ = e.AppendEvent(cid, "problems", &id, p, false)
		}
	}
	if teams, err := e.BuildGraftedTeams(cid, true); err == nil {
		for _, t := range teams {
			id := t["id"].(string)
			_, _ = e.AppendEvent(cid, "teams", &id, t, false)
		}
	}
}

func writeJSON(w http.ResponseWriter, status int, v interface{}) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
