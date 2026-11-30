package proctor

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"xcpc-hub/server/internal/bus"
	"xcpc-hub/server/internal/cds"
	"xcpc-hub/server/internal/control"
	"xcpc-hub/server/internal/storage"
)

type LearningItem struct {
	Category       string `json:"category"` // PROCESS | FILE | WEB
	Fingerprint    string `json:"fingerprint"`
	DisplayValue   string `json:"display_value"`
	SignerOrParent string `json:"signer_or_parent"`
	SHA256         string `json:"sha256"`
}

type Service struct {
	Store           *storage.Store
	Bus             *bus.EventBus
	CtrlHub         *control.Hub
	SuperPassSecret string
}

func NewService(store *storage.Store, evBus *bus.EventBus, cdsEng *cds.Engine, ctrlHub *control.Hub, superPass string) *Service {
	svc := &Service{
		Store:           store,
		Bus:             evBus,
		CtrlHub:         ctrlHub,
		SuperPassSecret: superPass,
	}
	if cdsEng != nil {
		cdsEng.OnSubAudit = svc.CheckSubmissionIPAnomaly
	}
	if ctrlHub != nil {
		ctrlHub.SetEventHandler(svc.HandleClientControlEvent)
	}
	return svc
}

// VerifySuperPassword checks either the configured super password or HMAC-TOTP rolling code for enabling client self-learning mode.
func (s *Service) VerifySuperPassword(input string) bool {
	input = strings.TrimSpace(input)
	if input == "" {
		return false
	}
	if hmac.Equal([]byte(input), []byte(s.SuperPassSecret)) {
		return true
	}
	mac := hmac.New(sha256.New, []byte(s.SuperPassSecret))
	mac.Write([]byte(fmt.Sprintf("learn:%d", time.Now().Unix()/300)))
	totp := strings.ToUpper(hex.EncodeToString(mac.Sum(nil)))[:8]
	return hmac.Equal([]byte(strings.ToUpper(input)), []byte(totp))
}

// AdvanceCheckinStage advances the 7-stage exam client lifecycle (PRE_LOCKED -> ARRIVAL_CHECKIN -> NOTICE_READING -> IDENTITY_VERIFY -> COUNTDOWN_LOCKED).
func (s *Service) AdvanceCheckinStage(contestID, teamID, targetStage string, verifyInputs map[string]string) (string, error) {
	var reloginLocked int
	err := s.Store.DB.QueryRow(`SELECT relogin_locked FROM teams WHERE contest_id=? AND id=?`, contestID, teamID).Scan(&reloginLocked)
	if err != nil {
		return "", errors.New("未找到对应参赛队伍")
	}
	if reloginLocked == 1 {
		return "", errors.New("该机位因异常退出已被保护锁定，请呼叫巡考员扫码放行")
	}

	if targetStage == "COUNTDOWN_LOCKED" && len(verifyInputs) > 0 {
		var teamName, icpcID string
		_ = s.Store.DB.QueryRow(`SELECT name, icpc_id FROM teams WHERE contest_id=? AND id=?`, contestID, teamID).Scan(&teamName, &icpcID)
		matched := false
		if v := strings.TrimSpace(verifyInputs["name"]); v != "" && (v == teamName || strings.Contains(teamName, v)) {
			matched = true
		}
		if v := strings.TrimSpace(verifyInputs["student_no"]); v != "" {
			if v == icpcID {
				matched = true
			} else {
				var cnt int
				_ = s.Store.DB.QueryRow(`SELECT COUNT(*) FROM persons WHERE contest_id=? AND team_id=? AND (student_no=? OR name=?)`,
					contestID, teamID, v, v).Scan(&cnt)
				if cnt > 0 {
					matched = true
				}
			}
		}
		if !matched {
			return "", errors.New("身份信息核对不一致，请重输或点击【呼叫巡考】由工作人员现场核实")
		}
	}

	now := time.Now().Format(time.RFC3339)
	checkedAt := sql.NullString{}
	if targetStage == "COUNTDOWN_LOCKED" || targetStage == "RUNNING" {
		checkedAt = sql.NullString{String: now, Valid: true}
	}
	_, err = s.Store.DB.Exec(`
		UPDATE teams SET checkin_stage=?, checked_in_at=COALESCE(?, checked_in_at)
		WHERE contest_id=? AND id=?
	`, targetStage, checkedAt, contestID, teamID)
	if err != nil {
		return "", err
	}
	s.Bus.PublishSystem(bus.SystemEvent{
		ContestID: contestID,
		Topic:     "proctor",
		Payload:   map[string]string{"event": "checkin_stage", "team_id": teamID, "stage": targetStage},
	})
	return targetStage, nil
}

// IngestLearningBatch deduplicates and merges process/file/web samples uploaded from self-learning exam clients.
func (s *Service) IngestLearningBatch(contestID, roomID string, items []LearningItem) (int, error) {
	now := time.Now().Format(time.RFC3339)
	merged := 0
	for _, it := range items {
		fp := strings.ToLower(strings.TrimSpace(it.Fingerprint))
		if fp == "" {
			continue
		}
		id := randID("smp")
		_, err := s.Store.DB.Exec(`
			INSERT INTO learning_samples (id, contest_id, room_id, category, fingerprint, display_value, signer_or_parent, sha256, hit_count, device_count, tag_status, last_seen_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, 1, 1, 'UNTAGGED', ?)
			ON CONFLICT(contest_id, category, fingerprint) DO UPDATE SET
				hit_count = learning_samples.hit_count + 1,
				last_seen_at = excluded.last_seen_at,
				signer_or_parent = CASE WHEN excluded.signer_or_parent != '' THEN excluded.signer_or_parent ELSE learning_samples.signer_or_parent END
		`, id, contestID, roomID, it.Category, fp, it.DisplayValue, it.SignerOrParent, it.SHA256, now)
		if err == nil {
			merged++
		}
	}
	return merged, nil
}

// TagLearningSamples marks selected self-learning items as IGNORE / WATCH / BLOCK and syncs the updated PolicyProfile to exam clients!
func (s *Service) TagLearningSamples(contestID, roomID string, sampleIDs []string, action string) (int, error) {
	if action != "IGNORE" && action != "WATCH" && action != "BLOCK" {
		return 0, errors.New("invalid action, must be IGNORE, WATCH, or BLOCK")
	}
	profileID := "prof_" + contestID + "_" + roomID
	now := time.Now().Format(time.RFC3339)
	_, _ = s.Store.DB.Exec(`
		INSERT OR IGNORE INTO policy_profiles (id, contest_id, room_id, name, updated_at)
		VALUES (?, ?, ?, ?, ?)
	`, profileID, contestID, roomID, "自学习安全策略包", now)

	updated := 0
	for _, sid := range sampleIDs {
		var cat, fp, disp string
		if err := s.Store.DB.QueryRow(`SELECT category, fingerprint, display_value FROM learning_samples WHERE id=?`, sid).Scan(&cat, &fp, &disp); err != nil {
			continue
		}
		_, _ = s.Store.DB.Exec(`UPDATE learning_samples SET tag_status=? WHERE id=?`, action, sid)
		ruleID := fmt.Sprintf("rul_%s_%s", sid, action)
		_, err := s.Store.DB.Exec(`
			INSERT OR REPLACE INTO policy_rules (id, profile_id, category, pattern, match_type, action, note, updated_at)
			VALUES (?, ?, ?, ?, 'exact', ?, ?, ?)
		`, ruleID, profileID, cat, fp, action, disp, now)
		if err == nil {
			updated++
		}
	}

	if s.CtrlHub != nil {
		rulesPayload := s.GetRoomPolicyBundle(contestID, roomID)
		scope := control.Scope{Type: "CONTEST", Target: contestID}
		if roomID != "" {
			scope = control.Scope{Type: "ROOM", Target: roomID}
		}
		s.CtrlHub.DispatchCommand(contestID, scope, "UPDATE_SECURITY_POLICY", rulesPayload, "policy_workbench")
	}
	return updated, nil
}

func (s *Service) GetRoomPolicyBundle(contestID, roomID string) map[string]interface{} {
	rows, err := s.Store.DB.Query(`
		SELECT r.category, r.pattern, r.match_type, r.action
		FROM policy_rules r
		JOIN policy_profiles p ON p.id = r.profile_id
		WHERE p.contest_id = ? AND (p.room_id = '' OR p.room_id = ?)
	`, contestID, roomID)
	var rules []map[string]string
	if err == nil {
		defer rows.Close()
		for rows.Next() {
			var cat, pat, mt, act string
			if rows.Scan(&cat, &pat, &mt, &act) == nil {
				rules = append(rules, map[string]string{
					"category": cat, "pattern": pat, "match_type": mt, "action": act,
				})
			}
		}
	}
	return map[string]interface{}{
		"contest_id": contestID,
		"room_id":    roomID,
		"rules":      rules,
		"updated_at": time.Now().Format(time.RFC3339),
	}
}

// CheckSubmissionIPAnomaly cross-checks upstream OJ submission IP against the assigned seat's bound IP/device IP to detect remote ghostwriters or account sharing!
func (s *Service) CheckSubmissionIPAnomaly(contestID, submissionID, teamID, clientIP string) {
	if clientIP == "" || strings.HasPrefix(clientIP, "127.") {
		return
	}
	var boundIP, devIP, roomID, seatCode string
	err := s.Store.DB.QueryRow(`
		SELECT COALESCE(st.bound_ip, ''), COALESCE(d.ip_addr, ''), COALESCE(st.room_id, ''), COALESCE(st.seat_code, '')
		FROM seat_assignments sa
		JOIN seats st ON st.id = sa.seat_id
		LEFT JOIN devices d ON d.seat_id = st.id
		WHERE sa.contest_id = ? AND sa.team_id = ?
	`, contestID, teamID).Scan(&boundIP, &devIP, &roomID, &seatCode)
	if err != nil {
		return
	}
	cleanDevIP := strings.Split(devIP, ":")[0]
	expected := boundIP
	if expected == "" {
		expected = cleanDevIP
	}
	if expected != "" && expected != clientIP {
		_, _ = s.RecordAlert(contestID, roomID, seatCode, teamID, "", "CRITICAL", "REMOTE_LOGIN",
			fmt.Sprintf("疑似账号异地登录/串号交题 (提交IP %s != 绑定机位IP %s)", clientIP, expected),
			map[string]string{"submission_id": submissionID, "submit_ip": clientIP, "expected_ip": expected}, "", 0)
	}
}

// ScanAbnormalOffline detects single-PC cable-pull (when >=70% of peers in the same room remain online while an active contestant PC drops offline).
func (s *Service) ScanAbnormalOffline(contestID string) int {
	var stage string
	if err := s.Store.DB.QueryRow(`SELECT exam_stage FROM contests WHERE id=?`, contestID).Scan(&stage); err != nil || stage != "RUNNING" {
		return 0
	}
	rows, err := s.Store.DB.Query(`
		SELECT d.client_id, d.room_id, COALESCE(st.seat_code, ''), COALESCE(sa.team_id, ''), d.status, d.last_seen_at
		FROM devices d
		LEFT JOIN seats st ON st.id = d.seat_id
		LEFT JOIN seat_assignments sa ON sa.contest_id = ? AND sa.seat_id = d.seat_id
		WHERE d.client_type = 'exam' AND d.room_id != ''
	`, contestID)
	if err != nil {
		return 0
	}
	defer rows.Close()

	type devRec struct {
		ClientID, RoomID, SeatCode, TeamID, Status, LastSeen string
	}
	byRoom := map[string][]devRec{}
	for rows.Next() {
		var dr devRec
		if rows.Scan(&dr.ClientID, &dr.RoomID, &dr.SeatCode, &dr.TeamID, &dr.Status, &dr.LastSeen) == nil {
			byRoom[dr.RoomID] = append(byRoom[dr.RoomID], dr)
		}
	}

	alertsTriggered := 0
	for roomID, list := range byRoom {
		if len(list) < 2 {
			continue
		}
		onlineCnt := 0
		for _, d := range list {
			if d.Status == "online" {
				onlineCnt++
			}
		}
		// Only flag single-PC offline if room network switch itself is healthy (>= 60% room online)
		if float64(onlineCnt)/float64(len(list)) < 0.6 {
			continue
		}
		for _, d := range list {
			if d.Status != "online" && d.TeamID != "" {
				_, created := s.RecordAlert(contestID, roomID, d.SeatCode, d.TeamID, d.ClientID, "HIGH", "ABNORMAL_OFFLINE",
					fmt.Sprintf("比赛期间单机异常掉线，疑似拔网线或强退 (%s)", d.SeatCode),
					map[string]string{"last_seen_at": d.LastSeen}, "", 0)
				if created {
					alertsTriggered++
				}
			}
		}
	}
	return alertsTriggered
}

// RecordAlert deduplicates identical alerts within 60 seconds to prevent alert storms.
func (s *Service) RecordAlert(contestID, roomID, seatCode, teamID, deviceID, severity, alertType, title string, detail interface{}, screenshotURL string, videoOffsetSec int) (string, bool) {
	cutoff := time.Now().Add(-60 * time.Second).Format(time.RFC3339)
	var existingID string
	err := s.Store.DB.QueryRow(`
		SELECT id FROM proctor_alerts
		WHERE contest_id=? AND team_id=? AND alert_type=? AND title=? AND updated_at >= ?
		LIMIT 1
	`, contestID, teamID, alertType, title, cutoff).Scan(&existingID)

	now := time.Now().Format(time.RFC3339)
	if err == nil && existingID != "" {
		_, _ = s.Store.DB.Exec(`UPDATE proctor_alerts SET hit_count = hit_count + 1, updated_at = ? WHERE id = ?`, now, existingID)
		return existingID, false
	}

	id := randID("alt")
	detRaw, _ := json.Marshal(detail)
	_, _ = s.Store.DB.Exec(`
		INSERT INTO proctor_alerts (id, contest_id, room_id, seat_code, team_id, device_id, severity, alert_type, title, detail_json, screenshot_url, video_offset_sec, hit_count, status, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 1, 'OPEN', ?, ?)
	`, id, contestID, roomID, seatCode, teamID, deviceID, severity, alertType, title, string(detRaw), screenshotURL, videoOffsetSec, now, now)

	s.Bus.PublishSystem(bus.SystemEvent{
		ContestID: contestID,
		Topic:     "proctor",
		Payload: map[string]interface{}{
			"id": id, "room_id": roomID, "seat_code": seatCode, "team_id": teamID,
			"severity": severity, "alert_type": alertType, "title": title, "video_offset_sec": videoOffsetSec, "created_at": now,
		},
	})
	return id, true
}

func (s *Service) CreateHelpdeskTicket(contestID, roomID, seatCode, teamID, deviceID, category, msg string) (string, error) {
	id := randID("tkt")
	now := time.Now().Format(time.RFC3339)
	_, err := s.Store.DB.Exec(`
		INSERT INTO floor_tickets (id, contest_id, room_id, seat_code, team_id, device_id, category, message, status, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, 'OPEN', ?)
	`, id, contestID, roomID, seatCode, teamID, deviceID, category, msg, now)
	if err == nil {
		s.Bus.PublishSystem(bus.SystemEvent{
			ContestID: contestID,
			Topic:     "proctor",
			Payload:   map[string]string{"event": "helpdesk_ticket", "id": id, "room_id": roomID, "seat_code": seatCode, "message": msg},
		})
	}
	return id, err
}

func (s *Service) PublishBroadcast(contestID, roomID, level, title, content string) (string, error) {
	id := randID("brd")
	now := time.Now().Format(time.RFC3339)
	_, err := s.Store.DB.Exec(`
		INSERT INTO broadcasts (id, contest_id, room_id, level, title, content, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)
	`, id, contestID, roomID, level, title, content, now)
	if err != nil {
		return "", err
	}
	payload := map[string]string{
		"id": id, "contest_id": contestID, "room_id": roomID, "level": level, "title": title, "content": content, "created_at": now,
	}
	s.Bus.PublishSystem(bus.SystemEvent{ContestID: contestID, Topic: "broadcast", Payload: payload})
	if s.CtrlHub != nil {
		scope := control.Scope{Type: "CONTEST", Target: contestID}
		if roomID != "" {
			scope = control.Scope{Type: "ROOM", Target: roomID}
		}
		s.CtrlHub.DispatchCommand(contestID, scope, "SHOW_BROADCAST", payload, "director")
	}
	return id, nil
}

func (s *Service) HandleClientControlEvent(client control.HelloPayload, frame control.Frame) {
	switch frame.Kind {
	case "LEARNING_BATCH":
		var batch struct {
			Items []LearningItem `json:"items"`
		}
		if json.Unmarshal(frame.Payload, &batch) == nil {
			_, _ = s.IngestLearningBatch(client.ContestID, client.RoomID, batch.Items)
		}
	case "EVENT":
		var ev struct {
			AlertType      string                 `json:"alert_type"`
			Severity       string                 `json:"severity"`
			Title          string                 `json:"title"`
			TeamID         string                 `json:"team_id"`
			SeatCode       string                 `json:"seat_code"`
			ScreenshotURL  string                 `json:"screenshot_url"`
			VideoOffsetSec int                    `json:"video_offset_sec"`
			Detail         map[string]interface{} `json:"detail"`
		}
		if json.Unmarshal(frame.Payload, &ev) == nil && ev.AlertType != "" {
			if ev.Severity == "" {
				ev.Severity = "HIGH"
			}
			s.RecordAlert(client.ContestID, client.RoomID, ev.SeatCode, ev.TeamID, client.ClientID,
				ev.Severity, ev.AlertType, ev.Title, ev.Detail, ev.ScreenshotURL, ev.VideoOffsetSec)
		}
	}
}

func randID(prefix string) string {
	b := make([]byte, 5)
	_, _ = rand.Read(b)
	return prefix + "_" + hex.EncodeToString(b)
}
