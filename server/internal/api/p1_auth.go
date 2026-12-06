package api

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"
)

// 登录页（原型 prototype/login.html）：
//  1. 连续输错密码的次数限制（提示“还可以尝试 N 次”，超过后暂时锁定）；
//  2. 扫码登录：电脑端展示二维码，已登录的手机扫码并确认后，电脑端自动登录。

const (
	loginMaxFails   = 5
	loginFailWindow = 15 * time.Minute
	loginLockFor    = 5 * time.Minute
	qrSessionTTL    = 2 * time.Minute
)

type loginAttempt struct {
	fails       int
	firstFailAt time.Time
	lockedUntil time.Time
}

var (
	loginMu       sync.Mutex
	loginAttempts = map[string]*loginAttempt{}
)

func loginKey(username string) string { return strings.ToLower(strings.TrimSpace(username)) }

// loginLockedFor 返回该账号剩余的锁定时长（0 表示未锁定）。
func loginLockedFor(username string) time.Duration {
	loginMu.Lock()
	defer loginMu.Unlock()
	a := loginAttempts[loginKey(username)]
	if a == nil {
		return 0
	}
	if d := time.Until(a.lockedUntil); d > 0 {
		return d
	}
	return 0
}

// loginFailed 记一次失败并返回剩余可尝试次数；为 0 时账号已被锁定。
func loginFailed(username string) int {
	loginMu.Lock()
	defer loginMu.Unlock()
	k := loginKey(username)
	now := time.Now()
	a := loginAttempts[k]
	if a == nil || now.Sub(a.firstFailAt) > loginFailWindow || (!a.lockedUntil.IsZero() && now.After(a.lockedUntil)) {
		a = &loginAttempt{firstFailAt: now}
		loginAttempts[k] = a
	}
	a.fails++
	if a.fails >= loginMaxFails {
		a.lockedUntil = now.Add(loginLockFor)
		return 0
	}
	return loginMaxFails - a.fails
}

func loginSucceeded(username string) {
	loginMu.Lock()
	delete(loginAttempts, loginKey(username))
	loginMu.Unlock()
}

func respondLoginLocked(w http.ResponseWriter, d time.Duration) {
	mins := int(d.Minutes()) + 1
	respondJSON(w, http.StatusTooManyRequests, map[string]interface{}{
		"error":      fmt.Sprintf("密码错误次数过多，请 %d 分钟后再试", mins),
		"locked_sec": int(d.Seconds()),
	})
}

func respondLoginFailed(w http.ResponseWriter, username, msg string) {
	left := loginFailed(username)
	if left == 0 {
		respondLoginLocked(w, loginLockFor)
		return
	}
	respondJSON(w, http.StatusUnauthorized, map[string]interface{}{
		"error":              fmt.Sprintf("%s，还可以尝试 %d 次", msg, left),
		"remaining_attempts": left,
	})
}

/* ---------------- 扫码登录 ---------------- */

type qrLoginSession struct {
	status      string // pending | scanned | approved
	expiresAt   time.Time
	scannedBy   string
	token       string
	defaultHome string
}

var (
	qrSessMu sync.Mutex
	qrSess   = map[string]*qrLoginSession{}
)

func newQRSessionID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func getQRSession(id string) *qrLoginSession {
	now := time.Now()
	for k, v := range qrSess {
		if now.After(v.expiresAt) {
			delete(qrSess, k)
		}
	}
	return qrSess[id]
}

// POST /api/v1/auth/qr-session —— 电脑端申请二维码
func (s *Server) handleCreateQRSession(w http.ResponseWriter, _ *http.Request) {
	id := newQRSessionID()
	qrSessMu.Lock()
	getQRSession("") // 顺带清理过期会话
	qrSess[id] = &qrLoginSession{status: "pending", expiresAt: time.Now().Add(qrSessionTTL)}
	qrSessMu.Unlock()
	respondJSON(w, http.StatusOK, map[string]interface{}{
		"session_id": id,
		"qr_text":    "XCPC1:WEBLOGIN:" + id,
		"expires_in": int(qrSessionTTL.Seconds()),
	})
}

// GET /api/v1/auth/qr-session/{sid} —— 电脑端轮询；确认后只返回一次登录凭证
func (s *Server) handlePollQRSession(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("sid")
	qrSessMu.Lock()
	defer qrSessMu.Unlock()
	q := getQRSession(id)
	if q == nil {
		respondJSON(w, http.StatusOK, map[string]string{"status": "expired"})
		return
	}
	out := map[string]interface{}{"status": q.status, "scanned_by": q.scannedBy, "expires_in": int(time.Until(q.expiresAt).Seconds())}
	if q.status == "approved" {
		out["token"] = q.token
		out["default_home"] = q.defaultHome
		delete(qrSess, id)
	}
	respondJSON(w, http.StatusOK, out)
}

// POST /api/v1/auth/qr-session/{sid}/scan {confirm} —— 已登录的手机扫码；confirm=true 时完成登录
func (s *Server) handleScanQRSession(w http.ResponseWriter, r *http.Request) {
	subj := s.resolveRequestSubject(r)
	if subj == nil || subj.Username == "" {
		respondJSON(w, http.StatusUnauthorized, map[string]string{"error": "请先在手机上登录"})
		return
	}
	var req struct {
		Confirm bool `json:"confirm"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	var tok string
	if err := s.Store.DB.QueryRow(`SELECT api_token FROM portal_users WHERE username = ? AND COALESCE(status,'active') != 'disabled'`, subj.Username).Scan(&tok); err != nil || tok == "" {
		respondJSON(w, http.StatusForbidden, map[string]string{"error": "当前账号不能用于扫码登录"})
		return
	}
	id := r.PathValue("sid")
	qrSessMu.Lock()
	defer qrSessMu.Unlock()
	q := getQRSession(id)
	if q == nil {
		respondJSON(w, http.StatusGone, map[string]string{"error": "二维码已过期，请在电脑上刷新"})
		return
	}
	if q.status == "approved" {
		respondJSON(w, http.StatusConflict, map[string]string{"error": "该二维码已使用"})
		return
	}
	name := subj.DisplayName
	if name == "" {
		name = subj.Username
	}
	q.scannedBy = name
	if !req.Confirm {
		q.status = "scanned"
		respondJSON(w, http.StatusOK, map[string]string{"status": "scanned"})
		return
	}
	q.status = "approved"
	q.token = tok
	q.defaultHome = subj.DefaultHome
	if q.defaultHome == "" {
		q.defaultHome = "/console"
	}
	_, _ = s.Store.DB.Exec(`UPDATE portal_users SET last_login_at = ? WHERE username = ?`, time.Now().Format(time.RFC3339), subj.Username)
	s.auditFromReq(r, "", "扫码登录电脑端", "account", subj.Username, "通过手机确认登录", "low")
	respondJSON(w, http.StatusOK, map[string]string{"status": "approved"})
}
