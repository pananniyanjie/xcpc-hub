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
	var all, pend, albums, td int
	_ = s.Store.DB.QueryRow(`SELECT COUNT(*), COALESCE(SUM(CASE WHEN COALESCE(status,'approved')='pending' THEN 1 ELSE 0 END),0) FROM team_photos WHERE contest_id = ?`, cid).Scan(&all, &pend)
	_ = s.Store.DB.QueryRow(`SELECT COUNT(*) FROM albums WHERE contest_id = ?`, cid).Scan(&albums)
	_ = s.Store.DB.QueryRow(`SELECT COUNT(*) FROM takedown_requests WHERE contest_id = ? AND status = 'pending'`, cid).Scan(&td)
	out["photos"], out["pending"], out["albums"], out["takedowns"] = all, pend, albums, td
	return out
}

// handleMediaCounts GET /contests/{cid}/media/counts
func (s *Server) handleMediaCounts(w http.ResponseWriter, r *http.Request) {
	respondJSON(w, http.StatusOK, s.mediaCounts(r.PathValue("cid")))
}
