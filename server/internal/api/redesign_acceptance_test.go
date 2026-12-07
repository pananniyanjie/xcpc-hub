package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func doReqJSON(t *testing.T, mux *http.ServeMux, method, path, token string, body interface{}) (*httptest.ResponseRecorder, map[string]interface{}) {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&buf).Encode(body)
	}
	req := httptest.NewRequest(method, path, &buf)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	var out map[string]interface{}
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec, out
}

func loginTestUser(t *testing.T, mux *http.ServeMux, username, password string) string {
	t.Helper()
	rec, out := doReqJSON(t, mux, http.MethodPost, "/api/v1/auth/login", "", map[string]string{
		"username": username,
		"password": password,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("login %s failed (%d): %s", username, rec.Code, rec.Body.String())
	}
	tok, _ := out["token"].(string)
	if tok == "" {
		t.Fatalf("empty token for %s", username)
	}
	return tok
}

func TestRedesignRBACCoachLiveScreenPairingAndArchivePrivacy(t *testing.T) {
	srv, mux := newTestAPIServer(t)
	adminTok := loginTestUser(t, mux, "admin", "admin123")

	// 1. Demo status is false by default (F-AC-06)
	rec, demoOut := doReqJSON(t, mux, http.MethodGet, "/api/v1/auth/demo-status", "", nil)
	if rec.Code != http.StatusOK || demoOut["demo_enabled"] != false {
		t.Fatalf("expected demo_enabled=false by default, got %v", demoOut)
	}

	// 2. Verify 12 builtin roles exist & /api/v1/accounts never leaks api_token (F-AC-04)
	rec, _ = doReqJSON(t, mux, http.MethodGet, "/api/v1/roles", adminTok, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("list roles failed: %d", rec.Code)
	}
	var rolesArr []map[string]interface{}
	_ = json.Unmarshal(rec.Body.Bytes(), &rolesArr)
	if len(rolesArr) < 12 {
		t.Fatalf("expected >= 12 builtin roles, got %d", len(rolesArr))
	}

	recAcc := httptest.NewRequest(http.MethodGet, "/api/v1/accounts", nil)
	recAcc.Header.Set("Authorization", "Bearer "+adminTok)
	wAcc := httptest.NewRecorder()
	mux.ServeHTTP(wAcc, recAcc)
	if strings.Contains(wAcc.Body.String(), "api_token") {
		t.Fatalf("security violation: /api/v1/accounts leaked api_token")
	}

	// 3. Create contest, room, and team
	cid := "redesign2026"
	rec, _ = doReqJSON(t, mux, http.MethodPost, "/api/v1/contests", adminTok, map[string]interface{}{
		"id":                 cid,
		"name":               "2026 XCPC 省赛",
		"participation_mode": "team",
		"exam_stage":         "PREP",
		"coach_live_enabled": false,
	})
	if rec.Code != http.StatusOK && rec.Code != http.StatusCreated {
		t.Fatalf("create contest: %d %s", rec.Code, rec.Body.String())
	}

	_, _ = doReqJSON(t, mux, http.MethodPost, "/api/v1/rooms", adminTok, map[string]interface{}{
		"id":         "room_301",
		"contest_id": cid,
		"name":       "301 机房",
		"rows":       4,
		"cols":       6,
	})

	_, _ = doReqJSON(t, mux, http.MethodPost, "/api/v1/contests/"+cid+"/teams", adminTok, map[string]interface{}{
		"id":                "team_thu_1",
		"name":              "紫荆先锋",
		"organization_name": "清华大学",
		"members":           []string{"张三", "李四", "王五"},
	})
	_, _ = doReqJSON(t, mux, http.MethodPost, "/api/v1/contests/"+cid+"/teams", adminTok, map[string]interface{}{
		"id":                "team_pku_2",
		"name":              "未名之星",
		"coach_name":        "清华陈教练",
		"organization_name": "北京大学",
		"members":           []string{"赵六"},
	})

	// 4. Multi-role scoped staff + Coach live access control (F-AC-01..03, F-MB-07a..d)
	rec, _ = doReqJSON(t, mux, http.MethodPost, "/api/v1/accounts", adminTok, map[string]interface{}{
		"username":     "coach_thu",
		"display_name": "清华陈教练",
		"password":     "coachpass123",
		"bindings": []map[string]interface{}{
			{
				"role_code":  "coach",
				"contest_id": cid,
				"team_ids":   []string{"team_thu_1"},
			},
		},
	})
	if rec.Code != http.StatusOK && rec.Code != http.StatusCreated {
		t.Fatalf("create coach account failed: %d %s", rec.Code, rec.Body.String())
	}
	coachTok := loginTestUser(t, mux, "coach_thu", "coachpass123")

	// Coach cannot access live video while coach_live_enabled is false
	rec, _ = doReqJSON(t, mux, http.MethodGet, "/api/v1/contests/"+cid+"/live/team_thu_1", coachTok, nil)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for coach when coach_live_enabled=false, got %d: %s", rec.Code, rec.Body.String())
	}

	// Enable coach live in RUNNING stage -> guided team_thu_1 succeeds with watermark, unguided team_pku_2 denied
	if rec, _ := doReqJSON(t, mux, http.MethodPost, "/api/v1/contests/"+cid+"/stage/next", adminTok, map[string]interface{}{
		"target_stage": "RUNNING", "force": true, "reason": "测试：直接进入比赛",
	}); rec.Code != http.StatusOK {
		t.Fatalf("advance to RUNNING failed: %d %s", rec.Code, rec.Body.String())
	}
	if rec, _ := doReqJSON(t, mux, http.MethodPut, "/api/v1/contests/"+cid, adminTok, map[string]interface{}{
		"coach_live_enabled": true,
		"coach_live_period":  "running",
	}); rec.Code != http.StatusOK {
		t.Fatalf("enable coach live failed: %d %s", rec.Code, rec.Body.String())
	}
	rec, liveOut := doReqJSON(t, mux, http.MethodGet, "/api/v1/contests/"+cid+"/live/team_thu_1", coachTok, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for guided team_thu_1 when coach_live_enabled=true, got %d: %s", rec.Code, rec.Body.String())
	}
	wm, _ := liveOut["watermark"].(string)
	if !strings.Contains(wm, "清华陈教练") {
		t.Fatalf("expected coach watermark containing 清华陈教练, got %q", wm)
	}
	previewSVG, _ := liveOut["preview_svg"].(string)
	rec, _ = doReqJSON(t, mux, http.MethodGet, "/api/v1/contests/"+cid+"/live/team_pku_2", coachTok, nil)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for unguided team_pku_2, got %d", rec.Code)
	}

	// A second role with unrestricted rooms and a different team must not widen coach access.
	if _, err := srv.Store.DB.Exec(`INSERT INTO user_role_bindings
        (id,user_id,role_id,contest_id,room_ids,org_ids,team_ids,created_by,created_at)
        SELECT 'photo-binding',id,'role_photographer',?,'[]','[]','["team_pku_2"]','test',CURRENT_TIMESTAMP
        FROM portal_users WHERE username='coach_thu'`, cid); err != nil {
		t.Fatal(err)
	}
	if _, err := srv.Store.DB.Exec(`UPDATE teams SET coach_name='清华陈教练' WHERE contest_id=? AND id='team_pku_2'`, cid); err != nil {
		t.Fatal(err)
	}
	rec, _ = doReqJSON(t, mux, http.MethodGet, "/api/v1/contests/"+cid+"/live/team_pku_2", coachTok, nil)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("unrelated binding and matching display name granted live access: %d", rec.Code)
	}
	rec, _ = doReqJSON(t, mux, http.MethodGet, "/api/v1/views/coach/"+cid+"/mine", coachTok, nil)
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "team_pku_2") || !strings.Contains(rec.Body.String(), "team_thu_1") {
		t.Fatalf("unexpected coach roster: %d %s", rec.Code, rec.Body.String())
	}

	// Instant revocation when organizer turns off coach_live_enabled (F-MB-07c)
	if rec, _ := doReqJSON(t, mux, http.MethodPut, "/api/v1/contests/"+cid, adminTok, map[string]interface{}{
		"coach_live_enabled": false,
	}); rec.Code != http.StatusOK {
		t.Fatalf("disable coach live failed: %d %s", rec.Code, rec.Body.String())
	}
	if previewSVG != "" {
		revReq := httptest.NewRequest(http.MethodGet, previewSVG, nil)
		revRec := httptest.NewRecorder()
		mux.ServeHTTP(revRec, revReq)
		if revRec.Code != http.StatusForbidden {
			t.Fatalf("expected signed watch URL to be revoked (403) after coach_live_enabled=false, got %d", revRec.Code)
		}
	}

	// 5. 6-Digit Big Screen Pairing Lifecycle (Doc 08 §1.3)
	rec, regOut := doReqJSON(t, mux, http.MethodPost, "/api/v1/screens/register", "", map[string]string{
		"screen_type": "venue",
		"resolution":  "1920x1080",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("screen register failed: %d", rec.Code)
	}
	pairCode, _ := regOut["pair_code"].(string)
	if len(pairCode) != 6 {
		t.Fatalf("expected 6-digit pair_code, got %q", pairCode)
	}
	rec, _ = doReqJSON(t, mux, http.MethodPost, "/api/v1/screens/pair", adminTok, map[string]string{
		"pair_code":     pairCode,
		"name":          "主会场中央大屏",
		"contest_id":    cid,
		"initial_scene": "scoreboard",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("screen pair failed: %d %s", rec.Code, rec.Body.String())
	}
	screenID, _ := regOut["id"].(string)
	screenTok, _ := regOut["screen_token"].(string)
	if screenTok == "" {
		t.Fatal("register must issue a screen credential")
	}
	if rec, _ := doReqJSON(t, mux, http.MethodGet, "/api/v1/screens/poll/"+screenID, "", nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("poll without screen credential = %d, want 401", rec.Code)
	}
	pollOut := screenGet(t, mux, "/api/v1/screens/poll/"+screenID, screenTok)
	if pollOut["paired"] != true {
		t.Fatalf("expected paired=true after pairing, got %v", pollOut)
	}
	// 冒用已有大屏编号重新注册：分配新编号，拿不到原屏的配对状态
	_, hijack := doReqJSON(t, mux, http.MethodPost, "/api/v1/screens/register", "", map[string]string{"id": screenID, "screen_type": "venue"})
	if hijack["id"] == screenID || hijack["paired"] == true {
		t.Fatalf("screen id hijack not prevented: %v", hijack)
	}

	// 6. Batch Device Command + Receipts + Dossier PDF + Public Archive Privacy
	if _, err := srv.Store.DB.Exec(`INSERT INTO devices(client_id,client_type,contest_id,last_seen_at) VALUES ('pc_a01','exam',?,CURRENT_TIMESTAMP),('pc_a02','exam',?,CURRENT_TIMESTAMP)`, cid, cid); err != nil {
		t.Fatal(err)
	}
	rec, cmdOut := doReqJSON(t, mux, http.MethodPost, "/api/v1/devices/commands", adminTok, map[string]interface{}{
		"contest_id":    cid,
		"action":        "SEND_MESSAGE",
		"device_ids":    []string{"pc_a01", "pc_a02"},
		"queue_offline": true,
		"params":        map[string]string{"message": "测试通知"},
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("batch command failed: %d %s", rec.Code, rec.Body.String())
	}
	cmdID, _ := cmdOut["command_id"].(string)
	rec, rcOut := doReqJSON(t, mux, http.MethodGet, "/api/v1/devices/commands/"+cmdID+"/receipts", adminTok, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("get command receipts failed: %d", rec.Code)
	}
	rcList, _ := rcOut["receipts"].([]interface{})
	if len(rcList) != 2 {
		t.Fatalf("expected 2 device receipts, got %d", len(rcList))
	}

	// Dossier PDF export
	pdfReq := httptest.NewRequest(http.MethodGet, "/api/v1/contests/"+cid+"/teams/team_thu_1/dossier.pdf", nil)
	pdfReq.Header.Set("Authorization", "Bearer "+adminTok)
	pdfRec := httptest.NewRecorder()
	mux.ServeHTTP(pdfRec, pdfReq)
	if pdfRec.Code != http.StatusOK || !strings.HasPrefix(pdfRec.Body.String(), "%PDF") {
		t.Fatalf("expected valid PDF dossier, got code=%d", pdfRec.Code)
	}

	// Public archive privacy check (zero student_no leak)
	_, _ = doReqJSON(t, mux, http.MethodPut, "/api/v1/contests/"+cid+"/archive", adminTok, map[string]interface{}{
		"slug":    "2026-prov",
		"status":  "published",
		"privacy": map[string]interface{}{"name_mode": "masked", "public_photos_only": true},
	})
	pubRec, _ := doReqJSON(t, mux, http.MethodGet, "/api/v1/public/archive/2026-prov", "", nil)
	if pubRec.Code != http.StatusOK {
		t.Fatalf("public archive failed: %d %s", pubRec.Code, pubRec.Body.String())
	}
	if strings.Contains(pubRec.Body.String(), "student_no") {
		t.Fatalf("privacy violation: public archive exposed student_no")
	}
}
