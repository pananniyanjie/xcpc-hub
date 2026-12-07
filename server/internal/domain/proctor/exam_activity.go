package proctor

import (
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"time"

	"xcpc-hub/server/internal/control"
	"xcpc-hub/server/internal/storage"
)

const (
	activityOnline          = "DEVICE_ONLINE"
	activityOffline         = "ABNORMAL_OFFLINE"
	activityCookieStart     = "COOKIE_SESSION_ESTABLISHED"
	activityCookieExit      = "COOKIE_SESSION_LOGGED_OUT"
	activityCookieSwap      = "COOKIE_SESSION_SWAPPED"
	activityAccountMismatch = "ACCOUNT_MISMATCH"
)

var examActivityKinds = map[string]struct{ title, severity string }{
	activityOnline:          {"考试机上线", "WARN"},
	activityOffline:         {"考试机下线", "HIGH"},
	activityCookieStart:     {"建立评测系统登录态基线", ""},
	activityCookieExit:      {"评测系统登录态已退出", "WARN"},
	activityCookieSwap:      {"评测系统登录态变化，疑似换号", "HIGH"},
	activityAccountMismatch: {"网页登录账号与机位绑定选手不符", "HIGH"},
}

type cookieObservation struct {
	contestID string
	teamID    string
	seatID    string
	eventKey  string
}

func isCookieActivity(kind string) bool {
	return kind == activityCookieStart || kind == activityCookieExit || kind == activityCookieSwap || kind == activityAccountMismatch
}

func checkinComplete(stage string) bool {
	return stage == "COUNTDOWN_LOCKED" || stage == "RUNNING"
}

func (s *Service) handleDevicePresence(client control.HelloPayload, online bool, observedAt time.Time) {
	if client.ClientType != "exam" {
		return
	}
	kind := activityOffline
	if online {
		kind = activityOnline
	}
	// Translate the connection timestamp to the same clock used for check-in and client time sync.
	if _, err := s.recordExamActivity("", client.ClientID, kind, s.now().Add(-time.Since(observedAt)), nil, nil, 0); err != nil {
		log.Printf("[监考] 记录设备 %s 的 %s 失败：%v", client.ClientID, kind, err)
	}
}

// Resolve the current seat on the server. A client snapshot is only used to reject a stale binding on replay.
func (s *Service) recordExamActivity(cid, clientID, kind string, observedAt time.Time, observed *cookieObservation, detail map[string]interface{}, videoOffset int) (bool, error) {
	activity := examActivityKinds[kind]
	var alertID, auditID string
	if observed != nil && observed.eventKey != "" {
		key := sha256.Sum256([]byte(cid + "\x00" + clientID + "\x00" + observed.eventKey))
		alertID, auditID = fmt.Sprintf("alt_%x", key[:16]), fmt.Sprintf("aud_%x", key[:16])
		var alreadyRecorded bool
		err := s.Store.DB.QueryRow(storage.TranslateQueryForDriver(s.Store.Driver, `
			SELECT EXISTS(SELECT 1 FROM proctor_alerts WHERE id = ?) OR EXISTS(SELECT 1 FROM audit_logs WHERE id = ?)
		`), alertID, auditID).Scan(&alreadyRecorded)
		if alreadyRecorded || err != nil {
			return false, err
		}
	}

	var contestID, roomID, seatID, seatCode, teamID, checkinStage, checkedAt string
	err := s.Store.DB.QueryRow(storage.TranslateQueryForDriver(s.Store.Driver, `
		SELECT COALESCE(d.contest_id, ''), COALESCE(st.room_id, d.room_id, ''), COALESCE(d.seat_id, ''), COALESCE(st.seat_code, ''),
		       COALESCE(t.id, ''), COALESCE(t.checkin_stage, ''), COALESCE(t.checked_in_at, '')
		FROM devices d
		LEFT JOIN seats st ON st.id = d.seat_id
		LEFT JOIN seat_assignments sa ON sa.seat_id = st.id AND sa.contest_id = d.contest_id
		LEFT JOIN teams t ON t.contest_id = sa.contest_id AND t.id = sa.team_id
		WHERE d.client_id = ? AND (? = '' OR d.contest_id = ?) AND d.client_type = 'exam'
	`), clientID, cid, cid).Scan(&contestID, &roomID, &seatID, &seatCode, &teamID, &checkinStage, &checkedAt)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return false, err
	}
	if cid == "" {
		cid = contestID
	}

	sameBinding := observed == nil || (observed.contestID == cid && observed.teamID == teamID && observed.seatID == seatID)
	checkedTime, timeErr := time.Parse(time.RFC3339Nano, checkedAt)
	postCheckin := teamID != "" && checkinComplete(checkinStage) && sameBinding && !observedAt.IsZero() &&
		((timeErr == nil && !observedAt.Before(checkedTime)) || (checkedAt == "" && observed == nil))
	if activity.severity != "" && postCheckin {
		if detail == nil {
			detail = map[string]interface{}{}
		}
		detail["observed_at"] = observedAt.Format(time.RFC3339Nano)
		_, created, err := s.recordAlert(alertID, cid, roomID, seatCode, teamID, clientID, activity.severity, kind, activity.title, detail, "", videoOffset)
		return created, err
	}

	targetType, targetID := "device", clientID
	if teamID != "" && sameBinding {
		targetType, targetID = "team", teamID
	}
	message := fmt.Sprintf("设备 %s", clientID)
	if seatCode != "" && sameBinding {
		message += " · 机位 " + seatCode
	}
	if !observedAt.IsZero() {
		message += " · 发生时间 " + observedAt.Format(time.RFC3339Nano)
	}
	if description, ok := detail["message"].(string); ok && description != "" {
		message += " · " + description
	}
	if hash, ok := detail["session_hash"].(string); ok && hash != "" {
		message += " · 会话指纹 " + hash
	}
	return false, s.Store.SaveAuditResult(auditID, cid, clientID, "考试机", "", activity.title, targetType, targetID, message, "low", "", "ok")
}
