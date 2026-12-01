package api

import (
	"bytes"
	"crypto/rand"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"xcpc-hub/server/internal/cds"
)

type oauthPendingState struct {
	ContestID     string
	TeamID        string
	InitiatorUser string
	InitiatorRole string
	ExpiresAt     time.Time
}

type oauthStateStore struct {
	mu     sync.Mutex
	states map[string]oauthPendingState
}

var zjyyOAuthStates = &oauthStateStore{
	states: make(map[string]oauthPendingState),
}

func (st *oauthStateStore) issue(contestID, teamID, initiatorUser, initiatorRole string, ttl time.Duration) (string, time.Time) {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	token := hex.EncodeToString(b)
	exp := time.Now().Add(ttl)
	st.mu.Lock()
	defer st.mu.Unlock()
	// prune expired
	now := time.Now()
	for k, v := range st.states {
		if now.After(v.ExpiresAt) {
			delete(st.states, k)
		}
	}
	st.states[token] = oauthPendingState{
		ContestID:     contestID,
		TeamID:        teamID,
		InitiatorUser: initiatorUser,
		InitiatorRole: initiatorRole,
		ExpiresAt:     exp,
	}
	return token, exp
}

func (st *oauthStateStore) consume(state string) (oauthPendingState, bool) {
	st.mu.Lock()
	defer st.mu.Unlock()
	v, ok := st.states[state]
	if !ok {
		return oauthPendingState{}, false
	}
	delete(st.states, state)
	if time.Now().After(v.ExpiresAt) {
		return oauthPendingState{}, false
	}
	return v, true
}

func zjyyOAuthConfig() (baseURL, clientID, clientSecret, redirectURI string) {
	baseURL = strings.TrimRight(os.Getenv("XCPC_ZJYYCOJ_OAUTH_BASE"), "/")
	if baseURL == "" {
		baseURL = "https://acm.creative3605.com"
	}
	clientID = os.Getenv("XCPC_ZJYYCOJ_CLIENT_ID")
	if clientID == "" {
		clientID = "xcpc-hub-local"
	}
	clientSecret = os.Getenv("XCPC_ZJYYCOJ_CLIENT_SECRET")
	redirectURI = os.Getenv("XCPC_ZJYYCOJ_REDIRECT_URI")
	if redirectURI == "" {
		redirectURI = "http://localhost:8080/api/v1/oauth/zjyycoj/callback"
	}
	return
}

// handleZJYYOAuthAuthorize generates an OAuth2 authorization URL with CSRF state protection.
// Binding to a specific existing team_id requires an authenticated session owning that team or privileged staff.
func (s *Server) handleZJYYOAuthAuthorize(w http.ResponseWriter, r *http.Request) {
	cid := strings.TrimSpace(r.URL.Query().Get("contest_id"))
	tid := strings.TrimSpace(r.URL.Query().Get("team_id"))
	if cid == "" {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "contest_id required"})
		return
	}

	callerUser, callerRole := s.CDS.ResolveCaller(r)
	if tid != "" {
		if callerUser == "anonymous" && callerRole == "public" {
			respondJSON(w, http.StatusUnauthorized, map[string]string{"error": "绑定指定队伍需要登录对应队伍账号或工作人员凭据"})
			return
		}
		if !cds.IsPrivilegedRole(callerRole) {
			var ownedTeam, ownedContest string
			_ = s.Store.DB.QueryRow(`SELECT COALESCE(team_id,''), COALESCE(contest_id,'') FROM portal_users WHERE username = ?`, callerUser).Scan(&ownedTeam, &ownedContest)
			if ownedTeam != tid || (ownedContest != "" && ownedContest != cid) {
				respondJSON(w, http.StatusForbidden, map[string]string{"error": "无权为其他队伍发起 OAuth 账号绑定"})
				return
			}
		}
	}

	baseURL, clientID, _, redirectURI := zjyyOAuthConfig()
	state, exp := zjyyOAuthStates.issue(cid, tid, callerUser, callerRole, 10*time.Minute)

	q := url.Values{}
	q.Set("response_type", "code")
	q.Set("client_id", clientID)
	q.Set("redirect_uri", redirectURI)
	q.Set("scope", "profile contest:register")
	q.Set("state", state)

	respondJSON(w, http.StatusOK, map[string]interface{}{
		"authorize_url": baseURL + "/oauth/authorize?" + q.Encode(),
		"state":         state,
		"contest_id":    cid,
		"expires_at":    exp.Format(time.RFC3339),
	})
}

// handleZJYYOAuthCallback validates CSRF state, exchanges code for access_token,
// fetches upstream profile, and binds the upstream OJ account only on valid authorization.
func (s *Server) handleZJYYOAuthCallback(w http.ResponseWriter, r *http.Request) {
	if oauthErr := strings.TrimSpace(r.URL.Query().Get("error")); oauthErr != "" {
		respondJSON(w, http.StatusForbidden, map[string]string{
			"error":             "oauth_denied",
			"error_description": oauthErr,
		})
		return
	}
	code := strings.TrimSpace(r.URL.Query().Get("code"))
	state := strings.TrimSpace(r.URL.Query().Get("state"))
	if code == "" || state == "" {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "missing code or state"})
		return
	}
	pending, ok := zjyyOAuthStates.consume(state)
	if !ok {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid or expired oauth state"})
		return
	}

	baseURL, clientID, clientSecret, redirectURI := zjyyOAuthConfig()
	tokenReqBody, _ := json.Marshal(map[string]string{
		"grant_type":    "authorization_code",
		"code":          code,
		"client_id":     clientID,
		"client_secret": clientSecret,
		"redirect_uri":  redirectURI,
	})
	httpClient := &http.Client{Timeout: 8 * time.Second}
	tokResp, err := httpClient.Post(baseURL+"/oauth/token", "application/json", bytes.NewReader(tokenReqBody))
	if err != nil {
		respondJSON(w, http.StatusBadGateway, map[string]string{"error": "upstream token exchange failed: " + err.Error()})
		return
	}
	defer tokResp.Body.Close()
	if tokResp.StatusCode != http.StatusOK {
		respondJSON(w, http.StatusUnauthorized, map[string]string{"error": fmt.Sprintf("upstream rejected code (HTTP %d)", tokResp.StatusCode)})
		return
	}

	var tokData struct {
		AccessToken string `json:"access_token"`
	}
	if err := json.NewDecoder(tokResp.Body).Decode(&tokData); err != nil || strings.TrimSpace(tokData.AccessToken) == "" {
		respondJSON(w, http.StatusUnauthorized, map[string]string{"error": "invalid upstream access_token"})
		return
	}

	// Fetch upstream user identity using the verified Bearer token
	profReq, _ := http.NewRequest("GET", baseURL+"/api/v1/user/me", nil)
	profReq.Header.Set("Authorization", "Bearer "+tokData.AccessToken)
	profResp, err := httpClient.Do(profReq)
	if err != nil {
		respondJSON(w, http.StatusBadGateway, map[string]string{"error": "upstream profile fetch failed: " + err.Error()})
		return
	}
	defer profResp.Body.Close()
	if profResp.StatusCode != http.StatusOK {
		respondJSON(w, http.StatusUnauthorized, map[string]string{"error": fmt.Sprintf("upstream profile rejected (HTTP %d)", profResp.StatusCode)})
		return
	}

	var profile struct {
		ID        string `json:"id"`
		Username  string `json:"username"`
		RealName  string `json:"real_name"`
		StudentNo string `json:"student_no"`
		OrgName   string `json:"organization_name"`
	}
	if err := json.NewDecoder(profResp.Body).Decode(&profile); err != nil || strings.TrimSpace(profile.Username) == "" {
		respondJSON(w, http.StatusBadGateway, map[string]string{"error": "invalid upstream user profile"})
		return
	}

	// Bind verified upstream account:
	// - If state targeted an existing local team_id, re-verify initiator authorization before writing.
	// - If anonymous self-registration (pending.TeamID == ""), only allow oauth_<username> (never overwrite arbitrary teams).
	tid := pending.TeamID
	if tid != "" {
		if !cds.IsPrivilegedRole(pending.InitiatorRole) {
			var ownedTeam, ownedContest string
			_ = s.Store.DB.QueryRow(`SELECT COALESCE(team_id,''), COALESCE(contest_id,'') FROM portal_users WHERE username = ?`, pending.InitiatorUser).Scan(&ownedTeam, &ownedContest)
			if ownedTeam != tid || (ownedContest != "" && ownedContest != pending.ContestID) {
				respondJSON(w, http.StatusForbidden, map[string]string{"error": "oauth callback team ownership check failed"})
				return
			}
		}
	} else {
		tid = "oauth_" + profile.Username
	}
	orgID := ""
	if profile.OrgName != "" {
		orgID = "org_" + profile.OrgName
		_, _ = s.Store.DB.Exec(`INSERT OR IGNORE INTO organizations (id, contest_id, icpc_id, name, formal_name) VALUES (?, ?, ?, ?, ?)`,
			orgID, pending.ContestID, orgID, profile.OrgName, profile.OrgName)
	}
	displayName := profile.RealName
	if displayName == "" {
		displayName = profile.Username
	}

	var existingID string
	_ = s.Store.DB.QueryRow(`SELECT id FROM teams WHERE contest_id = ? AND id = ?`, pending.ContestID, tid).Scan(&existingID)
	if existingID != "" {
		_, err = s.Store.DB.Exec(`UPDATE teams SET oj_username = ? WHERE contest_id = ? AND id = ?`,
			profile.Username, pending.ContestID, tid)
	} else {
		pbuf := make([]byte, 4)
		_, _ = rand.Read(pbuf)
		portalPass := strings.ToUpper(hex.EncodeToString(pbuf))
		_, err = s.Store.DB.Exec(`
			INSERT INTO teams (id, contest_id, icpc_id, org_id, name, oj_username, oj_password, team_portal_pass)
			VALUES (?, ?, ?, ?, ?, ?, '', ?)
		`, tid, pending.ContestID, "ZJYY-"+tid, orgID, displayName, profile.Username, portalPass)
	}
	if err != nil {
		respondJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	if profile.StudentNo != "" || profile.RealName != "" {
		_, _ = s.Store.DB.Exec(`
			INSERT OR REPLACE INTO persons (id, contest_id, team_id, student_no, name, role)
			VALUES (?, ?, ?, ?, ?, 'contestant')
		`, "per_"+tid+"_1", pending.ContestID, tid, profile.StudentNo, displayName)
	}

	respondJSON(w, http.StatusOK, map[string]interface{}{
		"bound":       true,
		"contest_id":  pending.ContestID,
		"team_id":     tid,
		"oj_username": profile.Username,
		"display":     displayName,
		"student_no":  profile.StudentNo,
	})
}

// ImportRowError describes a single row-level validation failure during CSV team import.
type ImportRowError struct {
	Row    int    `json:"row"`
	Field  string `json:"field"`
	Reason string `json:"reason"`
}

// handleImportTeamsCSV imports teams from CSV with row-level validation errors and partial success support.
// Expected header columns: id,name,organization_name,department_name,class_name,coach_name,members,student_nos,is_star,is_girl_team
func (s *Server) handleImportTeamsCSV(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	bodyBytes, err := io.ReadAll(io.LimitReader(r.Body, 8*1024*1024))
	if err != nil {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	// Strip UTF-8 BOM if present
	bodyBytes = bytes.TrimPrefix(bodyBytes, []byte{0xEF, 0xBB, 0xBF})

	reader := csv.NewReader(bytes.NewReader(bodyBytes))
	reader.FieldsPerRecord = -1
	records, err := reader.ReadAll()
	if err != nil || len(records) < 2 {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "CSV must contain a header row and at least one data row"})
		return
	}

	colIdx := make(map[string]int)
	for i, h := range records[0] {
		colIdx[strings.ToLower(strings.TrimSpace(h))] = i
	}
	getCol := func(row []string, name string) string {
		if idx, ok := colIdx[name]; ok && idx < len(row) {
			return strings.TrimSpace(row[idx])
		}
		return ""
	}
	parseBoolCol := func(v string) (bool, bool) {
		switch strings.ToLower(strings.TrimSpace(v)) {
		case "", "0", "false", "no", "否":
			return false, true
		case "1", "true", "yes", "是":
			return true, true
		default:
			return false, false
		}
	}

	seenIDs := make(map[string]bool)
	seenStudentNos := make(map[string]bool)
	var rowErrors []ImportRowError
	imported := 0

	for i := 1; i < len(records); i++ {
		rowNum := i + 1
		row := records[i]
		name := getCol(row, "name")
		if name == "" {
			rowErrors = append(rowErrors, ImportRowError{Row: rowNum, Field: "name", Reason: "队伍名称不能为空"})
			continue
		}
		tid := getCol(row, "id")
		if tid == "" {
			tid = fmt.Sprintf("CSV%03d", i)
		}
		if seenIDs[tid] {
			rowErrors = append(rowErrors, ImportRowError{Row: rowNum, Field: "id", Reason: "重复的队伍 ID: " + tid})
			continue
		}
		isStar, okStar := parseBoolCol(getCol(row, "is_star"))
		if !okStar {
			rowErrors = append(rowErrors, ImportRowError{Row: rowNum, Field: "is_star", Reason: "非法布尔值"})
			continue
		}
		isGirl, okGirl := parseBoolCol(getCol(row, "is_girl_team"))
		if !okGirl {
			rowErrors = append(rowErrors, ImportRowError{Row: rowNum, Field: "is_girl_team", Reason: "非法布尔值"})
			continue
		}

		membersRaw := getCol(row, "members")
		studentNosRaw := getCol(row, "student_nos")
		var members, studentNos []string
		if membersRaw != "" {
			for _, m := range strings.Split(membersRaw, "|") {
				if t := strings.TrimSpace(m); t != "" {
					members = append(members, t)
				}
			}
		}
		dupSno := ""
		if studentNosRaw != "" {
			for _, sno := range strings.Split(studentNosRaw, "|") {
				t := strings.TrimSpace(sno)
				if t != "" {
					if seenStudentNos[t] {
						dupSno = t
						break
					}
					studentNos = append(studentNos, t)
				}
			}
		}
		if dupSno != "" {
			rowErrors = append(rowErrors, ImportRowError{Row: rowNum, Field: "student_nos", Reason: "学号重复: " + dupSno})
			continue
		}

		seenIDs[tid] = true
		for _, sno := range studentNos {
			seenStudentNos[sno] = true
		}

		orgName := getCol(row, "organization_name")
		orgID := ""
		if orgName != "" {
			orgID = "org_" + orgName
			_, _ = s.Store.DB.Exec(`INSERT OR IGNORE INTO organizations (id, contest_id, icpc_id, name, formal_name) VALUES (?, ?, ?, ?, ?)`,
				orgID, cid, orgID, orgName, orgName)
		}

		b := make([]byte, 4)
		_, _ = rand.Read(b)
		pass := strings.ToUpper(hex.EncodeToString(b))
		ojUser := getCol(row, "oj_username")
		if ojUser == "" {
			ojUser = fmt.Sprintf("team_%s_%s", cid[maxInt(0, len(cid)-3):], tid)
		}
		icpcID := fmt.Sprintf("XCPC-%s-%s", cid[maxInt(0, len(cid)-4):], tid)

		groups := []string{"participants"}
		if isStar {
			groups = []string{"observers"}
		} else if isGirl {
			groups = append(groups, "girls")
		}
		gJSON, _ := json.Marshal(groups)

		_, err := s.Store.DB.Exec(`
			INSERT INTO teams (id, contest_id, icpc_id, org_id, name, department_name, class_name, coach_name, group_ids, is_star, is_girl_team, hidden, oj_username, oj_password, team_portal_pass)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT(contest_id, id) DO UPDATE SET
				name=excluded.name, org_id=excluded.org_id, department_name=excluded.department_name,
				class_name=excluded.class_name, coach_name=excluded.coach_name, is_star=excluded.is_star, is_girl_team=excluded.is_girl_team
		`, tid, cid, icpcID, orgID, name, getCol(row, "department_name"), getCol(row, "class_name"),
			getCol(row, "coach_name"), string(gJSON), boolInt(isStar), boolInt(isGirl), boolInt(isStar), ojUser, pass, pass)
		if err != nil {
			rowErrors = append(rowErrors, ImportRowError{Row: rowNum, Field: "db", Reason: err.Error()})
			continue
		}
		imported++
		for mIdx, mName := range members {
			sno := ""
			if mIdx < len(studentNos) {
				sno = studentNos[mIdx]
			}
			_, _ = s.Store.DB.Exec(`
				INSERT OR REPLACE INTO persons (id, contest_id, team_id, student_no, name, role)
				VALUES (?, ?, ?, ?, ?, 'contestant')
			`, fmt.Sprintf("per_%s_%d", tid, mIdx+1), cid, tid, sno, mName)
		}
	}

	if rowErrors == nil {
		rowErrors = []ImportRowError{}
	}
	respondJSON(w, http.StatusOK, map[string]interface{}{
		"imported": imported,
		"failed":   len(rowErrors),
		"errors":   rowErrors,
	})
}

// handleExportUpstreamMapping exports stable team <-> upstream OJ username <-> seat_code mappings.
func (s *Server) handleExportUpstreamMapping(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	format := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("format")))
	if format == "" {
		format = "json"
	}

	rows, err := s.Store.DB.Query(`
		SELECT t.id, t.icpc_id, t.name, COALESCE(o.name, ''), t.oj_username, COALESCE(s.seat_code, '')
		FROM teams t
		LEFT JOIN organizations o ON o.contest_id = t.contest_id AND o.id = t.org_id
		LEFT JOIN seat_assignments sa ON sa.contest_id = t.contest_id AND sa.team_id = t.id
		LEFT JOIN seats s ON s.id = sa.seat_id
		WHERE t.contest_id = ?
		ORDER BY t.id ASC
	`, cid)
	if err != nil {
		respondJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	defer rows.Close()

	type mappingRow struct {
		TeamID     string `json:"team_id"`
		ICPCID     string `json:"icpc_id"`
		TeamName   string `json:"team_name"`
		OrgName    string `json:"organization_name"`
		OJUsername string `json:"oj_username"`
		SeatCode   string `json:"seat_code"`
	}
	var out []mappingRow
	for rows.Next() {
		var m mappingRow
		if err := rows.Scan(&m.TeamID, &m.ICPCID, &m.TeamName, &m.OrgName, &m.OJUsername, &m.SeatCode); err == nil {
			out = append(out, m)
		}
	}

	if format == "csv" {
		var buf bytes.Buffer
		cw := csv.NewWriter(&buf)
		_ = cw.Write([]string{"team_id", "icpc_id", "team_name", "organization_name", "oj_username", "seat_code"})
		for _, m := range out {
			_ = cw.Write([]string{m.TeamID, m.ICPCID, m.TeamName, m.OrgName, m.OJUsername, m.SeatCode})
		}
		cw.Flush()
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s_upstream_mapping.csv"`, cid))
		_, _ = w.Write(buf.Bytes())
		return
	}

	if out == nil {
		out = []mappingRow{}
	}
	respondJSON(w, http.StatusOK, map[string]interface{}{
		"contest_id": cid,
		"count":      len(out),
		"mappings":   out,
	})
}
