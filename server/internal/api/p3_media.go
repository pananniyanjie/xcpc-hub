package api

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"xcpc-hub/server/internal/bus"
	"xcpc-hub/server/internal/cds"
)

// 原型 console-media.html：获奖照片清单（按奖项池与排名）、全部照片（上传 / 审核 / 关联队伍）、活动相册、竞赛档案。

var archiveSlugRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{1,63}$`)

var photoExt = map[string]bool{".jpg": true, ".jpeg": true, ".png": true, ".webp": true}

// matchTeamByFilename 按文件名（去扩展名）匹配队伍：机位号、队伍编号、队伍 ID、队名。
func (s *Server) matchTeamByFilename(cid, filename string) (string, string, string) {
	stem := strings.TrimSpace(strings.TrimSuffix(filepath.Base(filename), filepath.Ext(filename)))
	if stem == "" {
		return "", "", ""
	}
	// 允许 “302-017_1.jpg” “T12 (2).jpg” 这类带序号的文件名
	cands := []string{stem}
	for _, sep := range []string{"_", " ", "(", "（"} {
		if i := strings.Index(stem, sep); i > 0 {
			cands = append(cands, strings.TrimSpace(stem[:i]))
		}
	}
	for _, c := range cands {
		var tid, name string
		if s.Store.DB.QueryRow(`SELECT t.id, t.name FROM seat_assignments sa JOIN seats st ON st.id = sa.seat_id JOIN teams t ON t.contest_id = sa.contest_id AND t.id = sa.team_id
			WHERE sa.contest_id = ? AND LOWER(st.seat_code) = LOWER(?)`, cid, c).Scan(&tid, &name) == nil {
			return tid, name, "机位号"
		}
		if s.Store.DB.QueryRow(`SELECT id, name FROM teams WHERE contest_id = ? AND (LOWER(icpc_id) = LOWER(?) OR LOWER(id) = LOWER(?))`, cid, c, c).Scan(&tid, &name) == nil {
			return tid, name, "队伍编号"
		}
		if s.Store.DB.QueryRow(`SELECT id, name FROM teams WHERE contest_id = ? AND name = ?`, cid, c).Scan(&tid, &name) == nil {
			return tid, name, "队名"
		}
	}
	return "", "", ""
}

// handleMediaUpload POST /contests/{cid}/media/upload（multipart：photos[]、tag、team_id 可选）
// 上传的照片进入“待审核”，不会自动替换主图。
func (s *Server) handleMediaUpload(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	if err := r.ParseMultipartForm(64 << 20); err != nil || r.MultipartForm == nil {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "请选择照片"})
		return
	}
	tag := r.FormValue("tag")
	if tag != "desk" && tag != "freeze_focus" && tag != "ceremony" && tag != "activity" {
		tag = "desk"
	}
	forceTeam := strings.TrimSpace(r.FormValue("team_id"))
	files := r.MultipartForm.File["photos"]
	if len(files) == 0 {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "请选择照片"})
		return
	}
	dir := filepath.Join(s.Cfg.DataDir, "assets", "photos", safeSegment(cid))
	_ = os.MkdirAll(dir, 0755)
	actor := s.actorName(r)
	results := []map[string]interface{}{}
	uploaded, matched := 0, 0
	for _, fh := range files {
		res := map[string]interface{}{"filename": fh.Filename}
		ext := strings.ToLower(filepath.Ext(fh.Filename))
		if !photoExt[ext] {
			res["error"] = "仅支持 JPG、PNG、WEBP"
			results = append(results, res)
			continue
		}
		if fh.Size > 30<<20 {
			res["error"] = "超过 30 MB"
			results = append(results, res)
			continue
		}
		f, err := fh.Open()
		if err != nil {
			res["error"] = "读取失败"
			results = append(results, res)
			continue
		}
		raw, _ := io.ReadAll(f)
		f.Close()
		tid, tname, by := forceTeam, "", "手动指定"
		if tid != "" {
			_ = s.Store.DB.QueryRow(`SELECT name FROM teams WHERE contest_id = ? AND id = ?`, cid, tid).Scan(&tname)
		} else if tag != "activity" {
			tid, tname, by = s.matchTeamByFilename(cid, fh.Filename)
		}
		var room, seat string
		if tid != "" {
			_ = s.Store.DB.QueryRow(`SELECT COALESCE(st.room_id,''), COALESCE(st.seat_code,'') FROM seat_assignments sa JOIN seats st ON st.id = sa.seat_id WHERE sa.contest_id = ? AND sa.team_id = ?`, cid, tid).Scan(&room, &seat)
		}
		id := cds.UniqID("pho")
		name := id + ext
		if err := os.WriteFile(filepath.Join(dir, name), raw, 0644); err != nil {
			res["error"] = "保存失败"
			results = append(results, res)
			continue
		}
		url := fmt.Sprintf("/assets/photos/%s/%s", safeSegment(cid), name)
		_, err = s.Store.DB.Exec(`INSERT INTO team_photos (id, contest_id, team_id, room_id, seat_code, photo_url, tag, is_primary, photographer, created_at, status, is_public)
			VALUES (?, ?, ?, ?, ?, ?, ?, 0, ?, ?, 'pending', 1)`, id, cid, tid, room, seat, url, tag, actor, s.NTP.Now().Format(time.RFC3339))
		if err != nil {
			res["error"] = "保存失败"
			results = append(results, res)
			continue
		}
		uploaded++
		res["id"] = id
		res["photo_url"] = url
		if tid != "" {
			matched++
			res["team_id"], res["team_name"], res["matched_by"] = tid, tname, by
			_, _ = s.Store.DB.Exec(`UPDATE photo_requests SET done = 1 WHERE contest_id = ? AND team_id = ? AND done = 0`, cid, tid)
		}
		results = append(results, res)
	}
	s.auditFromReq(r, cid, "上传照片", "photo", cid, fmt.Sprintf("%d 张，关联队伍 %d 张", uploaded, matched), "low")
	respondJSON(w, http.StatusOK, map[string]interface{}{"uploaded": uploaded, "matched": matched, "results": results})
}

type awardPhotoTeam struct {
	TeamID     string          `json:"team_id"`
	Name       string          `json:"name"`
	Org        string          `json:"org"`
	Rank       int             `json:"rank"`
	SeatCode   string          `json:"seat_code"`
	PrimaryID  string          `json:"primary_id"`
	PrimaryURL string          `json:"primary_url"`
	Crops      json.RawMessage `json:"crops"`
	Candidates int             `json:"candidates"`
	Pending    int             `json:"pending"`
	Requested  bool            `json:"requested"`
	Status     string          `json:"status"` // ok | pending | missing
}

// handleAwardPhotos GET /contests/{cid}/media/award-photos —— 已发布按正式结果，未发布按评奖草稿与当前完整成绩。
func (s *Server) handleAwardPhotos(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	pools := s.loadAwardPools(cid)
	if len(pools) == 0 {
		pools = append(pools, awardPoolRow{ID: "pool_main_" + cid, Name: "全部队伍", Rule: defaultAwardRule()})
	}
	published := false
	for _, p := range pools {
		if p.Status == "published" {
			published = true
		}
	}
	type group struct {
		Tier  string           `json:"tier"`
		Title string           `json:"title"`
		Teams []awardPhotoTeam `json:"teams"`
	}
	outPools := []map[string]interface{}{}
	need, done, missing, pending := 0, 0, 0, 0
	for _, p := range pools {
		res, err := s.computeAwardPool(cid, p.ID, p.Name, p.ScopeID, p.Rule, p.Adjs)
		if err != nil {
			continue
		}
		groups := []group{}
		for _, t := range tierOrder {
			g := group{Tier: t, Title: tierName(p.Rule.Scheme, t), Teams: []awardPhotoTeam{}}
			for _, row := range res.Rows {
				if row.Tier != t {
					continue
				}
				at := awardPhotoTeam{TeamID: row.TeamID, Name: row.Name, Org: row.Org, Rank: row.Rank, Crops: json.RawMessage("{}")}
				_ = s.Store.DB.QueryRow(`SELECT COALESCE(st.seat_code,'') FROM seat_assignments sa JOIN seats st ON st.id = sa.seat_id WHERE sa.contest_id = ? AND sa.team_id = ?`, cid, row.TeamID).Scan(&at.SeatCode)
				var crops string
				if s.Store.DB.QueryRow(`SELECT id, photo_url, COALESCE(crops,'{}') FROM team_photos WHERE contest_id = ? AND team_id = ? AND is_primary = 1 AND COALESCE(status,'approved') = 'approved' LIMIT 1`, cid, row.TeamID).Scan(&at.PrimaryID, &at.PrimaryURL, &crops) == nil && json.Valid([]byte(crops)) {
					at.Crops = json.RawMessage(crops)
				}
				_ = s.Store.DB.QueryRow(`SELECT COUNT(*), COALESCE(SUM(CASE WHEN COALESCE(status,'approved')='pending' THEN 1 ELSE 0 END),0) FROM team_photos WHERE contest_id = ? AND team_id = ? AND COALESCE(status,'approved') != 'rejected'`, cid, row.TeamID).Scan(&at.Candidates, &at.Pending)
				var req int
				_ = s.Store.DB.QueryRow(`SELECT COUNT(*) FROM photo_requests WHERE contest_id = ? AND team_id = ? AND done = 0`, cid, row.TeamID).Scan(&req)
				at.Requested = req > 0
				switch {
				case at.PrimaryURL != "":
					at.Status = "ok"
					done++
				case at.Candidates > 0:
					at.Status = "pending"
					pending++
				default:
					at.Status = "missing"
					missing++
				}
				need++
				g.Teams = append(g.Teams, at)
			}
			if len(g.Teams) > 0 {
				groups = append(groups, g)
			}
		}
		// 特别奖 / 自定义混合奖项获奖队伍同样纳入获奖照片核查（不重复计入已存在的主档位队伍）
		seenAwardTeam := map[string]bool{}
		for _, g := range groups {
			for _, t := range g.Teams {
				seenAwardTeam[t.TeamID] = true
			}
		}
		specialTeams := []awardPhotoTeam{}
		for _, sp := range res.Specials {
			for _, tid := range sp.TeamIDs {
				if seenAwardTeam[tid] {
					continue
				}
				seenAwardTeam[tid] = true
				var nm, og string
				var rk int
				for _, rw := range res.Rows {
					if rw.TeamID == tid {
						nm, og, rk = rw.Name, rw.Org, rw.Rank
						break
					}
				}
				at := awardPhotoTeam{TeamID: tid, Name: nm, Org: og, Rank: rk, Crops: json.RawMessage("{}")}
				_ = s.Store.DB.QueryRow(`SELECT COALESCE(st.seat_code,'') FROM seat_assignments sa JOIN seats st ON st.id = sa.seat_id WHERE sa.contest_id = ? AND sa.team_id = ?`, cid, tid).Scan(&at.SeatCode)
				var crops string
				if s.Store.DB.QueryRow(`SELECT id, photo_url, COALESCE(crops,'{}') FROM team_photos WHERE contest_id = ? AND team_id = ? AND is_primary = 1 AND COALESCE(status,'approved') = 'approved' LIMIT 1`, cid, tid).Scan(&at.PrimaryID, &at.PrimaryURL, &crops) == nil && json.Valid([]byte(crops)) {
					at.Crops = json.RawMessage(crops)
				}
				_ = s.Store.DB.QueryRow(`SELECT COUNT(*), COALESCE(SUM(CASE WHEN COALESCE(status,'approved')='pending' THEN 1 ELSE 0 END),0) FROM team_photos WHERE contest_id = ? AND team_id = ? AND COALESCE(status,'approved') != 'rejected'`, cid, tid).Scan(&at.Candidates, &at.Pending)
				var reqCnt int
				_ = s.Store.DB.QueryRow(`SELECT COUNT(*) FROM photo_requests WHERE contest_id = ? AND team_id = ? AND done = 0`, cid, tid).Scan(&reqCnt)
				at.Requested = reqCnt > 0
				switch {
				case at.PrimaryURL != "":
					at.Status = "ok"
					done++
				case at.Candidates > 0:
					at.Status = "pending"
					pending++
				default:
					at.Status = "missing"
					missing++
				}
				need++
				specialTeams = append(specialTeams, at)
			}
		}
		if len(specialTeams) > 0 {
			groups = append(groups, group{Tier: "special", Title: "单项与自定义奖项", Teams: specialTeams})
		}
		outPools = append(outPools, map[string]interface{}{"id": p.ID, "name": p.Name, "groups": groups})
	}
	respondJSON(w, http.StatusOK, map[string]interface{}{
		"published": published, "pools": outPools,
		"totals": map[string]int{"need": need, "done": done, "missing": missing, "pending": pending},
	})
}

// handlePhotoRequest POST /contests/{cid}/media/requests {team_ids, reason} —— 加入摄影组拍摄清单的“优先拍摄”。
func (s *Server) handlePhotoRequest(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	var req struct {
		TeamIDs []string `json:"team_ids"`
		Reason  string   `json:"reason"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || len(req.TeamIDs) == 0 {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "请选择队伍"})
		return
	}
	n := s.addPhotoRequests(cid, req.TeamIDs, req.Reason)
	s.auditFromReq(r, cid, "通知摄影", "photo", cid, fmt.Sprintf("%d 支队伍：%s", n, req.Reason), "low")
	respondJSON(w, http.StatusOK, map[string]int{"requested": n})
}

func (s *Server) addPhotoRequests(cid string, teamIDs []string, reason string) int {
	n := 0
	now := s.NTP.Now().Format(time.RFC3339)
	for _, tid := range teamIDs {
		_, _ = s.Store.DB.Exec(`UPDATE photo_requests SET done = 1 WHERE contest_id = ? AND team_id = ? AND done = 0`, cid, tid)
		if _, err := s.Store.DB.Exec(`INSERT INTO photo_requests (id, contest_id, team_id, reason, done, created_at) VALUES (?, ?, ?, ?, 0, ?)`, cds.UniqID("preq"), cid, tid, strings.TrimSpace(reason), now); err == nil {
			n++
		}
	}
	return n
}

// handleDeleteMediaPhoto DELETE /contests/{cid}/media/photos/{pid}
func (s *Server) handleDeleteMediaPhoto(w http.ResponseWriter, r *http.Request) {
	cid, pid := r.PathValue("cid"), r.PathValue("pid")
	var tid, url string
	var prim int
	if s.Store.DB.QueryRow(`SELECT team_id, photo_url, is_primary FROM team_photos WHERE id = ? AND contest_id = ?`, pid, cid).Scan(&tid, &url, &prim) != nil {
		respondJSON(w, http.StatusNotFound, map[string]string{"error": "照片不存在"})
		return
	}
	_, _ = s.Store.DB.Exec(`DELETE FROM team_photos WHERE id = ?`, pid)
	_, _ = s.Store.DB.Exec(`UPDATE albums SET cover_photo_id = '' WHERE contest_id = ? AND cover_photo_id = ?`, cid, pid)
	if prim == 1 && tid != "" {
		_, _ = s.Store.DB.Exec(`UPDATE teams SET photo_url = '' WHERE contest_id = ? AND id = ? AND photo_url = ?`, cid, tid, url)
	}
	prefix := fmt.Sprintf("/assets/photos/%s/", safeSegment(cid))
	if strings.HasPrefix(url, prefix) {
		_ = os.Remove(filepath.Join(s.Cfg.DataDir, "assets", "photos", safeSegment(cid), filepath.Base(url)))
	}
	s.auditFromReq(r, cid, "删除照片", "photo", pid, url, "medium")
	respondJSON(w, http.StatusOK, map[string]bool{"deleted": true})
}

// handleDeleteAlbum DELETE /contests/{cid}/media/albums/{aid} —— 照片保留，只移出相册。
func (s *Server) handleDeleteAlbum(w http.ResponseWriter, r *http.Request) {
	cid, aid := r.PathValue("cid"), r.PathValue("aid")
	_, _ = s.Store.DB.Exec(`UPDATE team_photos SET album_id = '' WHERE contest_id = ? AND album_id = ?`, cid, aid)
	_, _ = s.Store.DB.Exec(`DELETE FROM albums WHERE contest_id = ? AND id = ?`, cid, aid)
	s.auditFromReq(r, cid, "删除相册", "album", aid, "", "low")
	respondJSON(w, http.StatusOK, map[string]bool{"deleted": true})
}

func maskName(name, mode string) string {
	switch mode {
	case "hidden":
		return ""
	case "masked":
		return maskChineseName(name)
	}
	return name
}

// buildArchivePayload 按“公开内容”勾选与隐私设置生成档案数据（公开页与后台预览共用）。
func (s *Server) buildArchivePayload(cid, slug, secRaw, privRaw, report, pubAt string) map[string]interface{} {
	sec := map[string]bool{}
	_ = json.Unmarshal([]byte(secRaw), &sec)
	var privacy struct {
		NameMode      string `json:"name_mode"`
		AllowTakedown *bool  `json:"allow_takedown"`
	}
	_ = json.Unmarshal([]byte(privRaw), &privacy)
	var cname, organizer, loc, stime string
	_ = s.Store.DB.QueryRow(`SELECT name, COALESCE(organizer,''), COALESCE(location,''), COALESCE(start_time,'') FROM contests WHERE id = ?`, cid).Scan(&cname, &organizer, &loc, &stime)
	var orgCnt, teamCnt int
	_ = s.Store.DB.QueryRow(`SELECT COUNT(*) FROM organizations WHERE contest_id = ?`, cid).Scan(&orgCnt)
	_ = s.Store.DB.QueryRow(`SELECT COUNT(*) FROM teams WHERE contest_id = ? AND hidden = 0`, cid).Scan(&teamCnt)
	out := map[string]interface{}{
		"contest_id": cid, "slug": slug, "contest_name": cname, "organizer": organizer, "location": loc, "start_time": stime,
		"org_count": orgCnt, "team_count": teamCnt, "sections": json.RawMessage(secRaw), "published_at": pubAt,
		"name_mode": privacy.NameMode, "allow_takedown": privacy.AllowTakedown == nil || *privacy.AllowTakedown,
	}
	members := map[string][]string{}
	if rows, err := s.Store.DB.Query(`SELECT team_id, name FROM persons WHERE contest_id = ? AND role = 'contestant' ORDER BY id`, cid); err == nil {
		for rows.Next() {
			var tid, n string
			if rows.Scan(&tid, &n) == nil {
				if m := maskName(n, privacy.NameMode); m != "" {
					members[tid] = append(members[tid], m)
				}
			}
		}
		rows.Close()
	}
	names := map[string][2]string{}
	if tr, err := s.Store.DB.Query(`SELECT t.id, t.name, COALESCE(o.name, t.department_name, '') FROM teams t LEFT JOIN organizations o ON o.contest_id = t.contest_id AND o.id = t.org_id WHERE t.contest_id = ? AND t.hidden = 0`, cid); err == nil {
		for tr.Next() {
			var id, n, o string
			if tr.Scan(&id, &n, &o) == nil {
				names[id] = [2]string{n, o}
			}
		}
		tr.Close()
	}
	if sec["scoreboard"] {
		board := []map[string]interface{}{}
		if sb, err := s.CDS.ComputeScoreboard(cid, true); err == nil {
			if rows, ok := sb["rows"].([]cds.ScoreboardRow); ok {
				for _, r := range rows {
					nm, ok := names[r.TeamID]
					if !ok {
						continue
					}
					board = append(board, map[string]interface{}{"rank": r.Rank, "team_id": r.TeamID, "team_name": nm[0], "org": nm[1], "solved": r.Score["num_solved"], "penalty": r.Score["total_time"], "members": members[r.TeamID]})
				}
			}
		}
		out["scoreboard"] = board
	}
	if sec["awards"] {
		awards := []map[string]interface{}{}
		if rows, err := s.Store.DB.Query(`SELECT id, citation, award_tier, team_ids_json FROM awards WHERE contest_id = ? ORDER BY sort_order, id`, cid); err == nil {
			for rows.Next() {
				var id, cit, tier, tids string
				if rows.Scan(&id, &cit, &tier, &tids) == nil {
					var list []string
					_ = json.Unmarshal([]byte(tids), &list)
					teams := []map[string]interface{}{}
					for _, t := range list {
						if nm, ok := names[t]; ok {
							teams = append(teams, map[string]interface{}{"team_id": t, "name": nm[0], "org": nm[1], "members": members[t]})
						}
					}
					awards = append(awards, map[string]interface{}{"id": id, "citation": cit, "tier": tier, "team_ids": list, "teams": teams})
				}
			}
			rows.Close()
		}
		out["awards"] = awards
	}
	if sec["problems"] || sec["stats"] {
		probs := []map[string]interface{}{}
		if rows, err := s.Store.DB.Query(`SELECT p.id, p.label, p.name, COALESCE(p.rgb,''),
				(SELECT COUNT(DISTINCT s.team_id) FROM judgements j JOIN submissions s ON s.contest_id = j.contest_id AND s.id = j.submission_id WHERE j.contest_id = p.contest_id AND s.problem_id = p.id AND j.judgement_type_id = 'AC'),
				(SELECT COUNT(*) FROM submissions s WHERE s.contest_id = p.contest_id AND s.problem_id = p.id)
			FROM problems p WHERE p.contest_id = ? ORDER BY p.ordinal, p.label`, cid); err == nil {
			for rows.Next() {
				var id, label, name, rgb string
				var solved, subs int
				if rows.Scan(&id, &label, &name, &rgb, &solved, &subs) == nil {
					m := map[string]interface{}{"id": id, "label": label, "name": name, "rgb": rgb}
					if sec["stats"] {
						m["solved_teams"], m["submissions"] = solved, subs
					}
					probs = append(probs, m)
				}
			}
			rows.Close()
		}
		out["problems"] = probs
		if sec["problems"] {
			var pdf string
			_ = s.Store.DB.QueryRow(`SELECT COALESCE(statement_pdf_url,'') FROM contests WHERE id = ?`, cid).Scan(&pdf)
			out["statement_pdf_url"] = pdf
		}
	}
	photoQuery := func(where string, args ...interface{}) []map[string]string {
		list := []map[string]string{}
		rows, err := s.Store.DB.Query(`SELECT p.id, p.team_id, COALESCE(t.name,''), p.photo_url, p.tag FROM team_photos p LEFT JOIN teams t ON t.contest_id = p.contest_id AND t.id = p.team_id
			WHERE p.contest_id = ? AND COALESCE(p.status,'approved') = 'approved' AND COALESCE(p.is_public,1) = 1 AND `+where+` ORDER BY p.created_at`, append([]interface{}{cid}, args...)...)
		if err != nil {
			return list
		}
		defer rows.Close()
		for rows.Next() {
			var id, tid, tn, url, tag string
			if rows.Scan(&id, &tid, &tn, &url, &tag) == nil {
				list = append(list, map[string]string{"id": id, "team_id": tid, "team_name": tn, "photo_url": url, "tag": tag})
			}
		}
		return list
	}
	if sec["photos"] {
		out["photos"] = photoQuery("p.is_primary = 1")
	}
	if sec["albums"] {
		albums := []map[string]interface{}{}
		type alb struct{ id, name string }
		list := []alb{}
		if rows, err := s.Store.DB.Query(`SELECT id, name FROM albums WHERE contest_id = ? AND is_public = 1 ORDER BY sort_order, created_at`, cid); err == nil {
			for rows.Next() {
				var a alb
				if rows.Scan(&a.id, &a.name) == nil {
					list = append(list, a)
				}
			}
			rows.Close()
		}
		for _, a := range list {
			albums = append(albums, map[string]interface{}{"id": a.id, "name": a.name, "photos": photoQuery("p.album_id = ?", a.id)})
		}
		out["albums"] = albums
	}
	if sec["report"] {
		out["report_markdown"] = report
	}
	out["verify"] = sec["verify"]
	return out
}

// handleArchivePreview GET /contests/{cid}/archive/preview —— 草稿也能预览，内容与发布后一致。
func (s *Server) handleArchivePreview(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	var slug, secRaw, privRaw, rep, pubAt string
	if s.Store.DB.QueryRow(`SELECT slug, sections_json, privacy_json, report_markdown, published_at FROM archives WHERE contest_id = ?`, cid).Scan(&slug, &secRaw, &privRaw, &rep, &pubAt) != nil {
		slug, secRaw, privRaw = cid, `{"scoreboard":true,"awards":true,"problems":true,"stats":true,"photos":true,"verify":true}`, `{"name_mode":"masked"}`
	}
	if q := r.URL.Query().Get("sections"); q != "" {
		secRaw = q
	}
	if q := r.URL.Query().Get("name_mode"); q != "" {
		privRaw = fmt.Sprintf(`{"name_mode":%q}`, q)
	}
	payload := s.buildArchivePayload(cid, slug, secRaw, privRaw, rep, pubAt)
	payload["participation_mode"] = s.participationMode(cid)
	respondJSON(w, http.StatusOK, payload)
}

// handlePublicArchiveP3 GET /public/archive/{slug} —— 只返回勾选公开的内容；学号从不公开。
func (s *Server) handlePublicArchiveP3(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	var cid, st, secRaw, privRaw, rep, pubAt string
	if err := s.Store.DB.QueryRow(`SELECT contest_id, status, sections_json, privacy_json, report_markdown, published_at FROM archives WHERE slug = ? OR contest_id = ?`, slug, slug).Scan(&cid, &st, &secRaw, &privRaw, &rep, &pubAt); err != nil || st != "published" {
		respondJSON(w, http.StatusNotFound, map[string]string{"error": "该赛事公开档案尚未发布或已下线"})
		return
	}
	respondJSON(w, http.StatusOK, s.buildArchivePayload(cid, slug, secRaw, privRaw, rep, pubAt))
}

// mediaPendingTakedowns 统计待处理撤图申请（供页签角标）。
func (s *Server) mediaCounts(cid string) map[string]int {
	out := map[string]int{}
	var all, pend, live, albums, td, totalTeams, shotTeams int
	_ = s.Store.DB.QueryRow(`SELECT COUNT(*), COALESCE(SUM(CASE WHEN COALESCE(status,'approved')='pending' THEN 1 ELSE 0 END),0), COALESCE(SUM(CASE WHEN COALESCE(is_live,0)=1 AND COALESCE(status,'approved')!='rejected' AND COALESCE(is_public,1)=1 THEN 1 ELSE 0 END),0) FROM team_photos WHERE contest_id = ?`, cid).Scan(&all, &pend, &live)
	_ = s.Store.DB.QueryRow(`SELECT COUNT(*) FROM albums WHERE contest_id = ?`, cid).Scan(&albums)
	_ = s.Store.DB.QueryRow(`SELECT COUNT(*) FROM takedown_requests WHERE contest_id = ? AND status = 'pending'`, cid).Scan(&td)
	_ = s.Store.DB.QueryRow(`SELECT COUNT(*) FROM teams WHERE contest_id = ? AND COALESCE(hidden,0) = 0`, cid).Scan(&totalTeams)
	_ = s.Store.DB.QueryRow(`SELECT COUNT(DISTINCT t.id) FROM teams t WHERE t.contest_id = ? AND COALESCE(t.hidden,0) = 0 AND (COALESCE(t.photo_url,'') != '' OR EXISTS (SELECT 1 FROM team_photos tp WHERE tp.contest_id = t.contest_id AND tp.team_id = t.id AND COALESCE(tp.status,'approved') != 'rejected'))`, cid).Scan(&shotTeams)
	out["photos"], out["pending"], out["live"], out["albums"], out["takedowns"] = all, pend, live, albums, td
	out["total_teams"], out["shot_teams"], out["unshot_teams"] = totalTeams, shotTeams, max0(totalTeams-shotTeams)
	return out
}

// handleMediaCounts GET /contests/{cid}/media/counts
func (s *Server) handleMediaCounts(w http.ResponseWriter, r *http.Request) {
	respondJSON(w, http.StatusOK, s.mediaCounts(r.PathValue("cid")))
}

type photoLiveConfig struct {
	Enabled             bool   `json:"enabled"`
	Title               string `json:"title"`
	Subtitle            string `json:"subtitle"`
	AutoPublishApproved bool   `json:"auto_publish_approved"`
	AllowDownload       bool   `json:"allow_download"`
	ShowTeamInfo        bool   `json:"show_team_info"`
}

func (s *Server) loadPhotoLiveConfig(cid string) photoLiveConfig {
	cfg := photoLiveConfig{
		Enabled:             false,
		AutoPublishApproved: true,
		AllowDownload:       true,
		ShowTeamInfo:        true,
	}
	var raw string
	if s.Store.DB.QueryRow(`SELECT COALESCE(photo_live_config,'{}') FROM contests WHERE id = ?`, cid).Scan(&raw) == nil && strings.TrimSpace(raw) != "" && raw != "{}" {
		_ = json.Unmarshal([]byte(raw), &cfg)
	}
	return cfg
}

// handleMediaTeamCoverage GET /contests/{cid}/media/team-coverage —— 按队伍/选手维度查看拍摄情况、照片数量、主图与直播状态
func (s *Server) handleMediaTeamCoverage(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	sb, _ := s.CDS.ComputeScoreboard(cid, true)
	rankMap := map[string]int{}
	solvedMap := map[string]int{}
	if rows, ok := sb["rows"].([]cds.ScoreboardRow); ok {
		for _, rw := range rows {
			rankMap[rw.TeamID] = rw.Rank
			solvedMap[rw.TeamID] = intOf(rw.Score["num_solved"])
		}
	}

	membersByTeam := map[string][]string{}
	if pRows, err := s.Store.DB.Query(`SELECT team_id, name FROM persons WHERE contest_id = ? AND role = 'contestant' ORDER BY id`, cid); err == nil {
		for pRows.Next() {
			var tid, nm string
			if pRows.Scan(&tid, &nm) == nil && nm != "" {
				membersByTeam[tid] = append(membersByTeam[tid], nm)
			}
		}
		pRows.Close()
	}

	type photoStat struct {
		count, approved, pending, live int
		primaryURL, latestURL          string
	}
	pStats := map[string]*photoStat{}
	if phRows, err := s.Store.DB.Query(`
		SELECT team_id, photo_url, is_primary, COALESCE(status,'approved'), COALESCE(is_live,0)
		FROM team_photos
		WHERE contest_id = ? AND team_id != '' AND COALESCE(status,'approved') != 'rejected'
		ORDER BY created_at DESC`, cid); err == nil {
		for phRows.Next() {
			var tid, purl, st string
			var prim, live int
			if phRows.Scan(&tid, &purl, &prim, &st, &live) != nil {
				continue
			}
			ps := pStats[tid]
			if ps == nil {
				ps = &photoStat{}
				pStats[tid] = ps
			}
			ps.count++
			if ps.latestURL == "" {
				ps.latestURL = purl
			}
			if prim == 1 {
				ps.primaryURL = purl
			}
			if st == "pending" {
				ps.pending++
			} else {
				ps.approved++
			}
			if live == 1 {
				ps.live++
			}
		}
		phRows.Close()
	}

	reqReason := map[string]string{}
	if rqRows, err := s.Store.DB.Query(`SELECT team_id, reason FROM photo_requests WHERE contest_id = ? AND done = 0 ORDER BY created_at DESC`, cid); err == nil {
		for rqRows.Next() {
			var tid, rsn string
			if rqRows.Scan(&tid, &rsn) == nil {
				if _, exists := reqReason[tid]; !exists {
					reqReason[tid] = rsn
				}
			}
		}
		rqRows.Close()
	}

	type teamItem struct {
		TeamID        string   `json:"team_id"`
		IcpcID        string   `json:"icpc_id"`
		Name          string   `json:"name"`
		Org           string   `json:"org"`
		Members       []string `json:"members"`
		RoomID        string   `json:"room_id"`
		RoomName      string   `json:"room_name"`
		SeatCode      string   `json:"seat_code"`
		Rank          int      `json:"rank"`
		Solved        int      `json:"solved"`
		PhotoCount    int      `json:"photo_count"`
		ApprovedCount int      `json:"approved_count"`
		PendingCount  int      `json:"pending_count"`
		LiveCount     int      `json:"live_count"`
		PrimaryURL    string   `json:"primary_url"`
		ThumbURL      string   `json:"thumb_url"`
		HasPhoto      bool     `json:"has_photo"`
		Requested     bool     `json:"requested"`
		RequestReason string   `json:"request_reason,omitempty"`
	}
	teams := []teamItem{}
	rooms := []map[string]string{}
	seenRooms := map[string]bool{}
	shotCnt := 0

	rows, err := s.Store.DB.Query(`
		SELECT t.id, COALESCE(t.icpc_id,''), t.name, COALESCE(o.name, t.department_name, ''), COALESCE(t.photo_url,''),
		       COALESCE(r.id,''), COALESCE(r.name,''), COALESCE(st.seat_code,'')
		FROM teams t
		LEFT JOIN organizations o ON o.contest_id = t.contest_id AND o.id = t.org_id
		LEFT JOIN seat_assignments sa ON sa.contest_id = t.contest_id AND sa.team_id = t.id
		LEFT JOIN seats st ON st.id = sa.seat_id
		LEFT JOIN rooms r ON r.id = st.room_id
		WHERE t.contest_id = ? AND COALESCE(t.hidden,0) = 0
		ORDER BY CASE WHEN st.seat_code IS NULL OR st.seat_code = '' THEN 1 ELSE 0 END, r.name, st.seat_code, t.name`, cid)
	if err == nil {
		for rows.Next() {
			var it teamItem
			var tPhoto string
			if rows.Scan(&it.TeamID, &it.IcpcID, &it.Name, &it.Org, &tPhoto, &it.RoomID, &it.RoomName, &it.SeatCode) != nil {
				continue
			}
			it.Members = membersByTeam[it.TeamID]
			if it.Members == nil {
				it.Members = []string{}
			}
			it.Rank = rankMap[it.TeamID]
			it.Solved = solvedMap[it.TeamID]
			if ps := pStats[it.TeamID]; ps != nil {
				it.PhotoCount = ps.count
				it.ApprovedCount = ps.approved
				it.PendingCount = ps.pending
				it.LiveCount = ps.live
				it.PrimaryURL = ps.primaryURL
				it.ThumbURL = ps.primaryURL
				if it.ThumbURL == "" {
					it.ThumbURL = ps.latestURL
				}
			}
			if it.ThumbURL == "" && tPhoto != "" {
				it.ThumbURL = tPhoto
				if it.PhotoCount == 0 {
					it.PhotoCount = 1
					it.ApprovedCount = 1
				}
			}
			it.HasPhoto = it.PhotoCount > 0
			if it.HasPhoto {
				shotCnt++
			}
			if rsn, ok := reqReason[it.TeamID]; ok {
				it.Requested = true
				it.RequestReason = rsn
			}
			if it.RoomID != "" && !seenRooms[it.RoomID] {
				seenRooms[it.RoomID] = true
				rooms = append(rooms, map[string]string{"id": it.RoomID, "name": it.RoomName})
			}
			teams = append(teams, it)
		}
		rows.Close()
	}

	respondJSON(w, http.StatusOK, map[string]interface{}{
		"teams": teams,
		"rooms": rooms,
		"totals": map[string]int{
			"total":  len(teams),
			"shot":   shotCnt,
			"unshot": max0(len(teams) - shotCnt),
		},
	})
}

// handlePhotoLiveConfig GET / PUT /contests/{cid}/media/photo-live
func (s *Server) handlePhotoLiveConfig(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	if r.Method == http.MethodGet {
		cfg := s.loadPhotoLiveConfig(cid)
		counts := s.mediaCounts(cid)
		respondJSON(w, http.StatusOK, map[string]interface{}{
			"config": cfg,
			"live":   counts["live"],
			"total":  counts["photos"],
		})
		return
	}
	var cfg photoLiveConfig
	if err := json.NewDecoder(r.Body).Decode(&cfg); err != nil {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "请求格式错误"})
		return
	}
	cfg.Title = strings.TrimSpace(cfg.Title)
	cfg.Subtitle = strings.TrimSpace(cfg.Subtitle)
	b, _ := json.Marshal(cfg)
	_, _ = s.Store.DB.Exec(`UPDATE contests SET photo_live_config = ? WHERE id = ?`, string(b), cid)
	if cfg.Enabled && cfg.AutoPublishApproved {
		nowStr := s.NTP.Now().Format(time.RFC3339)
		_, _ = s.Store.DB.Exec(`
			UPDATE team_photos
			SET is_live = 1, live_published_at = CASE WHEN COALESCE(live_published_at,'') = '' THEN ? ELSE live_published_at END
			WHERE contest_id = ? AND COALESCE(status,'approved') = 'approved' AND COALESCE(is_public,1) = 1`, nowStr, cid)
	}
	s.Bus.PublishSystem(bus.SystemEvent{ContestID: cid, Topic: "photo_live", Payload: map[string]interface{}{"event": "config_updated", "enabled": cfg.Enabled}})
	s.auditFromReq(r, cid, "更新照片直播配置", "photo_live", cid, fmt.Sprintf("enabled=%v", cfg.Enabled), "low")
	counts := s.mediaCounts(cid)
	respondJSON(w, http.StatusOK, map[string]interface{}{"saved": true, "config": cfg, "live": counts["live"]})
}

// handlePhotoLiveBatch POST /contests/{cid}/media/photos/live {photo_ids, is_live, publish_all_approved}
func (s *Server) handlePhotoLiveBatch(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	var req struct {
		PhotoIDs           []string `json:"photo_ids"`
		IsLive             bool     `json:"is_live"`
		PublishAllApproved bool     `json:"publish_all_approved"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "请求格式错误"})
		return
	}
	nowStr := s.NTP.Now().Format(time.RFC3339)
	updated := 0
	if req.PublishAllApproved {
		res, err := s.Store.DB.Exec(`
			UPDATE team_photos
			SET is_live = 1, live_published_at = CASE WHEN COALESCE(live_published_at,'') = '' THEN ? ELSE live_published_at END
			WHERE contest_id = ? AND COALESCE(status,'approved') = 'approved' AND COALESCE(is_public,1) = 1`, nowStr, cid)
		if err == nil {
			n, _ := res.RowsAffected()
			updated = int(n)
		}
	} else {
		for _, pid := range req.PhotoIDs {
			pid = strings.TrimSpace(pid)
			if pid == "" {
				continue
			}
			if req.IsLive {
				if res, err := s.Store.DB.Exec(`
					UPDATE team_photos
					SET is_live = 1, is_public = 1, status = CASE WHEN COALESCE(status,'pending') = 'pending' THEN 'approved' ELSE status END, live_published_at = ?
					WHERE id = ? AND contest_id = ? AND COALESCE(status,'approved') != 'rejected'`, nowStr, pid, cid); err == nil {
					n, _ := res.RowsAffected()
					updated += int(n)
				}
			} else {
				if res, err := s.Store.DB.Exec(`UPDATE team_photos SET is_live = 0 WHERE id = ? AND contest_id = ?`, pid, cid); err == nil {
					n, _ := res.RowsAffected()
					updated += int(n)
				}
			}
		}
	}
	// 发布照片直播时若直播总开关尚未打开且是正向发布，自动开启照片直播以便立即访问
	if (req.IsLive || req.PublishAllApproved) && updated > 0 {
		cfg := s.loadPhotoLiveConfig(cid)
		if !cfg.Enabled {
			cfg.Enabled = true
			b, _ := json.Marshal(cfg)
			_, _ = s.Store.DB.Exec(`UPDATE contests SET photo_live_config = ? WHERE id = ?`, string(b), cid)
		}
	}
	s.Bus.PublishSystem(bus.SystemEvent{ContestID: cid, Topic: "photo_live", Payload: map[string]interface{}{"event": "batch_updated", "count": updated}})
	s.auditFromReq(r, cid, "批量更新照片直播", "photo_live", cid, fmt.Sprintf("is_live=%v count=%d", req.IsLive || req.PublishAllApproved, updated), "low")
	counts := s.mediaCounts(cid)
	respondJSON(w, http.StatusOK, map[string]interface{}{"updated": updated, "live": counts["live"]})
}

// handlePublicPhotoLive GET /contests/{cid}/photo-live —— 公众端照片直播接口（严格过滤未上墙、不公开、退回照片，绝不返回学号等隐私字段）
func (s *Server) handlePublicPhotoLive(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	var cname, formal, loc, stime, banner string
	if err := s.Store.DB.QueryRow(`
		SELECT name, COALESCE(formal_name,''), COALESCE(location,''), COALESCE(start_time,''), COALESCE(banner_url,'')
		FROM contests WHERE id = ?`, cid).Scan(&cname, &formal, &loc, &stime, &banner); err != nil {
		respondJSON(w, http.StatusNotFound, map[string]string{"error": "赛事不存在"})
		return
	}
	cfg := s.loadPhotoLiveConfig(cid)
	title := cfg.Title
	if title == "" {
		if formal != "" {
			title = formal + " · 照片直播"
		} else {
			title = cname + " · 照片直播"
		}
	}
	if !cfg.Enabled {
		respondJSON(w, http.StatusOK, map[string]interface{}{
			"enabled":            false,
			"title":              title,
			"subtitle":           cfg.Subtitle,
			"contest_name":       cname,
			"banner_url":         banner,
			"location":           loc,
			"start_time":         stime,
			"participation_mode": s.participationMode(cid),
			"total":              0,
			"rooms":              []string{},
			"photos":             []interface{}{},
		})
		return
	}

	type livePhoto struct {
		ID          string `json:"id"`
		PhotoURL    string `json:"photo_url"`
		Tag         string `json:"tag"`
		TeamName    string `json:"team_name,omitempty"`
		OrgName     string `json:"org_name,omitempty"`
		SeatCode    string `json:"seat_code,omitempty"`
		RoomName    string `json:"room_name,omitempty"`
		PublishedAt string `json:"published_at"`
		CreatedAt   string `json:"created_at"`
	}
	photos := []livePhoto{}
	roomSet := map[string]bool{}
	rooms := []string{}
	rows, err := s.Store.DB.Query(`
		SELECT p.id, p.photo_url, COALESCE(p.tag,'desk'),
		       CASE WHEN COALESCE(t.hidden,0)=0 THEN COALESCE(t.name,'') ELSE '' END,
		       CASE WHEN COALESCE(t.hidden,0)=0 THEN COALESCE(o.name, t.department_name, '') ELSE '' END,
		       COALESCE(p.seat_code,''), COALESCE(rm.name,''),
		       COALESCE(NULLIF(p.live_published_at,''), p.created_at), p.created_at
		FROM team_photos p
		LEFT JOIN teams t ON t.contest_id = p.contest_id AND t.id = p.team_id
		LEFT JOIN organizations o ON o.contest_id = t.contest_id AND o.id = t.org_id
		LEFT JOIN rooms rm ON rm.id = p.room_id
		WHERE p.contest_id = ? AND COALESCE(p.is_live,0) = 1
		  AND COALESCE(p.status,'approved') != 'rejected' AND COALESCE(p.is_public,1) = 1
		ORDER BY COALESCE(NULLIF(p.live_published_at,''), p.created_at) DESC, p.created_at DESC
		LIMIT 500`, cid)
	if err == nil {
		for rows.Next() {
			var lp livePhoto
			if rows.Scan(&lp.ID, &lp.PhotoURL, &lp.Tag, &lp.TeamName, &lp.OrgName, &lp.SeatCode, &lp.RoomName, &lp.PublishedAt, &lp.CreatedAt) != nil {
				continue
			}
			if !cfg.ShowTeamInfo {
				lp.TeamName, lp.OrgName, lp.SeatCode = "", "", ""
			}
			if lp.RoomName != "" && !roomSet[lp.RoomName] {
				roomSet[lp.RoomName] = true
				rooms = append(rooms, lp.RoomName)
			}
			photos = append(photos, lp)
		}
		rows.Close()
	}

	respondJSON(w, http.StatusOK, map[string]interface{}{
		"enabled":            true,
		"title":              title,
		"subtitle":           cfg.Subtitle,
		"allow_download":     cfg.AllowDownload,
		"show_team_info":     cfg.ShowTeamInfo,
		"contest_name":       cname,
		"banner_url":         banner,
		"location":           loc,
		"start_time":         stime,
		"participation_mode": s.participationMode(cid),
		"total":              len(photos),
		"rooms":              rooms,
		"photos":             photos,
	})
}
