package api

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/jung-kurt/gofpdf"

	"xcpc-hub/server/internal/cds"
	"xcpc-hub/server/internal/pdfutil"
	"xcpc-hub/server/internal/scan"
)

// 原型 console-certs.html：模板与证书内容设置、真实数据预览、按评奖结果签发、单份 / 全部下载、作废（可重新签发）、核验次数。

type certConfig struct {
	Template      string `json:"template"` // classic | modern | dark
	Issuer        string `json:"issuer"`
	SignDate      string `json:"sign_date"` // YYYY-MM-DD
	CodeRule      string `json:"code_rule"` // 可用 {赛事} {奖项} {序号}
	ShowMembers   bool   `json:"show_members"`
	ShowCoach     bool   `json:"show_coach"`
	ShowRank      bool   `json:"show_rank"`
	ShowQR        bool   `json:"show_qr"`
	BackgroundURL string `json:"background_url"`
}

func (s *Server) loadCertConfig(cid string) certConfig {
	cfg := certConfig{Template: "classic", CodeRule: "{赛事}-{奖项}-{序号}", ShowMembers: true, ShowCoach: true, ShowQR: true}
	var raw, organizer string
	_ = s.Store.DB.QueryRow(`SELECT COALESCE(locale_template,'{}'), COALESCE(organizer,'') FROM contests WHERE id = ?`, cid).Scan(&raw, &organizer)
	cfg.Issuer = organizer
	var doc struct {
		Cert *certConfig `json:"cert_config"`
	}
	if json.Unmarshal([]byte(raw), &doc) == nil && doc.Cert != nil {
		cfg = *doc.Cert
	}
	if cfg.Template != "modern" && cfg.Template != "dark" {
		cfg.Template = "classic"
	}
	if strings.TrimSpace(cfg.CodeRule) == "" {
		cfg.CodeRule = "{赛事}-{奖项}-{序号}"
	}
	return cfg
}

var tierLetter = map[string]string{
	"GOLD": "G", "SILVER": "S", "BRONZE": "B", "FIRST_PRIZE": "P1", "SECOND_PRIZE": "P2", "THIRD_PRIZE": "P3",
	"HONORABLE": "H", "CHAMPION": "C", "FIRST_BLOOD": "F", "GROUP_BEST": "X", "TENACITY": "T",
}

func certKind(tier string) string {
	switch tier {
	case "GOLD", "SILVER", "BRONZE", "FIRST_PRIZE", "SECOND_PRIZE", "THIRD_PRIZE":
		return "main"
	case "HONORABLE":
		return "hm"
	}
	return "special"
}

type certPair struct {
	AwardID  string `json:"award_id"`
	Citation string `json:"citation"`
	Tier     string `json:"tier"`
	TeamID   string `json:"team_id"`
	TeamName string `json:"team_name"`
	OrgName  string `json:"org_name"`
	Code     string `json:"code"` // 已签发的有效证书编号，空为待签发
	Members  string `json:"members"`
	Coach    string `json:"coach"`
	Rank     int    `json:"rank"`
}

// certPairs 返回当前已发布奖项对应的“奖项 × 队伍”清单，并标出已签发的有效证书。
func (s *Server) certPairs(cid string) []certPair {
	out := []certPair{}
	rows, err := s.Store.DB.Query(`SELECT id, citation, award_tier, team_ids_json FROM awards WHERE contest_id = ? ORDER BY sort_order, id`, cid)
	if err != nil {
		return out
	}
	type aw struct{ id, cit, tier, tids string }
	list := []aw{}
	for rows.Next() {
		var a aw
		if rows.Scan(&a.id, &a.cit, &a.tier, &a.tids) == nil {
			list = append(list, a)
		}
	}
	rows.Close()
	ranks := map[string]int{}
	if len(list) > 0 {
		if sb, err := s.CDS.ComputeScoreboard(cid, true); err == nil {
			if rs, ok := sb["rows"].([]cds.ScoreboardRow); ok {
				for _, r := range rs {
					ranks[r.TeamID] = r.Rank
				}
			}
		}
	}
	for _, a := range list {
		var tids []string
		_ = json.Unmarshal([]byte(a.tids), &tids)
		for _, tid := range tids {
			p := certPair{AwardID: a.id, Citation: a.cit, Tier: a.tier, TeamID: tid}
			_ = s.Store.DB.QueryRow(`SELECT t.name, COALESCE(o.name, t.department_name, '') FROM teams t LEFT JOIN organizations o ON o.contest_id = t.contest_id AND o.id = t.org_id WHERE t.contest_id = ? AND t.id = ?`, cid, tid).Scan(&p.TeamName, &p.OrgName)
			_ = s.Store.DB.QueryRow(`SELECT code FROM certificates WHERE contest_id = ? AND award_id = ? AND team_id = ? AND COALESCE(status,'valid') = 'valid' LIMIT 1`, cid, a.id, tid).Scan(&p.Code)
			_ = s.Store.DB.QueryRow(`SELECT COALESCE(coach_name,'') FROM teams WHERE contest_id = ? AND id = ?`, cid, tid).Scan(&p.Coach)
			p.Members = s.teamMemberNames(cid, tid)
			p.Rank = ranks[tid]
			out = append(out, p)
		}
	}
	return out
}

type certData struct {
	Code, ContestName, Citation, TeamName, OrgName, Members, Coach, ScanCode, Date string
	Rank                                                                           int
	Individual                                                                     bool
}

func (s *Server) buildCertData(cid string, p certPair) certData {
	d := certData{Citation: p.Citation, TeamName: p.TeamName, OrgName: p.OrgName}
	var mode string
	_ = s.Store.DB.QueryRow(`SELECT name, COALESCE(participation_mode,'team') FROM contests WHERE id = ?`, cid).Scan(&d.ContestName, &mode)
	d.Individual = mode == "individual"
	d.Coach, d.Members, d.Rank = p.Coach, p.Members, p.Rank
	if d.Members == "" {
		d.Members = s.teamMemberNames(cid, p.TeamID)
		_ = s.Store.DB.QueryRow(`SELECT COALESCE(coach_name,'') FROM teams WHERE contest_id = ? AND id = ?`, cid, p.TeamID).Scan(&d.Coach)
	}
	return d
}

func (s *Server) teamMemberNames(cid, tid string) string {
	names := []string{}
	if rows, err := s.Store.DB.Query(`SELECT name FROM persons WHERE contest_id = ? AND team_id = ? AND role = 'contestant' ORDER BY id`, cid, tid); err == nil {
		for rows.Next() {
			var n string
			if rows.Scan(&n) == nil && n != "" {
				names = append(names, n)
			}
		}
		rows.Close()
	}
	return strings.Join(names, "、")
}

func formatCNDate(ymd string) string {
	t, err := time.Parse("2006-01-02", ymd)
	if err != nil {
		t = time.Now()
	}
	return fmt.Sprintf("%d 年 %d 月 %d 日", t.Year(), int(t.Month()), t.Day())
}

// renderCertPDF 按模板生成证书 PDF（A4 横向）。
func (s *Server) renderCertPDF(cid string, cfg certConfig, d certData) ([]byte, error) {
	pdf := gofpdf.New("L", "mm", "A4", "")
	pdf.SetAutoPageBreak(false, 0)
	pdf.AddPage()
	font, cjk := pdfutil.BindCJKFont(pdf)
	txt := func(s string) string {
		if cjk {
			return s
		}
		var b strings.Builder
		for _, r := range s {
			if r < 128 {
				b.WriteRune(r)
			}
		}
		return b.String()
	}
	W, H := 297.0, 210.0
	bgDrawn := false
	if cfg.BackgroundURL != "" {
		prefix := fmt.Sprintf("/assets/contest/%s/", safeSegment(cid))
		if strings.HasPrefix(cfg.BackgroundURL, prefix) {
			p := filepath.Join(s.Cfg.DataDir, "assets", "contest", safeSegment(cid), filepath.Base(cfg.BackgroundURL))
			ext := strings.ToUpper(strings.TrimPrefix(filepath.Ext(p), "."))
			if ext == "JPEG" {
				ext = "JPG"
			}
			if raw, err := os.ReadFile(p); err == nil && (ext == "PNG" || ext == "JPG") {
				opt := gofpdf.ImageOptions{ImageType: ext}
				pdf.RegisterImageOptionsReader("bg", opt, bytes.NewReader(raw))
				pdf.ImageOptions("bg", 0, 0, W, H, false, opt, 0, "")
				bgDrawn = true
			}
		}
	}
	// 配色
	title, body, accent, muted := [3]int{146, 64, 14}, [3]int{30, 41, 59}, [3]int{185, 28, 28}, [3]int{100, 116, 139}
	switch cfg.Template {
	case "modern":
		title, accent = [3]int{23, 92, 211}, [3]int{23, 92, 211}
	case "dark":
		title, body, accent, muted = [3]int{233, 185, 73}, [3]int{241, 245, 249}, [3]int{233, 185, 73}, [3]int{148, 163, 184}
	}
	if !bgDrawn {
		switch cfg.Template {
		case "classic":
			pdf.SetFillColor(255, 253, 245)
			pdf.Rect(0, 0, W, H, "F")
			pdf.SetDrawColor(180, 140, 50)
			pdf.SetLineWidth(1.8)
			pdf.Rect(10, 10, W-20, H-20, "D")
			pdf.SetLineWidth(0.5)
			pdf.Rect(14, 14, W-28, H-28, "D")
		case "modern":
			pdf.SetFillColor(23, 92, 211)
			pdf.Rect(0, 0, 12, H, "F")
		case "dark":
			pdf.SetFillColor(15, 23, 42)
			pdf.Rect(0, 0, W, H, "F")
			pdf.SetDrawColor(233, 185, 73)
			pdf.SetLineWidth(0.6)
			pdf.Rect(12, 12, W-24, H-24, "D")
		}
	}
	align := "C"
	left, width := 30.0, W-60
	if cfg.Template == "modern" {
		align, left, width = "L", 36.0, W-72
	}
	color := func(c [3]int) { pdf.SetTextColor(c[0], c[1], c[2]) }

	if cfg.Issuer != "" {
		color(muted)
		pdf.SetFont(font, "", 13)
		pdf.SetXY(left, 28)
		pdf.CellFormat(width, 8, txt(cfg.Issuer), "", 1, align, false, 0, "")
	}
	color(title)
	pdf.SetFont(font, "B", 34)
	pdf.SetXY(left, 40)
	pdf.CellFormat(width, 18, txt(map[bool]string{true: "荣 誉 证 书", false: "CERTIFICATE"}[cjk]), "", 1, align, false, 0, "")

	// 正文
	var sb strings.Builder
	if d.Individual {
		if d.OrgName != "" {
			sb.WriteString(d.OrgName + " ")
		}
		sb.WriteString(d.TeamName)
	} else {
		if d.OrgName != "" {
			sb.WriteString(d.OrgName + " 代表队 ")
		}
		sb.WriteString(d.TeamName)
		extra := []string{}
		if cfg.ShowMembers && d.Members != "" {
			extra = append(extra, "队员："+d.Members)
		}
		if cfg.ShowCoach && d.Coach != "" {
			extra = append(extra, "教练："+d.Coach)
		}
		if len(extra) > 0 {
			sb.WriteString("（" + strings.Join(extra, "；") + "）")
		}
	}
	sb.WriteString(" 在 " + d.ContestName + " 中")
	if cfg.ShowRank && d.Rank > 0 {
		sb.WriteString(fmt.Sprintf("获得第 %d 名，", d.Rank))
	}
	sb.WriteString("表现优异，荣获")
	color(body)
	pdf.SetFont(font, "", 15)
	pdf.SetXY(left, 72)
	pdf.MultiCell(width, 9, txt(sb.String()), "", align, false)

	color(accent)
	pdf.SetFont(font, "B", 30)
	pdf.SetXY(left, pdf.GetY()+8)
	pdf.CellFormat(width, 16, txt(d.Citation), "", 1, align, false, 0, "")

	// 落款
	color(muted)
	pdf.SetFont(font, "", 10.5)
	pdf.SetXY(left, H-46)
	pdf.CellFormat(150, 6, txt("证书编号 ")+d.Code, "", 1, "L", false, 0, "")
	pdf.SetXY(left, H-39)
	pdf.CellFormat(150, 6, txt(d.Date), "", 1, "L", false, 0, "")
	if cfg.Issuer != "" {
		color(body)
		pdf.SetFont(font, "", 13)
		pdf.SetXY(W-130, H-46)
		pdf.CellFormat(70, 7, txt(cfg.Issuer), "", 1, "C", false, 0, "")
	}
	if cfg.ShowQR && d.ScanCode != "" {
		if qr, err := scan.RenderQRPNG(d.ScanCode, 220); err == nil {
			opt := gofpdf.ImageOptions{ImageType: "PNG"}
			pdf.RegisterImageOptionsReader("qr", opt, bytes.NewReader(qr))
			pdf.ImageOptions("qr", W-56, H-62, 30, 30, false, opt, 0, "")
			color(muted)
			pdf.SetFont(font, "", 9)
			pdf.SetXY(W-60, H-31)
			pdf.CellFormat(38, 5, txt("扫码核验"), "", 1, "C", false, 0, "")
		}
	}
	var buf bytes.Buffer
	if err := pdf.Output(&buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// handleCertOverview GET /contests/{cid}/certificates/overview
func (s *Server) handleCertOverview(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	pairs := s.certPairs(cid)
	kinds := map[string]int{"main": 0, "hm": 0, "special": 0}
	for _, p := range pairs {
		kinds[certKind(p.Tier)]++
	}
	var issued, revoked, verified int
	_ = s.Store.DB.QueryRow(`SELECT COALESCE(SUM(CASE WHEN COALESCE(status,'valid')='valid' THEN 1 ELSE 0 END),0), COALESCE(SUM(CASE WHEN status='revoked' THEN 1 ELSE 0 END),0), COALESCE(SUM(COALESCE(verify_count,0)),0) FROM certificates WHERE contest_id = ?`, cid).Scan(&issued, &revoked, &verified)
	var pub int
	_ = s.Store.DB.QueryRow(`SELECT COUNT(*) FROM award_pools WHERE contest_id = ? AND status = 'published'`, cid).Scan(&pub)
	var short string
	_ = s.Store.DB.QueryRow(`SELECT COALESCE(short_code,'') FROM contests WHERE id = ?`, cid).Scan(&short)
	respondJSON(w, http.StatusOK, map[string]interface{}{
		"config": s.loadCertConfig(cid), "pairs": pairs, "published": pub > 0,
		"stats":      map[string]interface{}{"expected": len(pairs), "kinds": kinds, "issued": issued, "revoked": revoked, "verified": verified},
		"short_code": short,
	})
}

// handleSaveCertConfig PUT /contests/{cid}/certificates/config
func (s *Server) handleSaveCertConfig(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	var cfg certConfig
	if err := json.NewDecoder(r.Body).Decode(&cfg); err != nil {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "请求格式不正确"})
		return
	}
	if cfg.SignDate != "" {
		if _, err := time.Parse("2006-01-02", cfg.SignDate); err != nil {
			respondJSON(w, http.StatusBadRequest, map[string]string{"error": "落款日期格式不正确"})
			return
		}
	}
	if !strings.Contains(cfg.CodeRule, "{序号}") {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "编号规则必须包含 {序号}，否则编号会重复"})
		return
	}
	if strings.HasPrefix(cfg.BackgroundURL, "data:") {
		url, err := s.saveDataURLAsset(cid, "cert_bg", cfg.BackgroundURL)
		if err != nil {
			respondJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		cfg.BackgroundURL = url
	}
	var raw string
	_ = s.Store.DB.QueryRow(`SELECT COALESCE(locale_template,'{}') FROM contests WHERE id = ?`, cid).Scan(&raw)
	doc := map[string]interface{}{}
	_ = json.Unmarshal([]byte(raw), &doc)
	doc["cert_config"] = cfg
	merged, _ := json.Marshal(doc)
	_, _ = s.Store.DB.Exec(`UPDATE contests SET locale_template = ? WHERE id = ?`, string(merged), cid)
	s.auditFromReq(r, cid, "修改证书设置", "contest", cid, cfg.Template, "low")
	respondJSON(w, http.StatusOK, s.loadCertConfig(cid))
}

func (s *Server) certDate(cid string, cfg certConfig) string {
	if cfg.SignDate != "" {
		return formatCNDate(cfg.SignDate)
	}
	return formatCNDate(s.NTP.Now().Format("2006-01-02"))
}

// handleCertPreview GET /contests/{cid}/certificates/preview.pdf?award_id=&team_id=
func (s *Server) handleCertPreview(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	aid, tid := r.URL.Query().Get("award_id"), r.URL.Query().Get("team_id")
	var p *certPair
	for _, x := range s.certPairs(cid) {
		if (aid == "" || x.AwardID == aid) && (tid == "" || x.TeamID == tid) {
			x := x
			p = &x
			break
		}
	}
	if p == nil {
		respondJSON(w, http.StatusNotFound, map[string]string{"error": "还没有可预览的获奖队伍，请先发布评奖结果"})
		return
	}
	cfg := s.loadCertConfig(cid)
	d := s.buildCertData(cid, *p)
	d.Code, d.Date, d.ScanCode = s.previewCode(cid, cfg, p.Tier), s.certDate(cid, cfg), "PREVIEW"
	pdf, err := s.renderCertPDF(cid, cfg, d)
	if err != nil {
		respondJSON(w, http.StatusInternalServerError, map[string]string{"error": "生成失败"})
		return
	}
	w.Header().Set("Content-Type", "application/pdf")
	_, _ = w.Write(pdf)
}

func (s *Server) codePrefix(cid string, cfg certConfig, tier string) (string, string) {
	var short string
	_ = s.Store.DB.QueryRow(`SELECT COALESCE(short_code,'') FROM contests WHERE id = ?`, cid).Scan(&short)
	if short == "" {
		short = strings.ToUpper(cid)
	}
	l := tierLetter[tier]
	if l == "" {
		l = "A"
	}
	rule := strings.ReplaceAll(strings.ReplaceAll(cfg.CodeRule, "{赛事}", short), "{奖项}", l)
	parts := strings.SplitN(rule, "{序号}", 2)
	if len(parts) == 1 {
		parts = append(parts, "")
	}
	return parts[0], parts[1]
}

func (s *Server) previewCode(cid string, cfg certConfig, tier string) string {
	a, b := s.codePrefix(cid, cfg, tier)
	return a + "0001" + b
}

// nextCertCode 生成未被使用的证书编号。
func (s *Server) nextCertCode(cid string, cfg certConfig, tier string, seq map[string]int) string {
	a, b := s.codePrefix(cid, cfg, tier)
	key := a + "|" + b
	for {
		seq[key]++
		code := fmt.Sprintf("%s%04d%s", a, seq[key], b)
		var n int
		_ = s.Store.DB.QueryRow(`SELECT COUNT(*) FROM certificates WHERE code = ?`, code).Scan(&n)
		if n == 0 {
			return code
		}
	}
}

func (s *Server) issueOne(cid string, cfg certConfig, p certPair, seq map[string]int) (string, error) {
	code := s.nextCertCode(cid, cfg, p.Tier, seq)
	d := s.buildCertData(cid, p)
	d.Code, d.Date = code, s.certDate(cid, cfg)
	d.ScanCode = s.AwardSvc.Signer.Generate(scan.TypeAwardCert, cid, code)
	pdf, err := s.renderCertPDF(cid, cfg, d)
	if err != nil {
		return "", err
	}
	dir := filepath.Join(s.Cfg.DataDir, "pdfs", "certs", safeSegment(cid))
	_ = os.MkdirAll(dir, 0755)
	path := filepath.Join(dir, safeSegment(code)+".pdf")
	if err := os.WriteFile(path, pdf, 0644); err != nil {
		return "", err
	}
	_, err = s.Store.DB.Exec(`INSERT INTO certificates (code, contest_id, award_id, team_id, citation, team_name, org_name, members_text, coach_name, scan_code, pdf_path, issued_at, status, template_id)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 'valid', ?)`, code, cid, p.AwardID, p.TeamID, p.Citation, d.TeamName, d.OrgName, d.Members, d.Coach, d.ScanCode, path, s.NTP.Now().Format(time.RFC3339), cfg.Template)
	return code, err
}

// handleIssueCertificatesP3 POST /contests/{cid}/certificates/issue —— 只补签尚未签发的证书。
func (s *Server) handleIssueCertificatesP3(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	var pub int
	_ = s.Store.DB.QueryRow(`SELECT COUNT(*) FROM award_pools WHERE contest_id = ? AND status = 'published'`, cid).Scan(&pub)
	if pub == 0 {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "评奖结果发布后才能签发证书"})
		return
	}
	cfg := s.loadCertConfig(cid)
	seq := map[string]int{}
	issued, skipped := 0, 0
	for _, p := range s.certPairs(cid) {
		if p.Code != "" {
			skipped++
			continue
		}
		if _, err := s.issueOne(cid, cfg, p, seq); err == nil {
			issued++
		}
	}
	s.auditFromReq(r, cid, "签发电子证书", "certificate", cid, fmt.Sprintf("新签发 %d 份", issued), "medium")
	respondJSON(w, http.StatusOK, map[string]int{"issued": issued, "skipped": skipped})
}

// handleRevokeCertificateP3 POST /contests/{cid}/certificates/{code}/revoke {reason, reissue}
func (s *Server) handleRevokeCertificateP3(w http.ResponseWriter, r *http.Request) {
	cid, code := r.PathValue("cid"), r.PathValue("code")
	var req struct {
		Reason  string `json:"reason"`
		Reissue bool   `json:"reissue"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.Reason) == "" {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "作废证书必须填写原因"})
		return
	}
	var p certPair
	var st string
	if s.Store.DB.QueryRow(`SELECT award_id, team_id, citation, team_name, org_name, COALESCE(status,'valid') FROM certificates WHERE contest_id = ? AND code = ?`, cid, code).Scan(&p.AwardID, &p.TeamID, &p.Citation, &p.TeamName, &p.OrgName, &st) != nil {
		respondJSON(w, http.StatusNotFound, map[string]string{"error": "证书不存在"})
		return
	}
	if st == "revoked" {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "证书已作废"})
		return
	}
	_, _ = s.Store.DB.Exec(`UPDATE certificates SET status = 'revoked', revoke_reason = ? WHERE contest_id = ? AND code = ?`, strings.TrimSpace(req.Reason), cid, code)
	newCode := ""
	if req.Reissue {
		_ = s.Store.DB.QueryRow(`SELECT award_tier FROM awards WHERE contest_id = ? AND id = ?`, cid, p.AwardID).Scan(&p.Tier)
		c, err := s.issueOne(cid, s.loadCertConfig(cid), p, map[string]int{})
		if err != nil {
			respondJSON(w, http.StatusInternalServerError, map[string]string{"error": "已作废，但重新签发失败：" + err.Error()})
			return
		}
		newCode = c
		_, _ = s.Store.DB.Exec(`UPDATE certificates SET replaced_by = ? WHERE contest_id = ? AND code = ?`, newCode, cid, code)
	}
	s.auditFromReq(r, cid, "作废电子证书", "certificate", code, strings.TrimSpace(req.Reason)+map[bool]string{true: "，重新签发 " + newCode, false: ""}[newCode != ""], "high")
	respondJSON(w, http.StatusOK, map[string]string{"code": code, "status": "revoked", "replaced_by": newCode})
}

// handleCertList GET /contests/{cid}/certificates
func (s *Server) handleCertList(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	rows, err := s.Store.DB.Query(`SELECT c.code, c.award_id, COALESCE(a.award_tier,''), c.team_id, c.citation, c.team_name, c.org_name, COALESCE(c.status,'valid'), COALESCE(c.revoke_reason,''),
			COALESCE(c.replaced_by,''), COALESCE(c.verify_count,0), c.issued_at
		FROM certificates c LEFT JOIN awards a ON a.contest_id = c.contest_id AND a.id = c.award_id
		WHERE c.contest_id = ? ORDER BY c.issued_at DESC, c.code`, cid)
	out := []map[string]interface{}{}
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var code, aid, tier, tid, cit, tn, on, st, rr, rb, at string
			var vc int
			if rows.Scan(&code, &aid, &tier, &tid, &cit, &tn, &on, &st, &rr, &rb, &vc, &at) == nil {
				out = append(out, map[string]interface{}{"code": code, "award_id": aid, "tier": tier, "team_id": tid, "citation": cit, "team_name": tn, "org_name": on,
					"status": st, "revoke_reason": rr, "replaced_by": rb, "verify_count": vc, "issued_at": at})
			}
		}
	}
	respondJSON(w, http.StatusOK, out)
}

func (s *Server) certPDFBytes(cid, code string) ([]byte, error) {
	var path string
	if err := s.Store.DB.QueryRow(`SELECT pdf_path FROM certificates WHERE contest_id = ? AND code = ?`, cid, code).Scan(&path); err != nil {
		return nil, err
	}
	return os.ReadFile(path)
}

// handleCertPDF GET /contests/{cid}/certificates/{code}/pdf
func (s *Server) handleCertPDF(w http.ResponseWriter, r *http.Request) {
	cid, code := r.PathValue("cid"), r.PathValue("code")
	b, err := s.certPDFBytes(cid, code)
	if err != nil {
		respondJSON(w, http.StatusNotFound, map[string]string{"error": "证书文件不存在"})
		return
	}
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s.pdf"`, safeSegment(code)))
	_, _ = w.Write(b)
}

// handleCertZip GET /contests/{cid}/certificates/zip?codes=a,b —— 不传 codes 时打包全部有效证书。
func (s *Server) handleCertZip(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	codes := []string{}
	if q := strings.TrimSpace(r.URL.Query().Get("codes")); q != "" {
		codes = strings.Split(q, ",")
	} else if rows, err := s.Store.DB.Query(`SELECT code FROM certificates WHERE contest_id = ? AND COALESCE(status,'valid') = 'valid' ORDER BY code`, cid); err == nil {
		for rows.Next() {
			var c string
			if rows.Scan(&c) == nil {
				codes = append(codes, c)
			}
		}
		rows.Close()
	}
	if len(codes) == 0 {
		respondJSON(w, http.StatusNotFound, map[string]string{"error": "没有可下载的证书"})
		return
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	n := 0
	for _, c := range codes {
		b, err := s.certPDFBytes(cid, strings.TrimSpace(c))
		if err != nil {
			continue
		}
		f, _ := zw.Create(safeSegment(strings.TrimSpace(c)) + ".pdf")
		_, _ = f.Write(b)
		n++
	}
	_ = zw.Close()
	s.auditFromReq(r, cid, "下载证书", "certificate", cid, fmt.Sprintf("%d 份", n), "low")
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="certificates.zip"`)
	_, _ = w.Write(buf.Bytes())
}
