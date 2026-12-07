package api

import (
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestIntegrationsP2(t *testing.T) {
	srv, mux := newTestAPIServer(t)
	db := srv.Store.DB
	admin := srv.Store.AdminToken()
	_, _ = db.Exec(`INSERT INTO contests (id, name, exam_stage, created_at) VALUES ('c_i', 'i', 'PREP', ?)`, time.Now().Format(time.RFC3339))

	if rec, _ := doReqJSON(t, mux, http.MethodPost, "/api/v1/contests/c_i/integrations/accounts", admin, map[string]interface{}{"tool_type": "resolver", "name": "滚榜", "allowed_cidrs": []string{"10.0.0/8"}}); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad cidr = %d", rec.Code)
	}
	rec, b := doReqJSON(t, mux, http.MethodPost, "/api/v1/contests/c_i/integrations/accounts", admin, map[string]interface{}{"tool_type": "resolver", "name": "滚榜", "allowed_cidrs": []string{"10.30.8.0/24"}})
	if rec.Code != 200 {
		t.Fatalf("create = %d %v", rec.Code, b)
	}
	aid, user, pass := b["id"].(string), b["username"].(string), b["password_once"].(string)
	if sn, _ := b["snippets"].(map[string]interface{}); sn["启动参数"] == nil {
		t.Fatalf("snippets = %v", b["snippets"])
	}

	basic := func(u, p, remote string) string {
		req := httptest.NewRequest(http.MethodGet, "/api/contests/c_i", nil)
		req.RemoteAddr = remote
		req.Header.Set("Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte(u+":"+p)))
		_, role := srv.CDS.ResolveCaller(req)
		return role
	}
	if role := basic(user, pass, "192.168.1.5:5000"); role == "analyst" {
		t.Fatalf("source outside cidr accepted")
	}
	if role := basic(user, pass, "10.30.8.21:5000"); role != "analyst" {
		t.Fatalf("allowed source role = %q", role)
	}
	_ = basic(user, "wrong", "10.30.8.21:5000")

	// 重置后旧密码失效
	_, rb := doReqJSON(t, mux, http.MethodPost, "/api/v1/contests/c_i/integrations/accounts/"+aid+"/reset", admin, nil)
	if role := basic(user, pass, "10.30.8.21:5000"); role == "analyst" {
		t.Fatalf("old password still works")
	}
	newPass := rb["password_once"].(string)
	// 停用
	_, _ = doReqJSON(t, mux, http.MethodPut, "/api/v1/contests/c_i/integrations/accounts/"+aid, admin, map[string]interface{}{"disabled": true, "verified": true})
	if role := basic(user, newPass, "10.30.8.21:5000"); role == "analyst" {
		t.Fatalf("disabled account accepted")
	}

	rec, _ = doReqJSON(t, mux, http.MethodGet, "/api/v1/contests/c_i/integrations/logs", admin, nil)
	for _, k := range []string{`"event_kind":"connect"`, `"event_kind":"denied"`, `"event_kind":"auth_failed"`} {
		if !contains(rec.Body.String(), k) {
			t.Fatalf("logs missing %s: %s", k, rec.Body)
		}
	}
	_, ov := doReqJSON(t, mux, http.MethodGet, "/api/v1/contests/c_i/integrations/overview", admin, nil)
	if ov["tools"].(map[string]interface{})["resolver"] == nil || len(ov["presets"].([]interface{})) == 0 {
		t.Fatalf("overview = %v", ov)
	}
	if rec, _ := doReqJSON(t, mux, http.MethodPost, "/api/v1/contests/c_i/integrations/presentation", admin, map[string]interface{}{"uids": []string{}, "presentation": "scoreboard"}); rec.Code != http.StatusBadRequest {
		t.Fatalf("empty uids = %d", rec.Code)
	}
	req := httptest.NewRequest(http.MethodGet, "/api/v1/contests/c_i/integrations/commentary-pack", nil)
	req.Header.Set("Authorization", "Bearer "+admin)
	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, req)
	if rr.Code != 200 || rr.Body.Len() < 100 {
		t.Fatalf("pack = %d %d", rr.Code, rr.Body.Len())
	}
}
