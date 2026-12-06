package api

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func publishZip(t *testing.T, mux http.Handler, token, app, version, scope, rooms string) *httptest.ResponseRecorder {
	var zb bytes.Buffer
	zw := zip.NewWriter(&zb)
	f, _ := zw.Create("bin/app.exe")
	_, _ = f.Write([]byte("exe-" + version))
	_ = zw.Close()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	_ = mw.WriteField("version", version)
	_ = mw.WriteField("notes", "修复若干问题")
	_ = mw.WriteField("scope", scope)
	_ = mw.WriteField("room_ids", rooms)
	fw, _ := mw.CreateFormFile("file", "pkg.zip")
	_, _ = fw.Write(zb.Bytes())
	_ = mw.Close()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/distribution/"+app+"/releases", &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

func manifestVersion(t *testing.T, mux http.Handler, room string) string {
	req := httptest.NewRequest(http.MethodGet, "/api/v1/p2p/manifests/exam-client?room_id="+room, nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	var m map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &m)
	v, _ := m["version"].(string)
	return v
}

func TestDistributionP4(t *testing.T) {
	srv, mux := newTestAPIServer(t)
	db := srv.Store.DB
	admin := srv.Store.AdminToken()
	now := time.Now().Format(time.RFC3339)
	for _, q := range []string{
		`INSERT INTO rooms (id, name) VALUES ('R1', '一号机房'), ('R2', '二号机房')`,
		`INSERT INTO devices (client_id, client_type, room_id, version, last_seen_at) VALUES ('d1', 'exam', 'R1', '1.1.0', '` + now + `'), ('d2', 'exam', 'R1', '1.0.0', '` + now + `'), ('d3', 'exam', 'R2', '1.0.0', '` + now + `')`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	if rec := publishZip(t, mux, admin, "exam-client", "1.0.0", "all", ""); rec.Code != 200 {
		t.Fatalf("publish = %d %s", rec.Code, rec.Body.String())
	}
	if rec := publishZip(t, mux, admin, "exam-client", "1.1.0", "rooms", "R1"); rec.Code != 200 {
		t.Fatalf("gray = %d %s", rec.Code, rec.Body.String())
	}
	if rec := publishZip(t, mux, admin, "exam-client", "1.1.0", "all", ""); rec.Code != http.StatusConflict {
		t.Fatalf("dup = %d", rec.Code)
	}
	if a, b := manifestVersion(t, mux, "R1"), manifestVersion(t, mux, "R2"); a != "1.1.0" || b != "1.0.0" {
		t.Fatalf("gray manifest R1=%s R2=%s", a, b)
	}
	// 启动器未配置机房（room_default）时按设备编号查机房
	if v := manifestVersion(t, mux, "room_default&client_id=d1"); v != "1.1.0" {
		t.Fatalf("gray by client_id d1 = %s", v)
	}
	if v := manifestVersion(t, mux, "room_default&client_id=d3"); v != "1.0.0" {
		t.Fatalf("gray by client_id d3 = %s", v)
	}
	_, st := doReqJSON(t, mux, http.MethodGet, "/api/v1/distribution", admin, nil)
	exam := st["apps"].([]any)[0].(map[string]any)
	if exam["latest"].(map[string]any)["version"] != "1.1.0" {
		t.Fatalf("latest = %v", exam["latest"])
	}
	for _, x := range exam["rooms"].([]any) {
		r := x.(map[string]any)
		if r["room_id"] == "R1" && (r["target"] != "1.1.0" || r["updated"].(float64) != 1 || r["total"].(float64) != 2) {
			t.Fatalf("R1 = %v", r)
		}
		if r["room_id"] == "R2" && (r["target"] != "1.0.0" || r["updated"].(float64) != 1) {
			t.Fatalf("R2 = %v", r)
		}
	}
	doReqJSON(t, mux, http.MethodPost, "/api/v1/distribution/exam-client/releases/1.1.0/promote", admin, nil)
	if v := manifestVersion(t, mux, "R2"); v != "1.1.0" {
		t.Fatalf("after promote R2=%s", v)
	}
}
