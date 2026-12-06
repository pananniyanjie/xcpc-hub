package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAuditP4(t *testing.T) {
	srv, mux := newTestAPIServer(t)
	admin := srv.Store.AdminToken()
	srv.Store.RecordAudit("c1", "alice", "爱丽丝", "管理员", "修改赛事", "contest", "c1", "", "high", "10.0.0.1")
	srv.Store.RecordAudit("c1", "bob", "鲍勃", "监考", "处理告警", "alert", "a1", "", "low", "10.0.0.2")
	srv.Store.RecordAuditResult("c1", "bob", "鲍勃", "监考", "无权限的操作被拒绝", "api", "POST /x", "", "medium", "10.0.0.2", "denied")
	_, b := doReqJSON(t, mux, http.MethodGet, "/api/v1/audit?contest_id=c1&actor=bob", admin, nil)
	if b["total"].(float64) != 2 {
		t.Fatalf("actor filter = %v", b)
	}
	_, b = doReqJSON(t, mux, http.MethodGet, "/api/v1/audit?contest_id=c1&result=denied", admin, nil)
	if b["total"].(float64) != 1 {
		t.Fatalf("result filter = %v", b)
	}
	_, b = doReqJSON(t, mux, http.MethodGet, "/api/v1/audit?contest_id=c1&risk=high&to=2999-01-01", admin, nil)
	if b["total"].(float64) != 1 || len(b["actors"].([]any)) < 2 {
		t.Fatalf("risk filter = %v", b)
	}
	req := httptest.NewRequest(http.MethodGet, "/api/v1/audit?contest_id=c1&format=csv", nil)
	req.Header.Set("Authorization", "Bearer "+admin)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if !strings.Contains(rec.Body.String(), "被拒绝") {
		t.Fatalf("csv = %s", rec.Body.String())
	}
}
