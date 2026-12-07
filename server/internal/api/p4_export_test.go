package api

import (
	"archive/zip"
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestExportP4(t *testing.T) {
	srv, mux := newTestAPIServer(t)
	db := srv.Store.DB
	admin := srv.Store.AdminToken()
	now := time.Now().Format(time.RFC3339)
	for _, q := range []string{
		`INSERT INTO contests (id, name, created_at) VALUES ('c_ex', '导出杯', '` + now + `')`,
		`INSERT INTO teams (id, contest_id, icpc_id, name, oj_username) VALUES ('T1', 'c_ex', 'T1', '一队', 'team001')`,
		`INSERT INTO persons (id, contest_id, team_id, name, role) VALUES ('p1', 'c_ex', 'T1', '张三', 'contestant'), ('p2', 'c_ex', 'T1', '李四', 'contestant')`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	for _, d := range exportDefs {
		exportQueryErr = nil
		h, _ := srv.buildExportRows("c_ex", d.Key, nil, nil)
		if exportQueryErr != nil || len(h) == 0 {
			t.Fatalf("%s: %v", d.Key, exportQueryErr)
		}
		for _, f := range []string{"csv", "xlsx"} {
			req := httptest.NewRequest(http.MethodGet, "/api/v1/contests/c_ex/export/"+d.Key+"?format="+f, nil)
			req.Header.Set("Authorization", "Bearer "+admin)
			rec := httptest.NewRecorder()
			mux.ServeHTTP(rec, req)
			if rec.Code != 200 || rec.Body.Len() == 0 {
				t.Fatalf("%s %s = %d", d.Key, f, rec.Code)
			}
		}
	}
	_, rs := srv.buildExportRows("c_ex", "teams", nil, nil)
	if len(rs) != 1 || rs[0][5] != "张三、李四" {
		t.Fatalf("teams rows = %v", rs)
	}
	req := httptest.NewRequest(http.MethodGet, "/api/v1/contests/c_ex/export/archive", nil)
	req.Header.Set("Authorization", "Bearer "+admin)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	zr, err := zip.NewReader(bytes.NewReader(rec.Body.Bytes()), int64(rec.Body.Len()))
	if err != nil {
		t.Fatal(err)
	}
	names := []string{}
	for _, f := range zr.File {
		names = append(names, f.Name)
	}
	if len(zr.File) != len(exportDefs)+2 || !strings.Contains(strings.Join(names, ","), "event-feed.ndjson") {
		t.Fatalf("archive files = %v", names)
	}
}
