package api

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// 录像保留（06 §5.3）：默认赛后 90 天自动删除；“已确认违规”的录像永久保留，直到赛事主管手动删除（需填写理由并写入操作日志）。

const recordingRetention = 90 * 24 * time.Hour

// contestEndTime 比赛结束时刻（开始时间 + 时长）；无法确定时返回零值。
func (s *Server) contestEndTime(cid string) time.Time {
	var start string
	var dur int
	if err := s.Store.DB.QueryRow(`SELECT COALESCE(start_time,''), COALESCE(duration_sec,0) FROM contests WHERE id = ?`, cid).Scan(&start, &dur); err != nil {
		return time.Time{}
	}
	t, err := time.Parse(time.RFC3339, start)
	if err != nil {
		return time.Time{}
	}
	return t.Add(time.Duration(dur) * time.Second)
}

// recordingExpiry 录像的自动删除时刻；永久保留或比赛时间未知时返回空串。
func (s *Server) recordingExpiry(cid string, keep bool) string {
	if keep {
		return ""
	}
	end := s.contestEndTime(cid)
	if end.IsZero() {
		return ""
	}
	return end.Add(recordingRetention).Format(time.RFC3339)
}

func (s *Server) removeRecording(cid, rid string) {
	_ = os.RemoveAll(filepath.Join(s.Cfg.DataDir, "recordings", safeSegment(cid), safeSegment(rid)))
	_, _ = s.Store.DB.Exec(`DELETE FROM video_recordings WHERE id = ? AND contest_id = ?`, rid, cid)
}

// purgeExpiredRecordings 删除超过保留期限、且未标记永久保留的录像。
func (s *Server) purgeExpiredRecordings(now time.Time) int {
	rows, err := s.Store.DB.Query(`SELECT id, contest_id FROM video_recordings WHERE COALESCE(keep_forever,0) = 0 AND status != 'RECORDING'`)
	if err != nil {
		return 0
	}
	type rec struct{ id, cid string }
	var list []rec
	for rows.Next() {
		var r rec
		if rows.Scan(&r.id, &r.cid) == nil {
			list = append(list, r)
		}
	}
	rows.Close()
	ends := map[string]time.Time{}
	n := 0
	for _, r := range list {
		end, ok := ends[r.cid]
		if !ok {
			end = s.contestEndTime(r.cid)
			ends[r.cid] = end
		}
		if end.IsZero() || now.Before(end.Add(recordingRetention)) {
			continue
		}
		s.removeRecording(r.cid, r.id)
		n++
	}
	return n
}

// handleDeleteRecording DELETE /api/v1/contests/{cid}/teams/{tid}/recordings/{rid}（赛事主管）
func (s *Server) handleDeleteRecording(w http.ResponseWriter, r *http.Request) {
	cid, tid, rid := r.PathValue("cid"), r.PathValue("tid"), r.PathValue("rid")
	var req struct {
		Reason string `json:"reason"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	req.Reason = strings.TrimSpace(req.Reason)
	if req.Reason == "" {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "删除录像必须填写理由"})
		return
	}
	var status string
	var keep int
	if err := s.Store.DB.QueryRow(`SELECT status, COALESCE(keep_forever,0) FROM video_recordings WHERE id = ? AND contest_id = ? AND team_id = ?`, rid, cid, tid).Scan(&status, &keep); err != nil {
		respondJSON(w, http.StatusNotFound, map[string]string{"error": "录像不存在"})
		return
	}
	if status == "RECORDING" {
		respondJSON(w, http.StatusConflict, map[string]string{"error": "录像仍在录制，请先停止录制"})
		return
	}
	s.removeRecording(cid, rid)
	note := req.Reason
	if keep == 1 {
		note = "（永久保留的违规录像）" + note
	}
	s.auditFromReq(r, cid, "删除录像", "recording", rid, note, "high")
	respondJSON(w, http.StatusOK, map[string]bool{"deleted": true})
}
