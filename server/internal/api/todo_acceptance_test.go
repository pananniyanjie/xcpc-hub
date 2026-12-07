package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"xcpc-hub/server/internal/config"
	"xcpc-hub/server/internal/storage"
)

func newTestAPIServer(t *testing.T) (*Server, *http.ServeMux) {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "test_acceptance.db")
	st, err := storage.Open("sqlite", dbPath, "admin", "admin123")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	cfg := config.Load()
	// 每个测试独立的数据目录，避免录像、截图等文件跨测试 / 跨次运行残留
	cfg.DataDir = t.TempDir()
	srv, err := NewServer(cfg, st)
	if err != nil {
		t.Fatalf("new server: %v", err)
	}
	// Keep anti-flap grace short in acceptance tests so ws.Close() assertions finish quickly.
	srv.CtrlHub.SetDisconnectGrace(120 * time.Millisecond)
	mux := http.NewServeMux()
	srv.RegisterAllRoutes(mux)
	return srv, mux
}

func TestZJYYOAuth2AndImportMappingLoop(t *testing.T) {
	// Mock ZJYYCOJ OAuth2 provider
	mockOJ := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/oauth/token":
			var body map[string]string
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["code"] != "valid_code_123" {
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = w.Write([]byte(`{"error":"invalid_grant"}`))
				return
			}
			_, _ = w.Write([]byte(`{"access_token":"zjyy_tok_ok","token_type":"Bearer"}`))
		case "/api/v1/user/me":
			if r.Header.Get("Authorization") != "Bearer zjyy_tok_ok" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_, _ = w.Write([]byte(`{"id":"u99","username":"zjyy_chenjing","real_name":"陈旌","student_no":"20250001","organization_name":"育英学院"}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer mockOJ.Close()

	t.Setenv("XCPC_ZJYYCOJ_OAUTH_BASE", mockOJ.URL)
	t.Setenv("XCPC_ZJYYCOJ_CLIENT_ID", "test-client")
	t.Setenv("XCPC_ZJYYCOJ_CLIENT_SECRET", "test-secret")

	srv, mux := newTestAPIServer(t)
	cid := "oauth2026"
	_, _ = srv.Store.DB.Exec(`INSERT INTO contests (id, name, exam_stage) VALUES (?, 'OAuth Contest', 'PRE_LOCKED')`, cid)

	// 1. Authorize endpoint issues CSRF state & redirect URL
	req := httptest.NewRequest("GET", "/api/v1/oauth/zjyycoj/authorize?contest_id="+cid, nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("authorize expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var authRes map[string]string
	_ = json.Unmarshal(rec.Body.Bytes(), &authRes)
	if authRes["state"] == "" || !strings.Contains(authRes["authorize_url"], mockOJ.URL+"/oauth/authorize") {
		t.Fatalf("unexpected authorize response: %+v", authRes)
	}

	// 2. Denied callback must return 403 and create 0 teams
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/api/v1/oauth/zjyycoj/callback?error=access_denied", nil))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 on oauth denied, got %d", rec.Code)
	}

	// 3. Invalid state must return 400 and create 0 teams
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/api/v1/oauth/zjyycoj/callback?code=valid_code_123&state=forged", nil))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on forged state, got %d", rec.Code)
	}

	// 4. Valid state + invalid code must return 401 and create 0 teams
	recAuth2 := httptest.NewRecorder()
	mux.ServeHTTP(recAuth2, httptest.NewRequest("GET", "/api/v1/oauth/zjyycoj/authorize?contest_id="+cid, nil))
	var authRes2 map[string]string
	_ = json.Unmarshal(recAuth2.Body.Bytes(), &authRes2)
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/api/v1/oauth/zjyycoj/callback?code=bad_code&state="+authRes2["state"], nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 on invalid code, got %d", rec.Code)
	}
	var cntBefore int
	_ = srv.Store.DB.QueryRow(`SELECT COUNT(*) FROM teams WHERE contest_id = ?`, cid).Scan(&cntBefore)
	if cntBefore != 0 {
		t.Fatalf("unauthorized oauth attempts must not create teams, found %d", cntBefore)
	}

	// 5. Valid state + valid code binds team cleanly
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/api/v1/oauth/zjyycoj/callback?code=valid_code_123&state="+authRes["state"], nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on valid oauth callback, got %d: %s", rec.Code, rec.Body.String())
	}

	// 6. Replaying the same state must fail (one-time consume)
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/api/v1/oauth/zjyycoj/callback?code=valid_code_123&state="+authRes["state"], nil))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on replayed state, got %d", rec.Code)
	}

	// 7. CSV import with row-level error reporting (2 valid, 3 invalid rows)
	csvBody := strings.Join([]string{
		"id,name,organization_name,department_name,class_name,coach_name,members,student_nos,is_star,is_girl_team",
		"T01,星火一队,育英学院,数字学院,25计科,王教练,张三|李四,20251001|20251002,false,false",
		"T02,,育英学院,数字学院,25计科,王教练,王五,20251003,false,false",
		"T01,重复ID队,育英学院,数字学院,25计科,王教练,赵六,20251004,false,false",
		"T03,重复学号队,育英学院,数字学院,25计科,王教练,钱七,20251001,false,false",
		"T04,星火女队,育英学院,数字学院,25计科,王教练,周八,20251005,false,true",
	}, "\n")
	impReq := httptest.NewRequest("POST", "/api/v1/contests/"+cid+"/teams/import-csv", strings.NewReader(csvBody))
	impReq.Header.Set("Authorization", "Bearer "+srv.Store.AdminToken())
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, impReq)
	if rec.Code != http.StatusOK {
		t.Fatalf("import-csv expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var impRes struct {
		Imported int              `json:"imported"`
		Failed   int              `json:"failed"`
		Errors   []ImportRowError `json:"errors"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &impRes)
	if impRes.Imported != 2 || impRes.Failed != 3 || len(impRes.Errors) != 3 {
		t.Fatalf("expected 2 imported & 3 row errors, got %+v", impRes)
	}

	// 8. Export upstream account mapping (CSV & JSON)
	mapReq := httptest.NewRequest("GET", "/api/v1/contests/"+cid+"/teams/upstream-mapping?format=csv", nil)
	mapReq.Header.Set("Authorization", "Bearer "+srv.Store.AdminToken())
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, mapReq)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "zjyy_chenjing") || !strings.Contains(rec.Body.String(), "T01") {
		t.Fatalf("unexpected upstream CSV mapping: status=%d body=%s", rec.Code, rec.Body.String())
	}
}

func TestOpenAPICoverageAndScopedTokenEnforcement(t *testing.T) {
	srv, mux := newTestAPIServer(t)
	cid := "scope2026"
	_, _ = srv.Store.DB.Exec(`INSERT INTO contests (id, name, exam_stage) VALUES (?, 'Scope Test', 'RUNNING')`, cid)

	// 1. OpenAPI 3.1 completeness check
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/api/openapi.json", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("openapi.json expected 200, got %d", rec.Code)
	}
	var spec struct {
		OpenAPI string                 `json:"openapi"`
		Paths   map[string]interface{} `json:"paths"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &spec)
	if spec.OpenAPI != "3.1.0" || len(spec.Paths) < 55 {
		t.Fatalf("expected OpenAPI 3.1.0 with >=55 paths, got version=%s count=%d", spec.OpenAPI, len(spec.Paths))
	}

	// 2. /api/docs must NOT leak any seeded credential or default token
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/api/docs", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("/api/docs expected 200, got %d", rec.Code)
	}
	if strings.Contains(rec.Body.String(), "tok_admin_default_2026") || strings.Contains(rec.Body.String(), "admin123") {
		t.Fatalf("/api/docs leaked default credentials in HTML!")
	}

	// 3. Anonymous request rejected with 401
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/api/v1/contests/"+cid+"/proctor/alerts", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous staff request expected 401, got %d", rec.Code)
	}

	// Seed scoped test accounts cleanly
	seedStaffAccount(t, srv.Store, "u_coach", "coach_t", "tok_test_coach", "role_coach", "", nil)
	seedStaffAccount(t, srv.Store, "u_bal", "bal_t", "tok_test_balloon", "role_balloon_coord", "", nil)

	// 4. Coach role rejected with 403 on staff endpoint
	reqCoach := httptest.NewRequest("GET", "/api/v1/contests/"+cid+"/proctor/alerts", nil)
	reqCoach.Header.Set("Authorization", "Bearer tok_test_coach")
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, reqCoach)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("coach on proctor alerts expected 403, got %d", rec.Code)
	}

	// 5. Balloon token allowed on balloons module, forbidden on proctor module
	reqBalOK := httptest.NewRequest("POST", "/api/v1/contests/"+cid+"/balloons/pause", bytes.NewBufferString(`{"paused":true}`))
	reqBalOK.Header.Set("Authorization", "Bearer tok_test_balloon")
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, reqBalOK)
	if rec.Code != http.StatusOK {
		t.Fatalf("balloon token on balloons/pause expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	reqBalDenied := httptest.NewRequest("GET", "/api/v1/contests/"+cid+"/proctor/alerts", nil)
	reqBalDenied.Header.Set("Authorization", "Bearer tok_test_balloon")
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, reqBalDenied)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("balloon token on proctor/alerts expected 403, got %d", rec.Code)
	}

	// 6. Room-scoped proctor token allowed on room_302, forbidden on room_303
	seedStaffAccount(t, srv.Store, "usr_proc_302", "proc302", "tok_proc_302", "role_proctor", "", []string{"room_302"})
	reqRoomOK := httptest.NewRequest("GET", "/api/v1/contests/"+cid+"/proctor/alerts?room_id=room_302", nil)
	reqRoomOK.Header.Set("Authorization", "Bearer tok_proc_302")
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, reqRoomOK)
	if rec.Code != http.StatusOK {
		t.Fatalf("room_302 proctor on room_302 expected 200, got %d", rec.Code)
	}

	reqRoomDenied := httptest.NewRequest("GET", "/api/v1/contests/"+cid+"/proctor/alerts?room_id=room_303", nil)
	reqRoomDenied.Header.Set("Authorization", "Bearer tok_proc_302")
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, reqRoomDenied)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("room_302 proctor on room_303 expected 403, got %d", rec.Code)
	}
}

func TestCLICSReplayAndContractVerification(t *testing.T) {
	srv, mux := newTestAPIServer(t)
	cid := "replay2026"
	if _, err := srv.Store.DB.Exec(`INSERT INTO contests (id, name, formal_name, start_time, duration_sec, freeze_duration_sec, exam_stage, created_at)
		VALUES (?, 'Replay Cup', 'Replay Cup 2026', '2026-11-30T09:00:00+08:00', 18000, 3600, 'RUNNING', '2026-11-30T08:00:00Z')`, cid); err != nil {
		t.Fatalf("insert contest: %v", err)
	}

	// Build a realistic CLICS 2023-06 NDJSON event-feed file (including ZJYYCOJ array-packed & single-object events)
	ndjson := strings.Join([]string{
		`{"type":"organizations","id":"org1","data":{"id":"org1","icpc_id":"org1","name":"育英学院","formal_name":"浙江育英职业技术学院"}}`,
		`{"type":"groups","id":"participants","data":{"id":"participants","name":"正式队"}}`,
		`{"type":"problems","id":null,"data":[{"id":"pA","label":"A","name":"Hello XCPC","ordinal":0,"rgb":"#FF0000"},{"id":"pB","label":"B","name":"Graph Flow","ordinal":1,"rgb":"#00FF00"}]}`,
		`{"type":"teams","id":null,"data":[{"id":"t1","icpc_id":"t1","name":"Alpha","organization_id":"org1","group_ids":["participants"]},{"id":"t2","icpc_id":"t2","name":"Beta","organization_id":"org1","group_ids":["participants"]}]}`,
		`{"type":"submissions","id":"sub1","data":{"id":"sub1","team_id":"t1","problem_id":"pA","language_id":"cpp","time":"2026-11-30T09:10:00+08:00","contest_time":"0:10:00.000"}}`,
		`{"type":"judgements","id":"j1","data":{"id":"j1","submission_id":"sub1","judgement_type_id":"AC","start_time":"2026-11-30T09:10:01+08:00","end_time":"2026-11-30T09:10:02+08:00"}}`,
		`{"type":"submissions","id":"sub2","data":{"id":"sub2","team_id":"t2","problem_id":"pA","language_id":"cpp","time":"2026-11-30T09:15:00+08:00","contest_time":"0:15:00.000"}}`,
		`{"type":"judgements","id":"j2","data":{"id":"j2","submission_id":"sub2","judgement_type_id":"WA","start_time":"2026-11-30T09:15:01+08:00","end_time":"2026-11-30T09:15:02+08:00"}}`,
		// Rejudge sub2 to AC (tests idempotent rejudge update)
		`{"type":"judgements","id":"j2","data":{"id":"j2","submission_id":"sub2","judgement_type_id":"AC","start_time":"2026-11-30T09:16:01+08:00","end_time":"2026-11-30T09:16:02+08:00"}}`,
	}, "\n")

	ndjsonPath := filepath.Join(t.TempDir(), "event-feed.ndjson")
	if err := os.WriteFile(ndjsonPath, []byte(ndjson), 0o644); err != nil {
		t.Fatalf("write ndjson: %v", err)
	}

	ingested, err := srv.Adapter.ReplayNDJSONFile(cid, ndjsonPath, 0)
	if err != nil || ingested < 9 {
		t.Fatalf("replay failed: ingested=%d err=%v", ingested, err)
	}

	// Verify all core CLICS 2023-06 endpoints return 200 OK
	endpoints := []string{
		"/api",
		"/api/contests",
		"/api/contests/" + cid,
		"/api/contests/" + cid + "/state",
		"/api/contests/" + cid + "/organizations",
		"/api/contests/" + cid + "/groups",
		"/api/contests/" + cid + "/problems",
		"/api/contests/" + cid + "/teams",
		"/api/contests/" + cid + "/submissions",
		"/api/contests/" + cid + "/judgements",
		"/api/contests/" + cid + "/scoreboard",
		"/api/contests/" + cid + "/awards",
	}
	for _, ep := range endpoints {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("GET", ep, nil)
		req.Header.Set("Authorization", "Bearer "+srv.Store.AdminToken())
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("CLICS endpoint %s expected 200, got %d: %s", ep, rec.Code, rec.Body.String())
		}
	}

	// Verify scoreboard reflects first-to-solve (t1 rank 1, t2 rank 2 after rejudge to AC)
	recSB := httptest.NewRecorder()
	mux.ServeHTTP(recSB, httptest.NewRequest("GET", "/api/contests/"+cid+"/scoreboard", nil))
	var sb struct {
		Rows []struct {
			Rank   int    `json:"rank"`
			TeamID string `json:"team_id"`
			Score  struct {
				NumSolved int `json:"num_solved"`
			} `json:"score"`
		} `json:"rows"`
	}
	_ = json.Unmarshal(recSB.Body.Bytes(), &sb)
	if len(sb.Rows) != 2 || sb.Rows[0].TeamID != "t1" || sb.Rows[0].Score.NumSolved != 1 || sb.Rows[1].Score.NumSolved != 1 {
		t.Fatalf("unexpected replayed scoreboard: %+v", sb.Rows)
	}

	// Verify CLICS multi-value ids + output field projection over HTTP
	recProj := httptest.NewRecorder()
	mux.ServeHTTP(recProj, httptest.NewRequest("GET", "/api/contests/"+cid+"/teams?ids=t1&output=id,name", nil))
	if recProj.Code != http.StatusOK || !strings.Contains(recProj.Body.String(), `"Alpha"`) || strings.Contains(recProj.Body.String(), `"Beta"`) {
		t.Fatalf("unexpected CLICS filtered/projected teams: status=%d body=%s", recProj.Code, recProj.Body.String())
	}
}

func TestWave3MaterialsCheckinGuardAndCertVerify(t *testing.T) {
	srv, mux := newTestAPIServer(t)
	cid := "mat2026"
	auth := "Bearer " + srv.Store.AdminToken()

	doPost := func(path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("POST", path, strings.NewReader(body))
		req.Header.Set("Authorization", auth)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}

	if rec := doPost("/api/v1/contests", `{"id":"mat2026","name":"物料演练赛","mode":"multi_school","problem_count":3}`); rec.Code != 200 {
		t.Fatalf("create contest: %d %s", rec.Code, rec.Body.String())
	}
	if rec := doPost("/api/v1/rooms/vector-batch", `{"room_id":"room_m1","room_name":"实训101","rows":2,"cols":2,"prefix":"101-"}`); rec.Code != 200 {
		t.Fatalf("create room: %d", rec.Code)
	}
	if rec := doPost("/api/v1/contests/mat2026/teams/batch", `{"teams":[{"id":"M01","name":"测试一队","organization_name":"育英","members":["张三"],"student_nos":["20260001"]}]}`); rec.Code != 200 {
		t.Fatalf("batch teams: %d", rec.Code)
	}
	doPost("/api/v1/contests/mat2026/seats/auto-assign", `{}`)

	// 1. All 4 PDF material kinds must render valid PDF documents
	for _, kind := range []string{"stickers", "passwords", "roster", "signin"} {
		req := httptest.NewRequest("GET", "/api/v1/contests/"+cid+"/materials/"+kind, nil)
		req.Header.Set("Authorization", auth)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != 200 || !bytes.HasPrefix(rec.Body.Bytes(), []byte("%PDF")) {
			t.Fatalf("material %s expected valid PDF, got status=%d len=%d", kind, rec.Code, rec.Body.Len())
		}
	}

	// 2. Check-in rejects mismatched student_no
	badChk := doPost("/api/v1/contests/mat2026/checkin/advance", `{"team_id":"M01","target_stage":"COUNTDOWN_LOCKED","verify_inputs":{"student_no":"WRONG_999"}}`)
	if badChk.Code == 200 {
		t.Fatalf("expected mismatched student_no check-in to be rejected, got 200")
	}
	goodChk := doPost("/api/v1/contests/mat2026/checkin/advance", `{"team_id":"M01","target_stage":"COUNTDOWN_LOCKED","verify_inputs":{"student_no":"20260001"}}`)
	if goodChk.Code != 200 {
		t.Fatalf("expected valid student_no check-in to succeed, got %d: %s", goodChk.Code, goodChk.Body.String())
	}

	// 3. Certificate issuance & public verification (valid vs forged)
	_ = srv.CDS.IngestUpstreamEvent(cid, "submissions", strPtr("s1"), []byte(`{"id":"s1","team_id":"M01","problem_id":"prob_A","language_id":"cpp","time":"2026-11-30T09:10:00+08:00","contest_time":"0:10:00.000"}`))
	_ = srv.CDS.IngestUpstreamEvent(cid, "judgements", strPtr("j1"), []byte(`{"id":"j1","submission_id":"s1","judgement_type_id":"AC","start_time":"2026-11-30T09:10:01+08:00","end_time":"2026-11-30T09:10:01+08:00"}`))
	// 证书只能在评奖结果正式发布后签发（P3 评奖发布流程）
	if pub := doPost("/api/v1/contests/mat2026/awards/publish", `{"confirm":"发布","pools":[{"id":"pool_main_mat2026","name":"全部队伍","rule":{"scheme":"PRIZE","mode":"fixed","quotas":{"t1":1},"require_ac":true}}]}`); pub.Code != 200 {
		t.Fatalf("publish awards failed: %d %s", pub.Code, pub.Body.String())
	}
	certRec := doPost("/api/v1/contests/mat2026/certificates/issue", `{}`)
	if certRec.Code != 200 {
		t.Fatalf("issue certs failed: %d %s", certRec.Code, certRec.Body.String())
	}

	var certCode string
	_ = srv.Store.DB.QueryRow(`SELECT code FROM certificates WHERE contest_id = ? LIMIT 1`, cid).Scan(&certCode)
	if certCode == "" {
		t.Fatalf("expected at least 1 issued certificate code")
	}
	recValid := httptest.NewRecorder()
	mux.ServeHTTP(recValid, httptest.NewRequest("GET", "/api/v1/verify/certificate/"+certCode, nil))
	if recValid.Code != 200 || !strings.Contains(recValid.Body.String(), `"authentic":true`) {
		t.Fatalf("expected valid cert verify 200, got %d %s", recValid.Code, recValid.Body.String())
	}

	recForged := httptest.NewRecorder()
	mux.ServeHTTP(recForged, httptest.NewRequest("GET", "/api/v1/verify/certificate/XCPC1:AWD:mat2026:fake:0000:DEADBEEF", nil))
	if strings.Contains(recForged.Body.String(), `"authentic":true`) {
		t.Fatalf("forged certificate code must not validate: %s", recForged.Body.String())
	}
}

func strPtr(s string) *string { return &s }
