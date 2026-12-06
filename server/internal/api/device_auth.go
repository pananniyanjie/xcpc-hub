package api

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"net/http"
	"strings"
	"sync"
	"time"
)

// 设备凭据（B-04 / L-02）。
//
// 考试端首次拉取启动配置时由服务器签发（首次信任）：之后不再重复签发，丢失时由管理员在设备管理中重置。
// 视频上传、检录推进等设备接口用 X-Device-Token 头证明“我就是这台考试机”，伪造 client_id 不再能写入他人的录像。
// 服务器只保存凭据的哈希。

func hashDeviceToken(tok string) string {
	h := sha256.Sum256([]byte("xcpc-device-v1:" + tok))
	return hex.EncodeToString(h[:])
}

// issueDeviceToken 若该设备还没有凭据则签发一个并返回明文；已有凭据返回空串。
func (s *Server) issueDeviceToken(clientID, contestID string) string {
	if clientID == "" {
		return ""
	}
	var n int
	_ = s.Store.DB.QueryRow(`SELECT COUNT(*) FROM device_credentials WHERE client_id = ?`, clientID).Scan(&n)
	if n > 0 {
		return ""
	}
	b := make([]byte, 24)
	_, _ = rand.Read(b)
	tok := "dvt_" + hex.EncodeToString(b)
	res, err := s.Store.DB.Exec(`INSERT INTO device_credentials (client_id, token_hash, contest_id, issued_at) VALUES (?, ?, ?, ?) ON CONFLICT(client_id) DO NOTHING`,
		clientID, hashDeviceToken(tok), contestID, s.NTP.Now().Format(time.RFC3339))
	if err != nil {
		return ""
	}
	if k, _ := res.RowsAffected(); k == 0 {
		return ""
	}
	return tok
}

// deviceTokenValid 校验请求头中的设备凭据是否属于 clientID。
func (s *Server) deviceTokenValid(r *http.Request, clientID string) bool {
	tok := strings.TrimSpace(r.Header.Get("X-Device-Token"))
	if tok == "" || clientID == "" {
		return false
	}
	var stored string
	if err := s.Store.DB.QueryRow(`SELECT token_hash FROM device_credentials WHERE client_id = ?`, clientID).Scan(&stored); err != nil {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(stored), []byte(hashDeviceToken(tok))) == 1
}

// deviceInContest 设备凭据有效，且该设备属于此赛事：本赛事有它的排座、设备表登记在本赛事，或凭据就是在本赛事签发的。
// 防止持有凭据的设备往其他赛事写录像、补传告警或提交打印（B-04）。
func (s *Server) deviceInContest(r *http.Request, clientID, cid string) bool {
	if cid == "" || !s.deviceTokenValid(r, clientID) {
		return false
	}
	var n int
	_ = s.Store.DB.QueryRow(`SELECT
		(SELECT COUNT(*) FROM device_credentials WHERE client_id = ? AND contest_id = ?) +
		(SELECT COUNT(*) FROM devices WHERE client_id = ? AND contest_id = ?) +
		(SELECT COUNT(*) FROM seat_assignments WHERE contest_id = ? AND device_id = ?)`,
		clientID, cid, clientID, cid, cid, clientID).Scan(&n)
	return n > 0
}

// deviceSeatTeam 设备在该赛事机位上的队伍（未排座返回空）
func (s *Server) deviceSeatTeam(cid, clientID string) (team, room, seat string) {
	_ = s.Store.DB.QueryRow(`SELECT COALESCE(sa.team_id,''), COALESCE(st.room_id,''), COALESCE(st.seat_code,'')
		FROM devices d JOIN seat_assignments sa ON sa.seat_id = d.seat_id AND sa.contest_id = ?
		LEFT JOIN seats st ON st.id = d.seat_id WHERE d.client_id = ?`, cid, clientID).Scan(&team, &room, &seat)
	return
}

// 单台设备上传限额：每分钟最多 90 个分片、64 MB（正常 2 秒一段约 30 段/分钟，事件回溯会短时加速）。
type uploadWindow struct {
	start time.Time
	count int
	bytes int64
}

var (
	uploadMu      sync.Mutex
	uploadWindows = map[string]*uploadWindow{}
)

// 单设备每分钟上传额度。实时推流（2 秒一段）约 30 段/分钟；事件回溯要在几分钟内补传最多 15 分钟（约 450 段）的缓存，
// 两者分开计额，回溯不会挤掉实时画面。每段约 0.3–0.5 MB（5 帧/秒全屏）。
const (
	liveUploadPerMin       = 90
	liveUploadBytesPerMin  = 64 << 20
	backfillUploadPerMin   = 240
	backfillUploadBytesMin = 128 << 20
)

func allowDeviceUpload(clientID, kind string, size int64) bool {
	uploadMu.Lock()
	defer uploadMu.Unlock()
	maxCount, maxBytes := liveUploadPerMin, int64(liveUploadBytesPerMin)
	if kind == "backfill" {
		maxCount, maxBytes = backfillUploadPerMin, int64(backfillUploadBytesMin)
	}
	key := clientID + "|" + kind
	w := uploadWindows[key]
	now := time.Now()
	if w == nil || now.Sub(w.start) > time.Minute {
		w = &uploadWindow{start: now}
		uploadWindows[key] = w
	}
	if w.count >= maxCount || w.bytes+size > maxBytes {
		return false
	}
	w.count++
	w.bytes += size
	return true
}

// verifyDeviceUpload 校验视频上传：设备凭据、单设备限额、磁盘余量。失败时已写好响应。
func (s *Server) verifyDeviceUpload(w http.ResponseWriter, r *http.Request, cid, clientID, kind string) bool {
	if !s.deviceInContest(r, clientID, cid) {
		respondJSON(w, http.StatusUnauthorized, map[string]string{"error": "设备凭据无效，请重启考试端；仍失败请在设备管理中重置该设备凭据"})
		return false
	}
	if !allowDeviceUpload(clientID, kind, r.ContentLength) {
		w.Header().Set("Retry-After", "5")
		respondJSON(w, http.StatusTooManyRequests, map[string]string{"error": "上传过于频繁"})
		return false
	}
	if _, free, ok := diskUsage(s.Cfg.DataDir); ok && free < 1<<30 {
		respondJSON(w, http.StatusInsufficientStorage, map[string]string{"error": "服务器磁盘空间不足"})
		return false
	}
	return true
}

// handleResetDeviceCredential POST /api/v1/devices/{id}/credential/reset —— 设备重装或凭据丢失后，允许重新签发。
func (s *Server) handleResetDeviceCredential(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var room string
	_ = s.Store.DB.QueryRow(`SELECT room_id FROM devices WHERE client_id = ?`, id).Scan(&room)
	if subj := s.resolveRequestSubject(r); subj != nil && room != "" && !subj.AllowsRoom(room) {
		respondJSON(w, http.StatusForbidden, map[string]string{"error": "你没有该机房的访问权限"})
		return
	}
	_, _ = s.Store.DB.Exec(`DELETE FROM device_credentials WHERE client_id = ?`, id)
	s.auditFromReq(r, "", "重置设备凭据", "device", id, "设备下次拉取启动配置时重新签发", "high")
	respondJSON(w, http.StatusOK, map[string]any{"ok": true})
}
