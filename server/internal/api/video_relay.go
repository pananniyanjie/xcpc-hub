package api

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"xcpc-hub/server/internal/control"
)

type watchClaims struct {
	ContestID string `json:"cid"`
	TeamID    string `json:"tid"`
	SeatCode  string `json:"seat"`
	Viewer    string `json:"viewer"`
	Role      string `json:"role"`
	DelaySec  int    `json:"delay"`
	Watermark string `json:"wm"`
	Exp       int64  `json:"exp"`
	RecID     string `json:"rec,omitempty"`
}

func (s *Server) signWatchToken(c watchClaims) string {
	raw, _ := json.Marshal(c)
	b64 := base64.RawURLEncoding.EncodeToString(raw)
	mac := hmac.New(sha256.New, []byte(s.Cfg.ScanSecret+"-watch-v1"))
	mac.Write([]byte(b64))
	sig := hex.EncodeToString(mac.Sum(nil))[:24]
	return b64 + "." + sig
}

func (s *Server) verifyWatchToken(tok string) (*watchClaims, bool) {
	parts := strings.Split(tok, ".")
	if len(parts) != 2 {
		return nil, false
	}
	mac := hmac.New(sha256.New, []byte(s.Cfg.ScanSecret+"-watch-v1"))
	mac.Write([]byte(parts[0]))
	expect := hex.EncodeToString(mac.Sum(nil))[:24]
	if !hmac.Equal([]byte(parts[1]), []byte(expect)) {
		return nil, false
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return nil, false
	}
	var c watchClaims
	if err := json.Unmarshal(raw, &c); err != nil {
		return nil, false
	}
	if time.Now().Unix() > c.Exp {
		return nil, false
	}
	return &c, true
}

// 考试端上传名 = seg_ + 本次录屏会话号（启动时的秒数）+ 本地序号，考试端重启后不会与已有分片重名
var segNameRe = regexp.MustCompile(`^seg_[0-9]{1,18}\.ts$`)

// liveRenew 记录最近一次向某台考试机下发推流请求的时间，观看期间每 30 秒续期一次。
var (
	liveRenewMu sync.Mutex
	liveRenew   = map[string]time.Time{}
)

func (s *Server) renewLivePush(cid, clientID, by string) {
	liveRenewMu.Lock()
	last := liveRenew[clientID]
	due := time.Since(last) > 30*time.Second
	if due {
		liveRenew[clientID] = time.Now()
	}
	liveRenewMu.Unlock()
	if due {
		s.CtrlHub.DispatchCommand(cid, control.Scope{Type: "CLIENT", Target: clientID}, "REQUEST_LIVE_PUSH", map[string]interface{}{"quality": "smooth", "ttl_sec": 90}, by)
	}
}

// handlePushVideoSegment 接收考试机出站推送的分片（06 §5.1）。考试机只上传分片，播放列表由服务器生成。
// 若该机正处于事件录制窗口，分片同时写入录像目录。
func (s *Server) handlePushVideoSegment(w http.ResponseWriter, r *http.Request) {
	cid := safeSegment(r.PathValue("cid"))
	clientID := safeSegment(r.PathValue("clientId"))
	segFile := r.PathValue("file")
	if cid == "" || clientID == "" || !segNameRe.MatchString(segFile) {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid segment name"})
		return
	}
	if !s.verifyDeviceUpload(w, r, cid, clientID, "live") {
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 16*1024*1024))
	if err != nil || len(body) == 0 {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "read body failed"})
		return
	}
	now := s.NTP.Now()
	e := segFromRequest(segFile, r.Header.Get("X-Segment-Duration"), r.Header.Get("X-Segment-Start"), now)
	liveDir := filepath.Join(s.Cfg.DataDir, "streams", cid, clientID, "live")
	_ = os.MkdirAll(liveDir, 0755)
	_ = os.WriteFile(filepath.Join(liveDir, segFile), body, 0644)
	appendSegIndex(liveDir, e)
	// 直播缓冲保留 5 分钟（教练延迟观看最多 5 分钟）
	pruneLiveDir(liveDir, 5*time.Minute, now)

	var recID, endTime, maxEndTime string
	err = s.Store.DB.QueryRow(`
		SELECT id, end_time, max_end_time FROM video_recordings
		WHERE contest_id = ? AND client_id = ? AND status = 'RECORDING'
		ORDER BY created_at DESC LIMIT 1
	`, cid, clientID).Scan(&recID, &endTime, &maxEndTime)
	if err == nil && recID != "" {
		nowISO := now.Format(time.RFC3339)
		if (endTime != "" && nowISO > endTime) || (maxEndTime != "" && nowISO > maxEndTime) {
			_, _ = s.Store.DB.Exec(`UPDATE video_recordings SET status = 'COMPLETED' WHERE id = ?`, recID)
		} else {
			recDir := filepath.Join(s.Cfg.DataDir, "recordings", cid, recID)
			_ = os.MkdirAll(recDir, 0755)
			_ = os.WriteFile(filepath.Join(recDir, segFile), body, 0644)
			appendSegIndex(recDir, e)
		}
	}
	respondJSON(w, http.StatusOK, map[string]bool{"stored": true})
}

// handleBackfillVideoSegment 接收事件触发后考试机上传的事件前缓存分片（B-03）。只接受属于该考试机的录像窗口。
func (s *Server) handleBackfillVideoSegment(w http.ResponseWriter, r *http.Request) {
	cid := safeSegment(r.PathValue("cid"))
	clientID := safeSegment(r.PathValue("clientId"))
	recID := safeSegment(r.PathValue("recId"))
	segFile := r.PathValue("file")
	if cid == "" || clientID == "" || recID == "" || !segNameRe.MatchString(segFile) {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid backfill target"})
		return
	}
	if !s.verifyDeviceUpload(w, r, cid, clientID, "backfill") {
		return
	}
	var owner string
	if err := s.Store.DB.QueryRow(`SELECT client_id FROM video_recordings WHERE id = ? AND contest_id = ?`, recID, cid).Scan(&owner); err != nil || owner != clientID {
		respondJSON(w, http.StatusForbidden, map[string]string{"error": "录像窗口不存在或不属于该设备"})
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 16*1024*1024))
	if err != nil || len(body) == 0 {
		respondJSON(w, http.StatusBadRequest, map[string]string{"error": "read body failed"})
		return
	}
	e := segFromRequest(segFile, r.Header.Get("X-Segment-Duration"), r.Header.Get("X-Segment-Start"), s.NTP.Now())
	recDir := filepath.Join(s.Cfg.DataDir, "recordings", cid, recID)
	_ = os.MkdirAll(recDir, 0755)
	_ = os.WriteFile(filepath.Join(recDir, segFile), body, 0644)
	appendSegIndex(recDir, e)
	respondJSON(w, http.StatusOK, map[string]bool{"backfilled": true})
}

// TriggerEventRecording implements the 06 §5.3 state machine:
// - Backfills 10 minutes prior from exam client local cache
// - Records until 5 minutes after event ends (capped at 30 minutes from first trigger)
// - Merges overlapping events within the 30-minute window
func (s *Server) TriggerEventRecording(cid, teamID, seatCode, clientID, triggerType, eventSummary string) string {
	now := s.NTP.Now()
	if clientID == "" && teamID != "" {
		_ = s.Store.DB.QueryRow(`
			SELECT COALESCE(d.client_id,''), COALESCE(st.seat_code,'')
			FROM seat_assignments sa
			LEFT JOIN seats st ON st.id = sa.seat_id
			LEFT JOIN devices d ON d.seat_id = sa.seat_id
			WHERE sa.contest_id = ? AND sa.team_id = ?
			LIMIT 1
		`, cid, teamID).Scan(&clientID, &seatCode)
	}
	postEnd := now.Add(5 * time.Minute).Format(time.RFC3339)

	// Check for an existing active RECORDING window that hasn't hit its 30-min cap
	var existingID, maxEnd, evRaw string
	err := s.Store.DB.QueryRow(`
		SELECT id, max_end_time, events_json FROM video_recordings
		WHERE contest_id = ? AND team_id = ? AND status = 'RECORDING'
		ORDER BY created_at DESC LIMIT 1
	`, cid, teamID).Scan(&existingID, &maxEnd, &evRaw)
	if err == nil && existingID != "" && now.Format(time.RFC3339) < maxEnd {
		var evs []map[string]string
		_ = json.Unmarshal([]byte(evRaw), &evs)
		evs = append(evs, map[string]string{"time": now.Format(time.RFC3339), "summary": eventSummary})
		evBytes, _ := json.Marshal(evs)
		_, _ = s.Store.DB.Exec(`UPDATE video_recordings SET events_json = ? WHERE id = ?`, string(evBytes), existingID)
		// 结束时间按最新事件重新计算（只推迟不提前），上限仍从第一个事件起算
		s.extendRecordingTo(cid, teamID, now.Add(recordingTail))
		return existingID
	}

	b := make([]byte, 5)
	_, _ = rand.Read(b)
	recID := "rec_" + hex.EncodeToString(b)
	backfillFrom := now.Add(-10 * time.Minute).Format(time.RFC3339)
	var prevEnd string
	_ = s.Store.DB.QueryRow(`SELECT COALESCE(MAX(end_time),'') FROM video_recordings WHERE contest_id = ? AND team_id = ? AND status = 'COMPLETED'`, cid, teamID).Scan(&prevEnd)
	if prevEnd > backfillFrom && prevEnd < now.Format(time.RFC3339) {
		backfillFrom = prevEnd
	}
	maxEndTime := now.Add(30 * time.Minute).Format(time.RFC3339)
	evs := []map[string]string{{"time": now.Format(time.RFC3339), "summary": eventSummary}}
	evBytes, _ := json.Marshal(evs)

	_, _ = s.Store.DB.Exec(`
		INSERT INTO video_recordings (id, contest_id, team_id, seat_code, client_id, trigger_type, start_time, backfill_from, end_time, max_end_time, status, events_json, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 'RECORDING', ?, ?)
	`, recID, cid, teamID, seatCode, clientID, triggerType, now.Format(time.RFC3339), backfillFrom, postEnd, maxEndTime, string(evBytes), now.Format(time.RFC3339))

	// Instruct exam client to start outbound live push & low-priority 10-min backfill upload
	if clientID != "" {
		s.CtrlHub.DispatchCommand(cid, control.Scope{Type: "CLIENT", Target: clientID}, "START_STREAM_AND_BACKFILL", map[string]interface{}{
			"recording_id":  recID,
			"backfill_from": backfillFrom,
			"duration_sec":  300,
		}, "system")
	}
	return recID
}

// handleGetLiveStreamInfo validates proctor or coach permissions and returns a short-lived signed watch URL (S2-01, 07 §8.1).
func (s *Server) handleGetLiveStreamInfo(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	target := r.PathValue("seatId")
	subj := s.resolveRequestSubject(r)
	if subj == nil {
		respondJSON(w, http.StatusUnauthorized, map[string]string{"error": "请先登录"})
		return
	}

	// Resolve target (can be seat_id, seat_code, or team_id)
	var seatID, seatCode, roomID, teamID, teamName, orgID, coachUID, clientID, devStatus string
	err := s.Store.DB.QueryRow(`
		SELECT COALESCE(st.id,''), COALESCE(st.seat_code,''), COALESCE(st.room_id,''),
		       t.id, t.name, COALESCE(t.org_id,''), COALESCE(t.coach_user_id,''),
		       COALESCE(d.client_id,''), COALESCE(d.status,'offline')
		FROM teams t
		LEFT JOIN seat_assignments sa ON sa.contest_id = t.contest_id AND sa.team_id = t.id
		LEFT JOIN seats st ON st.id = sa.seat_id
		LEFT JOIN devices d ON d.seat_id = sa.seat_id
		WHERE t.contest_id = ? AND (t.id = ? OR st.id = ? OR st.seat_code = ?)
		LIMIT 1
	`, cid, target, target, target).Scan(&seatID, &seatCode, &roomID, &teamID, &teamName, &orgID, &coachUID, &clientID, &devStatus)
	if err != nil {
		respondJSON(w, http.StatusNotFound, map[string]string{"error": "未找到对应的机位或参赛单位"})
		return
	}

	delaySec := 0
	watermark := ""
	var roleMode string

	if subj.AllowsTarget("proctor.live", cid, roomID, orgID, teamID) || subj.AllowsTarget("dossier.video", cid, roomID, orgID, teamID) {
		roleMode = "proctor"
	} else if subj.HasPerm("coach.live") {
		roleMode = "coach"
		var liveEnabled int
		var livePeriod, examStage string
		_ = s.Store.DB.QueryRow(`
			SELECT COALESCE(coach_live_enabled,0), COALESCE(coach_live_period,'running'),
			       COALESCE(coach_live_delay_sec,60), COALESCE(exam_stage,'PRE_LOCKED')
			FROM contests WHERE id = ?
		`, cid).Scan(&liveEnabled, &livePeriod, &delaySec, &examStage)

		if liveEnabled != 1 {
			respondJSON(w, http.StatusForbidden, map[string]string{"error": "主办方已关闭画面查看", "code": "COACH_LIVE_DISABLED"})
			return
		}
		if !isCoachPeriodOpen(livePeriod, examStage, s.CDS.IsContestFrozenForPublic(cid)) {
			respondJSON(w, http.StatusForbidden, map[string]string{"error": "当前时段未开放画面查看", "code": "COACH_PERIOD_CLOSED"})
			return
		}
		// Strict guided-team check (07 §8.1, F-MB-07b)
		if !subj.GuidesTeam("coach.live", cid, roomID, orgID, teamID, coachUID) {
			respondJSON(w, http.StatusForbidden, map[string]string{"error": "只能查看本人指导的队伍画面"})
			return
		}
		watermark = fmt.Sprintf("%s · %s", subj.DisplayName, s.NTP.Now().Format("15:04:05"))
		s.auditFromReq(r, cid, "教练查看画面", "team", teamID, fmt.Sprintf("%s 查看 %s (%s) 画面，延迟 %d 秒", subj.DisplayName, teamName, seatCode, delaySec), "low")
	} else {
		respondJSON(w, http.StatusForbidden, map[string]string{"error": "你没有查看实时画面的权限"})
		return
	}

	// 权限通过后再说明画面为何不可用（B-06）：录像仍可查看，只是没有实时画面
	unavailable := ""
	switch {
	case seatID == "":
		unavailable = "该队伍尚未分配机位，暂无实时画面"
	case clientID == "":
		unavailable = "该机位尚未绑定考试机，暂无实时画面"
	case devStatus != "online":
		unavailable = "考试机离线，暂无实时画面"
	default:
		unavailable = s.liveVideoProblem(clientID)
	}
	// Request on-demand outbound stream from exam machine (06 §5.1)
	if clientID != "" {
		quality := r.URL.Query().Get("quality")
		if quality == "" {
			quality = "smooth" // 720p 5fps default; "hd" 1080p 15fps on fullscreen
		}
		s.CtrlHub.DispatchCommand(cid, control.Scope{Type: "CLIENT", Target: clientID}, "REQUEST_LIVE_PUSH", map[string]interface{}{
			"quality": quality,
			"ttl_sec": 90,
		}, subj.Username)
	}

	tok := s.signWatchToken(watchClaims{
		ContestID: cid,
		TeamID:    teamID,
		SeatCode:  seatCode,
		Viewer:    subj.Username,
		Role:      roleMode,
		DelaySec:  delaySec,
		Watermark: watermark,
		Exp:       time.Now().Add(10 * time.Minute).Unix(),
	})

	// 录像窗口与事件（B-05）：只给监考视角；教练只能看延迟直播
	var recordings, events []map[string]any
	if roleMode == "proctor" {
		recordings, events = s.playerTimeline(cid, teamID, subj.Username)
	}
	var contestStart string
	_ = s.Store.DB.QueryRow(`SELECT COALESCE(start_time,'') FROM contests WHERE id = ?`, cid).Scan(&contestStart)
	respondJSON(w, http.StatusOK, map[string]interface{}{
		"server_now":         s.NTP.Now().Format(time.RFC3339Nano),
		"contest_start":      contestStart,
		"recordings":         recordings,
		"events":             events,
		"contest_id":         cid,
		"team_id":            teamID,
		"team_name":          teamName,
		"seat_id":            seatID,
		"seat_code":          seatCode,
		"room_id":            roomID,
		"client_id":          clientID,
		"device_status":      devStatus,
		"watch_hls_url":      fmt.Sprintf("/api/v1/media/watch/%s/live.m3u8", tok),
		"delay_sec":          delaySec,
		"watermark":          watermark,
		"role_mode":          roleMode,
		"expires_in":         600,
		"unavailable_reason": unavailable,
	})
}

// handleWatchSignedMedia serves server-relayed HLS playlists/segments and preview frames using short-lived signed tokens.
// If the contest organizer turns off coach_live_enabled while a coach is watching, requests fail within 5s (F-MB-07c).
func (s *Server) handleWatchSignedMedia(w http.ResponseWriter, r *http.Request) {
	sig := r.PathValue("sig")
	rest := filepath.Base(r.PathValue("rest"))
	claims, ok := s.verifyWatchToken(sig)
	if !ok {
		http.Error(w, "观看凭证已过期，请刷新画面", http.StatusUnauthorized)
		return
	}

	if claims.Role == "coach" {
		var liveEnabled int
		_ = s.Store.DB.QueryRow(`SELECT COALESCE(coach_live_enabled,0) FROM contests WHERE id = ?`, claims.ContestID).Scan(&liveEnabled)
		if liveEnabled != 1 {
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"error":"主办方已关闭画面查看","code":"COACH_LIVE_DISABLED"}`))
			return
		}
		// 开放时段在每次取画面时都检查（S-04）：进入封榜或比赛结束后立即停止
		var livePeriod, examStage string
		_ = s.Store.DB.QueryRow(`SELECT COALESCE(coach_live_period,'running'), COALESCE(exam_stage,'PRE_LOCKED') FROM contests WHERE id = ?`, claims.ContestID).Scan(&livePeriod, &examStage)
		if !isCoachPeriodOpen(livePeriod, examStage, s.CDS.IsContestFrozenForPublic(claims.ContestID)) {
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"error":"当前时段未开放画面查看","code":"COACH_PERIOD_CLOSED"}`))
			return
		}
	}

	// 录像回放：凭证里带录像编号时，读取该录像目录
	if claims.RecID != "" {
		recDir := filepath.Join(s.Cfg.DataDir, "recordings", safeSegment(claims.ContestID), safeSegment(claims.RecID))
		if rest == "index.m3u8" {
			segs := readSegIndex(recDir)
			if len(segs) == 0 {
				http.Error(w, "该录像还没有画面", http.StatusNotFound)
				return
			}
			w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
			w.Header().Set("Cache-Control", "no-store")
			_, _ = w.Write([]byte(buildPlaylist(segs, false, 0, "")))
			return
		}
		if segNameRe.MatchString(rest) {
			w.Header().Set("Content-Type", "video/mp2t")
			http.ServeFile(w, r, filepath.Join(recDir, rest))
			return
		}
		http.NotFound(w, r)
		return
	}

	if s.serveTeamLive(w, r, claims.ContestID, claims.TeamID, rest, claims.Viewer, claims.DelaySec) {
		return
	}
	http.Error(w, "实时画面尚未就绪，请稍后重试", http.StatusNotFound)
}

func (s *Server) handleListTeamRecordings(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	tid := r.PathValue("tid")
	rows, err := s.Store.DB.Query(`
		SELECT id, seat_code, client_id, trigger_type, start_time, backfill_from, end_time, max_end_time, status, keep_forever, events_json, created_at
		FROM video_recordings WHERE contest_id = ? AND team_id = ? ORDER BY start_time ASC
	`, cid, tid)
	if err != nil {
		respondJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	defer rows.Close()
	out := []map[string]interface{}{}
	for rows.Next() {
		var id, scode, clid, ttype, st, bf, et, met, status, evRaw, cat string
		var keep int
		if rows.Scan(&id, &scode, &clid, &ttype, &st, &bf, &et, &met, &status, &keep, &evRaw, &cat) == nil {
			var evs []map[string]string
			_ = json.Unmarshal([]byte(evRaw), &evs)
			out = append(out, map[string]interface{}{
				"id":            id,
				"seat_code":     scode,
				"client_id":     clid,
				"trigger_type":  ttype,
				"start_time":    st,
				"backfill_from": bf,
				"end_time":      et,
				"max_end_time":  met,
				"status":        status,
				"keep_forever":  keep == 1,
				"events":        evs,
				"created_at":    cat,
			})
		}
	}
	respondJSON(w, http.StatusOK, out)
}

func (s *Server) handleManualRecordingStart(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	tid := r.PathValue("tid")
	recID := s.TriggerEventRecording(cid, tid, "", "", "manual", "工作人员手动开启录制")
	s.auditFromReq(r, cid, "手动开启事件录制", "team", tid, "录制窗口: "+recID, "low")
	respondJSON(w, http.StatusOK, map[string]string{"recording_id": recID})
}

func (s *Server) handleExtendOrStopRecording(w http.ResponseWriter, r *http.Request) {
	cid := r.PathValue("cid")
	rid := r.PathValue("rid")
	var req struct {
		Action     string `json:"action"` // extend | stop
		ExtendMins int    `json:"extend_minutes"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	if req.Action == "stop" {
		nowISO := s.NTP.Now().Format(time.RFC3339)
		_, _ = s.Store.DB.Exec(`UPDATE video_recordings SET status = 'COMPLETED', end_time = ? WHERE id = ? AND contest_id = ?`, nowISO, rid, cid)
		s.auditFromReq(r, cid, "手动停止录像", "recording", rid, "", "low")
		respondJSON(w, http.StatusOK, map[string]string{"status": "COMPLETED"})
		return
	}
	if req.ExtendMins <= 0 {
		req.ExtendMins = 10
	}
	var endRaw, maxRaw string
	if err := s.Store.DB.QueryRow(`SELECT end_time, max_end_time FROM video_recordings WHERE id = ? AND contest_id = ?`, rid, cid).Scan(&endRaw, &maxRaw); err != nil {
		respondJSON(w, http.StatusNotFound, map[string]string{"error": "录制记录不存在"})
		return
	}
	base, err := time.Parse(time.RFC3339, endRaw)
	if err != nil || base.Before(s.NTP.Now()) {
		base = s.NTP.Now()
	}
	nextEnd := base.Add(time.Duration(req.ExtendMins) * time.Minute).Format(time.RFC3339)
	if maxRaw != "" && nextEnd > maxRaw {
		nextEnd = maxRaw
	}
	_, _ = s.Store.DB.Exec(`UPDATE video_recordings SET end_time = ?, status = 'RECORDING' WHERE id = ?`, nextEnd, rid)
	if t, err := time.Parse(time.RFC3339, nextEnd); err == nil {
		var clientID string
		_ = s.Store.DB.QueryRow(`SELECT COALESCE(client_id,'') FROM video_recordings WHERE id = ?`, rid).Scan(&clientID)
		s.ensureRecordingPush(cid, rid, clientID, t, true)
	}
	s.auditFromReq(r, cid, "延长事件录制", "recording", rid, fmt.Sprintf("+%d 分钟", req.ExtendMins), "low")
	respondJSON(w, http.StatusOK, map[string]string{"end_time": nextEnd})
}

// serveTeamLive 从服务器上的推流缓冲返回某队的直播播放列表或分片；不会访问考试机。
// 返回 false 表示画面尚未就绪（调用方负责返回 404）。delaySec>0 时只给 now-delay 之前已结束的分片（S-03）。
func (s *Server) serveTeamLive(w http.ResponseWriter, r *http.Request, cid, teamID, rest, viewer string, delaySec int) bool {
	var clientID string
	_ = s.Store.DB.QueryRow(`
		SELECT COALESCE(d.client_id,'')
		FROM seat_assignments sa
		JOIN devices d ON d.seat_id = sa.seat_id
		WHERE sa.contest_id = ? AND sa.team_id = ?
		LIMIT 1
	`, cid, teamID).Scan(&clientID)
	if clientID == "" {
		return false
	}
	liveDir := filepath.Join(s.Cfg.DataDir, "streams", safeSegment(cid), safeSegment(clientID), "live")
	if rest == "live.m3u8" {
		// 观看期间持续续期推流
		s.renewLivePush(cid, clientID, viewer)
		segs := readSegIndex(liveDir)
		if delaySec > 0 {
			cut := s.NTP.Now().Add(-time.Duration(delaySec) * time.Second).UnixMilli()
			kept := segs[:0]
			for _, e := range segs {
				if e.StartMs+int64(e.Dur*1000) <= cut {
					kept = append(kept, e)
				}
			}
			segs = kept
		}
		if len(segs) == 0 {
			return false
		}
		w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write([]byte(buildPlaylist(segs, true, 6, "")))
		return true
	}
	if segNameRe.MatchString(rest) {
		if _, err := os.Stat(filepath.Join(liveDir, rest)); err == nil {
			// 延迟观看时分片同样要过延迟线，防止直接猜分片名取到最新画面（S-03）
			if delaySec > 0 {
				cut := s.NTP.Now().Add(-time.Duration(delaySec) * time.Second).UnixMilli()
				ok := false
				for _, e := range readSegIndex(liveDir) {
					if e.Name == rest {
						ok = e.StartMs+int64(e.Dur*1000) <= cut
						break
					}
				}
				if !ok {
					respondJSON(w, http.StatusForbidden, map[string]string{"error": "该画面尚未到可观看时间"})
					return true
				}
			}
			w.Header().Set("Content-Type", "video/mp2t")
			http.ServeFile(w, r, filepath.Join(liveDir, rest))
			return true
		}
	}
	return false
}
