package api

import (
	"crypto/rand"
	"database/sql"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"xcpc-hub/server/internal/bus"
	"xcpc-hub/server/internal/storage"
)

// ============================================================================
// A. Global Institutions Library & Contest Organizations (Doc 14 §A, OG-01~03)
// ============================================================================

func (s *Server) handleInstitutions(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		rows, _ := s.Store.DB.Query(`
			SELECT id, formal_name, display_name, short_name, name_en, short_name_en, aliases,
			       logo_light, logo_dark, brand_color, country, subdivision, city, category, icpc_id, updated_at,
			       (SELECT COUNT(DISTINCT o.contest_id) FROM organizations o WHERE o.institution_id = institutions.id)
			FROM institutions ORDER BY formal_name ASC
		`)
		var out []map[string]interface{}
		if rows != nil {
			for rows.Next() {
				var id, fn, dn, sn, ne, sne, al, ll, ld, bc, cnt, sub, city, cat, icpc, uat string
				var used int
				if rows.Scan(&id, &fn, &dn, &sn, &ne, &sne, &al, &ll, &ld, &bc, &cnt, &sub, &city, &cat, &icpc, &uat, &used) == nil {
					out = append(out, map[string]interface{}{
						"used_count": used,
						"id":         id, "formal_name": fn, "display_name": dn, "short_name": sn,
						"name_en": ne, "short_name_en": sne, "aliases": parseJSONStringSlice(al),
						"logo_light": ll, "logo_dark": ld, "brand_color": bc, "country": cnt,
						"subdivision": sub, "city": city, "category": cat, "icpc_id": icpc, "updated_at": uat,
					})
				}
			}
			rows.Close()
		}
		respondJSON(w, http.StatusOK, out)
		return
	}

	var req struct {
		ID          string   `json:"id"`
		FormalName  string   `json:"formal_name"`
		DisplayName string   `json:"display_name"`
		ShortName   string   `json:"short_name"`
		NameEn      string   `json:"name_en"`
		ShortNameEn string   `json:"short_name_en"`
		Aliases     []string `json:"aliases"`
		LogoLight   string   `json:"logo_light"`
		LogoDark    string   `json:"logo_dark"`
		BrandColor  string   `json:"brand_color"`
		Country     string   `json:"country"`
		Subdivision string   `json:"subdivision"`
		City        string   `json:"city"`
		Category    string   `json:"category"`
		ICPCID      string   `json:"icpc_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.FormalName) == "" {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "请填写学校全称"})
		return
	}
	id := strings.TrimSpace(req.ID)
	if id == "" {
		b := make([]byte, 4)
		_, _ = rand.Read(b)
		id = "inst_" + hex.EncodeToString(b)
	}
	if req.DisplayName == "" {
		req.DisplayName = req.FormalName
	}
	if req.BrandColor == "" {
		req.BrandColor = "#3370FF"
	}
	if req.Country == "" {
		req.Country = "CHN"
	}
	if req.Category == "" {
		req.Category = "undergrad"
	}
	alJSON, _ := json.Marshal(req.Aliases)
	now := s.NTP.Now().Format(time.RFC3339)
	_, err := s.Store.DB.Exec(storage.TranslateQueryForDriver(s.Store.Driver, `
		INSERT INTO institutions (id, formal_name, display_name, short_name, name_en, short_name_en, aliases, logo_light, logo_dark, brand_color, country, subdivision, city, category, icpc_id, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			formal_name=excluded.formal_name, display_name=excluded.display_name, short_name=excluded.short_name,
			name_en=excluded.name_en, short_name_en=excluded.short_name_en, aliases=excluded.aliases,
			logo_light=excluded.logo_light, logo_dark=excluded.logo_dark, brand_color=excluded.brand_color,
			country=excluded.country, subdivision=excluded.subdivision, city=excluded.city,
			category=excluded.category, icpc_id=excluded.icpc_id, updated_at=excluded.updated_at
	`), id, req.FormalName, req.DisplayName, req.ShortName, req.NameEn, req.ShortNameEn, string(alJSON), req.LogoLight, req.LogoDark, req.BrandColor, req.Country, req.Subdivision, req.City, req.Category, req.ICPCID, now, now)
	if err != nil {
		respondJSON(w, http.StatusInternalServerError, map[string]string{"error": "保存单位库失败"})
		return
	}
	respondJSON(w, http.StatusOK, map[string]string{"id": id})
}

func (s *Server) handleContestOrgs(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	if r.Method == http.MethodGet {
		rows, _ := s.Store.DB.Query(`
			SELECT id, COALESCE(institution_id,''), name, formal_name, COALESCE(display_name,''), short_name,
			       COALESCE(name_en,''), COALESCE(short_name_en,''), COALESCE(aliases,'[]'),
			       logo_url, COALESCE(logo_dark,''), COALESCE(brand_color,'#3370FF'),
			       category, country, subdivision, COALESCE(city,''), icpc_id,
			       (SELECT COUNT(*) FROM teams t WHERE t.contest_id = organizations.contest_id AND t.org_id = organizations.id)
			FROM organizations WHERE contest_id = ? ORDER BY name ASC
		`, cid)
		var out []map[string]interface{}
		missingLogo := 0
		missingEn := 0
		if rows != nil {
			for rows.Next() {
				var id, instID, name, fn, dn, sn, ne, sne, al, logo, logoD, bc, cat, cnt, sub, city, icpc string
				var teamCnt int
				if rows.Scan(&id, &instID, &name, &fn, &dn, &sn, &ne, &sne, &al, &logo, &logoD, &bc, &cat, &cnt, &sub, &city, &icpc, &teamCnt) == nil {
					if fn == "" {
						fn = name
					}
					if dn == "" {
						dn = name
					}
					issues := []string{}
					if logo == "" {
						missingLogo++
						issues = append(issues, "缺校徽")
					}
					if ne == "" {
						missingEn++
						issues = append(issues, "缺英文")
					}
					out = append(out, map[string]interface{}{
						"id": id, "institution_id": instID, "name": name, "formal_name": fn,
						"display_name": dn, "short_name": sn, "name_en": ne, "short_name_en": sne,
						"aliases": parseJSONStringSlice(al), "logo_url": logo, "logo_dark": logoD,
						"brand_color": bc, "category": cat, "country": cnt, "subdivision": sub,
						"city": city, "icpc_id": icpc, "team_count": teamCnt, "issues": issues,
					})
				}
			}
			rows.Close()
		}
		respondJSON(w, http.StatusOK, map[string]interface{}{
			"contest_id":   cid,
			"missing_logo": missingLogo,
			"missing_en":   missingEn,
			"orgs":         out,
		})
		return
	}

	var req struct {
		ID            string   `json:"id"`
		InstitutionID string   `json:"institution_id"`
		FormalName    string   `json:"formal_name"`
		DisplayName   string   `json:"display_name"`
		ShortName     string   `json:"short_name"`
		NameEn        string   `json:"name_en"`
		ShortNameEn   string   `json:"short_name_en"`
		Aliases       []string `json:"aliases"`
		LogoURL       string   `json:"logo_url"`
		LogoDark      string   `json:"logo_dark"`
		BrandColor    string   `json:"brand_color"`
		Category      string   `json:"category"`
		Country       string   `json:"country"`
		Subdivision   string   `json:"subdivision"`
		City          string   `json:"city"`
		ICPCID        string   `json:"icpc_id"`
		SyncLibrary   bool     `json:"sync_library"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.FormalName) == "" {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "请填写学校全称"})
		return
	}
	oid := strings.TrimSpace(req.ID)
	if oid == "" {
		b := make([]byte, 4)
		_, _ = rand.Read(b)
		oid = "org_" + hex.EncodeToString(b)
	}
	if req.DisplayName == "" {
		req.DisplayName = req.FormalName
	}
	if req.Category == "" {
		req.Category = "undergrad"
	}
	if req.Country == "" {
		req.Country = "CHN"
	}
	if req.BrandColor == "" {
		req.BrandColor = "#3370FF"
	}
	alJSON, _ := json.Marshal(req.Aliases)
	_, err := s.Store.DB.Exec(storage.TranslateQueryForDriver(s.Store.Driver, `
		INSERT INTO organizations (id, contest_id, institution_id, name, formal_name, display_name, short_name, name_en, short_name_en, aliases, logo_url, logo_dark, brand_color, category, country, subdivision, city, icpc_id)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(contest_id, id) DO UPDATE SET
			institution_id=excluded.institution_id, name=excluded.name, formal_name=excluded.formal_name,
			display_name=excluded.display_name, short_name=excluded.short_name, name_en=excluded.name_en,
			short_name_en=excluded.short_name_en, aliases=excluded.aliases, logo_url=excluded.logo_url,
			logo_dark=excluded.logo_dark, brand_color=excluded.brand_color, category=excluded.category,
			country=excluded.country, subdivision=excluded.subdivision, city=excluded.city, icpc_id=excluded.icpc_id
	`), oid, cid, req.InstitutionID, req.DisplayName, req.FormalName, req.DisplayName, req.ShortName, req.NameEn, req.ShortNameEn, string(alJSON), req.LogoURL, req.LogoDark, req.BrandColor, req.Category, req.Country, req.Subdivision, req.City, req.ICPCID)
	if err != nil {
		respondJSON(w, http.StatusInternalServerError, map[string]string{"error": "保存学校失败"})
		return
	}

	// Sync back to global institutions library so future contests reuse logos & English names (F-OG-05)
	if req.SyncLibrary || req.InstitutionID != "" {
		instID := req.InstitutionID
		if instID == "" {
			instID = "inst_" + oid
		}
		now := s.NTP.Now().Format(time.RFC3339)
		_, _ = s.Store.DB.Exec(storage.TranslateQueryForDriver(s.Store.Driver, `
			INSERT INTO institutions (id, formal_name, display_name, short_name, name_en, short_name_en, aliases, logo_light, logo_dark, brand_color, country, subdivision, city, category, icpc_id, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT(id) DO UPDATE SET
				formal_name=excluded.formal_name, display_name=excluded.display_name, short_name=excluded.short_name,
				name_en=excluded.name_en, short_name_en=excluded.short_name_en, aliases=excluded.aliases,
				logo_light=excluded.logo_light, logo_dark=excluded.logo_dark, brand_color=excluded.brand_color,
				updated_at=excluded.updated_at
		`), instID, req.FormalName, req.DisplayName, req.ShortName, req.NameEn, req.ShortNameEn, string(alJSON), req.LogoURL, req.LogoDark, req.BrandColor, req.Country, req.Subdivision, req.City, req.Category, req.ICPCID, now, now)
	}
	s.auditFromReq(r, cid, "保存学校单位", "org", oid, req.FormalName, "low")
	respondJSON(w, http.StatusOK, map[string]string{"id": oid})
}

func (s *Server) handleImportOrgsFromLibrary(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	var req struct {
		InstitutionIDs []string `json:"institution_ids"` // empty = import all
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	idSet := map[string]bool{}
	for _, id := range req.InstitutionIDs {
		idSet[id] = true
	}
	rows, _ := s.Store.DB.Query(`
		SELECT id, formal_name, display_name, short_name, name_en, short_name_en, aliases, logo_light, logo_dark, brand_color, category, country, subdivision, city, icpc_id
		FROM institutions
	`)
	imported := 0
	var insts [][15]string
	if rows != nil {
		for rows.Next() {
			var v [15]string
			if rows.Scan(&v[0], &v[1], &v[2], &v[3], &v[4], &v[5], &v[6], &v[7], &v[8], &v[9], &v[10], &v[11], &v[12], &v[13], &v[14]) == nil {
				insts = append(insts, v)
			}
		}
		rows.Close()
	}
	{
		// 读完单位库再写入，避免结果集未关闭时占用第二个连接
		for _, v := range insts {
			id, fn, dn, sn, ne, sne, al, ll, ld, bc, cat, cnt, sub, city, icpc := v[0], v[1], v[2], v[3], v[4], v[5], v[6], v[7], v[8], v[9], v[10], v[11], v[12], v[13], v[14]
			{
				if len(idSet) > 0 && !idSet[id] {
					continue
				}
				if dn == "" {
					dn = fn
				}
				_, err := s.Store.DB.Exec(storage.TranslateQueryForDriver(s.Store.Driver, `
					INSERT INTO organizations (id, contest_id, institution_id, name, formal_name, display_name, short_name, name_en, short_name_en, aliases, logo_url, logo_dark, brand_color, category, country, subdivision, city, icpc_id)
					VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
					ON CONFLICT(contest_id, id) DO UPDATE SET
						logo_url=CASE WHEN organizations.logo_url='' THEN excluded.logo_url ELSE organizations.logo_url END,
						name_en=CASE WHEN organizations.name_en='' THEN excluded.name_en ELSE organizations.name_en END,
						short_name_en=CASE WHEN organizations.short_name_en='' THEN excluded.short_name_en ELSE organizations.short_name_en END
				`), id, cid, id, dn, fn, dn, sn, ne, sne, al, ll, ld, bc, cat, cnt, sub, city, icpc)
				if err == nil {
					imported++
				}
			}
		}
	}
	s.auditFromReq(r, cid, "从单位库导入学校", "org", cid, fmt.Sprintf("导入 %d 所", imported), "low")
	respondJSON(w, http.StatusOK, map[string]int{"imported": imported})
}

func (s *Server) handleMergeOrgs(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	var req struct {
		KeepOrgID  string `json:"keep_org_id"`
		MergeOrgID string `json:"merge_org_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.KeepOrgID == "" || req.MergeOrgID == "" || req.KeepOrgID == req.MergeOrgID {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "请选择要保留与被合并的两所不同学校"})
		return
	}
	var oldName, keepAliasesRaw string
	_ = s.Store.DB.QueryRow(`SELECT name FROM organizations WHERE contest_id = ? AND id = ?`, cid, req.MergeOrgID).Scan(&oldName)
	_ = s.Store.DB.QueryRow(`SELECT COALESCE(aliases,'[]') FROM organizations WHERE contest_id = ? AND id = ?`, cid, req.KeepOrgID).Scan(&keepAliasesRaw)
	aliases := parseJSONStringSlice(keepAliasesRaw)
	if oldName != "" {
		aliases = appendUniqueStr(aliases, oldName)
	}
	alBytes, _ := json.Marshal(aliases)
	_, _ = s.Store.DB.Exec(`UPDATE teams SET org_id = ? WHERE contest_id = ? AND org_id = ?`, req.KeepOrgID, cid, req.MergeOrgID)
	_, _ = s.Store.DB.Exec(`UPDATE organizations SET aliases = ? WHERE contest_id = ? AND id = ?`, string(alBytes), cid, req.KeepOrgID)
	_, _ = s.Store.DB.Exec(`DELETE FROM organizations WHERE contest_id = ? AND id = ?`, cid, req.MergeOrgID)
	s.auditFromReq(r, cid, "合并学校记录", "org", req.KeepOrgID, fmt.Sprintf("合并 %s (%s)", oldName, req.MergeOrgID), "medium")
	respondJSON(w, http.StatusOK, map[string]bool{"merged": true})
}

func (s *Server) handleBatchOrgLogos(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	var req struct {
		Files []struct {
			Filename string `json:"filename"`
			DataURL  string `json:"data_url"`
			OrgID    string `json:"org_id"`
		} `json:"files"`
		Commit bool `json:"commit"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "请求格式错误"})
		return
	}

	// Load contest orgs for automatic stem matching (F-OG-02)
	type orgCandidate struct {
		id, name, fn, sn, sne string
		aliases               []string
	}
	var cands []orgCandidate
	rows, _ := s.Store.DB.Query(`SELECT id, name, formal_name, short_name, COALESCE(short_name_en,''), COALESCE(aliases,'[]') FROM organizations WHERE contest_id = ?`, cid)
	if rows != nil {
		for rows.Next() {
			var oc orgCandidate
			var al string
			if rows.Scan(&oc.id, &oc.name, &oc.fn, &oc.sn, &oc.sne, &al) == nil {
				oc.aliases = parseJSONStringSlice(al)
				cands = append(cands, oc)
			}
		}
		rows.Close()
	}

	var results []map[string]interface{}
	matchedCnt := 0
	for _, f := range req.Files {
		ext := filepath.Ext(f.Filename)
		stem := strings.ToLower(strings.TrimSpace(strings.TrimSuffix(f.Filename, ext)))
		matchedID := f.OrgID
		matchedName := ""
		matchedBy := ""
		if matchedID != "" {
			matchedBy = "手动指定"
		}
		if matchedID == "" {
			for _, oc := range cands {
				labels := []string{"编号", "名称", "全称", "简称", "英文简称"}
				keys := append([]string{oc.id, oc.name, oc.fn, oc.sn, oc.sne}, oc.aliases...)
				for ki, k := range keys {
					if k != "" && strings.EqualFold(strings.TrimSpace(k), stem) {
						matchedID = oc.id
						matchedName = oc.fn
						if matchedName == "" {
							matchedName = oc.name
						}
						if ki < len(labels) {
							matchedBy = labels[ki]
						} else {
							matchedBy = "别名 " + k
						}
						break
					}
				}
				if matchedID != "" {
					break
				}
			}
		} else {
			for _, oc := range cands {
				if oc.id == matchedID {
					matchedName = oc.name
					break
				}
			}
		}
		if matchedID != "" {
			matchedCnt++
			if req.Commit && f.DataURL != "" {
				if url, err := s.saveDataURLAsset(cid, "logo_"+safeSegment(matchedID), f.DataURL); err == nil {
					_, _ = s.Store.DB.Exec(`UPDATE organizations SET logo_url = ? WHERE contest_id = ? AND id = ?`, url, cid, matchedID)
				}
			}
		}
		results = append(results, map[string]interface{}{
			"filename":     f.Filename,
			"matched_id":   matchedID,
			"matched_name": matchedName,
			"matched_by":   matchedBy,
		})
	}
	respondJSON(w, http.StatusOK, map[string]interface{}{
		"total":   len(req.Files),
		"matched": matchedCnt,
		"results": results,
	})
}

// ============================================================================
// B. Group Dimensions, Team Scopes & Multi-Pool Awards (Doc 14 §B, GP-01~06)
// ============================================================================

func (s *Server) ensureBuiltinDimensionsAndScopes(cid string) {
	var cnt int
	_ = s.Store.DB.QueryRow(`SELECT COUNT(*) FROM group_dimensions WHERE contest_id = ?`, cid).Scan(&cnt)
	if cnt > 0 {
		return
	}
	dims := []struct {
		id, name, kind string
		sort           int
		vals           []struct{ id, name, color string }
	}{
		{"dim_way_" + cid, "参赛方式", "single", 1, []struct{ id, name, color string }{
			{"grp_offline", "线下", "#12B76A"},
			{"grp_online", "线上", "#3370FF"},
		}},
		{"dim_nature_" + cid, "参赛性质", "single", 2, []struct{ id, name, color string }{
			{"grp_official", "正式", "#101828"},
			{"grp_star", "打星", "#667085"},
		}},
		{"dim_attr_" + cid, "属性", "multi", 3, []struct{ id, name, color string }{
			{"grp_girl", "女队", "#EC4899"},
			{"grp_freshman", "新生队", "#8B5CF6"},
			{"grp_guest", "特邀", "#F79009"},
		}},
	}
	for _, d := range dims {
		_, _ = s.Store.DB.Exec(storage.TranslateQueryForDriver(s.Store.Driver, `
			INSERT OR IGNORE INTO group_dimensions (id, contest_id, name, kind, is_builtin, sort_order)
			VALUES (?, ?, ?, ?, 1, ?)
		`), d.id, cid, d.name, d.kind, d.sort)
		for idx, v := range d.vals {
			hidden := 0
			if v.id == "grp_star" {
				hidden = 1
			}
			_, _ = s.Store.DB.Exec(storage.TranslateQueryForDriver(s.Store.Driver, `
				INSERT OR IGNORE INTO groups (id, contest_id, icpc_id, name, dimension_id, color, is_hidden, sort_order)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?)
			`), v.id, cid, v.id, v.name, d.id, v.color, hidden, idx)
		}
	}

	now := s.NTP.Now().Format(time.RFC3339)
	defaultScopes := []struct{ id, name, expr string }{
		{"scp_all_" + cid, "全部队伍", `{"logic":"AND","conditions":[]}`},
		{"scp_offline_official_" + cid, "线下正式队", `{"logic":"AND","conditions":[{"field":"way","op":"eq","value":"offline"},{"field":"star","op":"eq","value":"false"}]}`},
		{"scp_online_official_" + cid, "线上正式队", `{"logic":"AND","conditions":[{"field":"way","op":"eq","value":"online"},{"field":"star","op":"eq","value":"false"}]}`},
		{"scp_offline_all_" + cid, "线下全部", `{"logic":"AND","conditions":[{"field":"way","op":"eq","value":"offline"}]}`},
		{"scp_girl_official_" + cid, "女队（正式）", `{"logic":"AND","conditions":[{"field":"girl","op":"eq","value":"true"},{"field":"star","op":"eq","value":"false"}]}`},
	}
	for _, sc := range defaultScopes {
		_, _ = s.Store.DB.Exec(storage.TranslateQueryForDriver(s.Store.Driver, `
			INSERT OR IGNORE INTO team_scopes (id, contest_id, name, expr_json, created_at)
			VALUES (?, ?, ?, ?, ?)
		`), sc.id, cid, sc.name, sc.expr, now)
	}
}

type scopeCondition struct {
	Field string `json:"field"` // way | star | girl | freshman | group_id | category
	Op    string `json:"op"`    // eq | neq | contains
	Value string `json:"value"`
}
type scopeExpr struct {
	Logic      string           `json:"logic"` // AND | OR
	Conditions []scopeCondition `json:"conditions"`
}

func (s *Server) evaluateTeamScope(cid string, expr scopeExpr) []map[string]interface{} {
	// Preload team_groups（先读完，再打开队伍结果集，避免同时占用两个连接）
	tgMap := map[string]map[string]bool{}
	tgRows, _ := s.Store.DB.Query(`SELECT team_id, group_id FROM team_groups WHERE contest_id = ?`, cid)
	if tgRows != nil {
		for tgRows.Next() {
			var tid, gid string
			if tgRows.Scan(&tid, &gid) == nil {
				if tgMap[tid] == nil {
					tgMap[tid] = map[string]bool{}
				}
				tgMap[tid][gid] = true
			}
		}
		tgRows.Close()
	}

	rows, _ := s.Store.DB.Query(`
		SELECT t.id, t.name, COALESCE(t.participation_way,'offline'), t.is_star, t.is_girl_team, t.is_freshman,
		       t.group_ids, COALESCE(o.category,'undergrad')
		FROM teams t
		LEFT JOIN organizations o ON o.contest_id = t.contest_id AND o.id = t.org_id
		WHERE t.contest_id = ?
		ORDER BY t.id ASC
	`, cid)
	var matched []map[string]interface{}
	if rows == nil {
		return matched
	}
	defer rows.Close()

	for rows.Next() {
		var tid, tname, way, gidsRaw, cat string
		var star, girl, fresh int
		if rows.Scan(&tid, &tname, &way, &star, &girl, &fresh, &gidsRaw, &cat) != nil {
			continue
		}
		gSet := map[string]bool{}
		for _, g := range parseJSONStringSlice(gidsRaw) {
			gSet[g] = true
		}
		for g := range tgMap[tid] {
			gSet[g] = true
		}

		checkCond := func(c scopeCondition) bool {
			var actual string
			switch c.Field {
			case "way", "participation_way":
				actual = way
			case "star", "is_star":
				if star == 1 || gSet["grp_star"] {
					actual = "true"
				} else {
					actual = "false"
				}
			case "girl", "is_girl_team":
				if girl == 1 || gSet["grp_girl"] {
					actual = "true"
				} else {
					actual = "false"
				}
			case "freshman", "is_freshman":
				if fresh == 1 || gSet["grp_freshman"] {
					actual = "true"
				} else {
					actual = "false"
				}
			case "category":
				actual = cat
			case "group_id":
				has := gSet[c.Value]
				if c.Op == "neq" {
					return !has
				}
				return has
			default:
				return true
			}
			if c.Op == "neq" {
				return actual != c.Value
			}
			return actual == c.Value
		}

		ok := true
		if len(expr.Conditions) > 0 {
			if strings.EqualFold(expr.Logic, "OR") {
				ok = false
				for _, c := range expr.Conditions {
					if checkCond(c) {
						ok = true
						break
					}
				}
			} else {
				for _, c := range expr.Conditions {
					if !checkCond(c) {
						ok = false
						break
					}
				}
			}
		}
		if ok {
			matched = append(matched, map[string]interface{}{"id": tid, "name": tname})
		}
	}
	return matched
}

func (s *Server) handleGroupDimensions(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	s.ensureBuiltinDimensionsAndScopes(cid)
	if r.Method == http.MethodGet {
		// 维度、分组、人数依次查询，每次都先读完结果集再发起下一次查询，避免同时占用多个连接。
		type dimRow struct {
			id, name, kind string
			builtin        int
		}
		type grpRow struct {
			id, name, color string
			hidden          int
		}
		var dimList []dimRow
		if dRows, err := s.Store.DB.Query(`SELECT id, name, kind, is_builtin FROM group_dimensions WHERE contest_id = ? ORDER BY sort_order ASC`, cid); err == nil {
			for dRows.Next() {
				var d dimRow
				if dRows.Scan(&d.id, &d.name, &d.kind, &d.builtin) == nil {
					dimList = append(dimList, d)
				}
			}
			dRows.Close()
		}
		grpByDim := map[string][]grpRow{}
		if gRows, err := s.Store.DB.Query(`SELECT dimension_id, id, name, COALESCE(color,'#667085'), is_hidden FROM groups WHERE contest_id = ? ORDER BY sort_order ASC`, cid); err == nil {
			for gRows.Next() {
				var dim string
				var g grpRow
				if gRows.Scan(&dim, &g.id, &g.name, &g.color, &g.hidden) == nil {
					grpByDim[dim] = append(grpByDim[dim], g)
				}
			}
			gRows.Close()
		}
		var dims []map[string]interface{}
		{
			for _, d := range dimList {
				did, dname, dkind, builtin := d.id, d.name, d.kind, d.builtin
				{
					var vals []map[string]interface{}
					{
						for _, g := range grpByDim[did] {
							gid, gname, gcol, ghid := g.id, g.name, g.color, g.hidden
							{
								var cnt int
								switch gid {
								case "grp_offline":
									_ = s.Store.DB.QueryRow(`SELECT COUNT(*) FROM teams WHERE contest_id = ? AND COALESCE(participation_way,'offline') = 'offline'`, cid).Scan(&cnt)
								case "grp_online":
									_ = s.Store.DB.QueryRow(`SELECT COUNT(*) FROM teams WHERE contest_id = ? AND COALESCE(participation_way,'offline') = 'online'`, cid).Scan(&cnt)
								case "grp_star":
									_ = s.Store.DB.QueryRow(`SELECT COUNT(*) FROM teams WHERE contest_id = ? AND is_star = 1`, cid).Scan(&cnt)
								case "grp_official":
									_ = s.Store.DB.QueryRow(`SELECT COUNT(*) FROM teams WHERE contest_id = ? AND is_star = 0`, cid).Scan(&cnt)
								case "grp_girl":
									_ = s.Store.DB.QueryRow(`SELECT COUNT(*) FROM teams WHERE contest_id = ? AND is_girl_team = 1`, cid).Scan(&cnt)
								case "grp_freshman":
									_ = s.Store.DB.QueryRow(`SELECT COUNT(*) FROM teams WHERE contest_id = ? AND is_freshman = 1`, cid).Scan(&cnt)
								default:
									_ = s.Store.DB.QueryRow(`SELECT COUNT(*) FROM team_groups WHERE contest_id = ? AND group_id = ?`, cid, gid).Scan(&cnt)
								}
								vals = append(vals, map[string]interface{}{
									"id": gid, "name": gname, "color": gcol, "is_hidden": ghid == 1, "count": cnt,
								})
							}
						}
					}
					dims = append(dims, map[string]interface{}{
						"id": did, "name": dname, "kind": dkind, "is_builtin": builtin == 1, "values": vals,
					})
				}
			}
		}
		respondJSON(w, http.StatusOK, dims)
		return
	}

	if r.Method == http.MethodDelete {
		if did := r.URL.Query().Get("dimension_id"); did != "" {
			s.deleteDimension(w, r, cid, did)
			return
		}
		s.deleteGroupValue(w, r, cid, r.URL.Query().Get("group_id"))
		return
	}

	var req struct {
		DimensionID string `json:"dimension_id"`
		Name        string `json:"name"`
		Kind        string `json:"kind"`
		GroupID     string `json:"group_id"`
		GroupName   string `json:"group_name"`
		Color       string `json:"color"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	did := strings.TrimSpace(req.DimensionID)
	if did == "" && req.Name != "" {
		b := make([]byte, 4)
		_, _ = rand.Read(b)
		did = "dim_" + hex.EncodeToString(b)
		if req.Kind == "" {
			req.Kind = "single"
		}
		_, _ = s.Store.DB.Exec(`INSERT INTO group_dimensions (id, contest_id, name, kind, is_builtin, sort_order) VALUES (?, ?, ?, ?, 0, 50)`, did, cid, req.Name, req.Kind)
	}
	if req.GroupName != "" && did != "" {
		gid := req.GroupID
		if gid == "" {
			b := make([]byte, 4)
			_, _ = rand.Read(b)
			gid = "grp_" + hex.EncodeToString(b)
		}
		if req.Color == "" {
			req.Color = "#3370FF"
		}
		_, _ = s.Store.DB.Exec(storage.TranslateQueryForDriver(s.Store.Driver, `
			INSERT OR REPLACE INTO groups (id, contest_id, icpc_id, name, dimension_id, color, is_hidden, sort_order)
			VALUES (?, ?, ?, ?, ?, ?, 0, 50)
		`), gid, cid, gid, req.GroupName, did, req.Color)
	}
	respondJSON(w, http.StatusOK, map[string]string{"dimension_id": did})
}

func (s *Server) handleTeamScopes(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	s.ensureBuiltinDimensionsAndScopes(cid)
	if r.Method == http.MethodGet {
		allRefs := s.teamScopeRefs(cid)
		// 先读完范围定义再逐个计算（计算本身要查库，结果集未关闭时会同时占用多个连接）
		type scopeRow struct{ id, name, expr, cat string }
		var scopeList []scopeRow
		if rows, err := s.Store.DB.Query(`SELECT id, name, expr_json, created_at FROM team_scopes WHERE contest_id = ? ORDER BY created_at ASC, id ASC`, cid); err == nil {
			for rows.Next() {
				var sr scopeRow
				if rows.Scan(&sr.id, &sr.name, &sr.expr, &sr.cat) == nil {
					scopeList = append(scopeList, sr)
				}
			}
			rows.Close()
		}
		out := []map[string]interface{}{}
		{
			for _, sr := range scopeList {
				id, name, exprRaw, cat := sr.id, sr.name, sr.expr, sr.cat
				{
					var expr scopeExpr
					_ = json.Unmarshal([]byte(exprRaw), &expr)
					matched := s.evaluateTeamScope(cid, expr)
					preview := matched
					if len(preview) > 10 {
						preview = preview[:10]
					}
					refs := allRefs[id]
					if refs == nil {
						refs = []scopeRef{}
					}
					out = append(out, map[string]interface{}{
						"refs":          refs,
						"builtin":       strings.HasPrefix(id, "scp_all_"),
						"id":            id,
						"name":          name,
						"expr":          expr,
						"matched_count": len(matched),
						"preview_teams": preview,
						"used_count":    len(refs),
						"created_at":    cat,
					})
				}
			}
		}
		respondJSON(w, http.StatusOK, out)
		return
	}

	var req struct {
		ID      string    `json:"id"`
		Name    string    `json:"name"`
		Expr    scopeExpr `json:"expr"`
		Preview bool      `json:"preview_only"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "请求格式错误"})
		return
	}
	matched := s.evaluateTeamScope(cid, req.Expr)
	preview := matched
	if len(preview) > 10 {
		preview = preview[:10]
	}
	if !req.Preview && strings.TrimSpace(req.Name) == "" {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "请填写范围名称"})
		return
	}
	if req.Preview {
		respondJSON(w, http.StatusOK, map[string]interface{}{"matched_count": len(matched), "preview_teams": preview})
		return
	}
	sid := strings.TrimSpace(req.ID)
	if sid == "" {
		b := make([]byte, 4)
		_, _ = rand.Read(b)
		sid = "scp_" + hex.EncodeToString(b)
	}
	exprBytes, _ := json.Marshal(req.Expr)
	now := s.NTP.Now().Format(time.RFC3339)
	_, _ = s.Store.DB.Exec(storage.TranslateQueryForDriver(s.Store.Driver, `
		INSERT INTO team_scopes (id, contest_id, name, expr_json, created_at)
		VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET name = excluded.name, expr_json = excluded.expr_json
	`), sid, cid, req.Name, string(exprBytes), now)
	respondJSON(w, http.StatusOK, map[string]interface{}{"id": sid, "matched_count": len(matched), "preview_teams": preview})
}

// handleBatchTeamGroups sets participation_way / star / girl / freshman / custom groups in bulk,
// releasing assigned seats when teams are switched to online (F-GP-05).
func (s *Server) handleBatchTeamGroups(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	var req struct {
		TeamIDs          []string `json:"team_ids"`
		ParticipationWay *string  `json:"participation_way"` // "offline" | "online"
		IsStar           *bool    `json:"is_star"`
		IsGirlTeam       *bool    `json:"is_girl_team"`
		IsFreshman       *bool    `json:"is_freshman"`
		AddGroupID       string   `json:"add_group_id"`
		RemoveGroupID    string   `json:"remove_group_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || len(req.TeamIDs) == 0 {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "请选择要设置的参赛单位"})
		return
	}
	releasedSeats := 0
	var siblings []string
	if req.AddGroupID != "" {
		siblings = s.singleDimensionSiblings(cid, req.AddGroupID)
	}
	for _, tid := range req.TeamIDs {
		if req.ParticipationWay != nil {
			_, _ = s.Store.DB.Exec(`UPDATE teams SET participation_way = ? WHERE contest_id = ? AND id = ?`, *req.ParticipationWay, cid, tid)
			if *req.ParticipationWay == "online" {
				res, _ := s.Store.DB.Exec(`DELETE FROM seat_assignments WHERE contest_id = ? AND team_id = ?`, cid, tid)
				if aff, _ := res.RowsAffected(); aff > 0 {
					releasedSeats += int(aff)
				}
			}
		}
		if req.IsStar != nil {
			v := 0
			if *req.IsStar {
				v = 1
			}
			_, _ = s.Store.DB.Exec(`UPDATE teams SET is_star = ?, hidden = ? WHERE contest_id = ? AND id = ?`, v, v, cid, tid)
		}
		if req.IsGirlTeam != nil {
			v := 0
			if *req.IsGirlTeam {
				v = 1
			}
			_, _ = s.Store.DB.Exec(`UPDATE teams SET is_girl_team = ? WHERE contest_id = ? AND id = ?`, v, cid, tid)
		}
		if req.IsFreshman != nil {
			v := 0
			if *req.IsFreshman {
				v = 1
			}
			_, _ = s.Store.DB.Exec(`UPDATE teams SET is_freshman = ? WHERE contest_id = ? AND id = ?`, v, cid, tid)
		}
		if req.RemoveGroupID != "" {
			_, _ = s.Store.DB.Exec(`DELETE FROM team_groups WHERE contest_id = ? AND team_id = ? AND group_id = ?`, cid, tid, req.RemoveGroupID)
		}
		if req.AddGroupID != "" {
			for _, sib := range siblings {
				_, _ = s.Store.DB.Exec(`DELETE FROM team_groups WHERE contest_id = ? AND team_id = ? AND group_id = ?`, cid, tid, sib)
			}
			_, _ = s.Store.DB.Exec(storage.TranslateQueryForDriver(s.Store.Driver, `
				INSERT OR IGNORE INTO team_groups (contest_id, team_id, group_id) VALUES (?, ?, ?)
			`), cid, tid, req.AddGroupID)
		}
	}
	s.auditFromReq(r, cid, "批量设置分组与标签", "team", cid, fmt.Sprintf("更新 %d 支，释放机位 %d 个", len(req.TeamIDs), releasedSeats), "medium")
	respondJSON(w, http.StatusOK, map[string]interface{}{
		"updated_count":  len(req.TeamIDs),
		"released_seats": releasedSeats,
	})
}

func (s *Server) handleAwardPools(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	s.ensureBuiltinDimensionsAndScopes(cid)

	if r.Method == http.MethodGet {
		rows, _ := s.Store.DB.Query(`
			SELECT id, name, scope_id, rule_json, adjustments_json, status, published_at, sort_order
			FROM award_pools WHERE contest_id = ? ORDER BY sort_order ASC
		`, cid)
		var pools []map[string]interface{}
		if rows != nil {
			for rows.Next() {
				var id, name, sid, rRaw, adjRaw, st, pubAt string
				var ord int
				if rows.Scan(&id, &name, &sid, &rRaw, &adjRaw, &st, &pubAt, &ord) == nil {
					pools = append(pools, map[string]interface{}{
						"id": id, "name": name, "scope_id": sid,
						"rule":        json.RawMessage(rRaw),
						"adjustments": json.RawMessage(adjRaw),
						"status":      st, "published_at": pubAt, "sort_order": ord,
					})
				}
			}
			rows.Close()
		}
		respondJSON(w, http.StatusOK, pools)
		return
	}

	var req struct {
		Pools []struct {
			ID          string          `json:"id"`
			Name        string          `json:"name"`
			ScopeID     string          `json:"scope_id"`
			Rule        json.RawMessage `json:"rule"`
			Adjustments json.RawMessage `json:"adjustments"`
			Status      string          `json:"status"`
		} `json:"pools"`
		Publish bool `json:"publish"`
		Revoke  bool `json:"revoke"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "请求格式错误"})
		return
	}

	// Detect overlapping teams across award pools (F-GP-04)
	seenTeamPool := map[string]string{}
	var conflicts []map[string]string
	for _, p := range req.Pools {
		if p.ScopeID == "" {
			continue
		}
		var exprRaw string
		if s.Store.DB.QueryRow(`SELECT expr_json FROM team_scopes WHERE id = ?`, p.ScopeID).Scan(&exprRaw) == nil {
			var expr scopeExpr
			_ = json.Unmarshal([]byte(exprRaw), &expr)
			for _, tm := range s.evaluateTeamScope(cid, expr) {
				tid := fmt.Sprint(tm["id"])
				if prevPool, dup := seenTeamPool[tid]; dup {
					conflicts = append(conflicts, map[string]string{
						"team_id":   tid,
						"team_name": fmt.Sprint(tm["name"]),
						"pool_a":    prevPool,
						"pool_b":    p.Name,
					})
				} else {
					seenTeamPool[tid] = p.Name
				}
			}
		}
	}
	if len(conflicts) > 0 {
		respondJSON(w, http.StatusBadRequest, map[string]interface{}{
			"error":     "两个奖项池的范围存在重叠队伍，同一参赛单位只能进入一个奖项池",
			"conflicts": conflicts,
		})
		return
	}

	nowISO := s.NTP.Now().Format(time.RFC3339)
	for idx, p := range req.Pools {
		pid := p.ID
		if pid == "" {
			b := make([]byte, 4)
			_, _ = rand.Read(b)
			pid = "pool_" + hex.EncodeToString(b)
		}
		st := p.Status
		if st == "" {
			st = "draft"
		}
		pubAt := ""
		if req.Publish {
			st = "published"
			pubAt = nowISO
		} else if req.Revoke {
			st = "draft"
		}
		rStr := string(p.Rule)
		if rStr == "" {
			rStr = "{}"
		}
		aStr := string(p.Adjustments)
		if aStr == "" {
			aStr = "[]"
		}
		_, _ = s.Store.DB.Exec(storage.TranslateQueryForDriver(s.Store.Driver, `
			INSERT INTO award_pools (id, contest_id, name, scope_id, rule_json, adjustments_json, status, published_at, sort_order)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT(id) DO UPDATE SET
				name=excluded.name, scope_id=excluded.scope_id, rule_json=excluded.rule_json,
				adjustments_json=excluded.adjustments_json, status=excluded.status,
				published_at=CASE WHEN excluded.published_at != '' THEN excluded.published_at ELSE award_pools.published_at END,
				sort_order=excluded.sort_order
		`), pid, cid, p.Name, p.ScopeID, rStr, aStr, st, pubAt, idx)
	}
	if req.Publish {
		s.auditFromReq(r, cid, "发布评奖结果", "award", cid, fmt.Sprintf("共 %d 个奖项池", len(req.Pools)), "high")
	} else if req.Revoke {
		s.auditFromReq(r, cid, "撤回已发布评奖", "award", cid, "", "high")
	}
	respondJSON(w, http.StatusOK, map[string]bool{"saved": true, "published": req.Publish})
}

func (s *Server) handleListCertificates(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	rows, _ := s.Store.DB.Query(`
		SELECT code, award_id, team_id, citation, team_name, org_name, members_text, coach_name,
		       COALESCE(status,'valid'), COALESCE(revoke_reason,''), COALESCE(template_id,'classic'), issued_at
		FROM certificates WHERE contest_id = ? ORDER BY issued_at DESC, code ASC
	`, cid)
	var out []map[string]interface{}
	if rows != nil {
		for rows.Next() {
			var code, aid, tid, cit, tn, on, mem, coach, st, rrsn, tpl, iat string
			if rows.Scan(&code, &aid, &tid, &cit, &tn, &on, &mem, &coach, &st, &rrsn, &tpl, &iat) == nil {
				out = append(out, map[string]interface{}{
					"code": code, "award_id": aid, "team_id": tid, "citation": cit,
					"team_name": tn, "org_name": on, "members_text": mem, "coach_name": coach,
					"status": st, "revoke_reason": rrsn, "template_id": tpl, "issued_at": iat,
				})
			}
		}
		rows.Close()
	}
	respondJSON(w, http.StatusOK, out)
}

func (s *Server) handleRevokeCertificate(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	code := r.PathValue("code")
	var req struct {
		Reason string `json:"reason"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.Reason) == "" {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "作废证书必须填写原因"})
		return
	}
	_, _ = s.Store.DB.Exec(`UPDATE certificates SET status = 'revoked', revoke_reason = ? WHERE contest_id = ? AND code = ?`, req.Reason, cid, code)
	s.auditFromReq(r, cid, "作废电子证书", "certificate", code, req.Reason, "high")
	respondJSON(w, http.StatusOK, map[string]string{"code": code, "status": "revoked"})
}

// ============================================================================
// Pre-Contest Import Preview/Commit, Approval, Seating Dry-Run & Undo (S4-02~05)
// ============================================================================

type ImportTeamRow struct {
	RowNo      int      `json:"row_no"`
	Name       string   `json:"name"`
	School     string   `json:"school"`
	Department string   `json:"department"`
	ClassName  string   `json:"class_name"`
	Coach      string   `json:"coach"`
	Members    []string `json:"members"` // "姓名:学号:性别" or "姓名"
	Way        string   `json:"way"`     // offline | online
	IsStar     bool     `json:"is_star"`
	IsGirl     bool     `json:"is_girl"`
	IsFreshman bool     `json:"is_freshman"`
}

func (s *Server) handleTeamsImportPreviewOrCommit(commit bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cid := r.PathValue("cid")
		var pmode string
		var minSz, maxSz int
		_ = s.Store.DB.QueryRow(`SELECT COALESCE(participation_mode,'team'), COALESCE(team_size_min,1), COALESCE(team_size_max,3) FROM contests WHERE id = ?`, cid).Scan(&pmode, &minSz, &maxSz)
		if pmode == "individual" {
			minSz = 1
			maxSz = 1
		}

		var req struct {
			CSVText string          `json:"csv_text"`
			Rows    []ImportTeamRow `json:"rows"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)

		rows := req.Rows
		if len(rows) == 0 && strings.TrimSpace(req.CSVText) != "" {
			cr := csv.NewReader(strings.NewReader(strings.TrimSpace(req.CSVText)))
			cr.FieldsPerRecord = -1
			recs, _ := cr.ReadAll()
			for idx, rec := range recs {
				if idx == 0 && len(rec) > 0 && (strings.Contains(rec[0], "队") || strings.Contains(rec[0], "姓名") || strings.EqualFold(rec[0], "name")) {
					continue
				}
				if len(rec) == 0 {
					continue
				}
				get := func(i int) string {
					if i < len(rec) {
						return strings.TrimSpace(rec[i])
					}
					return ""
				}
				if pmode == "individual" {
					// 个人赛模板: 姓名, 学号, 性别, 学校/院系, 班级, 教练
					m := get(0)
					if get(1) != "" {
						m += ":" + get(1)
					}
					if get(2) != "" {
						m += ":" + get(2)
					}
					rows = append(rows, ImportTeamRow{
						RowNo: idx + 1, Name: get(0), School: get(3), Department: get(3), ClassName: get(4), Coach: get(5),
						Members: []string{m}, IsGirl: get(2) == "女" || strings.EqualFold(get(2), "F"), Way: "offline",
					})
				} else {
					// 团队赛模板: 队名, 学校, 教练, 队员1, 队员2, 队员3
					var mems []string
					for mIdx := 3; mIdx <= 6; mIdx++ {
						if mv := get(mIdx); mv != "" {
							mems = append(mems, mv)
						}
					}
					rows = append(rows, ImportTeamRow{
						RowNo: idx + 1, Name: get(0), School: get(1), Coach: get(2), Members: mems, Way: "offline",
					})
				}
			}
		}

		// 已有学校（全称、简称、英文简称、别名），用于自动识别与合并（F-OG-03）
		var cands []orgCandidate
		oRows, _ := s.Store.DB.Query(`SELECT id, name, COALESCE(short_name,''), COALESCE(short_name_en,''), COALESCE(aliases,'[]') FROM organizations WHERE contest_id = ?`, cid)
		if oRows != nil {
			for oRows.Next() {
				var c orgCandidate
				var sn, sne, al string
				if oRows.Scan(&c.ID, &c.Name, &sn, &sne, &al) == nil {
					c.Names = []string{normOrgName(c.Name), normOrgName(sn), normOrgName(sne)}
					for _, a := range parseJSONStringSlice(al) {
						c.Names = append(c.Names, normOrgName(a))
					}
					cands = append(cands, c)
				}
			}
			oRows.Close()
		}
		matcher := newOrgMatcher(cands)
		createdOrgs := 0
		mergedRows := 0

		var checked []map[string]interface{}
		validCnt := 0
		errCnt := 0
		importedCnt := 0

		extra := s.importExtraErrors(cid, pmode, rows)
		for idx, rItem := range rows {
			if rItem.RowNo == 0 {
				rItem.RowNo = idx + 1
			}
			errs := append([]string{}, extra[idx]...)
			var hints []string
			if strings.TrimSpace(rItem.Name) == "" {
				errs = append(errs, "缺少名称")
			}
			memCnt := len(rItem.Members)
			if memCnt == 0 && pmode == "individual" && rItem.Name != "" {
				rItem.Members = []string{rItem.Name}
				memCnt = 1
			}
			if memCnt > maxSz {
				if pmode == "individual" {
					errs = append(errs, "个人赛每条仅允许 1 名选手")
				} else {
					errs = append(errs, fmt.Sprintf("队员超过 %d 人", maxSz))
				}
			} else if memCnt < minSz {
				errs = append(errs, fmt.Sprintf("队员少于 %d 人", minSz))
			}

			// 识别学校：能匹配到已有学校（含简称、别名、全角半角 / 括号 / 校区差异）就并入，否则导入时新建
			matchedOrgID := ""
			orgAction := ""
			schoolTrim := strings.TrimSpace(rItem.School)
			if schoolTrim != "" {
				if i, similar := matcher.Match(schoolTrim); i >= 0 {
					matchedOrgID = matcher.cands[i].ID
					if matcher.cands[i].Name != schoolTrim {
						orgAction = "合并到“" + matcher.cands[i].Name + "”"
					} else {
						orgAction = "已有学校"
					}
				} else {
					orgAction = "新建学校"
					if similar != "" {
						hints = append(hints, fmt.Sprintf("新学校“%s”，可能是“%s”？如为同一学校，请在“学校”页添加别名后重新预览", schoolTrim, similar))
					}
				}
			}
			if len(errs) > 0 {
				errCnt++
			} else {
				validCnt++
				if commit {
					if matchedOrgID == "" && schoolTrim != "" {
						matchedOrgID = "org_" + shortHash(normOrgName(schoolTrim))
						if res, err := s.Store.DB.Exec(storage.TranslateQueryForDriver(s.Store.Driver, `INSERT OR IGNORE INTO organizations (id, contest_id, icpc_id, name, formal_name) VALUES (?, ?, ?, ?, ?)`), matchedOrgID, cid, matchedOrgID, schoolTrim, schoolTrim); err == nil {
							if n, _ := res.RowsAffected(); n > 0 {
								createdOrgs++
							}
						}
						// 同一批次后续同名行直接并入
						matcher.Add(orgCandidate{ID: matchedOrgID, Name: schoolTrim, Names: []string{normOrgName(schoolTrim)}})
					} else if orgAction != "" && orgAction != "已有学校" {
						mergedRows++
					}
					tid := fmt.Sprintf("T%03d_%s", rItem.RowNo, shortHash(rItem.Name)[:4])
					way := rItem.Way
					if way == "" {
						way = "offline"
					}
					pass := generateReadablePassword(6)
					starInt, girlInt, freshInt := boolInt(rItem.IsStar), boolInt(rItem.IsGirl), boolInt(rItem.IsFreshman)
					_, err := s.Store.DB.Exec(storage.TranslateQueryForDriver(s.Store.Driver, `
						INSERT OR REPLACE INTO teams (id, contest_id, icpc_id, org_id, name, display_name, department_name, class_name, coach_name, participation_way, is_star, is_girl_team, is_freshman, team_portal_pass, registration_status)
						VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 'approved')
					`), tid, cid, tid, matchedOrgID, rItem.Name, rItem.Name, rItem.Department, rItem.ClassName, rItem.Coach, way, starInt, girlInt, freshInt, pass)
					if err == nil {
						importedCnt++
						_, _ = s.Store.DB.Exec(`DELETE FROM persons WHERE contest_id = ? AND team_id = ? AND role = 'contestant'`, cid, tid)
						for mIdx, mRaw := range rItem.Members {
							parts := strings.Split(mRaw, ":")
							mName := parts[0]
							mSno := ""
							mGen := ""
							if len(parts) > 1 {
								mSno = parts[1]
							}
							if len(parts) > 2 {
								mGen = parts[2]
							}
							pid := fmt.Sprintf("p_%s_%d", tid, mIdx+1)
							_, _ = s.Store.DB.Exec(storage.TranslateQueryForDriver(s.Store.Driver, `
								INSERT OR REPLACE INTO persons (id, contest_id, team_id, student_no, name, gender, role)
								VALUES (?, ?, ?, ?, ?, ?, 'contestant')
							`), pid, cid, tid, mSno, mName, mGen)
						}
					}
				}
			}

			checked = append(checked, map[string]interface{}{
				"row_no":     rItem.RowNo,
				"row":        rItem,
				"valid":      len(errs) == 0,
				"errors":     errs,
				"hints":      hints,
				"org_action": orgAction,
				"org_id":     matchedOrgID,
			})
			// 预览时同名新学校只提示一次“新建”
			if !commit && orgAction == "新建学校" && schoolTrim != "" {
				matcher.Add(orgCandidate{ID: "pending:" + schoolTrim, Name: schoolTrim, Names: []string{normOrgName(schoolTrim)}})
			}
		}

		if commit {
			s.auditFromReq(r, cid, "批量导入参赛名单", "team", cid, fmt.Sprintf("导入 %d 条，跳过 %d 条，新建学校 %d 所，合并 %d 条", importedCnt, errCnt, createdOrgs, mergedRows), "medium")
		}
		respondJSON(w, http.StatusOK, map[string]interface{}{
			"total_rows":     len(rows),
			"valid_count":    validCnt,
			"error_count":    errCnt,
			"imported_count": importedCnt,
			"created_orgs":   createdOrgs,
			"merged_rows":    mergedRows,
			"rows":           checked,
		})
	}
}

func (s *Server) handleApproveOrRejectTeams(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	var req struct {
		TeamIDs []string `json:"team_ids"`
		Status  string   `json:"status"` // approved | rejected
		Reason  string   `json:"reason"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || len(req.TeamIDs) == 0 {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "请选择要审核的报名记录"})
		return
	}
	if req.Status == "rejected" && strings.TrimSpace(req.Reason) == "" {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "退回报名请说明原因"})
		return
	}
	for _, tid := range req.TeamIDs {
		_, _ = s.Store.DB.Exec(`UPDATE teams SET registration_status = ?, reject_reason = ? WHERE contest_id = ? AND id = ?`, req.Status, req.Reason, cid, tid)
	}
	s.auditFromReq(r, cid, "报名审核", "team", cid, fmt.Sprintf("%s %d 条", req.Status, len(req.TeamIDs)), "low")
	respondJSON(w, http.StatusOK, map[string]int{"updated": len(req.TeamIDs)})
}

func cryptoRandIntn(n int) int {
	if n <= 1 {
		return 0
	}
	var b [4]byte
	_, _ = rand.Read(b[:])
	v := int(uint32(b[0])<<24|uint32(b[1])<<16|uint32(b[2])<<8|uint32(b[3])) & 0x7fffffff
	return v % n
}

func stratifiedSelectIndices(total, k int) []int {
	if k <= 0 || total <= 0 {
		return nil
	}
	if k >= total {
		out := make([]int, total)
		for i := 0; i < total; i++ {
			out[i] = i
		}
		return out
	}
	out := make([]int, 0, k)
	used := map[int]bool{}
	for i := 0; i < k; i++ {
		lo := (i * total) / k
		hi := ((i + 1) * total) / k
		if hi <= lo {
			hi = lo + 1
		}
		if hi > total {
			hi = total
		}
		pick := lo + cryptoRandIntn(hi-lo)
		for used[pick] && pick+1 < total {
			pick++
		}
		used[pick] = true
		out = append(out, pick)
	}
	sort.Ints(out)
	return out
}

// handleSeatingPlanPreview generates a non-destructive seating preview with anti-cheat metrics (S4-04, F-ST-01).
func (s *Server) handleSeatingPlanPreview(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	var req struct {
		Strategy      string   `json:"strategy"` // disperse_school | disperse_class | order | group_school
		RoomIDs       []string `json:"room_ids"`
		SparePerRoom  int      `json:"spare_per_room"`
		StarPlacement string   `json:"star_placement"` // mix | separate
		// 分散策略：同类参赛方之间至少隔开几个机位（1 或 2），以及按哪些属性分散（school / class / gender）
		Gap        int      `json:"gap"`
		SeparateBy []string `json:"separate_by"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	if req.Strategy == "" {
		req.Strategy = "disperse_school"
	}
	if req.Gap < 1 || req.Gap > 3 {
		req.Gap = 1
	}
	if len(req.SeparateBy) == 0 {
		req.SeparateBy = []string{"school"}
		if req.Strategy == "disperse_class" {
			req.SeparateBy = []string{"school", "class"}
		}
	}
	sepBy := map[string]bool{}
	for _, k := range req.SeparateBy {
		sepBy[k] = true
	}

	roomFilter := map[string]bool{}
	for _, rid := range req.RoomIDs {
		roomFilter[rid] = true
	}

	// Load candidate normal seats
	type seatSlot struct {
		SeatID   string  `json:"seat_id"`
		SeatCode string  `json:"seat_code"`
		RoomID   string  `json:"room_id"`
		RowIdx   int     `json:"row_idx"`
		ColIdx   int     `json:"col_idx"`
		PosX     float64 `json:"pos_x"`
		PosY     float64 `json:"pos_y"`
	}
	sRows, _ := s.Store.DB.Query(`
		SELECT st.id, st.seat_code, st.room_id, st.row_idx, st.col_idx, st.pos_x, st.pos_y, st.status
		FROM seats st
		JOIN rooms r ON r.id = st.room_id
		WHERE st.status IN ('normal', 'spare') AND COALESCE(r.enabled, 1) = 1
		ORDER BY st.room_id ASC, st.row_idx ASC, st.col_idx ASC, st.seat_code ASC
	`)
	byRoom := map[string][]seatSlot{}
	spareByRoom := map[string]int{}
	if sRows != nil {
		for sRows.Next() {
			var sl seatSlot
			var stStatus string
			if sRows.Scan(&sl.SeatID, &sl.SeatCode, &sl.RoomID, &sl.RowIdx, &sl.ColIdx, &sl.PosX, &sl.PosY, &stStatus) == nil {
				if len(roomFilter) > 0 && !roomFilter[sl.RoomID] {
					continue
				}
				if stStatus == "spare" {
					spareByRoom[sl.RoomID]++
					continue
				}
				byRoom[sl.RoomID] = append(byRoom[sl.RoomID], sl)
			}
		}
		sRows.Close()
	}

	var availSeats []seatSlot
	var roomKeys []string
	for k := range byRoom {
		roomKeys = append(roomKeys, k)
	}
	sort.Strings(roomKeys)
	for _, rk := range roomKeys {
		list := byRoom[rk]
		extraSpare := req.SparePerRoom - spareByRoom[rk]
		if extraSpare > 0 && len(list) > extraSpare {
			list = list[:len(list)-extraSpare]
		}
		availSeats = append(availSeats, list...)
	}

	// Load offline teams
	type teamItem struct {
		ID      string
		Name    string
		OrgKey  string
		OrgName string
		Class   string
		Gender  string
		IsStar  bool
	}
	// 参赛方性别：成员性别一致时取该性别（女队记为女），混合则不参与性别分散
	genders := map[string]string{}
	if gRows, err := s.Store.DB.Query(`SELECT team_id, GROUP_CONCAT(DISTINCT gender) FROM persons WHERE contest_id = ? AND role = 'contestant' AND gender != '' GROUP BY team_id`, cid); err == nil {
		for gRows.Next() {
			var tid, gs string
			if gRows.Scan(&tid, &gs) == nil && !strings.Contains(gs, ",") {
				genders[tid] = normGender(gs)
			}
		}
		gRows.Close()
	}
	tRows, _ := s.Store.DB.Query(`
		SELECT t.id, t.name, t.org_id, COALESCE(o.name, t.department_name, ''), t.class_name, t.is_star, t.is_girl_team
		FROM teams t
		LEFT JOIN organizations o ON o.contest_id = t.contest_id AND o.id = t.org_id
		WHERE t.contest_id = ? AND COALESCE(t.participation_way,'offline') = 'offline'
		ORDER BY t.id ASC
	`, cid)
	var teams []teamItem
	if tRows != nil {
		for tRows.Next() {
			var ti teamItem
			var orgID, orgName, cls string
			var star, girl int
			if tRows.Scan(&ti.ID, &ti.Name, &orgID, &orgName, &cls, &star, &girl) == nil {
				ti.Class = cls
				ti.Gender = genders[ti.ID]
				if girl == 1 {
					ti.Gender = "F"
				}
				ti.OrgKey = orgID
				if req.Strategy == "disperse_class" && cls != "" {
					ti.OrgKey = cls
				} else if ti.OrgKey == "" {
					ti.OrgKey = orgName
				}
				ti.OrgName = orgName
				ti.IsStar = star == 1
				teams = append(teams, ti)
			}
		}
		tRows.Close()
	}

	// Order teams according to strategy
	if req.Strategy == "group_school" {
		sort.SliceStable(teams, func(i, j int) bool { return teams[i].OrgKey < teams[j].OrgKey })
	} else if req.Strategy == "disperse_school" || req.Strategy == "disperse_class" {
		// Interleave largest organizations across stride slots to maximize Manhattan distance
		buckets := map[string][]teamItem{}
		for _, t := range teams {
			buckets[t.OrgKey] = append(buckets[t.OrgKey], t)
		}
		type bPair struct {
			k    string
			list []teamItem
		}
		var bps []bPair
		for k, l := range buckets {
			bps = append(bps, bPair{k, l})
		}
		sort.Slice(bps, func(i, j int) bool {
			if len(bps[i].list) != len(bps[j].list) {
				return len(bps[i].list) > len(bps[j].list)
			}
			return bps[i].k < bps[j].k
		})
		var interleaved []teamItem
		for {
			added := false
			for idx := range bps {
				if len(bps[idx].list) > 0 {
					interleaved = append(interleaved, bps[idx].list[0])
					bps[idx].list = bps[idx].list[1:]
					added = true
				}
			}
			if !added {
				break
			}
		}
		teams = interleaved
	}
	// 打星队单独区域：排在最后，占用机房末尾的连续机位
	if req.StarPlacement == "separate" {
		var normal, stars []teamItem
		for _, t := range teams {
			if t.IsStar {
				stars = append(stars, t)
			} else {
				normal = append(normal, t)
			}
		}
		teams = append(normal, stars...)
	}

	// Build preview assignments & compute adjacent same-school pairs + min distance
	type planEntry struct {
		SeatID   string  `json:"seat_id"`
		SeatCode string  `json:"seat_code"`
		RoomID   string  `json:"room_id"`
		RowIdx   int     `json:"row_idx"`
		ColIdx   int     `json:"col_idx"`
		PosX     float64 `json:"pos_x"`
		PosY     float64 `json:"pos_y"`
		TeamID   string  `json:"team_id"`
		TeamName string  `json:"team_name"`
		OrgKey   string  `json:"org_key"`
		OrgName  string  `json:"org_name"`
		IsStar   bool    `json:"is_star"`
		Class    string  `json:"class_name"`
		Gender   string  `json:"gender"`
	}
	var assignments []planEntry
	limit := len(teams)
	if len(availSeats) < limit {
		limit = len(availSeats)
	}
	// 当参赛队伍少于可用正常机位时，采用分层随机采样将空余座位均匀随机打散在全机房，不挤在末尾！
	selectedSeats := availSeats
	if limit > 0 && limit < len(availSeats) {
		nStar := 0
		if req.StarPlacement == "separate" {
			for _, t := range teams[:limit] {
				if t.IsStar {
					nStar++
				}
			}
		}
		if nStar > 0 && nStar < limit && len(availSeats) > nStar {
			mainIdx := stratifiedSelectIndices(len(availSeats)-nStar, limit-nStar)
			picked := make([]seatSlot, 0, limit)
			for _, idx := range mainIdx {
				picked = append(picked, availSeats[idx])
			}
			picked = append(picked, availSeats[len(availSeats)-nStar:]...)
			selectedSeats = picked
		} else {
			idxs := stratifiedSelectIndices(len(availSeats), limit)
			picked := make([]seatSlot, 0, limit)
			for _, idx := range idxs {
				picked = append(picked, availSeats[idx])
			}
			selectedSeats = picked
		}
	} else if limit == 0 {
		selectedSeats = nil
	}

	order := make([]int, len(selectedSeats))
	for i := range order {
		order[i] = i
	}
	points := make([]seatPoint, len(selectedSeats))
	for i, sl := range selectedSeats {
		points[i] = seatPoint{Room: sl.RoomID, X: sl.PosX, Y: sl.PosY}
	}
	people := make([]seatPerson, limit)
	for i := 0; i < limit; i++ {
		t := teams[i]
		people[i] = seatPerson{School: t.OrgKey, Class: t.Class, Gender: t.Gender}
		if t.OrgKey == "" {
			people[i].School = t.OrgName
		}
	}
	if (req.Strategy == "disperse_school" || req.Strategy == "disperse_class") && limit > 0 {
		chosen := teams[:limit]
		pp := people
		// 打星单独区域：最后若干机位单独成区
		if req.StarPlacement == "separate" {
			nStar := 0
			for i, t := range chosen {
				if t.IsStar {
					pp[i].Pool = 1
					nStar++
				}
			}
			for i := limit - nStar; i < limit && i >= 0; i++ {
				points[i].Pool = 1
			}
		}
		w := seatWeights{}
		if sepBy["school"] {
			w.School = 10
		}
		if sepBy["class"] {
			w.Class = 4
		}
		if sepBy["gender"] {
			w.Gender = 1
		}
		got := distributeSeats(points, pp, req.Gap, w)
		copy(order, got)
	}
	for i := 0; i < len(selectedSeats); i++ {
		if order[i] < 0 || order[i] >= len(teams) {
			continue
		}
		sl := selectedSeats[i]
		tm := teams[order[i]]
		assignments = append(assignments, planEntry{
			SeatID: sl.SeatID, SeatCode: sl.SeatCode, RoomID: sl.RoomID,
			RowIdx: sl.RowIdx, ColIdx: sl.ColIdx, PosX: sl.PosX, PosY: sl.PosY,
			TeamID: tm.ID, TeamName: tm.Name, OrgKey: tm.OrgKey, OrgName: tm.OrgName, IsStar: tm.IsStar,
			Class: tm.Class, Gender: tm.Gender,
		})
	}

	// 指标：按平面图坐标计算，单位为机位
	adjacentPairs, minDistF := seatingMetrics(points, people, order)
	minDist := minDistF

	var existingCount int
	_ = s.Store.DB.QueryRow(`SELECT COUNT(*) FROM seat_assignments WHERE contest_id = ?`, cid).Scan(&existingCount)

	b := make([]byte, 5)
	_, _ = rand.Read(b)
	planID := "plan_" + hex.EncodeToString(b)
	snapBytes, _ := json.Marshal(assignments)
	stats := map[string]interface{}{
		"assigned_count":    len(assignments),
		"unassigned_count":  maxInt(0, len(teams)-len(assignments)),
		"existing_count":    existingCount,
		"adjacent_pairs":    adjacentPairs,
		"min_same_org_dist": minDist,
	}
	statsBytes, _ := json.Marshal(stats)
	now := s.NTP.Now()
	_, _ = s.Store.DB.Exec(`
		INSERT INTO seating_snapshots (id, contest_id, snapshot_json, stats_json, is_preview, expires_at, created_by, created_at)
		VALUES (?, ?, ?, ?, 1, ?, 'preview', ?)
	`, planID, cid, string(snapBytes), string(statsBytes), now.Add(30*time.Minute).Format(time.RFC3339), now.Format(time.RFC3339))

	respondJSON(w, http.StatusOK, map[string]interface{}{
		"plan_id":     planID,
		"stats":       stats,
		"assignments": assignments,
	})
}

// handleSeatingPlanApply commits a previewed (and optionally manually swapped) seating plan,
// saving an undo snapshot valid for 10 minutes and marking printed materials stale (F-ST-02).
func (s *Server) handleSeatingPlanApply(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	planID := r.PathValue("pid")
	var req struct {
		Assignments []struct {
			SeatID string `json:"seat_id"`
			TeamID string `json:"team_id"`
		} `json:"assignments"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	var planExp string
	if s.Store.DB.QueryRow(`SELECT expires_at FROM seating_snapshots WHERE id = ? AND contest_id = ? AND is_preview = 1`, planID, cid).Scan(&planExp) != nil {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "排座方案不存在，请重新生成"})
		return
	}
	if planExp != "" && s.NTP.Now().Format(time.RFC3339) > planExp {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "排座方案已过期（30 分钟），请重新生成"})
		return
	}
	// 手动调整后提交的方案：机位和队伍都不能重复
	seenSeat, seenTeam := map[string]bool{}, map[string]bool{}
	for _, a := range req.Assignments {
		if a.SeatID == "" || a.TeamID == "" {
			continue
		}
		if seenSeat[a.SeatID] || seenTeam[a.TeamID] {
			respondJSON(w, http.StatusBadRequest, map[string]string{"error": "方案中有重复的机位或队伍，请重新生成"})
			return
		}
		seenSeat[a.SeatID], seenTeam[a.TeamID] = true, true
	}

	// Save previous seat_assignments as undo snapshot (valid 10 minutes)
	prevRows, _ := s.Store.DB.Query(`SELECT seat_id, team_id, device_id, assigned_at FROM seat_assignments WHERE contest_id = ?`, cid)
	var prev []map[string]string
	if prevRows != nil {
		for prevRows.Next() {
			var sid, tid, did, aat string
			if prevRows.Scan(&sid, &tid, &did, &aat) == nil {
				prev = append(prev, map[string]string{"seat_id": sid, "team_id": tid, "device_id": did, "assigned_at": aat})
			}
		}
		prevRows.Close()
	}
	prevBytes, _ := json.Marshal(prev)
	now := s.NTP.Now()
	undoID := "undo_" + cid
	_, _ = s.Store.DB.Exec(storage.TranslateQueryForDriver(s.Store.Driver, `
		INSERT OR REPLACE INTO seating_snapshots (id, contest_id, snapshot_json, stats_json, is_preview, expires_at, created_by, created_at)
		VALUES (?, ?, ?, '{}', 0, ?, 'undo', ?)
	`), undoID, cid, string(prevBytes), now.Add(10*time.Minute).Format(time.RFC3339), now.Format(time.RFC3339))

	targets := req.Assignments
	if len(targets) == 0 && planID != "" {
		var snapRaw string
		if s.Store.DB.QueryRow(`SELECT snapshot_json FROM seating_snapshots WHERE id = ? AND contest_id = ?`, planID, cid).Scan(&snapRaw) == nil {
			_ = json.Unmarshal([]byte(snapRaw), &targets)
		}
	}

	_, _ = s.Store.DB.Exec(`DELETE FROM seat_assignments WHERE contest_id = ?`, cid)
	nowISO := now.Format(time.RFC3339)
	applied := 0
	for _, item := range targets {
		if item.SeatID == "" || item.TeamID == "" {
			continue
		}
		_, err := s.Store.DB.Exec(`
			INSERT INTO seat_assignments (contest_id, seat_id, team_id, assigned_at)
			VALUES (?, ?, ?, ?)
		`, cid, item.SeatID, item.TeamID, nowISO)
		if err == nil {
			applied++
		}
	}

	// Mark already-printed materials as needing reprint (09 §3, F-ST-02)
	_, _ = s.Store.DB.Exec(`UPDATE materials_status SET spec_json = '{"needs_reprint":true}' WHERE contest_id = ?`, cid)
	s.auditFromReq(r, cid, "应用排座方案", "seating", planID, fmt.Sprintf("分配 %d 个机位", applied), "medium")
	respondJSON(w, http.StatusOK, map[string]interface{}{
		"applied_count":   applied,
		"undo_expires_at": now.Add(10 * time.Minute).Format(time.RFC3339),
	})
}

func (s *Server) handleSeatingUndo(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	var snapRaw, expRaw string
	err := s.Store.DB.QueryRow(`SELECT snapshot_json, expires_at FROM seating_snapshots WHERE id = ? AND contest_id = ?`, "undo_"+cid, cid).Scan(&snapRaw, &expRaw)
	if err != nil || (expRaw != "" && s.NTP.Now().Format(time.RFC3339) > expRaw) {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "排座撤销窗口（10 分钟）已过期或无历史快照"})
		return
	}
	var prev []map[string]string
	_ = json.Unmarshal([]byte(snapRaw), &prev)
	_, _ = s.Store.DB.Exec(`DELETE FROM seat_assignments WHERE contest_id = ?`, cid)
	for _, row := range prev {
		_, _ = s.Store.DB.Exec(`INSERT INTO seat_assignments (contest_id, seat_id, team_id, device_id, assigned_at) VALUES (?, ?, ?, ?, ?)`,
			cid, row["seat_id"], row["team_id"], row["device_id"], row["assigned_at"])
	}
	_, _ = s.Store.DB.Exec(`DELETE FROM seating_snapshots WHERE id = ?`, "undo_"+cid)
	s.auditFromReq(r, cid, "撤销排座方案", "seating", cid, fmt.Sprintf("恢复 %d 条排座", len(prev)), "medium")
	respondJSON(w, http.StatusOK, map[string]int{"restored_count": len(prev)})
}

func (s *Server) handleMaterialsStatus(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	if r.Method == http.MethodGet {
		rows, _ := s.Store.DB.Query(`SELECT kind, printed_at, printed_by, spec_json FROM materials_status WHERE contest_id = ?`, cid)
		out := map[string]interface{}{}
		if rows != nil {
			for rows.Next() {
				var kind, pat, pby, spec string
				if rows.Scan(&kind, &pat, &pby, &spec) == nil {
					out[kind] = map[string]interface{}{"printed_at": pat, "printed_by": pby, "spec": json.RawMessage(spec)}
				}
			}
			rows.Close()
		}
		respondJSON(w, http.StatusOK, out)
		return
	}
	var req struct {
		Kind string                 `json:"kind"`
		Spec map[string]interface{} `json:"spec"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	subj := s.resolveRequestSubject(r)
	actor := "赛务"
	if subj != nil {
		actor = subj.DisplayName
	}
	specBytes, _ := json.Marshal(req.Spec)
	nowISO := s.NTP.Now().Format(time.RFC3339)
	_, _ = s.Store.DB.Exec(storage.TranslateQueryForDriver(s.Store.Driver, `
		INSERT OR REPLACE INTO materials_status (contest_id, kind, printed_at, printed_by, spec_json)
		VALUES (?, ?, ?, ?, ?)
	`), cid, req.Kind, nowISO, actor, string(specBytes))
	respondJSON(w, http.StatusOK, map[string]string{"kind": req.Kind, "printed_at": nowISO})
}

// ============================================================================
// C. Media Center & Public Contest Archive (Doc 14 §C, MC-01~03, F-MD-11~14)
// ============================================================================

func (s *Server) handleMediaPhotos(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	rows, _ := s.Store.DB.Query(`
		SELECT p.id, p.team_id, COALESCE(t.name,''), COALESCE(o.name,''), p.seat_code, p.photo_url, p.tag, p.is_primary,
		       p.photographer, COALESCE(p.status,'approved'), COALESCE(p.reject_reason,''),
		       COALESCE(p.crops,'{}'), COALESCE(p.is_public,1), COALESCE(p.album_id,''), p.created_at,
		       COALESCE(p.is_live,0), COALESCE(p.live_published_at,'')
		FROM team_photos p
		LEFT JOIN teams t ON t.contest_id = p.contest_id AND t.id = p.team_id
		LEFT JOIN organizations o ON o.contest_id = t.contest_id AND o.id = t.org_id
		WHERE p.contest_id = ?
		ORDER BY p.created_at DESC
	`, cid)
	var out []map[string]interface{}
	if rows != nil {
		for rows.Next() {
			var id, tid, tname, oname, sc, purl, tag, ph, st, rrsn, crops, aid, cat, liveAt string
			var prim, pub, live int
			if rows.Scan(&id, &tid, &tname, &oname, &sc, &purl, &tag, &prim, &ph, &st, &rrsn, &crops, &pub, &aid, &cat, &live, &liveAt) == nil {
				out = append(out, map[string]interface{}{
					"id": id, "team_id": tid, "team_name": tname, "org_name": oname, "seat_code": sc,
					"photo_url": purl, "tag": tag, "is_primary": prim == 1, "photographer": ph,
					"status": st, "reject_reason": rrsn, "crops": json.RawMessage(crops),
					"is_public": pub == 1, "album_id": aid, "created_at": cat,
					"is_live": live == 1, "live_published_at": liveAt,
				})
			}
		}
		rows.Close()
	}
	respondJSON(w, http.StatusOK, out)
}

func (s *Server) handleUpdateMediaPhoto(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	pid := r.PathValue("pid")
	var req struct {
		Status       string          `json:"status"` // approved | rejected
		RejectReason string          `json:"reject_reason"`
		SetPrimary   *bool           `json:"set_primary"`
		IsPublic     *bool           `json:"is_public"`
		IsLive       *bool           `json:"is_live"`
		AlbumID      *string         `json:"album_id"`
		Crops        json.RawMessage `json:"crops"` // {"16:9":...,"4:3":...,"1:1":...}
		TeamID       *string         `json:"team_id"`
		Tag          string          `json:"tag"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "请求格式错误"})
		return
	}
	if req.Status != "" && req.Status != "approved" && req.Status != "rejected" && req.Status != "pending" {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "状态无效"})
		return
	}
	if req.Status == "rejected" && strings.TrimSpace(req.RejectReason) == "" {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "请填写退回原因"})
		return
	}
	var teamID, photoURL string
	var wasPrimary int
	if err := s.Store.DB.QueryRow(`SELECT team_id, photo_url, is_primary FROM team_photos WHERE id = ? AND contest_id = ?`, pid, cid).Scan(&teamID, &photoURL, &wasPrimary); err != nil {
		respondJSON(w, http.StatusNotFound, map[string]string{"error": "照片不存在"})
		return
	}
	if req.TeamID != nil && *req.TeamID != teamID {
		nt := strings.TrimSpace(*req.TeamID)
		var room, seat string
		if nt != "" {
			var n int
			_ = s.Store.DB.QueryRow(`SELECT COUNT(*) FROM teams WHERE contest_id = ? AND id = ?`, cid, nt).Scan(&n)
			if n == 0 {
				respondJSON(w, http.StatusBadRequest, map[string]string{"error": "队伍不存在"})
				return
			}
			_ = s.Store.DB.QueryRow(`SELECT COALESCE(st.room_id,''), COALESCE(st.seat_code,'') FROM seat_assignments sa JOIN seats st ON st.id = sa.seat_id WHERE sa.contest_id = ? AND sa.team_id = ?`, cid, nt).Scan(&room, &seat)
		}
		if wasPrimary == 1 && teamID != "" {
			_, _ = s.Store.DB.Exec(`UPDATE teams SET photo_url = '' WHERE contest_id = ? AND id = ? AND photo_url = ?`, cid, teamID, photoURL)
		}
		_, _ = s.Store.DB.Exec(`UPDATE team_photos SET team_id = ?, room_id = ?, seat_code = ?, is_primary = 0 WHERE id = ?`, nt, room, seat, pid)
		teamID = nt
	}
	if req.Tag == "desk" || req.Tag == "freeze_focus" || req.Tag == "ceremony" || req.Tag == "activity" {
		_, _ = s.Store.DB.Exec(`UPDATE team_photos SET tag = ? WHERE id = ?`, req.Tag, pid)
	}

	if req.Status != "" {
		_, _ = s.Store.DB.Exec(`UPDATE team_photos SET status = ?, reject_reason = ? WHERE id = ?`, req.Status, req.RejectReason, pid)
		if req.Status == "approved" {
			liveCfg := s.loadPhotoLiveConfig(cid)
			if liveCfg.Enabled && liveCfg.AutoPublishApproved {
				nowStr := s.NTP.Now().Format(time.RFC3339)
				_, _ = s.Store.DB.Exec(`UPDATE team_photos SET is_live = 1, live_published_at = CASE WHEN COALESCE(live_published_at,'') = '' THEN ? ELSE live_published_at END WHERE id = ?`, nowStr, pid)
				s.Bus.PublishSystem(bus.SystemEvent{ContestID: cid, Topic: "photo_live", Payload: map[string]string{"event": "published", "photo_id": pid}})
			}
		}
		if req.Status == "rejected" {
			_, _ = s.Store.DB.Exec(`UPDATE team_photos SET is_live = 0 WHERE id = ?`, pid)
			if wasPrimary == 1 && teamID != "" {
				_, _ = s.Store.DB.Exec(`UPDATE team_photos SET is_primary = 0 WHERE id = ?`, pid)
				_, _ = s.Store.DB.Exec(`UPDATE teams SET photo_url = '' WHERE contest_id = ? AND id = ? AND photo_url = ?`, cid, teamID, photoURL)
			}
			if teamID != "" {
				s.addPhotoRequests(cid, []string{teamID}, "退回重拍："+req.RejectReason)
			}
			// Notify photographers via realtime bus so team is pinned at top of mobile checklist (F-MD-12)
			s.Bus.PublishSystem(bus.SystemEvent{
				ContestID: cid,
				Topic:     "photo",
				Payload:   map[string]string{"event": "reshoot_requested", "team_id": teamID, "photo_id": pid, "reason": req.RejectReason},
			})
		}
	}
	if len(req.Crops) > 0 {
		_, _ = s.Store.DB.Exec(`UPDATE team_photos SET crops = ? WHERE id = ?`, string(req.Crops), pid)
	}
	if req.IsPublic != nil {
		v := 0
		if *req.IsPublic {
			v = 1
		}
		_, _ = s.Store.DB.Exec(`UPDATE team_photos SET is_public = ? WHERE id = ?`, v, pid)
		if v == 0 {
			_, _ = s.Store.DB.Exec(`UPDATE team_photos SET is_live = 0 WHERE id = ?`, pid)
		}
	}
	if req.IsLive != nil {
		if *req.IsLive {
			nowStr := s.NTP.Now().Format(time.RFC3339)
			_, _ = s.Store.DB.Exec(`UPDATE team_photos SET is_live = 1, is_public = 1, status = CASE WHEN COALESCE(status,'pending') = 'pending' THEN 'approved' ELSE status END, live_published_at = ? WHERE id = ?`, nowStr, pid)
			s.Bus.PublishSystem(bus.SystemEvent{ContestID: cid, Topic: "photo_live", Payload: map[string]string{"event": "published", "photo_id": pid}})
		} else {
			_, _ = s.Store.DB.Exec(`UPDATE team_photos SET is_live = 0 WHERE id = ?`, pid)
			s.Bus.PublishSystem(bus.SystemEvent{ContestID: cid, Topic: "photo_live", Payload: map[string]string{"event": "unpublished", "photo_id": pid}})
		}
	}
	if req.AlbumID != nil {
		_, _ = s.Store.DB.Exec(`UPDATE team_photos SET album_id = ? WHERE id = ?`, *req.AlbumID, pid)
	}
	if req.SetPrimary != nil && *req.SetPrimary {
		if teamID == "" {
			respondJSON(w, http.StatusBadRequest, map[string]string{"error": "请先关联队伍"})
			return
		}
		_, _ = s.Store.DB.Exec(`UPDATE team_photos SET is_primary = 0 WHERE contest_id = ? AND team_id = ?`, cid, teamID)
		_, _ = s.Store.DB.Exec(`UPDATE team_photos SET is_primary = 1, status = 'approved' WHERE id = ?`, pid)
		// Sync primary photo to teams.photo_url for CLICS /teams & Resolver (F-MD-11)
		_, _ = s.Store.DB.Exec(`UPDATE teams SET photo_url = ? WHERE contest_id = ? AND id = ?`, photoURL, cid, teamID)
	}
	s.auditFromReq(r, cid, "更新现场照片状态", "photo", pid, req.Status, "low")
	respondJSON(w, http.StatusOK, map[string]bool{"updated": true})
}

func (s *Server) handleMediaAlbums(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	if r.Method == http.MethodGet {
		rows, _ := s.Store.DB.Query(`SELECT id, name, cover_photo_id, is_public, sort_order, created_at FROM albums WHERE contest_id = ? ORDER BY sort_order ASC, created_at ASC`, cid)
		var out []map[string]interface{}
		if rows != nil {
			for rows.Next() {
				var id, name, cov, cat string
				var pub, ord int
				if rows.Scan(&id, &name, &cov, &pub, &ord, &cat) == nil {
					out = append(out, map[string]interface{}{
						"id": id, "name": name, "cover_photo_id": cov, "is_public": pub == 1, "created_at": cat,
					})
				}
			}
			rows.Close()
		}
		// 结果集关闭后再补照片数和封面，避免同时占用两个连接
		for _, m := range out {
			id, cov := m["id"].(string), m["cover_photo_id"].(string)
			var pcnt int
			_ = s.Store.DB.QueryRow(`SELECT COUNT(*) FROM team_photos WHERE contest_id = ? AND album_id = ?`, cid, id).Scan(&pcnt)
			var coverURL string
			_ = s.Store.DB.QueryRow(`SELECT photo_url FROM team_photos WHERE contest_id = ? AND album_id = ? ORDER BY CASE WHEN id = ? THEN 0 ELSE 1 END, created_at LIMIT 1`, cid, id, cov).Scan(&coverURL)
			m["photo_count"], m["cover_url"] = pcnt, coverURL
		}
		respondJSON(w, http.StatusOK, out)
		return
	}
	var req struct {
		ID           string `json:"id"`
		Name         string `json:"name"`
		CoverPhotoID string `json:"cover_photo_id"`
		IsPublic     bool   `json:"is_public"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.Name) == "" {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "请填写相册名称"})
		return
	}
	aid := req.ID
	if aid == "" {
		b := make([]byte, 4)
		_, _ = rand.Read(b)
		aid = "alb_" + hex.EncodeToString(b)
	}
	pub := boolInt(req.IsPublic)
	now := s.NTP.Now().Format(time.RFC3339)
	_, _ = s.Store.DB.Exec(storage.TranslateQueryForDriver(s.Store.Driver, `
		INSERT INTO albums (id, contest_id, name, cover_photo_id, is_public, sort_order, created_at)
		VALUES (?, ?, ?, ?, ?, 10, ?)
		ON CONFLICT(id) DO UPDATE SET name=excluded.name, cover_photo_id=excluded.cover_photo_id, is_public=excluded.is_public
	`), aid, cid, req.Name, req.CoverPhotoID, pub, now)
	respondJSON(w, http.StatusOK, map[string]string{"id": aid})
}

func (s *Server) handleContestArchiveConfig(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	if r.Method == http.MethodGet {
		var slug, st, secRaw, privRaw, rep, pubAt, uat string
		err := s.Store.DB.QueryRow(`SELECT slug, status, sections_json, privacy_json, report_markdown, published_at, updated_at FROM archives WHERE contest_id = ?`, cid).Scan(&slug, &st, &secRaw, &privRaw, &rep, &pubAt, &uat)
		if err != nil {
			var sc string
			_ = s.Store.DB.QueryRow(`SELECT short_code FROM contests WHERE id = ?`, cid).Scan(&sc)
			if sc == "" {
				sc = cid
			}
			respondJSON(w, http.StatusOK, map[string]interface{}{
				"contest_id": cid,
				"slug":       sc,
				"status":     "draft",
				"sections": map[string]bool{
					"scoreboard": true, "awards": true, "problems": true,
					"stats": true, "photos": true, "albums": true, "report": true, "verify": true,
				},
				"privacy": map[string]interface{}{
					"name_mode":          "full", // full | masked | hidden
					"public_photos_only": true,
				},
				"report_markdown": "",
			})
			return
		}
		respondJSON(w, http.StatusOK, map[string]interface{}{
			"contest_id":      cid,
			"slug":            slug,
			"status":          st,
			"sections":        json.RawMessage(secRaw),
			"privacy":         json.RawMessage(privRaw),
			"report_markdown": rep,
			"published_at":    pubAt,
			"updated_at":      uat,
		})
		return
	}

	var req struct {
		Slug           string          `json:"slug"`
		Status         string          `json:"status"` // draft | published | offline
		Sections       json.RawMessage `json:"sections"`
		Privacy        json.RawMessage `json:"privacy"`
		ReportMarkdown string          `json:"report_markdown"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "请求格式错误"})
		return
	}
	req.Slug = strings.TrimSpace(req.Slug)
	if req.Slug == "" {
		req.Slug = cid
	}
	if !archiveSlugRe.MatchString(req.Slug) {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "档案地址只能包含字母、数字、短横线和下划线，2–64 个字符"})
		return
	}
	var taken int
	_ = s.Store.DB.QueryRow(`SELECT COUNT(*) FROM archives WHERE slug = ? AND contest_id != ?`, req.Slug, cid).Scan(&taken)
	if taken > 0 {
		respondJSON(w, http.StatusConflict, map[string]string{"error": "该档案地址已被其他赛事使用"})
		return
	}
	if req.Status == "" {
		req.Status = "draft"
	}
	if req.Status != "draft" && req.Status != "published" && req.Status != "offline" {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "状态无效"})
		return
	}
	nowISO := s.NTP.Now().Format(time.RFC3339)
	pubAt := ""
	if req.Status == "published" {
		pubAt = nowISO
	}
	secStr := string(req.Sections)
	if secStr == "" {
		secStr = "{}"
	}
	privStr := string(req.Privacy)
	if privStr == "" {
		privStr = `{"name_mode":"full","public_photos_only":true}`
	}
	_, err := s.Store.DB.Exec(storage.TranslateQueryForDriver(s.Store.Driver, `
		INSERT INTO archives (contest_id, slug, status, sections_json, privacy_json, report_markdown, published_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(contest_id) DO UPDATE SET
			slug=excluded.slug, status=excluded.status, sections_json=excluded.sections_json,
			privacy_json=excluded.privacy_json, report_markdown=excluded.report_markdown,
			published_at=CASE WHEN excluded.published_at != '' THEN excluded.published_at ELSE archives.published_at END,
			updated_at=excluded.updated_at
	`), cid, req.Slug, req.Status, secStr, privStr, req.ReportMarkdown, pubAt, nowISO)
	if err != nil {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "档案链接简称已被占用，请换一个"})
		return
	}
	s.auditFromReq(r, cid, "更新竞赛公开档案", "archive", req.Slug, "状态: "+req.Status, "medium")
	respondJSON(w, http.StatusOK, map[string]string{"slug": req.Slug, "status": req.Status})
}

// handlePublicArchive serves /api/v1/public/archive/{slug}, enforcing privacy desensitization (never exposes student_no, masks names, filters non-public photos — F-MD-13).
func (s *Server) handlePublicArchive(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	var cid, st, secRaw, privRaw, rep, pubAt string
	err := s.Store.DB.QueryRow(`SELECT contest_id, status, sections_json, privacy_json, report_markdown, published_at FROM archives WHERE slug = ? OR contest_id = ?`, slug, slug).Scan(&cid, &st, &secRaw, &privRaw, &rep, &pubAt)
	if err != nil || st != "published" {
		respondJSON(w, http.StatusNotFound, map[string]string{"error": "该赛事公开档案尚未发布或已下线"})
		return
	}
	var privacy struct {
		NameMode string `json:"name_mode"` // full | masked | hidden
	}
	_ = json.Unmarshal([]byte(privRaw), &privacy)

	var cname, organizer, loc, stime string
	_ = s.Store.DB.QueryRow(`SELECT name, COALESCE(organizer,''), COALESCE(location,''), start_time FROM contests WHERE id = ?`, cid).Scan(&cname, &organizer, &loc, &stime)
	var orgCnt, teamCnt int
	_ = s.Store.DB.QueryRow(`SELECT COUNT(*) FROM organizations WHERE contest_id = ?`, cid).Scan(&orgCnt)
	_ = s.Store.DB.QueryRow(`SELECT COUNT(*) FROM teams WHERE contest_id = ?`, cid).Scan(&teamCnt)

	// Load desensitized members (NEVER include student_no — 14 §C.4)
	memberNames := map[string][]string{}
	pRows, _ := s.Store.DB.Query(`SELECT team_id, name FROM persons WHERE contest_id = ? AND role = 'contestant'`, cid)
	if pRows != nil {
		for pRows.Next() {
			var tid, mname string
			if pRows.Scan(&tid, &mname) == nil {
				if privacy.NameMode == "hidden" {
					continue
				} else if privacy.NameMode == "masked" {
					mname = maskChineseName(mname)
				}
				memberNames[tid] = append(memberNames[tid], mname)
			}
		}
		pRows.Close()
	}

	sb, _ := s.CDS.ComputeScoreboard(cid, true)
	// Public approved & marked-public photos only
	phRows, _ := s.Store.DB.Query(`
		SELECT p.id, p.team_id, COALESCE(t.name,''), p.photo_url, p.tag
		FROM team_photos p
		LEFT JOIN teams t ON t.contest_id = p.contest_id AND t.id = p.team_id
		WHERE p.contest_id = ? AND COALESCE(p.status,'approved') = 'approved' AND COALESCE(p.is_public,1) = 1
	`, cid)
	var photos []map[string]string
	if phRows != nil {
		for phRows.Next() {
			var pid, tid, tn, purl, tag string
			if phRows.Scan(&pid, &tid, &tn, &purl, &tag) == nil {
				photos = append(photos, map[string]string{"id": pid, "team_id": tid, "team_name": tn, "photo_url": purl, "tag": tag})
			}
		}
		phRows.Close()
	}

	respondJSON(w, http.StatusOK, map[string]interface{}{
		"contest_id":      cid,
		"slug":            slug,
		"contest_name":    cname,
		"organizer":       organizer,
		"location":        loc,
		"start_time":      stime,
		"org_count":       orgCnt,
		"team_count":      teamCnt,
		"sections":        json.RawMessage(secRaw),
		"report_markdown": rep,
		"published_at":    pubAt,
		"scoreboard":      sb,
		"team_members":    memberNames,
		"photos":          photos,
	})
}

func maskChineseName(name string) string {
	runes := []rune(strings.TrimSpace(name))
	if len(runes) <= 1 {
		return "*"
	}
	if len(runes) == 2 {
		return string(runes[0]) + "*"
	}
	return string(runes[0]) + "*" + string(runes[len(runes)-1])
}

func (s *Server) handleSubmitTakedownRequest(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	var cid, privRaw, arcStatus string
	if err := s.Store.DB.QueryRow(`SELECT contest_id, privacy_json, status FROM archives WHERE slug = ? OR contest_id = ?`, slug, slug).Scan(&cid, &privRaw, &arcStatus); err != nil || arcStatus != "published" {
		respondJSON(w, http.StatusNotFound, map[string]string{"error": "档案不存在"})
		return
	}
	var priv struct {
		AllowTakedown *bool `json:"allow_takedown"`
	}
	_ = json.Unmarshal([]byte(privRaw), &priv)
	if priv.AllowTakedown != nil && !*priv.AllowTakedown {
		respondJSON(w, http.StatusForbidden, map[string]string{"error": "该档案未开放在线撤图申请，请联系组委会"})
		return
	}
	var req struct {
		PhotoID   string `json:"photo_id"`
		Requester string `json:"requester"`
		Contact   string `json:"contact"`
		Reason    string `json:"reason"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.PhotoID == "" || strings.TrimSpace(req.Reason) == "" {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "请选择照片并填写撤图原因"})
		return
	}
	var n int
	_ = s.Store.DB.QueryRow(`SELECT COUNT(*) FROM team_photos WHERE id = ? AND contest_id = ?`, req.PhotoID, cid).Scan(&n)
	if n == 0 {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "照片不存在"})
		return
	}
	if strings.TrimSpace(req.Requester) == "" {
		req.Requester = "匿名"
	}
	b := make([]byte, 5)
	_, _ = rand.Read(b)
	id := "tkd_" + hex.EncodeToString(b)
	now := s.NTP.Now().Format(time.RFC3339)
	_, _ = s.Store.DB.Exec(`
		INSERT INTO takedown_requests (id, contest_id, photo_id, requester, contact, reason, status, created_at)
		VALUES (?, ?, ?, ?, ?, ?, 'pending', ?)
	`, id, cid, req.PhotoID, req.Requester, req.Contact, req.Reason, now)
	respondJSON(w, http.StatusOK, map[string]string{"id": id, "status": "pending"})
}

func (s *Server) handleManageTakedownRequests(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	if r.Method == http.MethodGet {
		rows, _ := s.Store.DB.Query(`
			SELECT tr.id, tr.photo_id, COALESCE(tp.photo_url,''), tr.requester, tr.contact, tr.reason, tr.status, tr.handled_by, tr.handled_at, tr.created_at
			FROM takedown_requests tr
			LEFT JOIN team_photos tp ON tp.id = tr.photo_id
			WHERE tr.contest_id = ? ORDER BY tr.created_at DESC
		`, cid)
		var out []map[string]string
		if rows != nil {
			for rows.Next() {
				var id, pid, purl, reqr, cont, rsn, st, hby, hat, cat string
				if rows.Scan(&id, &pid, &purl, &reqr, &cont, &rsn, &st, &hby, &hat, &cat) == nil {
					out = append(out, map[string]string{
						"id": id, "photo_id": pid, "photo_url": purl, "requester": reqr,
						"contact": cont, "reason": rsn, "status": st, "handled_by": hby, "handled_at": hat, "created_at": cat,
					})
				}
			}
			rows.Close()
		}
		respondJSON(w, http.StatusOK, out)
		return
	}
	var req struct {
		ID      string `json:"id"`
		Approve bool   `json:"approve"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	st := "rejected"
	if req.Approve {
		st = "approved"
		var pid string
		_ = s.Store.DB.QueryRow(`SELECT photo_id FROM takedown_requests WHERE id = ? AND contest_id = ?`, req.ID, cid).Scan(&pid)
		if pid != "" {
			// Immediately hide photo from public archive (< 1s, satisfying F-MD-14)
			_, _ = s.Store.DB.Exec(`UPDATE team_photos SET is_public = 0, is_live = 0 WHERE id = ?`, pid)
		}
	}
	subj := s.resolveRequestSubject(r)
	actor := "赛事主管"
	if subj != nil {
		actor = subj.DisplayName
	}
	now := s.NTP.Now().Format(time.RFC3339)
	_, _ = s.Store.DB.Exec(`UPDATE takedown_requests SET status = ?, handled_by = ?, handled_at = ? WHERE id = ? AND contest_id = ?`, st, actor, now, req.ID, cid)
	s.auditFromReq(r, cid, "处理档案撤图申请", "takedown", req.ID, st, "low")
	respondJSON(w, http.StatusOK, map[string]string{"id": req.ID, "status": st})
}

// ============================================================================
// D. Big Screen 6-Digit Pairing & External Integrations (Docs 08, 14 §D, S5-03)
// ============================================================================

func (s *Server) handleRegisterUnpairedScreen(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID         string `json:"id"`
		ScreenType string `json:"screen_type"` // venue | command
		ClientName string `json:"client_name"`
		Resolution string `json:"resolution"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	sid := strings.TrimSpace(req.ID)
	if sid == "" {
		b := make([]byte, 5)
		_, _ = rand.Read(b)
		sid = "scr_" + hex.EncodeToString(b)
	}
	if req.ScreenType == "" {
		req.ScreenType = "venue"
	}
	var existingCode, cid, name, scene, payload, tokHash string
	if s.Store.DB.QueryRow(`SELECT pair_code, contest_id, name, current_scene, scene_payload, COALESCE(token_hash,'') FROM paired_screens WHERE id = ?`, sid).Scan(&existingCode, &cid, &name, &scene, &payload, &tokHash) == nil && existingCode != "" {
		// 已有大屏：必须带本屏凭据才能恢复（旧版本没有凭据的大屏，首次恢复时补发）
		issued := ""
		switch {
		case tokHash == "":
			issued = newScreenToken()
			_, _ = s.Store.DB.Exec(`UPDATE paired_screens SET token_hash = ? WHERE id = ?`, hashScreenToken(issued), sid)
		case !s.screenTokenValid(r, sid):
			// 冒用他人大屏编号：按新大屏处理，分配新编号
			sid = ""
		}
		if sid != "" {
			_, _ = s.Store.DB.Exec(`UPDATE paired_screens SET last_seen_at = ?, resolution = ? WHERE id = ?`, s.NTP.Now().Format(time.RFC3339), req.Resolution, sid)
			resp := map[string]interface{}{
				"id": sid, "pair_code": existingCode, "paired": cid != "",
				"contest_id": cid, "name": name, "current_scene": scene, "scene_payload": json.RawMessage(payload),
			}
			if issued != "" {
				resp["screen_token"] = issued
			}
			respondJSON(w, http.StatusOK, resp)
			return
		}
		b := make([]byte, 5)
		_, _ = rand.Read(b)
		sid = "scr_" + hex.EncodeToString(b)
	}
	rb := make([]byte, 3)
	_, _ = rand.Read(rb)
	num := (int(rb[0])<<16 | int(rb[1])<<8 | int(rb[2])) % 900000
	pairCode := fmt.Sprintf("%06d", 100000+num)
	token := newScreenToken()
	nowISO := s.NTP.Now().Format(time.RFC3339)
	_, _ = s.Store.DB.Exec(storage.TranslateQueryForDriver(s.Store.Driver, `
		INSERT OR REPLACE INTO paired_screens (id, pair_code, screen_type, name, contest_id, current_scene, scene_payload, last_seen_at, resolution, token_hash)
		VALUES (?, ?, ?, ?, '', 'idle', '{}', ?, ?, ?)
	`), sid, pairCode, req.ScreenType, req.ClientName, nowISO, req.Resolution, hashScreenToken(token))
	respondJSON(w, http.StatusOK, map[string]interface{}{
		"id": sid, "pair_code": pairCode, "paired": false, "current_scene": "idle", "screen_token": token,
	})
}

func (s *Server) handlePollScreenState(w http.ResponseWriter, r *http.Request) {
	sid := r.PathValue("id")
	if !s.screenTokenValid(r, sid) {
		respondJSON(w, http.StatusUnauthorized, map[string]string{"error": "大屏凭据无效，请重新配对"})
		return
	}
	var pairCode, stype, name, cid, scene, payload, pairedAt string
	if err := s.Store.DB.QueryRow(`SELECT pair_code, screen_type, name, contest_id, current_scene, scene_payload, paired_at FROM paired_screens WHERE id = ?`, sid).Scan(&pairCode, &stype, &name, &cid, &scene, &payload, &pairedAt); err != nil {
		respondJSON(w, http.StatusNotFound, map[string]string{"error": "screen not registered"})
		return
	}
	_, _ = s.Store.DB.Exec(`UPDATE paired_screens SET last_seen_at = ? WHERE id = ?`, s.NTP.Now().Format(time.RFC3339), sid)
	var cname, effectsRaw string
	if cid != "" {
		_ = s.Store.DB.QueryRow(`SELECT name, COALESCE(screen_effects,'{}') FROM contests WHERE id = ?`, cid).Scan(&cname, &effectsRaw)
	}
	if effectsRaw == "" {
		effectsRaw = `{"particles":true,"first_blood":true,"flip_num":true}`
	}
	// 大屏不登录、不连实时通道，场景、特效、滚榜进度和插播都通过轮询获得
	var rev string
	var message, broadcast interface{}
	if cid != "" {
		rev = s.loadCerState(cid).Rev
		message = s.activeScreenMessage(cid)
		var bid, title, content, cat string
		since := s.NTP.Now().Add(-2 * time.Minute).Format(time.RFC3339)
		if s.Store.DB.QueryRow(`SELECT id, title, content, created_at FROM broadcasts WHERE contest_id = ? AND room_id = '' AND channels LIKE '%screen%' AND created_at >= ? ORDER BY created_at DESC LIMIT 1`, cid, since).Scan(&bid, &title, &content, &cat) == nil {
			broadcast = map[string]string{"id": bid, "title": title, "content": content, "created_at": cat}
		}
	}
	var extras map[string]any
	if cid != "" && pairedAt != "" {
		extras = s.screenPollExtras(cid, sid)
	}
	respondJSON(w, http.StatusOK, map[string]interface{}{
		"control":       extras,
		"ceremony_rev":  rev,
		"message":       message,
		"broadcast":     broadcast,
		"id":            sid,
		"pair_code":     pairCode,
		"screen_type":   stype,
		"name":          name,
		"paired":        pairedAt != "" && cid != "",
		"contest_id":    cid,
		"contest_name":  cname,
		"current_scene": scene,
		"scene_payload": json.RawMessage(payload),
		"effects":       json.RawMessage(effectsRaw),
	})
}

func (s *Server) handlePairScreenByCode(w http.ResponseWriter, r *http.Request) {
	var req struct {
		PairCode  string `json:"pair_code"`
		ContestID string `json:"contest_id"`
		Name      string `json:"name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "请求格式错误"})
		return
	}
	cleanCode := strings.ReplaceAll(strings.TrimSpace(req.PairCode), " ", "")
	var sid, stype string
	if err := s.Store.DB.QueryRow(`SELECT id, screen_type FROM paired_screens WHERE pair_code = ?`, cleanCode).Scan(&sid, &stype); err != nil {
		respondJSON(w, http.StatusNotFound, map[string]string{"error": "未找到该 6 位配对码，请核对大屏画面上的数字"})
		return
	}
	// Command screen pairing requires director/admin permission (08 §3)
	subj := s.resolveRequestSubject(r)
	if stype == "command" && (subj == nil || (!subj.HasWildcard && !subj.HasPerm("contest.edit"))) {
		respondJSON(w, http.StatusForbidden, map[string]string{"error": "配对指挥大屏需要赛事主管权限"})
		return
	}
	if req.Name == "" {
		req.Name = "主会场大屏"
	}
	defaultScene := "scoreboard"
	if stype == "command" {
		defaultScene = "command"
	}
	nowISO := s.NTP.Now().Format(time.RFC3339)
	_, _ = s.Store.DB.Exec(`UPDATE paired_screens SET contest_id = ?, name = ?, current_scene = ?, paired_at = ? WHERE id = ?`,
		req.ContestID, req.Name, defaultScene, nowISO, sid)
	s.Bus.PublishSystem(bus.SystemEvent{
		ContestID: req.ContestID,
		Topic:     "screen",
		Payload:   map[string]string{"screen_id": sid, "scene": defaultScene, "name": req.Name},
	})
	s.auditFromReq(r, req.ContestID, "配对大屏", "screen", sid, req.Name+" ("+cleanCode+")", "low")
	respondJSON(w, http.StatusOK, map[string]string{"id": sid, "name": req.Name, "current_scene": defaultScene})
}

func (s *Server) handleListPairedScreens(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	rows, _ := s.Store.DB.Query(`
		SELECT id, pair_code, screen_type, name, current_scene, scene_payload, paired_at, last_seen_at, COALESCE(resolution,'')
		FROM paired_screens WHERE contest_id = ? AND paired_at != '' ORDER BY paired_at ASC
	`, cid)
	var out []map[string]interface{}
	now := s.NTP.Now()
	if rows != nil {
		for rows.Next() {
			var id, code, stype, name, scene, pay, pat, ls, res string
			if rows.Scan(&id, &code, &stype, &name, &scene, &pay, &pat, &ls, &res) == nil {
				online := true
				if t, err := time.Parse(time.RFC3339, ls); err == nil && now.Sub(t) > 30*time.Second {
					online = false
				}
				out = append(out, map[string]interface{}{
					"id": id, "pair_code": code, "screen_type": stype, "name": name,
					"current_scene": scene, "scene_payload": json.RawMessage(pay),
					"online": online, "paired_at": pat, "last_seen_at": ls, "resolution": res,
				})
			}
		}
		rows.Close()
	}
	respondJSON(w, http.StatusOK, out)
}

func (s *Server) handleSetScreenScene(w http.ResponseWriter, r *http.Request) {
	sid := r.PathValue("id")
	var req struct {
		ContestID string                 `json:"contest_id"`
		Scene     string                 `json:"scene"`
		Payload   map[string]interface{} `json:"payload"`
		Effects   map[string]bool        `json:"effects"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "请求格式错误"})
		return
	}
	payBytes, _ := json.Marshal(req.Payload)
	if req.Scene != "" {
		// 可见级别与防误推（16 §5）
		var ids []string
		if sid == "all" {
			rows, _ := s.Store.DB.Query(`SELECT id FROM paired_screens WHERE contest_id = ?`, req.ContestID)
			for rows != nil && rows.Next() {
				var id string
				if rows.Scan(&id) == nil {
					ids = append(ids, id)
				}
			}
			if rows != nil {
				rows.Close()
			}
		} else {
			ids = []string{sid}
		}
		for _, id := range ids {
			vis, stype := s.screenGroupVisibility(req.ContestID, id)
			if why := s.sceneBlocked(req.ContestID, req.Scene, vis, stype); why != "" {
				respondJSON(w, http.StatusConflict, map[string]string{"error": why})
				return
			}
		}
		if sid == "all" {
			_, _ = s.Store.DB.Exec(`UPDATE paired_screens SET current_scene = ?, scene_payload = ? WHERE contest_id = ?`, req.Scene, string(payBytes), req.ContestID)
		} else {
			_, _ = s.Store.DB.Exec(`UPDATE paired_screens SET current_scene = ?, scene_payload = ? WHERE id = ? AND contest_id = ?`, req.Scene, string(payBytes), sid, req.ContestID)
		}
	}
	if len(req.Effects) > 0 && req.ContestID != "" {
		effBytes, _ := json.Marshal(req.Effects)
		_, _ = s.Store.DB.Exec(`UPDATE contests SET screen_effects = ? WHERE id = ?`, string(effBytes), req.ContestID)
	}
	s.Bus.PublishSystem(bus.SystemEvent{
		ContestID: req.ContestID,
		Topic:     "screen",
		Payload:   map[string]interface{}{"screen_id": sid, "scene": req.Scene, "payload": req.Payload, "effects": req.Effects},
	})
	s.auditFromReq(r, req.ContestID, "切换大屏场景", "screen", sid, req.Scene, "low")
	respondJSON(w, http.StatusOK, map[string]string{"id": sid, "scene": req.Scene})
}

// handleScreenSelfUnpair POST /api/v1/screens/{id}/self-unpair —— 大屏本机设置里的“解除配对”。
// 凭大屏凭据删除自己的登记；此前本机只清了一个没用到的本地字段，刷新后服务器又恢复了配对。
func (s *Server) handleScreenSelfUnpair(w http.ResponseWriter, r *http.Request) {
	sid := r.PathValue("id")
	if !s.screenTokenValid(r, sid) {
		respondJSON(w, http.StatusUnauthorized, map[string]string{"error": "大屏凭据无效"})
		return
	}
	_, _ = s.Store.DB.Exec(`DELETE FROM paired_screens WHERE id = ?`, sid)
	respondJSON(w, http.StatusOK, map[string]bool{"unpaired": true})
}

func (s *Server) handleUnpairScreen(w http.ResponseWriter, r *http.Request) {
	sid := r.PathValue("id")
	_, _ = s.Store.DB.Exec(`DELETE FROM paired_screens WHERE id = ?`, sid)
	respondJSON(w, http.StatusOK, map[string]bool{"unpaired": true})
}

// External Integrations & Tool Accounts (Doc 14 §D, IT-02~05, F-IT-01~04)
func (s *Server) handleIntegrationAccounts(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	if r.Method == http.MethodGet {
		rows, _ := s.Store.DB.Query(`
			SELECT id, tool_type, name, username, role_scope, allowed_cidrs, verified, expires_at, last_connected_at, created_at
			FROM tool_accounts WHERE contest_id = ? ORDER BY created_at DESC
		`, cid)
		var out []map[string]interface{}
		if rows != nil {
			for rows.Next() {
				var id, tt, name, un, rs, cidrs, exp, lc, cat string
				var ver int
				if rows.Scan(&id, &tt, &name, &un, &rs, &cidrs, &ver, &exp, &lc, &cat) == nil {
					out = append(out, map[string]interface{}{
						"id": id, "tool_type": tt, "name": name, "username": un, "role_scope": rs,
						"allowed_cidrs": parseJSONStringSlice(cidrs), "verified": ver == 1,
						"expires_at": exp, "last_connected_at": lc, "created_at": cat,
					})
				}
			}
			rows.Close()
		}
		var evCnt int
		_ = s.Store.DB.QueryRow(`SELECT COUNT(*) FROM clics_events WHERE contest_id = ?`, cid).Scan(&evCnt)
		respondJSON(w, http.StatusOK, map[string]interface{}{
			"clics_version": "2023-06",
			"event_count":   evCnt,
			"pres_clients":  s.PresHub.ListClients(),
			"accounts":      out,
		})
		return
	}

	if r.Method == http.MethodDelete {
		id := r.URL.Query().Get("id")
		_, _ = s.Store.DB.Exec(`DELETE FROM tool_accounts WHERE id = ? AND contest_id = ?`, id, cid)
		s.auditFromReq(r, cid, "删除外部工具账号", "tool_account", id, "", "medium")
		respondJSON(w, http.StatusOK, map[string]bool{"deleted": true})
		return
	}

	var req struct {
		ToolType     string   `json:"tool_type"` // icpc_live | presentation | resolver | balloon_util | coach_view | xcpc_tools | clics_client
		Name         string   `json:"name"`
		AllowedCIDRs []string `json:"allowed_cidrs"`
		ExpiresDays  int      `json:"expires_days"`
		ExpiresAt    string   `json:"expires_at"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.ToolType == "" {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "请选择外部工具类型"})
		return
	}
	roleScope := "readonly"
	switch req.ToolType {
	case "presentation":
		roleScope = "presentation"
	case "icpc_live", "resolver":
		roleScope = "analyst"
	case "balloon_util", "xcpc_tools":
		roleScope = "balloon"
	}
	if req.Name == "" {
		req.Name = req.ToolType + " 专用账号"
	}
	if msg := validateCIDRList(req.AllowedCIDRs); msg != "" {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": msg})
		return
	}
	if req.AllowedCIDRs == nil {
		req.AllowedCIDRs = []string{}
	}
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	suffix := hex.EncodeToString(b)
	id := "tacc_" + suffix
	uname := fmt.Sprintf("ext_%s_%s", req.ToolType, suffix[:4])
	plainPass := generateReadablePassword(12)
	apiTok := storage.GenerateSecureToken()
	cidrsJSON, _ := json.Marshal(req.AllowedCIDRs)
	now := s.NTP.Now()
	exp := ""
	if req.ExpiresDays > 0 {
		exp = now.Add(time.Duration(req.ExpiresDays) * 24 * time.Hour).Format(time.RFC3339)
	} else if t, err := time.Parse(time.RFC3339, req.ExpiresAt); err == nil {
		exp = t.Format(time.RFC3339)
	}
	_, err := s.Store.DB.Exec(`
		INSERT INTO tool_accounts (id, contest_id, tool_type, name, username, password_hash, api_token, role_scope, allowed_cidrs, expires_at, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, id, cid, req.ToolType, req.Name, uname, storage.HashPassword(plainPass), apiTok, roleScope, string(cidrsJSON), exp, now.Format(time.RFC3339))
	if err != nil {
		respondJSON(w, http.StatusInternalServerError, map[string]string{"error": "创建工具账号失败"})
		return
	}

	snippets := toolSnippets(r, cid, req.ToolType, req.Name, uname, plainPass)
	s.auditFromReq(r, cid, "签发外部工具账号", "tool_account", id, req.Name, "medium")
	respondJSON(w, http.StatusOK, map[string]interface{}{
		"id":            id,
		"username":      uname,
		"password_once": plainPass,
		"token_once":    apiTok,
		"role_scope":    roleScope,
		"snippets":      snippets,
	})
}

func (s *Server) handleResolverReadinessCheck(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	state, err := s.CDS.GetContestState(cid)
	if err == sql.ErrNoRows {
		respondJSON(w, http.StatusNotFound, map[string]string{"error": "赛事不存在"})
		return
	}
	if err != nil {
		respondJSON(w, http.StatusInternalServerError, map[string]string{"error": "读取赛事状态失败"})
		return
	}
	var pubPools, orgTotal, orgWithLogo, orgWithEn, awardTeamCnt, photoTeamCnt int
	_ = s.Store.DB.QueryRow(`SELECT COUNT(*) FROM award_pools WHERE contest_id = ? AND status = 'published'`, cid).Scan(&pubPools)
	_ = s.Store.DB.QueryRow(`SELECT COUNT(*) FROM organizations WHERE contest_id = ?`, cid).Scan(&orgTotal)
	_ = s.Store.DB.QueryRow(`SELECT COUNT(*) FROM organizations WHERE contest_id = ? AND logo_url != ''`, cid).Scan(&orgWithLogo)
	_ = s.Store.DB.QueryRow(`SELECT COUNT(*) FROM organizations WHERE contest_id = ? AND COALESCE(name_en,'') != ''`, cid).Scan(&orgWithEn)
	_ = s.Store.DB.QueryRow(`SELECT COUNT(*) FROM teams WHERE contest_id = ?`, cid).Scan(&awardTeamCnt)
	_ = s.Store.DB.QueryRow(`SELECT COUNT(*) FROM teams WHERE contest_id = ? AND photo_url != ''`, cid).Scan(&photoTeamCnt)

	respondJSON(w, http.StatusOK, map[string]interface{}{
		"contest_id":       cid,
		"finalized":        state["finalized"] != nil,
		"awards_published": pubPools > 0,
		"orgs_total":       orgTotal,
		"orgs_with_logo":   orgWithLogo,
		"orgs_with_en":     orgWithEn,
		"teams_total":      awardTeamCnt,
		"teams_with_photo": photoTeamCnt,
		"event_feed_url":   fmt.Sprintf("/api/contests/%s/event-feed?stream=false", cid),
	})
}

// ============================================================================
// Audit Logs & System Health Overview (S5-07, G-13, F-VD-11)
// ============================================================================

func shortHash(v string) string {
	return storage.HashPassword(v)[:10]
}

func sharedPrefixRunes(a, b string) int {
	ra, rb := []rune(a), []rune(b)
	n := len(ra)
	if len(rb) < n {
		n = len(rb)
	}
	cnt := 0
	for i := 0; i < n; i++ {
		if ra[i] == rb[i] {
			cnt++
		} else {
			break
		}
	}
	return cnt
}

// handleSeatingUndoState GET /contests/{cid}/seats/undo —— 页面刷新后仍能显示“撤销本次排座”。
func (s *Server) handleSeatingUndoState(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	var exp string
	_ = s.Store.DB.QueryRow(`SELECT expires_at FROM seating_snapshots WHERE id = ? AND contest_id = ?`, "undo_"+cid, cid).Scan(&exp)
	if exp != "" && s.NTP.Now().Format(time.RFC3339) > exp {
		exp = ""
	}
	respondJSON(w, http.StatusOK, map[string]string{"undo_expires_at": exp})
}
