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
		mux.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/v1/command-center/"+contest, nil))
		return response
	}
	assertCounts := func(open, critical int) {
		t.Helper()
		response := getOverview()
		if response.Code != http.StatusOK {
			t.Fatalf("overview status = %d, body = %s", response.Code, response.Body)
		}
		var overview struct {
			ProctorView struct {
				Open     int `json:"open_alerts"`
				Critical int `json:"critical_alerts"`
			} `json:"proctor_view"`
		}
		if err := json.Unmarshal(response.Body.Bytes(), &overview); err != nil {
			t.Fatal(err)
		}
		if overview.ProctorView.Open != open || overview.ProctorView.Critical != critical {
			t.Fatalf("counts = %+v, want open=%d critical=%d", overview.ProctorView, open, critical)
		}
	}
	closeAlert := func(id string) {
		t.Helper()
		path := "/api/v1/contests/" + contest + "/proctor/alerts/" + id + "/status"
		request := httptest.NewRequest(http.MethodPost, path, strings.NewReader(`{"status":"DISMISSED"}`))
		request.Header.Set("Authorization", "Bearer tok_admin_default_2026")
		response := httptest.NewRecorder()
		mux.ServeHTTP(response, request)
		if response.Code != http.StatusOK {
			t.Fatalf("close alert status = %d, body = %s", response.Code, response.Body)
		}
	}

	assertCounts(3, 2)
	closeAlert(first)
	assertCounts(2, 1)
	closeAlert(second)
	assertCounts(1, 0)

	if _, err := store.DB.Exec(`ALTER TABLE proctor_alerts RENAME TO inaccessible_proctor_alerts`); err != nil {
		t.Fatal(err)
	}
	if response := getOverview(); response.Code != http.StatusInternalServerError {
		t.Fatalf("overview status with unavailable alerts = %d, body = %s", response.Code, response.Body)
	}
}
