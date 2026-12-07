package api

import (
	"net/http"
	"strings"
	"testing"
)

func TestLoginAttemptLimitAndQRSession(t *testing.T) {
	srv, mux := newTestAPIServer(t)
	seedStaffAccount(t, srv.Store, "uL", "limit_user", "tok_limit", "role_proctor", "", nil)
	defer loginSucceeded("limit_user")

	for i := 1; i <= 4; i++ {
		rec, body := doReqJSON(t, mux, http.MethodPost, "/api/v1/auth/login", "", map[string]string{"username": "limit_user", "password": "bad"})
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("attempt %d: %d", i, rec.Code)
		}
		if int(body["remaining_attempts"].(float64)) != 5-i {
			t.Fatalf("attempt %d remaining = %v", i, body["remaining_attempts"])
		}
	}
	if rec, _ := doReqJSON(t, mux, http.MethodPost, "/api/v1/auth/login", "", map[string]string{"username": "limit_user", "password": "bad"}); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("5th attempt = %d", rec.Code)
	}
	// 锁定期间即使密码正确也拒绝
	if rec, _ := doReqJSON(t, mux, http.MethodPost, "/api/v1/auth/login", "", map[string]string{"username": "limit_user", "password": "h"}); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("locked login = %d", rec.Code)
	}

	// 扫码登录：申请 → 手机扫码 → 确认 → 电脑端拿到凭证（只返回一次）
	rec, body := doReqJSON(t, mux, http.MethodPost, "/api/v1/auth/qr-session", "", nil)
	if rec.Code != 200 || !strings.HasPrefix(body["qr_text"].(string), "XCPC1:WEBLOGIN:") {
		t.Fatalf("create: %d %v", rec.Code, body)
	}
	sid := body["session_id"].(string)
	if rec, _ := doReqJSON(t, mux, http.MethodPost, "/api/v1/auth/qr-session/"+sid+"/scan", "", map[string]bool{"confirm": true}); rec.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous scan = %d", rec.Code)
	}
	if rec, _ := doReqJSON(t, mux, http.MethodPost, "/api/v1/auth/qr-session/"+sid+"/scan", "tok_limit", map[string]bool{"confirm": false}); rec.Code != 200 {
		t.Fatalf("scan = %d", rec.Code)
	}
	if _, b := doReqJSON(t, mux, http.MethodGet, "/api/v1/auth/qr-session/"+sid, "", nil); b["status"] != "scanned" || b["token"] != nil {
		t.Fatalf("after scan: %v", b)
	}
	if rec, _ := doReqJSON(t, mux, http.MethodPost, "/api/v1/auth/qr-session/"+sid+"/scan", "tok_limit", map[string]bool{"confirm": true}); rec.Code != 200 {
		t.Fatalf("confirm = %d", rec.Code)
	}
	if _, b := doReqJSON(t, mux, http.MethodGet, "/api/v1/auth/qr-session/"+sid, "", nil); b["status"] != "approved" || b["token"] != "tok_limit" {
		t.Fatalf("approved poll: %v", b)
	}
	if _, b := doReqJSON(t, mux, http.MethodGet, "/api/v1/auth/qr-session/"+sid, "", nil); b["status"] != "expired" {
		t.Fatalf("token must be single-use: %v", b)
	}
}
