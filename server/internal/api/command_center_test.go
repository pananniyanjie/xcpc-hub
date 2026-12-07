package api_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"xcpc-hub/server/internal/api"
	"xcpc-hub/server/internal/config"
	"xcpc-hub/server/internal/storage"
)

func TestCommandCenterProctorAlertCounts(t *testing.T) {
	cfg := config.Load()
	cfg.DataDir = t.TempDir()
	cfg.DBDsn = filepath.Join(cfg.DataDir, "command-center.db")
	store, err := storage.Open("sqlite", cfg.DBDsn, cfg.DefaultAdminUser, cfg.DefaultAdminPass)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	srv, err := api.NewServer(cfg, store)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	srv.RegisterAllRoutes(mux)

	const contest = "command-center"
	if _, err := store.DB.Exec(`INSERT INTO contests (id, name, created_at) VALUES (?, '指挥杯', '2026-12-01T00:00:00Z')`, contest); err != nil {
		t.Fatal(err)
	}
	recordAlert := func(contestID, severity, title string) string {
		t.Helper()
		id, created := srv.Proctor.RecordAlert(contestID, "", "", "", "", severity, "BLOCK_PROCESS", title, nil, "", 0)
		if !created {
			t.Fatalf("expected to create alert %q", title)
		}
		return id
	}
	first := recordAlert(contest, "CRITICAL", "critical one")
	second := recordAlert(contest, "CRITICAL", "critical two")
	recordAlert(contest, "HIGH", "high")
	recordAlert("other-contest", "CRITICAL", "another contest")

	getOverview := func() *httptest.ResponseRecorder {
		response := httptest.NewRecorder()
		request := httptest.NewRequest(http.MethodGet, "/api/v1/contests/"+contest+"/screen/command", nil)
		request.Header.Set("Authorization", "Bearer "+store.AdminToken())
		mux.ServeHTTP(response, request)
		return response
	}
	// 旧接口 /command-center 已删除（L-03），改为验证指挥大屏接口：未处理告警中高危（CRITICAL/HIGH）的数量
	assertCounts := func(open, danger int) {
		t.Helper()
		response := getOverview()
		if response.Code != http.StatusOK {
			t.Fatalf("overview status = %d, body = %s", response.Code, response.Body)
		}
		var overview struct {
			Alerts struct {
				Danger int `json:"danger"`
				Warn   int `json:"warn"`
			} `json:"alerts"`
		}
		if err := json.Unmarshal(response.Body.Bytes(), &overview); err != nil {
			t.Fatal(err)
		}
		if overview.Alerts.Danger+overview.Alerts.Warn != open || overview.Alerts.Danger != danger {
			t.Fatalf("counts = %+v, want open=%d danger=%d", overview.Alerts, open, danger)
		}
	}
	closeAlert := func(id string) {
		t.Helper()
		path := "/api/v1/contests/" + contest + "/proctor/alerts/" + id + "/triage"
		request := httptest.NewRequest(http.MethodPost, path, strings.NewReader(`{"action":"dismiss","ignore_reason":"规则误报"}`))
		request.Header.Set("Authorization", "Bearer "+store.AdminToken())
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, request)
		if response.Code != http.StatusOK {
			t.Fatalf("close alert status = %d, body = %s", response.Code, response.Body)
		}
	}

	assertCounts(3, 3)
	closeAlert(first)
	assertCounts(2, 2)
	closeAlert(second)
	assertCounts(1, 1)
}
