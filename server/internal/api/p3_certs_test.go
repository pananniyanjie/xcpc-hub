package api

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestCertsP3(t *testing.T) {
	srv, mux := newTestAPIServer(t)
	db := srv.Store.DB
	admin := srv.Store.AdminToken()
	cid := "c_ct"
	now := time.Now().Format(time.RFC3339)
	_, _ = db.Exec(`INSERT INTO contests (id, name, short_code, exam_stage, created_at) VALUES (?, '证书杯', 'ZJ26', 'ENDED', ?)`, cid, now)
	_, _ = db.Exec(`INSERT INTO teams (id, contest_id, icpc_id, name) VALUES ('T1', ?, 'T1', '星辰'), ('T2', ?, 'T2', '夜航')`, cid, cid)
	_, _ = db.Exec(`INSERT INTO persons (id, contest_id, team_id, name, role) VALUES ('p1', ?, 'T1', '林一', 'contestant')`, cid)
	_, _ = db.Exec(`INSERT INTO awards (id, contest_id, citation, award_tier, display_mode, sort_order, team_ids_json) VALUES ('gold-medal', ?, '金牌', 'GOLD', 'DETAIL', 1, '["T1","T2"]')`, cid)

	if rec, _ := doReqJSON(t, mux, http.MethodPost, "/api/v1/contests/"+cid+"/certificates/issue", admin, nil); rec.Code != http.StatusBadRequest {
		t.Fatalf("issue before publish = %d", rec.Code)
	}
	_, _ = db.Exec(`INSERT INTO award_pools (id, contest_id, name, status, published_at) VALUES ('p', ?, '全部', 'published', ?)`, cid, now)
	if rec, _ := doReqJSON(t, mux, http.MethodPut, "/api/v1/contests/"+cid+"/certificates/config", admin, map[string]interface{}{"template": "dark", "code_rule": "{赛事}-{奖项}", "show_qr": true}); rec.Code != http.StatusBadRequest {
		t.Fatalf("rule without seq = %d", rec.Code)
	}
	_, _ = doReqJSON(t, mux, http.MethodPut, "/api/v1/contests/"+cid+"/certificates/config", admin, map[string]interface{}{"template": "dark", "issuer": "竞赛委员会", "code_rule": "{赛事}-{奖项}-{序号}", "show_members": true, "show_qr": true, "show_rank": true})

	req := httptest.NewRequest(http.MethodGet, "/api/v1/contests/"+cid+"/certificates/preview.pdf", nil)
	req.Header.Set("Authorization", "Bearer "+admin)
	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, req)
	if rr.Code != 200 || rr.Header().Get("Content-Type") != "application/pdf" {
		t.Fatalf("preview = %d %s", rr.Code, rr.Body.String())
	}

	_, b := doReqJSON(t, mux, http.MethodPost, "/api/v1/contests/"+cid+"/certificates/issue", admin, nil)
	if b["issued"].(float64) != 2 {
		t.Fatalf("issue = %v", b)
	}
	_, b = doReqJSON(t, mux, http.MethodPost, "/api/v1/contests/"+cid+"/certificates/issue", admin, nil)
	if b["issued"].(float64) != 0 || b["skipped"].(float64) != 2 {
		t.Fatalf("reissue = %v", b)
	}
	var code string
	_ = db.QueryRow(`SELECT code FROM certificates WHERE contest_id=? AND team_id='T1'`, cid).Scan(&code)
	if code != "ZJ26-G-0001" && code != "ZJ26-G-0002" {
		t.Fatalf("code = %s", code)
	}
	_, _ = doReqJSON(t, mux, http.MethodGet, "/api/v1/verify/certificate/"+code, "", nil)
	_, b = doReqJSON(t, mux, http.MethodPost, "/api/v1/contests/"+cid+"/certificates/"+code+"/revoke", admin, map[string]interface{}{"reason": "姓名有误", "reissue": true})
	if b["replaced_by"] == "" || b["replaced_by"] == nil {
		t.Fatalf("revoke = %v", b)
	}
	_, ov := doReqJSON(t, mux, http.MethodGet, "/api/v1/contests/"+cid+"/certificates/overview", admin, nil)
	st := ov["stats"].(map[string]interface{})
	if st["issued"].(float64) != 2 || st["revoked"].(float64) != 1 || st["verified"].(float64) != 1 {
		t.Fatalf("stats = %v", st)
	}
	req = httptest.NewRequest(http.MethodGet, "/api/v1/contests/"+cid+"/certificates/zip", nil)
	req.Header.Set("Authorization", "Bearer "+admin)
	rr = httptest.NewRecorder()
	mux.ServeHTTP(rr, req)
	if rr.Code != 200 || rr.Body.Len() < 500 {
		t.Fatalf("zip = %d %d", rr.Code, rr.Body.Len())
	}
}
