package api

import (
	"net/http"
	"testing"
)

func TestSystemOverviewP4(t *testing.T) {
	srv, mux := newTestAPIServer(t)
	rec, b := doReqJSON(t, mux, http.MethodGet, "/api/v1/system/overview", srv.Store.AdminToken(), nil)
	if rec.Code != 200 {
		t.Fatalf("code = %d", rec.Code)
	}
	db := b["db"].(map[string]any)
	st := b["storage"].(map[string]any)
	if db["healthy"] != true || st["disk_known"] != true || st["disk_total"].(float64) <= 0 {
		t.Fatalf("overview = %v", b)
	}
	t.Logf("db size=%v driver=%v issues=%v", db["size_bytes"], db["driver"], b["issues"])
}
