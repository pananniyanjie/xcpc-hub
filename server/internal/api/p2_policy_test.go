package api

import (
	"net/http"
	"testing"
	"time"
)

func TestPolicyP2(t *testing.T) {
	srv, mux := newTestAPIServer(t)
	db := srv.Store.DB
	admin := srv.Store.AdminToken()
	now := time.Now().Format(time.RFC3339)
	_, _ = db.Exec(`INSERT INTO contests (id, name, exam_stage, created_at) VALUES ('c_p', 'p', 'PREP', ?)`, now)

	// 尚未保存时 network_saved=false
	_, ov := doReqJSON(t, mux, http.MethodGet, "/api/v1/contests/c_p/policy/overview", admin, nil)
	if ov["network_saved"] != false {
		t.Fatalf("overview = %v", ov)
	}
	// 保存全部机房策略 → 记录版本
	rec, b := doReqJSON(t, mux, http.MethodPut, "/api/v1/contests/c_p/network-policy", admin, map[string]interface{}{"enforce_mode": "AUDIT_ONLY", "allowed_domains": []string{"oj.example.com"}})
	if rec.Code != 200 {
		t.Fatalf("save = %d %v", rec.Code, b)
	}
	_, ov = doReqJSON(t, mux, http.MethodGet, "/api/v1/contests/c_p/policy/overview", admin, nil)
	if ov["network_saved"] != true || ov["last_push"] == nil {
		t.Fatalf("overview after save = %v", ov)
	}

	// 环境学习按机房建的规则包不能覆盖网络策略
	_, _ = db.Exec(`INSERT INTO learning_samples (id, contest_id, room_id, category, fingerprint, display_value, last_seen_at) VALUES ('ls1','c_p','r1','PROCESS','qq.exe','QQ',?)`, now)
	if rec, _ := doReqJSON(t, mux, http.MethodPost, "/api/v1/contests/c_p/learning/tag", admin, map[string]interface{}{"sample_ids": []string{"ls1"}, "action": "BLOCK"}); rec.Code != 200 {
		t.Fatalf("tag = %d", rec.Code)
	}
	if p := srv.Proctor.GetNetworkPolicy("c_p", "r1"); p.EnforceMode != "AUDIT_ONLY" {
		t.Fatalf("room fallback = %v", p)
	}
	// 改标注不留旧规则
	_, _ = doReqJSON(t, mux, http.MethodPost, "/api/v1/contests/c_p/learning/tag", admin, map[string]interface{}{"sample_ids": []string{"ls1"}, "action": "IGNORE"})
	var n int
	_ = db.QueryRow(`SELECT COUNT(*) FROM policy_rules WHERE id LIKE 'rul_ls1_%'`).Scan(&n)
	if n != 1 {
		t.Fatalf("rules after retag = %d", n)
	}

	// 规则增改删
	rec, b = doReqJSON(t, mux, http.MethodPost, "/api/v1/contests/c_p/policy/rules", admin, map[string]interface{}{"category": "PROCESS", "pattern": "sunlogin", "match_type": "contains", "action": "BLOCK", "severity": "high", "note": "远程控制"})
	if rec.Code != 200 {
		t.Fatalf("create rule = %d %v", rec.Code, b)
	}
	rid := b["id"].(string)
	if rec, _ := doReqJSON(t, mux, http.MethodPost, "/api/v1/contests/c_p/policy/rules", admin, map[string]interface{}{"category": "PROCESS", "pattern": "sunlogin", "match_type": "contains", "action": "WATCH"}); rec.Code != http.StatusConflict {
		t.Fatalf("dup rule = %d", rec.Code)
	}
	if rec, _ := doReqJSON(t, mux, http.MethodPost, "/api/v1/contests/c_p/policy/rules", admin, map[string]interface{}{"category": "USB", "pattern": "x", "action": "WATCH"}); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad category = %d", rec.Code)
	}
	if rec, _ := doReqJSON(t, mux, http.MethodPut, "/api/v1/contests/c_p/policy/rules/"+rid, admin, map[string]interface{}{"category": "PROCESS", "pattern": "sunlogin", "match_type": "contains", "action": "IGNORE", "severity": "high"}); rec.Code != 200 {
		t.Fatalf("update rule = %d", rec.Code)
	}
	var sev string
	_ = db.QueryRow(`SELECT severity FROM policy_rules WHERE id=?`, rid).Scan(&sev)
	if sev != "" {
		t.Fatalf("ignore rule keeps severity %q", sev)
	}
	rec, _ = doReqJSON(t, mux, http.MethodGet, "/api/v1/contests/c_p/policy/rules", admin, nil)
	if !contains(rec.Body.String(), "sunlogin") {
		t.Fatalf("rules = %s", rec.Body)
	}
	if rec, _ := doReqJSON(t, mux, http.MethodDelete, "/api/v1/contests/c_p/policy/rules/"+rid, admin, nil); rec.Code != 200 {
		t.Fatalf("delete rule = %d", rec.Code)
	}

	// 界面配置按键合并
	_, _ = doReqJSON(t, mux, http.MethodPut, "/api/v1/contests/c_p", admin, map[string]interface{}{"client_ui_config": map[string]interface{}{"theme": "dark"}})
	_, _ = doReqJSON(t, mux, http.MethodPut, "/api/v1/contests/c_p", admin, map[string]interface{}{"client_ui_config": map[string]interface{}{"show_qr": false}})
	var raw string
	_ = db.QueryRow(`SELECT locale_template FROM contests WHERE id='c_p'`).Scan(&raw)
	if !contains(raw, `"theme":"dark"`) || !contains(raw, `"show_qr":false`) {
		t.Fatalf("ui merge = %s", raw)
	}

	rec, _ = doReqJSON(t, mux, http.MethodGet, "/api/v1/contests/c_p/policy/history", admin, nil)
	for _, k := range []string{`"kind":"network"`, `"kind":"rules"`, `"kind":"ui"`, `"kind":"learning"`} {
		if !contains(rec.Body.String(), k) {
			t.Fatalf("history missing %s: %s", k, rec.Body)
		}
	}
}
