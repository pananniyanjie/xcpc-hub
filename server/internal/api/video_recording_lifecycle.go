package api

import (
	"context"
	"sync"
	"time"

	"xcpc-hub/server/internal/control"
)

// 事件录制的生命周期（06 §5.3，17 S-05）：
//   - 瞬时事件：录到事件后 5 分钟；
//   - 持续型事件（违规进程仍在运行、外设仍接入、离线等）：检测端持续上报同一告警，每次命中都把结束时间推到“命中后 5 分钟”，
//     条件消失（不再命中）后 5 分钟自然结束；
//   - 研判（关注 / 忽略 / 确认）视为事件结束：若窗口内没有其他待研判告警，结束时间收紧到研判后 5 分钟；
//   - 上限仍从第一个事件起算 30 分钟；后台每 10 秒把到期的窗口标记为已完成，不依赖新分片到达。
// 结束时间变化时同步续期考试机推流，保证录制期间一直有画面上传。

const recordingTail = 5 * time.Minute

var (
	recPushMu   sync.Mutex
	recPushLast = map[string]time.Time{}
)

// ensureRecordingPush 让考试机至少推流到 until；同一录像 30 秒内只下发一次。
func (s *Server) ensureRecordingPush(cid, recID, clientID string, until time.Time, force bool) {
	if clientID == "" {
		return
	}
	ttl := int(time.Until(until).Seconds()) + 15
	if ttl <= 0 {
		return
	}
	recPushMu.Lock()
	due := force || time.Since(recPushLast[recID]) > 30*time.Second
	if due {
		recPushLast[recID] = time.Now()
	}
	recPushMu.Unlock()
	if due {
		s.CtrlHub.DispatchCommand(cid, control.Scope{Type: "CLIENT", Target: clientID}, "REQUEST_LIVE_PUSH", map[string]interface{}{
			"quality": "smooth", "ttl_sec": ttl, "recording_id": recID,
		}, "system")
	}
}

// extendRecordingTo 把该队进行中的录像结束时间推迟到 end（不超过上限、不提前），并续期推流。
func (s *Server) extendRecordingTo(cid, teamID string, end time.Time) {
	var recID, endRaw, maxRaw, clientID string
	if err := s.Store.DB.QueryRow(`
		SELECT id, end_time, max_end_time, COALESCE(client_id,'') FROM video_recordings
		WHERE contest_id = ? AND team_id = ? AND status = 'RECORDING'
		ORDER BY created_at DESC LIMIT 1
	`, cid, teamID).Scan(&recID, &endRaw, &maxRaw, &clientID); err != nil {
		return
	}
	next := end.Format(time.RFC3339)
	if maxRaw != "" && next > maxRaw {
		next = maxRaw
	}
	if next <= endRaw {
		return
	}
	_, _ = s.Store.DB.Exec(`UPDATE video_recordings SET end_time = ? WHERE id = ? AND status = 'RECORDING'`, next, recID)
	if t, err := time.Parse(time.RFC3339, next); err == nil {
		s.ensureRecordingPush(cid, recID, clientID, t, false)
	}
}

// onAlertHit 持续型告警再次命中：仍待研判时延长录制到命中后 5 分钟。
func (s *Server) onAlertHit(cid, teamID, alertID string) {
	if teamID == "" {
		return
	}
	var status string
	if err := s.Store.DB.QueryRow(`SELECT status FROM proctor_alerts WHERE id = ?`, alertID).Scan(&status); err != nil || status != "OPEN" {
		return
	}
	s.extendRecordingTo(cid, teamID, s.NTP.Now().Add(recordingTail))
}

// settleRecordingAfterTriage 告警被研判：窗口内没有其他待研判告警时，录制收紧到研判后 5 分钟。
func (s *Server) settleRecordingAfterTriage(cid, alertID string) {
	var teamID string
	if err := s.Store.DB.QueryRow(`SELECT COALESCE(team_id,'') FROM proctor_alerts WHERE id = ? AND contest_id = ?`, alertID, cid).Scan(&teamID); err != nil || teamID == "" {
		return
	}
	var recID, startRaw, endRaw string
	if err := s.Store.DB.QueryRow(`
		SELECT id, start_time, end_time FROM video_recordings
		WHERE contest_id = ? AND team_id = ? AND status = 'RECORDING' AND trigger_type != 'manual'
		ORDER BY created_at DESC LIMIT 1
	`, cid, teamID).Scan(&recID, &startRaw, &endRaw); err != nil {
		return
	}
	var stillOpen int
	_ = s.Store.DB.QueryRow(`
		SELECT COUNT(*) FROM proctor_alerts
		WHERE contest_id = ? AND team_id = ? AND status = 'OPEN' AND id != ? AND updated_at >= ?
	`, cid, teamID, alertID, startRaw).Scan(&stillOpen)
	if stillOpen > 0 {
		return
	}
	next := s.NTP.Now().Add(recordingTail).Format(time.RFC3339)
	if next < endRaw {
		_, _ = s.Store.DB.Exec(`UPDATE video_recordings SET end_time = ? WHERE id = ?`, next, recID)
	}
}

// closeExpiredRecordings 把超过结束时间或上限的录像窗口标记为已完成。
func (s *Server) closeExpiredRecordings(now time.Time) int64 {
	nowISO := now.Format(time.RFC3339)
	res, err := s.Store.DB.Exec(`
		UPDATE video_recordings SET status = 'COMPLETED',
			end_time = CASE WHEN max_end_time != '' AND max_end_time < end_time THEN max_end_time ELSE end_time END
		WHERE status = 'RECORDING' AND ((end_time != '' AND end_time < ?) OR (max_end_time != '' AND max_end_time < ?))
	`, nowISO, nowISO)
	if err != nil {
		return 0
	}
	n, _ := res.RowsAffected()
	return n
}

// StartRecordingCloser 后台每 10 秒结束到期的录像窗口，每小时清理超过保留期限的录像。
func (s *Server) StartRecordingCloser(ctx context.Context) {
	go func() {
		t := time.NewTicker(10 * time.Second)
		defer t.Stop()
		// 录像保留期限检查：启动时一次，之后每小时一次
		s.purgeExpiredRecordings(s.NTP.Now())
		lastPurge := time.Now()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				s.closeExpiredRecordings(s.NTP.Now())
				if time.Since(lastPurge) > time.Hour {
					s.purgeExpiredRecordings(s.NTP.Now())
					lastPurge = time.Now()
				}
			}
		}
	}()
}
