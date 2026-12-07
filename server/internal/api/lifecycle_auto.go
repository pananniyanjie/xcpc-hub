package api

import (
	"context"
	"strings"
	"time"

	"xcpc-hub/server/internal/control"
)

const (
	ControlModeFree   = "FREE"
	ControlModeAuto   = "AUTO"
	ControlModeManual = "MANUAL"
)

// IsSpecialStage reports whether a contest stage is a manual/special operational mode
// that must NEVER be overwritten by the automatic timeline scheduler.
func IsSpecialStage(stage string) bool {
	switch strings.ToUpper(strings.TrimSpace(stage)) {
	case "SEAT_REGISTRATION", "PAUSED_LOCKED", "THAWED":
		return true
	default:
		return false
	}
}

func NormalizeControlMode(mode string) string {
	switch strings.ToUpper(strings.TrimSpace(mode)) {
	case ControlModeFree:
		return ControlModeFree
	case ControlModeManual:
		return ControlModeManual
	default:
		return ControlModeAuto
	}
}

func ParseContestTime(raw string) (time.Time, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return time.Time{}, false
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02T15:04:05.000-07:00", "2006-01-02 15:04:05"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

// InferAutoContestStage computes the contest-level stage purely from wall-clock time and schedule.
// Special modes (SEAT_REGISTRATION, PAUSED_LOCKED, THAWED) are preserved untouched.
func InferAutoContestStage(now, startTime time.Time, durationSec, freezeSec int, currentStage string) (stage string, shouldFreeze bool) {
	if IsSpecialStage(currentStage) {
		return currentStage, false
	}
	if startTime.IsZero() {
		return currentStage, false
	}
	if durationSec <= 0 {
		durationSec = 14400
	}
	endTime := startTime.Add(time.Duration(durationSec) * time.Second)
	if !now.Before(endTime) {
		return "ENDED_LOCKED", false
	}
	if !now.Before(startTime) {
		freeze := freezeSec > 0 && !now.Before(endTime.Add(-time.Duration(freezeSec)*time.Second))
		return "RUNNING", freeze
	}
	return "PRE_LOCKED", false
}

// ClientExamStage 把赛事阶段换算成考试机能识别的阶段：封榜只影响榜单，选手照常答题（RUNNING）；
// 解封发生在比赛结束后（ENDED_LOCKED）。考试端只认 RUNNING 为可答题，其他未知阶段都会锁屏。
func ClientExamStage(stage string) string {
	switch stage {
	case "FROZEN":
		return "RUNNING"
	case "THAWED":
		return "ENDED_LOCKED"
	}
	return stage
}

// InferClientEffectiveStage computes the exact UI/lock stage for an individual exam client
// combining control_mode (FREE / AUTO / MANUAL), contest schedule, special modes, and the student's login progress.
func InferClientEffectiveStage(controlMode, contestStage, seatCheckinStage string, now, startTime time.Time, durationSec int) string {
	contestStage = ClientExamStage(contestStage)
	// 1. Special modes always win immediately across all control modes
	if contestStage == "SEAT_REGISTRATION" || contestStage == "PAUSED_LOCKED" {
		return contestStage
	}
	cm := NormalizeControlMode(controlMode)
	// 2. FREE mode: machines are unlocked & free to connect/disconnect
	if cm == ControlModeFree {
		return "FREE_MODE"
	}
	// 3. MANUAL mode: administrator explicitly drives the stage
	if cm == ControlModeManual {
		if contestStage == "RUNNING" || contestStage == "ENDED_LOCKED" || contestStage == "COUNTDOWN_LOCKED" {
			return contestStage
		}
		if seatCheckinStage != "" {
			return seatCheckinStage
		}
		return contestStage
	}
	// 4. AUTO mode: infer from schedule + student's own login/checkin progression
	if contestStage == "ENDED_LOCKED" {
		return "ENDED_LOCKED"
	}
	if !startTime.IsZero() {
		if durationSec <= 0 {
			durationSec = 14400
		}
		endTime := startTime.Add(time.Duration(durationSec) * time.Second)
		if !now.Before(endTime) {
			return "ENDED_LOCKED"
		}
		if !now.Before(startTime) {
			// Contest has started:
			// - If student already logged in (COUNTDOWN_LOCKED/RUNNING) or no seat team bound yet, open exam immediately
			if seatCheckinStage == "" || seatCheckinStage == "COUNTDOWN_LOCKED" || seatCheckinStage == "RUNNING" {
				return "RUNNING"
			}
			// Late student still on login screen: keep them on login until verified, then advanceCheckin promotes directly to RUNNING
			return seatCheckinStage
		}
		// Before start_time:
		// - If student has logged in -> show countdown lock
		if seatCheckinStage == "COUNTDOWN_LOCKED" || seatCheckinStage == "RUNNING" {
			return "COUNTDOWN_LOCKED"
		}
		// - Otherwise show Banner + Seat lock screen (or NOTICE_READING / IDENTITY_VERIFY during login)
		if seatCheckinStage != "" {
			return seatCheckinStage
		}
		return "PRE_LOCKED"
	}
	if seatCheckinStage != "" {
		return seatCheckinStage
	}
	return contestStage
}

// StartAutoLifecycleLoop launches the 1-second background scheduler that automatically advances
// all contests in AUTO mode according to their configured start_time / duration_sec / freeze_duration_sec.
func (s *Server) StartAutoLifecycleLoop(ctx context.Context) {
	go func() {
		ticker := time.NewTicker(1 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				s.TickAutoLifecycleOnce(s.NTP.Now())
			}
		}
	}()
}

// TickAutoLifecycleOnce evaluates all AUTO-mode contests once at `now` and returns how many transitioned.
func (s *Server) TickAutoLifecycleOnce(now time.Time) int {
	rows, err := s.Store.DB.Query(`
		SELECT id, start_time, duration_sec, freeze_duration_sec, exam_stage, COALESCE(frozen_at, '')
		FROM contests
		WHERE COALESCE(control_mode, 'AUTO') = 'AUTO'
	`)
	if err != nil {
		return 0
	}
	type autoRow struct {
		id, startRaw, stage, frozenAt string
		durSec, frzSec                int
	}
	var list []autoRow
	for rows.Next() {
		var r autoRow
		if rows.Scan(&r.id, &r.startRaw, &r.durSec, &r.frzSec, &r.stage, &r.frozenAt) == nil {
			list = append(list, r)
		}
	}
	rows.Close()

	transitions := 0
	nowISO := now.Format("2006-01-02T15:04:05.000+08:00")
	for _, r := range list {
		startTime, ok := ParseContestTime(r.startRaw)
		if !ok {
			continue
		}
		nextStage, shouldFreeze := InferAutoContestStage(now, startTime, r.durSec, r.frzSec, r.stage)
		changed := false

		if nextStage != r.stage {
			switch nextStage {
			case "RUNNING":
				_, _ = s.Store.DB.Exec(`UPDATE contests SET exam_stage='RUNNING', started_at=COALESCE(started_at, ?) WHERE id=?`, nowISO, r.id)
			case "ENDED_LOCKED":
				_, _ = s.Store.DB.Exec(`UPDATE contests SET exam_stage='ENDED_LOCKED', ended_at=COALESCE(ended_at, ?) WHERE id=?`, nowISO, r.id)
			default:
				_, _ = s.Store.DB.Exec(`UPDATE contests SET exam_stage=? WHERE id=?`, nextStage, r.id)
			}
			changed = true
		}

		if shouldFreeze && r.frozenAt == "" {
			_, _ = s.Store.DB.Exec(`UPDATE contests SET frozen_at=? WHERE id=?`, nowISO, r.id)
			changed = true
		}

		if nextStage != r.stage {
			s.recordScheduleLog(r.id, "", "时间表自动执行", r.stage, nextStage, r.stage+" → "+nextStage, "", "")
		}
		if shouldFreeze && r.frozenAt == "" {
			s.recordScheduleLog(r.id, "", "时间表自动执行", nextStage, "FROZEN", "封榜", "", "")
		}
		if changed {
			transitions++
			if st, err := s.CDS.GetContestState(r.id); err == nil {
				_, _ = s.CDS.AppendEvent(r.id, "state", nil, st, false)
			}
			s.CtrlHub.DispatchCommand(r.id, control.Scope{Type: "CONTEST", Target: r.id}, "SET_EXAM_STAGE", map[string]interface{}{
				"contest_id":   r.id,
				"stage":        ClientExamStage(nextStage),
				"control_mode": ControlModeAuto,
				"server_time":  nowISO,
				"auto_trigger": true,
			}, "auto_scheduler")
		}
	}
	return transitions
}
