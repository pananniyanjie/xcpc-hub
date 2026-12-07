package logistics

import (
	"bytes"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/jung-kurt/gofpdf"
	"xcpc-hub/server/internal/bus"
	"xcpc-hub/server/internal/cds"
	"xcpc-hub/server/internal/control"
	"xcpc-hub/server/internal/pdfutil"
	"xcpc-hub/server/internal/printtpl"
	"xcpc-hub/server/internal/scan"
	"xcpc-hub/server/internal/storage"
)

type DefaultReceiptTemplate struct {
	HeaderTitle    string `json:"header_title"`
	SubTitle       string `json:"sub_title"`
	PaperWidthMM   int    `json:"paper_width_mm"`
	SeatFontScale  int    `json:"seat_font_scale"`
	ShowOrgAndTeam bool   `json:"show_org_and_team"`
	ShowFirstBlood bool   `json:"show_first_blood"`
	ShowQRCode     bool   `json:"show_qrcode"`
	ShowBarcode    bool   `json:"show_barcode"`
	FooterText     string `json:"footer_text"`
}

type Service struct {
	Store   *storage.Store
	Bus     *bus.EventBus
	CDS     *cds.Engine
	CtrlHub *control.Hub
	Signer  *scan.Signer
	DataDir string
}

func NewService(store *storage.Store, evBus *bus.EventBus, cdsEng *cds.Engine, ctrlHub *control.Hub, signer *scan.Signer, dataDir string) *Service {
	svc := &Service{
		Store:   store,
		Bus:     evBus,
		CDS:     cdsEng,
		CtrlHub: ctrlHub,
		Signer:  signer,
		DataDir: dataDir,
	}
	if cdsEng != nil {
		cdsEng.OnAC = svc.HandleFirstSolveAC
	}
	return svc
}

func DefaultTemplate() DefaultReceiptTemplate {
	return DefaultReceiptTemplate{
		HeaderTitle:    "XCPC 气球派发单",
		SubTitle:       "请核对机房与座位号准确派送",
		PaperWidthMM:   58,
		SeatFontScale:  2,
		ShowOrgAndTeam: true,
		ShowFirstBlood: true,
		ShowQRCode:     true,
		ShowBarcode:    true,
		FooterText:     "扫码即可核销送达 / 卡纸重打 / 寻座导航",
	}
}

// HandleFirstSolveAC is invoked atomically whenever an AC judgement arrives on the CDS engine.
func (s *Service) HandleFirstSolveAC(contestID, submissionID, teamID, problemID string, isFirstBlood bool) {
	// Respect participation_way & balloon_config scope/issuer (Doc 14 §B.2 & §D.2.2, F-GP-01, F-CL-09)
	var pWay, balCfgRaw string
	_ = s.Store.DB.QueryRow(`SELECT COALESCE(participation_way,'offline') FROM teams WHERE contest_id=? AND id=?`, contestID, teamID).Scan(&pWay)
	_ = s.Store.DB.QueryRow(`SELECT COALESCE(balloon_config,'{}') FROM contests WHERE id=?`, contestID).Scan(&balCfgRaw)
	var balCfg struct {
		IncludeOnline bool   `json:"include_online"`
		Issuer        string `json:"issuer"` // local | xcpc-tools
	}
	_ = json.Unmarshal([]byte(balCfgRaw), &balCfg)
	if pWay == "online" && !balCfg.IncludeOnline {
		return
	}
	if balCfg.Issuer == "xcpc-tools" {
		return
	}

	var probLabel, rgb, colorName string
	err := s.Store.DB.QueryRow(`SELECT label, rgb, color_name FROM problems WHERE contest_id=? AND id=?`,
		contestID, problemID).Scan(&probLabel, &rgb, &colorName)
	if err != nil {
		probLabel = problemID
		rgb = "#3B82F6"
		colorName = "蓝色"
	}

	var roomID, roomName, seatCode string
	_ = s.Store.DB.QueryRow(`
		SELECT COALESCE(r.id, ''), COALESCE(r.name, ''), COALESCE(st.seat_code, '')
		FROM seat_assignments sa
		JOIN seats st ON st.id = sa.seat_id
		JOIN rooms r ON r.id = st.room_id
		WHERE sa.contest_id = ? AND sa.team_id = ?
	`, contestID, teamID).Scan(&roomID, &roomName, &seatCode)

	taskID := randID("bal")
	scanCode := s.Signer.Generate(scan.TypeBalloon, contestID, taskID)
	fbInt := 0
	if isFirstBlood {
		fbInt = 1
	}
	now := time.Now().Format(time.RFC3339)

	res, err := s.Store.DB.Exec(`
		INSERT OR IGNORE INTO balloon_tasks
		(id, contest_id, submission_id, team_id, problem_id, problem_label, rgb, color_name, room_id, room_name, seat_code, is_first_blood, status, scan_code, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 'PENDING', ?, ?)
	`, taskID, contestID, submissionID, teamID, problemID, probLabel, rgb, colorName, roomID, roomName, seatCode, fbInt, scanCode, now)
	if err != nil {
		return
	}
	affected, _ := res.RowsAffected()
	if affected == 0 {
		return // Team already solved this problem earlier; idempotent ignore
	}

	// Check if printing is currently paused globally or for this room
	var contestPaused, roomPaused int
	_ = s.Store.DB.QueryRow(`SELECT balloon_print_paused FROM contests WHERE id=?`, contestID).Scan(&contestPaused)
	if roomID != "" {
		_ = s.Store.DB.QueryRow(`SELECT print_paused FROM rooms WHERE id=?`, roomID).Scan(&roomPaused)
	}

	taskPayload := s.GetBalloonTaskDetail(taskID)
	s.Bus.PublishSystem(bus.SystemEvent{ContestID: contestID, Topic: "balloon", Payload: taskPayload})

	if contestPaused == 0 && roomPaused == 0 && s.CtrlHub != nil {
		scope := control.Scope{Type: "TYPE", Target: "balloon_printer"}
		if roomID != "" {
			scope = control.Scope{Type: "ROOM", Target: roomID}
		}
		s.CtrlHub.DispatchCommand(contestID, scope, "PRINT_BALLOON_TICKET", taskPayload, "balloon_engine")
	}
}

// MarkBalloonPrinted handles receipt print confirmation, honoring MANUAL_SIGN vs AUTO_SIGN_ON_PRINT!
func (s *Service) MarkBalloonPrinted(taskID string) error {
	var contestID, curStatus string
	err := s.Store.DB.QueryRow(`SELECT contest_id, status FROM balloon_tasks WHERE id=?`, taskID).Scan(&contestID, &curStatus)
	if err != nil {
		return err
	}
	var signoffMode string
	_ = s.Store.DB.QueryRow(`SELECT balloon_signoff_mode FROM contests WHERE id=?`, contestID).Scan(&signoffMode)

	now := time.Now().Format(time.RFC3339)
	if signoffMode == "AUTO_SIGN_ON_PRINT" {
		_, err = s.Store.DB.Exec(`
			UPDATE balloon_tasks SET status='DELIVERED', printed_at=COALESCE(printed_at, ?), delivered_at=COALESCE(delivered_at, ?)
			WHERE id=?
		`, now, now, taskID)
	} else if curStatus == "PENDING" {
		_, err = s.Store.DB.Exec(`UPDATE balloon_tasks SET status='PRINTED', printed_at=? WHERE id=?`, now, taskID)
	} else if curStatus == "CLAIMED" {
		// 打印前就被领取/改派的任务：只补记打印时间，保持“派送中”
		_, err = s.Store.DB.Exec(`UPDATE balloon_tasks SET printed_at=COALESCE(printed_at, ?) WHERE id=?`, now, taskID)
	}
	s.Bus.PublishSystem(bus.SystemEvent{ContestID: contestID, Topic: "balloon", Payload: s.GetBalloonTaskDetail(taskID)})
	return err
}

func (s *Service) MarkBalloonDelivered(taskID, riderID string) error {
	var contestID string
	if err := s.Store.DB.QueryRow(`SELECT contest_id FROM balloon_tasks WHERE id=?`, taskID).Scan(&contestID); err != nil {
		return err
	}
	now := time.Now().Format(time.RFC3339)
	// 不改写领取人（rider_id），确认送达的人另记 delivered_by：撤销送达时才能正确退回原状态
	res, err := s.Store.DB.Exec(`
		UPDATE balloon_tasks SET status='DELIVERED', delivered_by=?, delivered_at=?
		WHERE id=? AND status != 'DELIVERED'
	`, riderID, now, taskID)
	if err == nil {
		if n, _ := res.RowsAffected(); n == 0 {
			return errors.New("该气球已送达")
		}
	}
	s.Bus.PublishSystem(bus.SystemEvent{ContestID: contestID, Topic: "balloon", Payload: s.GetBalloonTaskDetail(taskID)})
	return err
}

func (s *Service) ReprintBalloonTicket(taskID string) (map[string]interface{}, error) {
	_, err := s.Store.DB.Exec(`UPDATE balloon_tasks SET reprint_count = reprint_count + 1 WHERE id = ?`, taskID)
	if err != nil {
		return nil, err
	}
	detail := s.GetBalloonTaskDetail(taskID)
	if detail == nil {
		return nil, errors.New("balloon task not found")
	}
	detail["is_reprint"] = true
	cid, _ := detail["contest_id"].(string)
	roomID, _ := detail["room_id"].(string)
	if s.CtrlHub != nil {
		scope := control.Scope{Type: "TYPE", Target: "balloon_printer"}
		if roomID != "" {
			scope = control.Scope{Type: "ROOM", Target: roomID}
		}
		s.CtrlHub.DispatchCommand(cid, scope, "PRINT_BALLOON_TICKET", detail, "reprint")
	}
	return detail, nil
}

// SetBalloonPrintPaused toggles Start/Pause printing; when resumed, flushes queued PENDING tasks in order!
func (s *Service) SetBalloonPrintPaused(contestID, roomID string, paused bool) (int, error) {
	pInt := 0
	if paused {
		pInt = 1
	}
	if roomID != "" {
		_, err := s.Store.DB.Exec(`UPDATE rooms SET print_paused=? WHERE id=?`, pInt, roomID)
		if err != nil {
			return 0, err
		}
	} else {
		_, err := s.Store.DB.Exec(`UPDATE contests SET balloon_print_paused=? WHERE id=?`, pInt, contestID)
		if err != nil {
			return 0, err
		}
	}

	flushed := 0
	if !paused && s.CtrlHub != nil {
		rows, err := s.Store.DB.Query(`SELECT id, room_id FROM balloon_tasks WHERE contest_id=? AND printed_at IS NULL AND status IN ('PENDING','CLAIMED') ORDER BY created_at ASC`, contestID)
		if err == nil {
			var ids []struct{ id, room string }
			for rows.Next() {
				var tid, r string
				if rows.Scan(&tid, &r) == nil {
					if roomID == "" || roomID == r {
						ids = append(ids, struct{ id, room string }{tid, r})
					}
				}
			}
			rows.Close()
			for _, item := range ids {
				scope := control.Scope{Type: "TYPE", Target: "balloon_printer"}
				if item.room != "" {
					scope = control.Scope{Type: "ROOM", Target: item.room}
				}
				s.CtrlHub.DispatchCommand(contestID, scope, "PRINT_BALLOON_TICKET", s.GetBalloonTaskDetail(item.id), "resume_flush")
				flushed++
			}
		}
	}
	return flushed, nil
}

func (s *Service) SaveReceiptTemplate(contestID string, paperWidth int, tplJSON json.RawMessage) error {
	id := "tpl_" + contestID
	now := time.Now().Format(time.RFC3339)
	_, err := s.Store.DB.Exec(`
		INSERT INTO receipt_templates (id, contest_id, name, paper_width_mm, template_json, updated_at)
		VALUES (?, ?, '默认气球小票模板', ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET paper_width_mm=excluded.paper_width_mm, template_json=excluded.template_json, updated_at=excluded.updated_at
	`, id, contestID, paperWidth, string(tplJSON), now)
	if err == nil && s.CtrlHub != nil {
		s.CtrlHub.DispatchCommand(contestID, control.Scope{Type: "TYPE", Target: "balloon_printer"},
			"UPDATE_RECEIPT_TEMPLATE", tplJSON, "template_editor")
	}
	return err
}

func (s *Service) GetReceiptTemplate(contestID string) json.RawMessage {
	var raw string
	err := s.Store.DB.QueryRow(`SELECT template_json FROM receipt_templates WHERE contest_id=? LIMIT 1`, contestID).Scan(&raw)
	if err != nil || raw == "" {
		b, _ := json.Marshal(DefaultTemplate())
		return b
	}
	return json.RawMessage(raw)
}

func (s *Service) GetBalloonTaskDetail(taskID string) map[string]interface{} {
	var id, cid, subID, tid, pid, plabel, rgb, cname, rid, rname, scode, status, rider, scanCode, cat, failReason string
	var fb, reprints int
	var pat, dat sql.NullString
	err := s.Store.DB.QueryRow(`
		SELECT id, contest_id, submission_id, team_id, problem_id, problem_label, rgb, color_name,
		       room_id, room_name, seat_code, is_first_blood, status, CASE WHEN status = 'DELIVERED' AND rider_id = '' THEN COALESCE(delivered_by,'') ELSE rider_id END, reprint_count, scan_code,
		       created_at, printed_at, delivered_at, COALESCE(fail_reason,'')
		FROM balloon_tasks WHERE id=?
	`, taskID).Scan(&id, &cid, &subID, &tid, &pid, &plabel, &rgb, &cname, &rid, &rname, &scode, &fb, &status, &rider, &reprints, &scanCode, &cat, &pat, &dat, &failReason)
	if err != nil {
		return nil
	}
	var teamName, orgName string
	_ = s.Store.DB.QueryRow(`
		SELECT t.name, COALESCE(o.name, '')
		FROM teams t LEFT JOIN organizations o ON o.contest_id=t.contest_id AND o.id=t.org_id
		WHERE t.contest_id=? AND t.id=?
	`, cid, tid).Scan(&teamName, &orgName)

	return map[string]interface{}{
		"id":             id,
		"contest_id":     cid,
		"submission_id":  subID,
		"team_id":        tid,
		"team_name":      teamName,
		"organization":   orgName,
		"problem_id":     pid,
		"problem_label":  plabel,
		"rgb":            rgb,
		"color_name":     cname,
		"room_id":        rid,
		"room_name":      rname,
		"seat_code":      scode,
		"is_first_blood": fb == 1,
		"status":         status,
		"rider_id":       rider,
		"reprint_count":  reprints,
		"is_reprint":     reprints > 0,
		"scan_code":      scanCode,
		"created_at":     cat,
		"printed_at":     pat.String,
		"delivered_at":   dat.String,
		"fail_reason":    failReason,
	}
}

// SubmitCodePrint enforces rate limits, generates a cover+numbered-code PDF with PRT QR code, and routes to room laser printer.
func (s *Service) SubmitCodePrint(contestID, teamID, filename, language, sourceCode string) (map[string]interface{}, error) {
	if strings.TrimSpace(sourceCode) == "" {
		return nil, errors.New("source code is empty")
	}
	var maxPages, cooldownSec int
	var cfgRaw string
	_ = s.Store.DB.QueryRow(`SELECT code_print_max_pages, code_print_cooldown_sec, COALESCE(print_config,'') FROM contests WHERE id=?`,
		contestID).Scan(&maxPages, &cooldownSec, &cfgRaw)
	// 控制台“代码打印 → 规则设置”保存在 print_config；旧字段作为兜底
	cfg := struct {
		MaxTeamPages   int   `json:"max_team_pages"`
		MaxSinglePages int   `json:"max_single_pages"`
		CoverPage      *bool `json:"cover_page"`
		CooldownSec    int   `json:"cooldown_sec"`
	}{}
	_ = json.Unmarshal([]byte(cfgRaw), &cfg)
	if cfg.MaxTeamPages > 0 {
		maxPages = cfg.MaxTeamPages
	}
	if cfg.CooldownSec > 0 {
		cooldownSec = cfg.CooldownSec
	}
	withCover := cfg.CoverPage == nil || *cfg.CoverPage
	if maxPages <= 0 {
		maxPages = 50
	}

	lines := strings.Split(sourceCode, "\n")
	estPages := (len(lines) + 49) / 50
	if estPages < 1 {
		estPages = 1
	}

	var usedPages int
	var lastCreated sql.NullString
	_ = s.Store.DB.QueryRow(`
		SELECT COALESCE(SUM(page_count), 0), MAX(created_at)
		FROM print_jobs WHERE contest_id=? AND team_id=? AND status != 'REJECTED'
	`, contestID, teamID).Scan(&usedPages, &lastCreated)

	if cfg.MaxSinglePages > 0 && estPages > cfg.MaxSinglePages {
		return nil, fmt.Errorf("单次打印不能超过 %d 页（本次约 %d 页），请拆分后再提交", cfg.MaxSinglePages, estPages)
	}
	if usedPages+estPages > maxPages {
		return nil, fmt.Errorf("超出单队打印总页数上限 (%d/%d 页)", usedPages, maxPages)
	}
	if lastCreated.Valid && cooldownSec > 0 {
		if tLast, err := time.Parse(time.RFC3339, lastCreated.String); err == nil {
			if time.Since(tLast) < time.Duration(cooldownSec)*time.Second {
				return nil, fmt.Errorf("打印冷却中，请等待 %d 秒后再提交", cooldownSec-int(time.Since(tLast).Seconds()))
			}
		}
	}

	var roomID, roomName, seatCode, teamName string
	_ = s.Store.DB.QueryRow(`
		SELECT COALESCE(r.id, ''), COALESCE(r.name, ''), COALESCE(st.seat_code, 'UNASSIGNED'), t.name
		FROM teams t
		LEFT JOIN seat_assignments sa ON sa.contest_id=t.contest_id AND sa.team_id=t.id
		LEFT JOIN seats st ON st.id=sa.seat_id
		LEFT JOIN rooms r ON r.id=st.room_id
		WHERE t.contest_id=? AND t.id=?
	`, contestID, teamID).Scan(&roomID, &roomName, &seatCode, &teamName)

	jobID := randID("prt")
	scanCode := s.Signer.Generate(scan.TypePrint, contestID, jobID)
	pdfsDir := filepath.Join(s.DataDir, "pdfs")
	_ = os.MkdirAll(pdfsDir, 0755)
	pdfRel := fmt.Sprintf("/api/v1/prints/%s/pdf", jobID)
	pdfDisk := filepath.Join(pdfsDir, jobID+".pdf")

	coverTpl, _ := printtpl.LoadCover(s.Store.DB, contestID)
	if pdfBytes, err := RenderCodePrintPDF(coverTpl, jobID, roomName, seatCode, teamID, teamName, filename, language, scanCode, lines, withCover); err == nil {
		_ = os.WriteFile(pdfDisk, pdfBytes, 0644)
	}

	now := time.Now().Format(time.RFC3339)
	_, err := s.Store.DB.Exec(`
		INSERT INTO print_jobs (id, contest_id, team_id, room_id, room_name, seat_code, filename, language, source_code, page_count, status, scan_code, pdf_path, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 'QUEUED', ?, ?, ?)
	`, jobID, contestID, teamID, roomID, roomName, seatCode, filename, language, sourceCode, estPages, scanCode, pdfDisk, now)
	if err != nil {
		return nil, err
	}

	payload := map[string]interface{}{
		"id":         jobID,
		"contest_id": contestID,
		"team_id":    teamID,
		"team_name":  teamName,
		"room_id":    roomID,
		"room_name":  roomName,
		"seat_code":  seatCode,
		"filename":   filename,
		"language":   language,
		"page_count": estPages,
		"status":     "QUEUED",
		"scan_code":  scanCode,
		"pdf_url":    pdfRel,
		"created_at": now,
	}
	s.Bus.PublishSystem(bus.SystemEvent{ContestID: contestID, Topic: "print", Payload: payload})
	if s.CtrlHub != nil {
		scope := control.Scope{Type: "TYPE", Target: "code_printer"}
		if roomID != "" {
			scope = control.Scope{Type: "ROOM", Target: roomID}
		}
		s.CtrlHub.DispatchCommand(contestID, scope, "PRINT_CODE_PDF", payload, "print_engine")
	}
	return payload, nil
}

// SaveTeamSitePhoto powers the Photography Center (/photo): binds uploaded photos by seat_code or team_id and updates CLICS teams.photo!
func (s *Service) SaveTeamSitePhoto(contestID, teamID, seatCode, tag, photographer string, imgBytes []byte, ext string) (map[string]interface{}, error) {
	if teamID == "" && seatCode != "" {
		_ = s.Store.DB.QueryRow(`
			SELECT sa.team_id FROM seat_assignments sa
			JOIN seats st ON st.id = sa.seat_id
			WHERE sa.contest_id = ? AND st.seat_code = ?
		`, contestID, seatCode).Scan(&teamID)
	}
	if teamID == "" {
		return nil, errors.New("未找到该座位号对应的参赛队伍")
	}

	var roomID string
	_ = s.Store.DB.QueryRow(`
		SELECT COALESCE(st.room_id, ''), COALESCE(st.seat_code, ?)
		FROM seat_assignments sa JOIN seats st ON st.id = sa.seat_id
		WHERE sa.contest_id = ? AND sa.team_id = ?
	`, seatCode, contestID, teamID).Scan(&roomID, &seatCode)

	photoID := randID("pho")
	if ext == "" {
		ext = ".jpg"
	}
	photoDir := filepath.Join(s.DataDir, "assets", "photos", contestID)
	if err := os.MkdirAll(photoDir, 0755); err != nil {
		return nil, err
	}
	fileName := photoID + ext
	if err := os.WriteFile(filepath.Join(photoDir, fileName), imgBytes, 0644); err != nil {
		return nil, err
	}
	publicURL := fmt.Sprintf("/assets/photos/%s/%s", contestID, fileName)
	now := time.Now().Format(time.RFC3339)

	_, _ = s.Store.DB.Exec(`UPDATE team_photos SET is_primary=0 WHERE contest_id=? AND team_id=?`, contestID, teamID)
	_, err := s.Store.DB.Exec(`
		INSERT INTO team_photos (id, contest_id, team_id, room_id, seat_code, photo_url, tag, is_primary, photographer, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, 1, ?, ?)
	`, photoID, contestID, teamID, roomID, seatCode, publicURL, tag, photographer, now)
	if err != nil {
		return nil, err
	}
	_, _ = s.Store.DB.Exec(`UPDATE teams SET photo_url=? WHERE contest_id=? AND id=?`, publicURL, contestID, teamID)

	// Push live CLICS teams event so official Resolver & Ceremony BigScreen get the new site photo immediately
	if s.CDS != nil {
		if teams, err := s.CDS.BuildGraftedTeams(contestID, true); err == nil {
			for _, t := range teams {
				if t["id"] == teamID {
					tid := teamID
					_, _ = s.CDS.AppendEvent(contestID, "teams", &tid, t, false)
					break
				}
			}
		}
	}

	return map[string]interface{}{
		"id":           photoID,
		"contest_id":   contestID,
		"team_id":      teamID,
		"seat_code":    seatCode,
		"photo_url":    publicURL,
		"photographer": photographer,
		"created_at":   now,
	}, nil
}

// ReprintCodeJob increments reprint_count, marks the job QUEUED, and dispatches PRINT_CODE_PDF to the target room laser printer.
func (s *Service) ReprintCodeJob(jobID string) (map[string]interface{}, error) {
	_, err := s.Store.DB.Exec(`UPDATE print_jobs SET reprint_count = reprint_count + 1, status = 'QUEUED' WHERE id = ?`, jobID)
	if err != nil {
		return nil, err
	}
	var cid, tid, rid, rname, scode, fn, lang, sc string
	var pc, rc int
	err = s.Store.DB.QueryRow(`
		SELECT contest_id, team_id, room_id, room_name, seat_code, filename, language, page_count, reprint_count, scan_code
		FROM print_jobs WHERE id = ?
	`, jobID).Scan(&cid, &tid, &rid, &rname, &scode, &fn, &lang, &pc, &rc, &sc)
	if err != nil {
		return nil, errors.New("print job not found")
	}
	payload := map[string]interface{}{
		"id":            jobID,
		"contest_id":    cid,
		"team_id":       tid,
		"room_id":       rid,
		"room_name":     rname,
		"seat_code":     scode,
		"filename":      fn,
		"language":      lang,
		"page_count":    pc,
		"reprint_count": rc,
		"is_reprint":    true,
		"status":        "QUEUED",
		"scan_code":     sc,
		"pdf_url":       fmt.Sprintf("/api/v1/prints/%s/pdf", jobID),
	}
	if s.CtrlHub != nil {
		scope := control.Scope{Type: "TYPE", Target: "code_printer"}
		if rid != "" {
			scope = control.Scope{Type: "ROOM", Target: rid}
		}
		s.CtrlHub.DispatchCommand(cid, scope, "PRINT_CODE_PDF", payload, "reprint_code")
	}
	return payload, nil
}

// RenderCodePrintPDF 按封面模板渲染代码打印 PDF（也用于模板编辑页的预览）
func RenderCodePrintPDF(tpl printtpl.CoverTemplate, jobID, roomName, seatCode, teamID, teamName, filename, language, scanCode string, lines []string, withCover bool) ([]byte, error) {
	pdf := gofpdf.New("P", "mm", "A4", "")
	pdf.SetAutoPageBreak(true, 14)
	fontFam, hasCJK := pdfutil.BindCJKFont(pdf)
	var conv func(string) string
	if !hasCJK {
		conv = toASCIIPrintable
	}
	if tpl.Footer != "" {
		footer := tpl.Footer
		pdf.SetFooterFunc(func() {
			pdf.SetY(-10)
			pdf.SetFont(fontFam, "", 8)
			pdf.SetTextColor(100, 116, 139)
			txt := printtpl.Expand(footer, map[string]string{"seat": seatCode, "room": roomName, "team": teamName, "team_id": teamID, "file": filename, "lang": language, "job": jobID})
			if conv != nil {
				txt = conv(txt)
			}
			pdf.CellFormat(0, 5, fmt.Sprintf("%s    %d", txt, pdf.PageNo()), "", 0, "C", false, 0, "")
		})
	}
	pdf.AddPage()
	vars := map[string]string{
		"seat": seatCode, "room": roomName, "team": teamName, "team_id": teamID, "file": filename, "lang": language,
		"time": time.Now().Format("15:04:05"), "job": jobID, "pages": fmt.Sprint(len(lines)),
	}
	if seatCode == "UNASSIGNED" {
		vars["seat"] = "未排座"
	}
	codeTop := 52.0
	if !withCover {
		// 不打印封面：只保留一行机位抬头和小二维码（派送核销仍需扫码）
		head := printtpl.Expand(tpl.CompactHeader, vars)
		if conv != nil {
			head = conv(head)
		}
		pdf.SetTextColor(15, 23, 42)
		pdf.SetFont(fontFam, "B", 12)
		pdf.SetXY(10, 10)
		pdf.CellFormat(170, 8, head, "B", 0, "L", false, 0, "")
		if tpl.CompactQR {
			if qrBytes, err := scan.RenderQRPNG(scanCode, 120); err == nil {
				opt := gofpdf.ImageOptions{ImageType: "PNG", ReadDpi: true}
				pdf.RegisterImageOptionsReader("prt_qr", opt, bytes.NewReader(qrBytes))
				pdf.ImageOptions("prt_qr", 184, 6, 16, 16, false, opt, 0, "")
			}
		}
		codeTop = 24
	} else {
		bannerH := tpl.BannerH
		if tpl.BannerColor != "" {
			bg := printtpl.RGB(tpl.BannerColor, [3]int{240, 244, 255})
			pdf.SetFillColor(bg[0], bg[1], bg[2])
			pdf.Rect(10, 10, printtpl.CoverWidth, bannerH, "F")
		}
		pdf.ClipRect(10, 10, printtpl.CoverWidth, bannerH, false)
		printtpl.DrawElems(pdf, 10, 10, tpl.Elements, printtpl.DrawOpts{
			FontFam: fontFam, Vars: vars, Conv: conv,
			QR: func(qx, qy, size float64) {
				if qrBytes, err := scan.RenderQRPNG(scanCode, 180); err == nil {
					opt := gofpdf.ImageOptions{ImageType: "PNG", ReadDpi: true}
					pdf.RegisterImageOptionsReader("prt_qr", opt, bytes.NewReader(qrBytes))
					pdf.ImageOptions("prt_qr", qx, qy, size, size, false, opt, 0, "")
				}
			},
		})
		pdf.ClipEnd()
		codeTop = 10 + bannerH + 6
	}

	pdf.SetXY(10, codeTop)
	pdf.SetFont(fontFam, "", tpl.CodeFontSize)
	lineH := tpl.CodeFontSize * 0.3528 * 1.45
	maxChars := int(190 / (tpl.CodeFontSize * 0.3528 * 0.6))
	if tpl.ShowLineNumbers {
		maxChars -= 7
	}
	for i, rawLine := range lines {
		line := strings.ReplaceAll(strings.TrimRight(rawLine, ""), "	", "    ")
		if conv != nil {
			line = conv(line)
		}
		trimmed := strings.TrimSpace(line)
		pdf.SetTextColor(15, 23, 42)
		if tpl.SyntaxColor {
			switch {
			case strings.HasPrefix(trimmed, "//") || strings.HasPrefix(trimmed, "/*") || strings.HasPrefix(trimmed, "*") || strings.HasPrefix(trimmed, "# "):
				pdf.SetTextColor(21, 128, 61)
			case strings.HasPrefix(trimmed, "#include") || strings.HasPrefix(trimmed, "#define") || strings.HasPrefix(trimmed, "import ") || strings.HasPrefix(trimmed, "package "):
				pdf.SetTextColor(126, 34, 206)
			case hasLeadingKeyword(trimmed):
				pdf.SetTextColor(29, 78, 216)
			}
		}
		runes := []rune(line)
		if maxChars > 10 && len(runes) > maxChars {
			line = string(runes[:maxChars]) + "..."
		}
		if tpl.ShowLineNumbers {
			line = fmt.Sprintf("%4d | %s", i+1, line)
		}
		pdf.CellFormat(190, lineH, line, "", 1, "L", false, 0, "")
	}
	pdf.SetTextColor(15, 23, 42)

	var buf bytes.Buffer
	if err := pdf.Output(&buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func hasLeadingKeyword(trimmed string) bool {
	for _, kw := range []string{"int ", "long ", "void ", "return ", "if ", "if(", "for ", "for(", "while ", "while(", "class ", "struct ", "def ", "public ", "using "} {
		if strings.HasPrefix(trimmed, kw) {
			return true
		}
	}
	return false
}

func toASCIIPrintable(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r == '\t' {
			b.WriteString("    ")
		} else if r >= 32 && r <= 126 {
			b.WriteRune(r)
		} else if r != '\r' {
			b.WriteRune('?')
		}
	}
	return b.String()
}

func randID(prefix string) string {
	b := make([]byte, 5)
	_, _ = rand.Read(b)
	return prefix + "_" + hex.EncodeToString(b)
}
