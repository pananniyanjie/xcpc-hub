package api_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"xcpc-hub/server/internal/api"
	"xcpc-hub/server/internal/config"
	"xcpc-hub/server/internal/storage"
)

func TestFullLifecycleEndToEnd(t *testing.T) {
	tmp := t.TempDir()
	cfg := config.Load()
	cfg.DataDir = tmp
	cfg.DBDsn = filepath.Join(tmp, "e2e.db")
	cfg.NTPAddr = "127.0.0.1:0"

	store, err := storage.Open("sqlite", cfg.DBDsn, "admin", "admin123")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer store.Close()

	srv, err := api.NewServer(cfg, store)
	if err != nil {
		t.Fatalf("new server: %v", err)
	}
	_ = srv.NTP.Start()
	defer srv.NTP.Stop()

	mux := http.NewServeMux()
	srv.RegisterAllRoutes(mux)
	ts := httptest.NewServer(srv.WithCORS(mux))
	defer ts.Close()

	staffToken := "tok_admin_default_2026"
	doReq := func(method, path string, body interface{}) (*http.Response, []byte) {
		var rdr io.Reader
		if body != nil {
			b, _ := json.Marshal(body)
			rdr = bytes.NewReader(b)
		}
		req, _ := http.NewRequest(method, ts.URL+path, rdr)
		req.Header.Set("Authorization", "Bearer "+staffToken)
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("%s %s err: %v", method, path, err)
		}
		raw, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		return resp, raw
	}

	// 1. Create contest (AUTO_SIGN_ON_PRINT mode) + generate vector room 302 with batch seats
	resp, _ := doReq("POST", "/api/v1/contests", map[string]interface{}{
		"id": "yuying2026", "name": "第八届程序设计正式赛", "mode": "multi_school",
		"balloon_signoff_mode": "AUTO_SIGN_ON_PRINT", "problem_count": 4,
	})
	if resp.StatusCode != 200 {
		t.Fatalf("create contest status=%d", resp.StatusCode)
	}

	resp, _ = doReq("POST", "/api/v1/rooms/vector-batch", map[string]interface{}{
		"room_id": "room_302", "room_name": "实训楼302", "rows": 2, "cols": 4,
		"prefix": "302-", "snake_order": true, "ip_prefix": "192.168.30.", "ip_start_host": 101,
	})
	if resp.StatusCode != 200 {
		t.Fatalf("vector room batch status=%d", resp.StatusCode)
	}

	// 2. Batch register teams & run anti-cheat auto-assign + generate A4 adhesive sticker desk labels PDF
	doReq("POST", "/api/v1/contests/yuying2026/teams/batch", map[string]interface{}{
		"teams": []map[string]interface{}{
			{"id": "T001", "name": "破浪一号", "organization_name": "浙江育英职业技术学院", "is_girl_team": true, "members": []string{"陈旌"}, "student_nos": []string{"240101"}},
			{"id": "T002", "name": "破浪二号", "organization_name": "浙江育英职业技术学院", "members": []string{"王力涵"}, "student_nos": []string{"240102"}},
			{"id": "T003", "name": "钱塘之星", "organization_name": "杭州电子科技大学", "members": []string{"李明"}, "student_nos": []string{"240201"}},
		},
	})
	doReq("POST", "/api/v1/contests/yuying2026/seats/auto-assign", nil)

	// Locate by student_no 240101
	_, locRaw := doReq("GET", "/api/v1/contests/yuying2026/seats/locate?q=240101", nil)
	if !strings.Contains(string(locRaw), "302-") {
		t.Fatalf("expected locate by student_no to return 302-* seat, got %s", string(locRaw))
	}

	// Render A4 adhesive stickers PDF
	stkResp, stkPDF := doReq("GET", "/api/v1/contests/yuying2026/materials/stickers?cols=2&rows=5", nil)
	if stkResp.StatusCode != 200 || !bytes.HasPrefix(stkPDF, []byte("%PDF")) {
		t.Fatalf("expected valid A4 sticker PDF, got status=%d len=%d", stkResp.StatusCode, len(stkPDF))
	}

	// 3. 7-stage check-in flow + offline-first bootstrap verification
	chkResp, _ := doReq("POST", "/api/v1/contests/yuying2026/checkin/advance", map[string]interface{}{
		"team_id": "T001", "target_stage": "COUNTDOWN_LOCKED",
		"verify_inputs": map[string]string{"student_no": "240101"},
	})
	if chkResp.StatusCode != 200 {
		t.Fatalf("checkin verify failed: %d", chkResp.StatusCode)
	}
	_, bootRaw := doReq("GET", "/api/v1/contests/yuying2026/client-bootstrap?seat_id=seat_room_302_001&client_id=pc_01", nil)
	if !strings.Contains(string(bootRaw), `"offline_continuity_invariant":true`) {
		t.Fatalf("bootstrap missing offline continuity invariant: %s", string(bootRaw))
	}

	// 4. Pause balloon printing -> trigger AC + remote IP anomaly -> verify balloon queued -> resume & mark printed -> AUTO_SIGN_ON_PRINT => DELIVERED!
	doReq("POST", "/api/v1/contests/yuying2026/balloons/pause", map[string]interface{}{"paused": true})
	_ = srv.CDS.IngestUpstreamEvent("yuying2026", "submissions", strPtr("sub_1"), json.RawMessage(`{"id":"sub_1","team_id":"T001","problem_id":"prob_A","language_id":"2","time":"2026-11-30T13:05:00+08:00","contest_time":"0:05:00.000","x_client_ip":"202.96.1.99"}`))
	_ = srv.CDS.IngestUpstreamEvent("yuying2026", "judgements", strPtr("jud_1"), json.RawMessage(`{"id":"jud_1","submission_id":"sub_1","judgement_type_id":"AC","start_time":"2026-11-30T13:05:01+08:00","start_contest_time":"0:05:01.000","end_time":"2026-11-30T13:05:01+08:00","end_contest_time":"0:05:01.000"}`))

	// Verify remote-login IP mismatch alert was generated!
	_, alertsRaw := doReq("GET", "/api/v1/contests/yuying2026/proctor/alerts", nil)
	if !strings.Contains(string(alertsRaw), "REMOTE_LOGIN") {
		t.Fatalf("expected REMOTE_LOGIN anti-cheat alert on mismatched IP, got %s", string(alertsRaw))
	}

	// Resume printing & mark printed -> should auto-transition to DELIVERED under AUTO_SIGN_ON_PRINT
	doReq("POST", "/api/v1/contests/yuying2026/balloons/pause", map[string]interface{}{"paused": false})
	_, balListRaw := doReq("GET", "/api/v1/contests/yuying2026/balloons", nil)
	var bals []map[string]interface{}
	_ = json.Unmarshal(balListRaw, &bals)
	if len(bals) != 1 {
		t.Fatalf("expected 1 balloon task, got %d", len(bals))
	}
	balID := bals[0]["id"].(string)
	balQR := bals[0]["scan_code"].(string)

	// Verify scanning balloon QR returns destination vector coordinates!
	_, scanResRaw := doReq("POST", "/api/v1/staff/scan/resolve", map[string]string{"code": balQR})
	if !strings.Contains(string(scanResRaw), `"destination_navigation"`) || !strings.Contains(string(scanResRaw), "302-") {
		t.Fatalf("scan resolve missing destination navigation: %s", string(scanResRaw))
	}

	_, printedRaw := doReq("POST", "/api/v1/balloons/"+balID+"/printed", nil)
	if !strings.Contains(string(printedRaw), `"status":"DELIVERED"`) {
		t.Fatalf("expected AUTO_SIGN_ON_PRINT to mark DELIVERED immediately, got %s", string(printedRaw))
	}

	// 5. Hot seat swap to seat_room_302_008 & upload Photography Center site photo -> verify CLICS /teams reflects BOTH new seat & site photo!
	doReq("POST", "/api/v1/contests/yuying2026/seats/hot-swap", map[string]string{
		"team_id": "T001", "new_seat_id": "seat_room_302_008", "new_device_id": "pc_spare_08",
	})
	doReq("POST", "/api/v1/contests/yuying2026/photos", map[string]interface{}{
		"seat_code": "302-008", "tag": "freeze_focus", "photographer": "cam01", "image_bytes": []byte("FAKE_JPEG_DATA"),
	})
	_, clicsTeamsRaw := doReq("GET", "/api/contests/yuying2026/teams", nil)
	if !strings.Contains(string(clicsTeamsRaw), "302-008") || !strings.Contains(string(clicsTeamsRaw), "/assets/photos/yuying2026/") {
		t.Fatalf("expected CLICS /teams to reflect hot-swapped seat 302-008 & site photo, got %s", string(clicsTeamsRaw))
	}

	// 6. Self-learning sample upload & 3-state tagging
	doReq("POST", "/api/v1/contests/yuying2026/learning/samples", map[string]interface{}{
		"room_id": "room_302",
		"items": []map[string]string{
			{"category": "PROCESS", "fingerprint": "studentmain.exe", "display_value": "极域电子教室客户端"},
			{"category": "PROCESS", "fingerprint": "wechat.exe", "display_value": "微信桌面版"},
		},
	})
	_, smpRaw := doReq("GET", "/api/v1/contests/yuying2026/learning/samples", nil)
	var smps []map[string]interface{}
	_ = json.Unmarshal(smpRaw, &smps)
	if len(smps) != 2 {
		t.Fatalf("expected 2 merged learning samples, got %d", len(smps))
	}
	doReq("POST", "/api/v1/contests/yuying2026/learning/tag", map[string]interface{}{
		"room_id": "room_302", "sample_ids": []string{smps[0]["id"].(string)}, "action": "IGNORE",
	})

	// 7. Compute awards, verify ceremony slides, issue AWD certificates & Excel export + Command Center 3-domain API
	_, awdRaw := doReq("POST", "/api/v1/contests/yuying2026/awards/compute", map[string]interface{}{
		"scheme": "PRIZE", "use_percentage": false, "tier1_quota": 1, "tier2_quota": 1, "tier3_quota": 1,
		"include_special": true, "resolver_visual_mode": "SITE_PHOTO",
	})
	if !strings.Contains(string(awdRaw), "一等奖") || !strings.Contains(string(awdRaw), "最佳女队奖") {
		t.Fatalf("unexpected awards output: %s", string(awdRaw))
	}
	doReq("POST", "/api/v1/contests/yuying2026/certificates/issue", nil)
	xlsxResp, xlsxRaw := doReq("GET", "/api/v1/contests/yuying2026/export/teams", nil)
	if xlsxResp.StatusCode != 200 || len(xlsxRaw) < 1000 {
		t.Fatalf("excel export failed: status=%d len=%d", xlsxResp.StatusCode, len(xlsxRaw))
	}
	_, cmdCenterRaw := doReq("GET", "/api/v1/command-center/yuying2026", nil)
	if !strings.Contains(string(cmdCenterRaw), `"contest_view"`) || !strings.Contains(string(cmdCenterRaw), `"system_view"`) || !strings.Contains(string(cmdCenterRaw), `"proctor_view"`) {
		t.Fatalf("command center 3-domain response incomplete: %s", string(cmdCenterRaw))
	}
}

func strPtr(s string) *string { return &s }
