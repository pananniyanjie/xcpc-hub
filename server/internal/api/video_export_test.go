package api

import (
	"archive/zip"
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRecordingExport(t *testing.T) {
	t.Setenv("XCPC_FFMPEG", filepath.Join(t.TempDir(), "missing-ffmpeg"))
	t.Setenv("PATH", "")
	srv, mux := newTestAPIServer(t)
	db := srv.Store.DB
	now := time.Now()
	for _, q := range []string{
		`INSERT INTO contests (id, name, created_at) VALUES ('ce', '导出杯', '` + now.Format(time.RFC3339) + `')`,
		`INSERT INTO teams (id, contest_id, icpc_id, name) VALUES ('T1', 'ce', 'T1', '一队')`,
		`INSERT INTO video_recordings (id, contest_id, team_id, seat_code, client_id, trigger_type, start_time, backfill_from, end_time, max_end_time, status, events_json, created_at)
			VALUES ('rx', 'ce', 'T1', 'A01', 'pc1', 'alert_high', '', '', '', '', 'COMPLETED', '[{"time":"t0","summary":"发现违规进程"}]', '')`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(q, err)
		}
	}
	admin := srv.Store.AdminToken()
	path := "/api/v1/contests/ce/teams/T1/recordings/rx/export"
	if rec, _ := doReqJSON(t, mux, http.MethodGet, path, admin, nil); rec.Code != http.StatusConflict {
		t.Fatalf("export without media = %d", rec.Code)
	}
	dir := filepath.Join(srv.Cfg.DataDir, "recordings", "ce", "rx")
	_ = os.MkdirAll(dir, 0755)
	for i := 0; i < 3; i++ {
		e := segEntry{Name: "seg_00000" + string(rune('1'+i)) + ".ts", Dur: 2, StartMs: now.UnixMilli() + int64(i)*2000}
		_ = os.WriteFile(filepath.Join(dir, e.Name), []byte("TS"), 0644)
		appendSegIndex(dir, e)
	}
	if rec, _ := doReqJSON(t, mux, http.MethodGet, path, "", nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous export = %d", rec.Code)
	}
	req := httptest.NewRequest(http.MethodGet, path, nil)
	req.Header.Set("Authorization", "Bearer "+admin)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("export = %d %s", rec.Code, rec.Body.String())
	}
	zr, err := zip.NewReader(bytes.NewReader(rec.Body.Bytes()), int64(rec.Body.Len()))
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]string{}
	for _, f := range zr.File {
		rc, _ := f.Open()
		b, _ := io.ReadAll(rc)
		rc.Close()
		names[f.Name] = string(b)
	}
	if !strings.Contains(names["事件列表.txt"], "发现违规进程") || !strings.Contains(names["事件列表.txt"], "导出人") {
		t.Fatalf("event list missing content: %q", names["事件列表.txt"])
	}
	if strings.Count(names["hls/index.m3u8"], "#EXTINF") != 3 || names["hls/seg_000001.ts"] != "TS" {
		t.Fatalf("hls fallback incomplete: %v", names)
	}
	var n int
	_ = db.QueryRow(`SELECT COUNT(*) FROM audit_logs WHERE action = '导出录像'`).Scan(&n)
	if n != 1 {
		t.Fatalf("export audit count = %d", n)
	}
}
