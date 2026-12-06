package api

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestScreenshotUploadAndView(t *testing.T) {
	srv, mux := newTestAPIServer(t)
	now := time.Now().Format(time.RFC3339)
	if _, err := srv.Store.DB.Exec(`INSERT INTO command_receipts (command_id, client_id, room_id, status, updated_at) VALUES ('cmdS', 'pc1', 'R1', 'PENDING', ?)`, now); err != nil {
		t.Fatal(err)
	}
	seedStaffAccount(t, srv.Store, "p1", "p1", "p1-token", "role_proctor", "", []string{"R1"})
	seedStaffAccount(t, srv.Store, "p2", "p2", "p2-token", "role_proctor", "", []string{"R2"})

	png := append(append([]byte{}, pngMagic...), []byte("IHDRfake")...)
	upload := func(token string, body []byte) int {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/media/screenshot/cv/pc1?command_id=cmdS", bytes.NewReader(body))
		if token != "" {
			req.Header.Set("X-Device-Token", token)
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec.Code
	}
	if c := upload("", png); c != 401 {
		t.Fatalf("upload without device token = %d", c)
	}
	tok := srv.issueDeviceToken("pc1", "cv")
	if c := upload(tok, []byte("not a png")); c != 400 {
		t.Fatalf("non-png upload = %d", c)
	}
	if c := upload(tok, png); c != 200 {
		t.Fatalf("png upload = %d", c)
	}

	path := "/api/v1/devices/commands/cmdS/screenshots/pc1"
	if rec, _ := doReqJSON(t, mux, http.MethodGet, path, "", nil); rec.Code != 401 {
		t.Fatalf("anonymous view = %d", rec.Code)
	}
	if rec, _ := doReqJSON(t, mux, http.MethodGet, path, "p2-token", nil); rec.Code != 403 {
		t.Fatalf("other-room proctor view = %d", rec.Code)
	}
	req := httptest.NewRequest(http.MethodGet, path, nil)
	req.Header.Set("Authorization", "Bearer p1-token")
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != 200 || !bytes.Equal(rec.Body.Bytes(), png) {
		t.Fatalf("own-room proctor view = %d (%d bytes)", rec.Code, rec.Body.Len())
	}
}
