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
	srv, err := NewServer(cfg, st)
	if err != nil {
		t.Fatalf("new server: %v", err)
	}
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
	impReq.Header.Set("Authorization", "Bearer tok_admin_default_2026")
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
	mapReq.Header.Set("Authorization", "Bearer tok_admin_default_2026")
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

	// 4. Coach role rejected with 403 on staff endpoint
	reqCoach := httptest.NewRequest("GET", "/api/v1/contests/"+cid+"/proctor/alerts", nil)
	reqCoach.Header.Set("Authorization", "Bearer tok_coach_default_2026")
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, reqCoach)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("coach on proctor alerts expected 403, got %d", rec.Code)
	}

	// 5. Balloon token allowed on balloons module, forbidden on proctor module
	reqBalOK := httptest.NewRequest("POST", "/api/v1/contests/"+cid+"/balloons/pause", bytes.NewBufferString(`{"paused":true}`))
	reqBalOK.Header.Set("Authorization", "Bearer tok_balloon_default_2026")
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, reqBalOK)
	if rec.Code != http.StatusOK {
		t.Fatalf("balloon token on balloons/pause expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	reqBalDenied := httptest.NewRequest("GET", "/api/v1/contests/"+cid+"/proctor/alerts", nil)
	reqBalDenied.Header.Set("Authorization", "Bearer tok_balloon_default_2026")
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, reqBalDenied)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("balloon token on proctor/alerts expected 403, got %d", rec.Code)
	}

	// 6. Room-scoped proctor token allowed on room_302, forbidden on room_303
	_, _ = srv.Store.DB.Exec(`
		INSERT INTO portal_users (id, username, password_hash, role, room_scopes, api_token, display_name, created_at)
		VALUES ('usr_proc_302', 'proc302', 'h', 'proctor', '["room_302"]', 'tok_proc_302', '302监考', '2026-11-30T00:00:00Z')
	`)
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
		req.Header.Set("Authorization", "Bearer tok_admin_default_2026")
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
}
