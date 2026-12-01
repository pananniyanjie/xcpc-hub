package media

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"xcpc-hub/server/internal/bus"
	"xcpc-hub/server/internal/cds"
	"xcpc-hub/server/internal/storage"
)

func TestMediaGatewayDesktopHLSAuthGuard(t *testing.T) {
	tmp := t.TempDir()
	st, err := storage.Open("sqlite", filepath.Join(tmp, "media.db"), "admin", "admin123")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer st.Close()

	eb := bus.NewEventBus()
	cdsEng := cds.NewEngine(st, eb)
	gw, err := NewGateway(st, cdsEng, tmp)
	if err != nil {
		t.Fatalf("new gateway: %v", err)
	}

	mux := http.NewServeMux()
	gw.RegisterRoutes(mux)

	// Unauthenticated request to team desktop HLS stream must be rejected (401/403)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/stream/c2026/teams/T001/desktop/live.m3u8", nil))
	if rec.Code != http.StatusUnauthorized && rec.Code != http.StatusForbidden {
		t.Fatalf("expected unauthorized HLS desktop request to be rejected (401/403), got %d", rec.Code)
	}

	// Dynamic SVG badge fallback works cleanly
	recBadge := httptest.NewRecorder()
	mux.ServeHTTP(recBadge, httptest.NewRequest("GET", "/api/v1/media/badge/c2026/org1.svg", nil))
	if recBadge.Code != http.StatusOK || recBadge.Header().Get("Content-Type") != "image/svg+xml; charset=utf-8" {
		t.Fatalf("expected SVG badge 200, got %d %s", recBadge.Code, recBadge.Header().Get("Content-Type"))
	}
}
