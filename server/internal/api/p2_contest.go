package api

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// ---------- 静态资源：现场照、赛事横幅等上传文件 ----------

// handleServeAssets GET /assets/... —— 提供 DataDir/assets 下的上传文件（不列目录）。
func (s *Server) handleServeAssets(w http.ResponseWriter, r *http.Request) {
	rel := strings.TrimPrefix(r.URL.Path, "/assets/")
	clean := filepath.Clean("/" + rel)
	if rel == "" || strings.HasSuffix(r.URL.Path, "/") || strings.Contains(rel, "..") {
		http.NotFound(w, r)
		return
	}
	full := filepath.Join(s.Cfg.DataDir, "assets", filepath.FromSlash(clean))
	st, err := os.Stat(full)
	if err != nil || st.IsDir() {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "public, max-age=86400")
	http.ServeFile(w, r, full)
}

var allowedAssetExt = map[string]bool{".png": true, ".jpg": true, ".jpeg": true, ".webp": true, ".svg": false, ".pdf": true}

// handleUploadContestAsset POST /api/v1/contests/{cid}/assets (multipart: file, kind) —— 上传横幅 / 题面 PDF 等赛事素材。
func (s *Server) handleUploadContestAsset(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	if err := r.ParseMultipartForm(20 << 20); err != nil {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "文件过大或格式不正确（上限 20 MB）"})
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "请选择文件"})
		return
	}
	defer file.Close()
	ext := strings.ToLower(filepath.Ext(header.Filename))
	if !allowedAssetExt[ext] {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "仅支持 PNG、JPG、WEBP 图片或 PDF"})
		return
	}
	kind := strings.TrimSpace(r.FormValue("kind"))
	if kind == "" {
		kind = "misc"
	}
	kind = strings.Map(func(c rune) rune {
		if (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '_' {
			return c
		}
		return -1
	}, strings.ToLower(kind))
	dir := filepath.Join(s.Cfg.DataDir, "assets", "contest", safeSegment(cid))
	if err := os.MkdirAll(dir, 0755); err != nil {
		respondJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	buf := make([]byte, 6)
	_, _ = rand.Read(buf)
	name := fmt.Sprintf("%s_%s%s", kind, hex.EncodeToString(buf), ext)
	out, err := os.Create(filepath.Join(dir, name))
	if err != nil {
		respondJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	n, err := io.Copy(out, file)
	out.Close()
	if err != nil {
		respondJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	url := fmt.Sprintf("/assets/contest/%s/%s", safeSegment(cid), name)
	s.auditFromReq(r, cid, "上传赛事素材", "contest", cid, kind+" "+header.Filename, "low")
	respondJSON(w, http.StatusOK, map[string]interface{}{"url": url, "size": n, "name": header.Filename})
}

func safeSegment(v string) string {
	return strings.Map(func(c rune) rune {
		if c == '/' || c == '\\' || c == '.' || c == ':' {
			return '_'
		}
		return c
	}, v)
}

// ---------- 报名设置（contests.registration_config） ----------

type registrationConfig struct {
	PublicOpen    bool   `json:"public_open"`
	StartAt       string `json:"start_at"`
	EndAt         string `json:"end_at"`
	RequireReview bool   `json:"require_review"`
}

func (s *Server) loadRegistrationConfig(cid string) registrationConfig {
	cfg := registrationConfig{PublicOpen: true}
	var raw string
	_ = s.Store.DB.QueryRow(`SELECT COALESCE(registration_config,'{}') FROM contests WHERE id = ?`, cid).Scan(&raw)
	var m map[string]interface{}
	if json.Unmarshal([]byte(raw), &m) == nil && len(m) > 0 {
		if v, ok := m["public_open"].(bool); ok {
			cfg.PublicOpen = v
		}
		cfg.StartAt, _ = m["start_at"].(string)
		cfg.EndAt, _ = m["end_at"].(string)
		cfg.RequireReview, _ = m["require_review"].(bool)
	}
	return cfg
}

// registrationState 返回报名是否开放以及关闭原因（门户与报名接口共用同一规则）。
func (s *Server) registrationState(cid, stage string) (bool, string) {
	if !registrationOpenStages[stage] {
		return false, "比赛已进入检录阶段，报名已关闭"
	}
	cfg := s.loadRegistrationConfig(cid)
	if !cfg.PublicOpen {
		return false, "本场未开放公开报名，队伍由各校统一提交"
	}
	now := s.NTP.Now()
	if t, ok := ParseContestTime(cfg.StartAt); ok && now.Before(t) {
		return false, "报名尚未开始，开始时间 " + t.Format("01-02 15:04")
	}
	if t, ok := ParseContestTime(cfg.EndAt); ok && now.After(t) {
		return false, "报名已于 " + t.Format("01-02 15:04") + " 截止"
	}
	return true, ""
}

// ---------- 新建赛事时复制已有赛事配置 ----------

// copyContestConfig 复制题目颜色、考试端界面与须知、小票模板、考试端策略等配置，不复制队伍与座位。
func (s *Server) copyContestConfig(from, to string, copyProblems bool) error {
	var exists int
	_ = s.Store.DB.QueryRow(`SELECT COUNT(*) FROM contests WHERE id = ?`, from).Scan(&exists)
	if exists == 0 {
		return fmt.Errorf("要复制的赛事不存在")
	}
	cols := []string{"notice_markdown", "notice_read_sec", "verify_fields", "locale_template", "banner_url", "resolver_visual_mode",
		"balloon_signoff_mode", "print_config", "balloon_config", "screen_effects", "coach_view_all_org", "coach_live_enabled",
		"coach_live_period", "coach_live_delay_sec", "rule_type", "penalty_minutes", "star_in_rank", "ce_penalty",
		"code_print_max_pages", "code_print_cooldown_sec", "registration_config", "logo_url", "organizer", "location"}
	for _, c := range cols {
		_, _ = s.Store.DB.Exec(fmt.Sprintf(`UPDATE contests SET %s = (SELECT %s FROM contests WHERE id = ?) WHERE id = ?`, c, c), from, to)
	}
	if copyProblems {
		_, _ = s.Store.DB.Exec(`DELETE FROM problems WHERE contest_id = ?`, to)
		_, _ = s.Store.DB.Exec(`INSERT INTO problems (id, contest_id, label, name, ordinal, rgb, color_name)
			SELECT id, ?, label, name, ordinal, rgb, color_name FROM problems WHERE contest_id = ?`, to, from)
	}
	now := time.Now().Format(time.RFC3339)
	// 小票模板
	if rows, err := s.Store.DB.Query(`SELECT id, name, paper_width_mm, template_json FROM receipt_templates WHERE contest_id = ?`, from); err == nil {
		type tpl struct {
			id, name, js string
			w            int
		}
		var list []tpl
		for rows.Next() {
			var t tpl
			if rows.Scan(&t.id, &t.name, &t.w, &t.js) == nil {
				list = append(list, t)
			}
		}
		rows.Close()
		for _, t := range list {
			_, _ = s.Store.DB.Exec(`INSERT INTO receipt_templates (id, contest_id, name, paper_width_mm, template_json, updated_at) VALUES (?, ?, ?, ?, ?, ?)`,
				newCopyID("tpl"), to, t.name, t.w, t.js, now)
		}
	}
	// 考试端策略（方案 + 规则）
	type prof struct{ id, room, name, cidrs, urls, mode, domains string }
	var profs []prof
	if rows, err := s.Store.DB.Query(`SELECT id, room_id, name, allowed_cidrs, allowed_urls, network_enforce_mode, allowed_domains FROM policy_profiles WHERE contest_id = ?`, from); err == nil {
		for rows.Next() {
			var p prof
			if rows.Scan(&p.id, &p.room, &p.name, &p.cidrs, &p.urls, &p.mode, &p.domains) == nil {
				profs = append(profs, p)
			}
		}
		rows.Close()
	}
	for _, p := range profs {
		nid := newCopyID("pol")
		_, _ = s.Store.DB.Exec(`INSERT INTO policy_profiles (id, contest_id, room_id, name, allowed_cidrs, allowed_urls, network_enforce_mode, allowed_domains, policy_version, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, 1, ?)`, nid, to, p.room, p.name, p.cidrs, p.urls, p.mode, p.domains, now)
		_, _ = s.Store.DB.Exec(`INSERT INTO policy_rules (id, profile_id, category, pattern, match_type, action, note, updated_at)
			SELECT id || '_' || ?, ?, category, pattern, match_type, action, note, ? FROM policy_rules WHERE profile_id = ?`, nid, nid, now, p.id)
	}
	return nil
}

func newCopyID(prefix string) string {
	b := make([]byte, 5)
	_, _ = rand.Read(b)
	return prefix + "_" + hex.EncodeToString(b)
}

// handleContestSetupStats GET /api/v1/contests/{cid}/setup-stats —— 赛事设置页需要的统计（是否可改参赛形式、教练关联情况）。
func (s *Server) handleContestSetupStats(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	var teams, withCoach, problems int
	_ = s.Store.DB.QueryRow(`SELECT COUNT(*) FROM teams WHERE contest_id = ?`, cid).Scan(&teams)
	_ = s.Store.DB.QueryRow(`SELECT COUNT(*) FROM teams WHERE contest_id = ? AND (COALESCE(coach_user_id,'') != '' OR COALESCE(coach_name,'') != '')`, cid).Scan(&withCoach)
	_ = s.Store.DB.QueryRow(`SELECT COUNT(*) FROM problems WHERE contest_id = ?`, cid).Scan(&problems)
	reg := s.loadRegistrationConfig(cid)
	var stage string
	_ = s.Store.DB.QueryRow(`SELECT COALESCE(exam_stage,'') FROM contests WHERE id = ?`, cid).Scan(&stage)
	open, why := s.registrationState(cid, stage)
	respondJSON(w, http.StatusOK, map[string]interface{}{
		"team_count":          teams,
		"coach_linked":        withCoach,
		"problem_count":       problems,
		"registration":        reg,
		"registration_open":   open,
		"registration_reason": why,
	})
}
