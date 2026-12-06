package award

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/jung-kurt/gofpdf"
	"xcpc-hub/server/internal/cds"
	"xcpc-hub/server/internal/pdfutil"
	"xcpc-hub/server/internal/scan"
	"xcpc-hub/server/internal/storage"
)

type RuleSpec struct {
	Scheme             string  `json:"scheme"`               // "MEDAL" (金银铜) or "PRIZE" (一二三等奖+优胜奖)
	UsePercentage      bool    `json:"use_percentage"`       // true = ratio of effective teams, false = fixed counts
	Tier1Quota         float64 `json:"tier1_quota"`          // e.g. 0.10 (10%) or 10
	Tier2Quota         float64 `json:"tier2_quota"`          // e.g. 0.20 (20%) or 20
	Tier3Quota         float64 `json:"tier3_quota"`          // e.g. 0.30 (30%) or 30
	HonorableQuota     float64 `json:"honorable_quota"`      // e.g. 0.10 or 0
	MaxTeamsPerOrg     int     `json:"max_teams_per_org"`    // 0 = unlimited; >0 = school deduplication cap per main award
	RequireAtLeast1AC  bool    `json:"require_at_least_1ac"` // require >= 1 solved problem to win medal/prize
	IncludeSpecial     bool    `json:"include_special"`      // First Blood, Best Girl Team, Tenacity (Last AC)
	TeamsPerSlide      int     `json:"teams_per_slide"`      // ceremony pagination batch size (e.g. 6 or 8)
	ResolverVisualMode string  `json:"resolver_visual_mode"` // ORG_LOGO | TEAM_AVATAR | SITE_PHOTO | BADGE_AND_PHOTO
}

type Service struct {
	Store   *storage.Store
	CDS     *cds.Engine
	Signer  *scan.Signer
	DataDir string
}

func NewService(store *storage.Store, cdsEng *cds.Engine, signer *scan.Signer, dataDir string) *Service {
	return &Service{Store: store, CDS: cdsEng, Signer: signer, DataDir: dataDir}
}

func DefaultRuleSpec() RuleSpec {
	return RuleSpec{
		Scheme:             "PRIZE",
		UsePercentage:      true,
		Tier1Quota:         0.10,
		Tier2Quota:         0.20,
		Tier3Quota:         0.30,
		HonorableQuota:     0.10,
		MaxTeamsPerOrg:     0,
		RequireAtLeast1AC:  true,
		IncludeSpecial:     true,
		TeamsPerSlide:      6,
		ResolverVisualMode: "BADGE_AND_PHOTO",
	}
}

// ComputeAndPersistAwards evaluates final unfrozen standings, applies domestic XCPC rules (star/disq filter, school cap, special awards), and writes to CLICS /awards.
func (s *Service) ComputeAndPersistAwards(contestID string, rule RuleSpec) ([]map[string]interface{}, error) {
	if rule.ResolverVisualMode != "" {
		_, _ = s.Store.DB.Exec(`UPDATE contests SET resolver_visual_mode=? WHERE id=?`, rule.ResolverVisualMode, contestID)
	}
	sb, err := s.CDS.ComputeScoreboard(contestID, true)
	if err != nil {
		return nil, err
	}
	rows, _ := sb["rows"].([]cds.ScoreboardRow)

	type teamInfo struct {
		ID, Name, OrgID, OrgName, Coach string
		IsStar, IsGirl, IsFresh, Disq   bool
	}
	tMap := map[string]teamInfo{}
	tRows, err := s.Store.DB.Query(`
		SELECT t.id, t.name, t.org_id, COALESCE(o.name, ''), t.coach_name, t.is_star, t.is_girl_team, t.is_freshman,
		       CASE WHEN t.disqualified=1 OR COALESCE(t.verdict_status,'')='no_award' THEN 1 ELSE 0 END
		FROM teams t LEFT JOIN organizations o ON o.contest_id=t.contest_id AND o.id=t.org_id
		WHERE t.contest_id=?
	`, contestID)
	if err == nil {
		for tRows.Next() {
			var ti teamInfo
			var st, gl, fr, dq int
			if tRows.Scan(&ti.ID, &ti.Name, &ti.OrgID, &ti.OrgName, &ti.Coach, &st, &gl, &fr, &dq) == nil {
				ti.IsStar = st == 1
				ti.IsGirl = gl == 1
				ti.IsFresh = fr == 1
				ti.Disq = dq == 1
				tMap[ti.ID] = ti
			}
		}
		tRows.Close()
	}

	// Count eligible official teams
	var eligible []cds.ScoreboardRow
	for _, r := range rows {
		ti := tMap[r.TeamID]
		if ti.IsStar || ti.Disq {
			continue
		}
		solved, _ := r.Score["num_solved"].(int)
		if rule.RequireAtLeast1AC && solved <= 0 {
			continue
		}
		eligible = append(eligible, r)
	}

	nTotal := float64(len(eligible))
	calcCnt := func(q float64) int {
		if q <= 0 {
			return 0
		}
		if rule.UsePercentage {
			return int(math.Ceil(nTotal * q))
		}
		return int(q)
	}
	c1 := calcCnt(rule.Tier1Quota)
	c2 := calcCnt(rule.Tier2Quota)
	c3 := calcCnt(rule.Tier3Quota)
	c4 := calcCnt(rule.HonorableQuota)

	orgWonCount := map[string]int{}
	var tier1IDs, tier2IDs, tier3IDs, honIDs []string
	var bestGirlTeamID, bestFreshmanTeamID string

	for _, r := range eligible {
		ti := tMap[r.TeamID]
		if bestGirlTeamID == "" && ti.IsGirl {
			bestGirlTeamID = r.TeamID
		}
		if bestFreshmanTeamID == "" && ti.IsFresh {
			bestFreshmanTeamID = r.TeamID
		}
		orgKey := ti.OrgID
		if orgKey == "" {
			orgKey = ti.ID
		}
		if rule.MaxTeamsPerOrg > 0 && orgWonCount[orgKey] >= rule.MaxTeamsPerOrg {
			continue
		}
		if len(tier1IDs) < c1 {
			tier1IDs = append(tier1IDs, r.TeamID)
			orgWonCount[orgKey]++
		} else if len(tier2IDs) < c2 {
			tier2IDs = append(tier2IDs, r.TeamID)
			orgWonCount[orgKey]++
		} else if len(tier3IDs) < c3 {
			tier3IDs = append(tier3IDs, r.TeamID)
			orgWonCount[orgKey]++
		} else if len(honIDs) < c4 {
			honIDs = append(honIDs, r.TeamID)
		}
	}

	type awardRow struct {
		ID, Citation, Tier, Mode string
		Order                    int
		TeamIDs                  []string
	}
	var generated []awardRow
	if rule.Scheme == "MEDAL" {
		generated = append(generated,
			awardRow{"gold-medal", "金牌 (Gold Medal)", "GOLD", "DETAIL", 1, tier1IDs},
			awardRow{"silver-medal", "银牌 (Silver Medal)", "SILVER", "DETAIL", 2, tier2IDs},
			awardRow{"bronze-medal", "铜牌 (Bronze Medal)", "BRONZE", "DETAIL", 3, tier3IDs},
		)
	} else {
		generated = append(generated,
			awardRow{"honors-first", "一等奖", "FIRST_PRIZE", "DETAIL", 1, tier1IDs},
			awardRow{"honors-second", "二等奖", "SECOND_PRIZE", "DETAIL", 2, tier2IDs},
			awardRow{"honors-third", "三等奖", "THIRD_PRIZE", "DETAIL", 3, tier3IDs},
		)
	}
	if len(honIDs) > 0 {
		generated = append(generated, awardRow{"honors-mention", "优胜奖", "HONORABLE", "LIST", 4, honIDs})
	}
	if len(tier1IDs) > 0 {
		generated = append([]awardRow{{"winner", "全场总冠军", "CHAMPION", "DETAIL", 0, []string{tier1IDs[0]}}}, generated...)
	}

	if rule.IncludeSpecial {
		if bestGirlTeamID != "" {
			generated = append(generated, awardRow{"group-winner-girls", "最佳女队奖", "GROUP_BEST", "DETAIL", 10, []string{bestGirlTeamID}})
		}
		if bestFreshmanTeamID != "" {
			generated = append(generated, awardRow{"group-winner-freshman", "最佳新生队奖", "GROUP_BEST", "DETAIL", 11, []string{bestFreshmanTeamID}})
		}
		// First-to-solve (一血) awards per problem
		fbOrder := 20
		pRows, pErr := s.Store.DB.Query(`SELECT id, label FROM problems WHERE contest_id=? ORDER BY ordinal ASC, label ASC`, contestID)
		if pErr == nil {
			type pMeta struct{ id, label string }
			var probs []pMeta
			for pRows.Next() {
				var pm pMeta
				if pRows.Scan(&pm.id, &pm.label) == nil {
					probs = append(probs, pm)
				}
			}
			pRows.Close()
			for _, pm := range probs {
				var fbTeam string
				_ = s.Store.DB.QueryRow(`
					SELECT s.team_id FROM judgements j
					JOIN submissions s ON s.contest_id=j.contest_id AND s.id=j.submission_id
					JOIN teams t ON t.contest_id=s.contest_id AND t.id=s.team_id
					WHERE j.contest_id=? AND s.problem_id=? AND j.judgement_type_id='AC' AND t.disqualified=0 AND COALESCE(t.verdict_status,'')<>'no_award'
					ORDER BY length(s.contest_time) ASC, s.contest_time ASC LIMIT 1
				`, contestID, pm.id).Scan(&fbTeam)
				if fbTeam != "" {
					generated = append(generated, awardRow{
						ID:       "first-to-solve-" + pm.id,
						Citation: fmt.Sprintf("最快解题奖 (%s 题一血)", pm.label),
						Tier:     "FIRST_BLOOD",
						Mode:     "DETAIL",
						Order:    fbOrder,
						TeamIDs:  []string{fbTeam},
					})
					fbOrder++
				}
			}
		}
		// Tenacity award: latest valid AC submission in the contest
		var lastACTeam string
		_ = s.Store.DB.QueryRow(`
			SELECT s.team_id FROM judgements j
			JOIN submissions s ON s.contest_id=j.contest_id AND s.id=j.submission_id
			JOIN teams t ON t.contest_id=s.contest_id AND t.id=s.team_id
			WHERE j.contest_id=? AND j.judgement_type_id='AC' AND t.disqualified=0 AND COALESCE(t.verdict_status,'')<>'no_award'
			ORDER BY length(s.contest_time) DESC, s.contest_time DESC LIMIT 1
		`, contestID).Scan(&lastACTeam)
		if lastACTeam != "" {
			generated = append(generated, awardRow{"honors-tenacity", "顽强拼搏奖", "TENACITY", "DETAIL", 90, []string{lastACTeam}})
		}
	}

	_, _ = s.Store.DB.Exec(`DELETE FROM awards WHERE contest_id=?`, contestID)
	var out []map[string]interface{}
	for _, a := range generated {
		if a.TeamIDs == nil {
			a.TeamIDs = []string{}
		}
		tidsJSON, _ := json.Marshal(a.TeamIDs)
		_, _ = s.Store.DB.Exec(`
			INSERT INTO awards (id, contest_id, citation, award_tier, display_mode, sort_order, team_ids_json)
			VALUES (?, ?, ?, ?, ?, ?, ?)
		`, a.ID, contestID, a.Citation, a.Tier, a.Mode, a.Order, string(tidsJSON))
		aid := a.ID
		payload := map[string]interface{}{
			"id":           a.ID,
			"citation":     a.Citation,
			"award_tier":   a.Tier,
			"display_mode": strings.ToLower(a.Mode),
			"team_ids":     a.TeamIDs,
		}
		if s.CDS != nil {
			_, _ = s.CDS.AppendEvent(contestID, "awards", &aid, payload, false)
		}
		out = append(out, payload)
	}
	return out, nil
}

// BuildCeremonySlides generates paginated full-screen ceremony presentation pages (supporting badge, avatar, or Photography Center site photo).
func (s *Service) BuildCeremonySlides(contestID string, perSlide int) (map[string]interface{}, error) {
	if perSlide <= 0 {
		perSlide = 6
	}
	var contestName, visualMode string
	_ = s.Store.DB.QueryRow(`SELECT name, resolver_visual_mode FROM contests WHERE id=?`, contestID).Scan(&contestName, &visualMode)

	rows, err := s.Store.DB.Query(`SELECT id, citation, award_tier, team_ids_json FROM awards WHERE contest_id=? ORDER BY sort_order DESC, id`, contestID)
	if err != nil {
		return nil, err
	}
	// 先读完奖项再逐队查询，避免结果集未关闭时再占用连接
	type awardRow struct{ aid, cit, tier, tids string }
	var awardList []awardRow
	for rows.Next() {
		var a awardRow
		if rows.Scan(&a.aid, &a.cit, &a.tier, &a.tids) == nil {
			awardList = append(awardList, a)
		}
	}
	rows.Close()

	var slides []map[string]interface{}
	for _, a := range awardList {
		aid, cit, tier, tidsRaw := a.aid, a.cit, a.tier, a.tids
		var tids []string
		_ = json.Unmarshal([]byte(tidsRaw), &tids)
		if len(tids) == 0 {
			continue
		}

		var enriched []map[string]interface{}
		for _, tid := range tids {
			var tname, oid, oname, logo, coach, avatar, photo, seatCode string
			_ = s.Store.DB.QueryRow(`
				SELECT t.name, t.org_id, COALESCE(o.name, ''), COALESCE(o.logo_url, ''), t.coach_name,
				       t.avatar_url, t.photo_url, COALESCE(st.seat_code, '')
				FROM teams t
				LEFT JOIN organizations o ON o.contest_id=t.contest_id AND o.id=t.org_id
				LEFT JOIN seat_assignments sa ON sa.contest_id=t.contest_id AND sa.team_id=t.id
				LEFT JOIN seats st ON st.id=sa.seat_id
				WHERE t.contest_id=? AND t.id=?
			`, contestID, tid).Scan(&tname, &oid, &oname, &logo, &coach, &avatar, &photo, &seatCode)
			if logo == "" && oid != "" {
				logo = fmt.Sprintf("/api/v1/media/badge/%s/%s.svg", contestID, oid)
			}
			var members []string
			pRows, err := s.Store.DB.Query(`SELECT name FROM persons WHERE contest_id=? AND team_id=? AND role='contestant'`, contestID, tid)
			if err == nil {
				for pRows.Next() {
					var pn string
					if pRows.Scan(&pn) == nil {
						members = append(members, pn)
					}
				}
				pRows.Close()
			}
			enriched = append(enriched, map[string]interface{}{
				"team_id":        tid,
				"team_name":      tname,
				"organization":   oname,
				"org_logo_url":   logo,
				"avatar_url":     avatar,
				"site_photo_url": photo,
				"coach_name":     coach,
				"members":        members,
				"seat_code":      seatCode,
			})
		}

		totalBatches := (len(enriched) + perSlide - 1) / perSlide
		for b := 0; b < totalBatches; b++ {
			end := (b + 1) * perSlide
			if end > len(enriched) {
				end = len(enriched)
			}
			slides = append(slides, map[string]interface{}{
				"award_id":    aid,
				"citation":    cit,
				"award_tier":  tier,
				"batch_index": b + 1,
				"batch_total": totalBatches,
				"teams":       enriched[b*perSlide : end],
			})
		}
	}

	return map[string]interface{}{
		"contest_id":           contestID,
		"contest_name":         contestName,
		"resolver_visual_mode": visualMode,
		"slides":               slides,
	}, nil
}

// ManualAwardItem allows organizers to manually fine-tune award team lists and persist back to CLICS /awards.
type ManualAwardItem struct {
	ID          string   `json:"id"`
	Citation    string   `json:"citation"`
	AwardTier   string   `json:"award_tier"`
	DisplayMode string   `json:"display_mode"`
	SortOrder   int      `json:"sort_order"`
	TeamIDs     []string `json:"team_ids"`
}

func (s *Service) SaveManualAwards(contestID string, items []ManualAwardItem) ([]map[string]interface{}, error) {
	_, _ = s.Store.DB.Exec(`DELETE FROM awards WHERE contest_id=?`, contestID)
	var out []map[string]interface{}
	for idx, a := range items {
		if a.TeamIDs == nil {
			a.TeamIDs = []string{}
		}
		if a.DisplayMode == "" {
			a.DisplayMode = "DETAIL"
		}
		if a.SortOrder == 0 {
			a.SortOrder = idx + 1
		}
		tidsJSON, _ := json.Marshal(a.TeamIDs)
		_, _ = s.Store.DB.Exec(`
			INSERT INTO awards (id, contest_id, citation, award_tier, display_mode, sort_order, team_ids_json)
			VALUES (?, ?, ?, ?, ?, ?, ?)
		`, a.ID, contestID, a.Citation, a.AwardTier, a.DisplayMode, a.SortOrder, string(tidsJSON))
		aid := a.ID
		payload := map[string]interface{}{
			"id":           a.ID,
			"citation":     a.Citation,
			"award_tier":   a.AwardTier,
			"display_mode": strings.ToLower(a.DisplayMode),
			"team_ids":     a.TeamIDs,
		}
		if s.CDS != nil {
			_, _ = s.CDS.AppendEvent(contestID, "awards", &aid, payload, false)
		}
		out = append(out, payload)
	}
	return out, nil
}

// IssueCertificates generates verifiable AWD QR-coded UTF-8 CJK PDF certificates for all award-winning teams.
func (s *Service) IssueCertificates(contestID string) (int, error) {
	var contestName string
	_ = s.Store.DB.QueryRow(`SELECT name FROM contests WHERE id=?`, contestID).Scan(&contestName)
	if contestName == "" {
		contestName = contestID
	}

	rows, err := s.Store.DB.Query(`SELECT id, citation, team_ids_json FROM awards WHERE contest_id=? ORDER BY sort_order ASC`, contestID)
	if err != nil {
		return 0, err
	}
	defer rows.Close()

	certDir := filepath.Join(s.DataDir, "pdfs", "certs", contestID)
	_ = os.MkdirAll(certDir, 0755)

	type awdPair struct{ aid, cit, tid string }
	var pairs []awdPair
	for rows.Next() {
		var aid, cit, tidsRaw string
		if rows.Scan(&aid, &cit, &tidsRaw) == nil {
			var tids []string
			_ = json.Unmarshal([]byte(tidsRaw), &tids)
			for _, tid := range tids {
				pairs = append(pairs, awdPair{aid, cit, tid})
			}
		}
	}

	issued := 0
	now := time.Now().Format(time.RFC3339)
	for _, p := range pairs {
		var tname, oname, coach string
		_ = s.Store.DB.QueryRow(`
			SELECT t.name, COALESCE(o.name, ''), t.coach_name
			FROM teams t LEFT JOIN organizations o ON o.contest_id=t.contest_id AND o.id=t.org_id
			WHERE t.contest_id=? AND t.id=?
		`, contestID, p.tid).Scan(&tname, &oname, &coach)

		var memberNames []string
		pRows, pErr := s.Store.DB.Query(`SELECT name FROM persons WHERE contest_id=? AND team_id=? AND role='contestant' ORDER BY id ASC`, contestID, p.tid)
		if pErr == nil {
			for pRows.Next() {
				var pn string
				if pRows.Scan(&pn) == nil && pn != "" {
					memberNames = append(memberNames, pn)
				}
			}
			pRows.Close()
		}
		membersText := strings.Join(memberNames, "、")
		if membersText == "" {
			membersText = tname
		}

		code := fmt.Sprintf("CERT-%s-%s", strings.ToUpper(contestID[maxInt(0, len(contestID)-4):]), strings.ToUpper(shortHex()))
		scanCode := s.Signer.Generate(scan.TypeAwardCert, contestID, code)
		pdfPath := filepath.Join(certDir, code+".pdf")

		if pdfBytes, err := renderCertificatePDF(code, contestName, p.cit, p.tid, tname, oname, membersText, coach, scanCode); err == nil {
			_ = os.WriteFile(pdfPath, pdfBytes, 0644)
		}

		_, err := s.Store.DB.Exec(`
			INSERT OR REPLACE INTO certificates (code, contest_id, award_id, team_id, citation, team_name, org_name, members_text, coach_name, scan_code, pdf_path, issued_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		`, code, contestID, p.aid, p.tid, p.cit, tname, oname, membersText, coach, scanCode, pdfPath, now)
		if err == nil {
			issued++
		}
	}
	return issued, nil
}

func renderCertificatePDF(certCode, contestName, citation, teamID, teamName, orgName, membersText, coachName, scanCode string) ([]byte, error) {
	pdf := gofpdf.New("L", "mm", "A4", "")
	pdf.AddPage()
	fontFam, hasCJK := pdfutil.BindCJKFont(pdf)

	pdf.SetDrawColor(180, 140, 50)
	pdf.SetLineWidth(1.8)
	pdf.Rect(10, 10, 277, 190, "D")
	pdf.SetLineWidth(0.5)
	pdf.Rect(14, 14, 269, 182, "D")

	pdf.SetTextColor(146, 64, 14)
	pdf.SetFont(fontFam, "B", 30)
	pdf.SetXY(20, 24)
	if hasCJK {
		pdf.CellFormat(257, 15, "获 奖 证 书", "", 1, "C", false, 0, "")
	} else {
		pdf.CellFormat(257, 15, "CERTIFICATE OF ACHIEVEMENT", "", 1, "C", false, 0, "")
	}

	pdf.SetTextColor(30, 41, 59)
	pdf.SetFont(fontFam, "B", 16)
	pdf.SetXY(20, 46)
	if hasCJK {
		pdf.CellFormat(257, 10, contestName, "", 1, "C", false, 0, "")
	} else {
		pdf.CellFormat(257, 10, toASCII(contestName), "", 1, "C", false, 0, "")
	}

	pdf.SetTextColor(185, 28, 28)
	pdf.SetFont(fontFam, "B", 26)
	pdf.SetXY(20, 68)
	if hasCJK {
		pdf.CellFormat(257, 14, citation, "", 1, "C", false, 0, "")
	} else {
		pdf.CellFormat(257, 14, toASCII(citation), "", 1, "C", false, 0, "")
	}

	pdf.SetTextColor(15, 23, 42)
	pdf.SetFont(fontFam, "B", 18)
	pdf.SetXY(20, 92)
	if hasCJK {
		line := teamName
		if orgName != "" {
			line = orgName + " · " + teamName
		}
		pdf.CellFormat(257, 11, line, "", 1, "C", false, 0, "")
	} else {
		pdf.CellFormat(257, 11, fmt.Sprintf("TEAM: %s (%s)", toASCII(teamName), teamID), "", 1, "C", false, 0, "")
	}

	pdf.SetFont(fontFam, "", 13)
	pdf.SetXY(20, 110)
	if hasCJK {
		pdf.CellFormat(257, 9, "参赛队员: "+membersText, "", 1, "C", false, 0, "")
		if coachName != "" {
			pdf.SetXY(20, 121)
			pdf.CellFormat(257, 9, "指导教师: "+coachName, "", 1, "C", false, 0, "")
		}
	}

	pdf.SetTextColor(71, 85, 105)
	pdf.SetFont(fontFam, "", 10)
	pdf.SetXY(24, 160)
	pdf.CellFormat(190, 7, "证书编号 / Serial: "+certCode, "", 1, "L", false, 0, "")
	pdf.SetXY(24, 168)
	pdf.CellFormat(190, 7, "防伪核验码 / Verify QR: "+scanCode, "", 1, "L", false, 0, "")

	if qrBytes, err := scan.RenderQRPNG(scanCode, 220); err == nil {
		opt := gofpdf.ImageOptions{ImageType: "PNG", ReadDpi: true}
		pdf.RegisterImageOptionsReader("awd_qr", opt, bytes.NewReader(qrBytes))
		pdf.ImageOptions("awd_qr", 238, 145, 36, 36, false, opt, 0, "")
	}

	var buf bytes.Buffer
	if err := pdf.Output(&buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func toASCII(s string) string {
	var out strings.Builder
	for _, r := range s {
		if r >= 32 && r <= 126 {
			out.WriteRune(r)
		}
	}
	res := strings.TrimSpace(out.String())
	if res == "" {
		return "HONOR"
	}
	return res
}

func shortHex() string {
	b := make([]byte, 3)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
