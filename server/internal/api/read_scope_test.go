package api

import (
	"net/http"
	"testing"
)

// 遗留的公开读接口已收紧（18 §4.3）：匿名 401，机房列表与座位表按机房范围过滤。
func TestLegacyReadEndpointsRequireAuth(t *testing.T) {
	srv, mux := newTestAPIServer(t)
	db := srv.Store.DB
	for _, q := range []string{
		`INSERT INTO rooms (id, name) VALUES ('R1', '一号机房'), ('R2', '二号机房')`,
		`INSERT INTO seats (id, room_id, seat_code) VALUES ('S1', 'R1', 'A01'), ('S2', 'R2', 'B01')`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(q, err)
		}
	}
	for _, p := range []string{"/api/v1/rooms", "/api/v1/contests/c1/seats", "/api/v1/contests/c1/network-policy", "/api/v1/contests/c1/ceremony/slides"} {
		if rec, _ := doReqJSON(t, mux, http.MethodGet, p, "", nil); rec.Code != http.StatusUnauthorized {
			t.Fatalf("anonymous %s = %d", p, rec.Code)
		}
	}
	seedStaffAccount(t, srv.Store, "p1", "p1", "p1-token", "role_proctor", "", []string{"R1"})
	rec, _ := doReqJSON(t, mux, http.MethodGet, "/api/v1/rooms", "p1-token", nil)
	if rec.Code != 200 || !contains(rec.Body.String(), `"R1"`) || contains(rec.Body.String(), `"R2"`) {
		t.Fatalf("scoped rooms = %d %s", rec.Code, rec.Body.String())
	}
	rec, _ = doReqJSON(t, mux, http.MethodGet, "/api/v1/contests/c1/seats", "p1-token", nil)
	if rec.Code != 200 || !contains(rec.Body.String(), "A01") || contains(rec.Body.String(), "B01") {
		t.Fatalf("scoped seats = %d %s", rec.Code, rec.Body.String())
	}
}
