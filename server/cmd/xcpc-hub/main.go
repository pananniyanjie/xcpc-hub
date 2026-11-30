package main

import (
	"embed"
	"io/fs"
	"log"
	"net/http"
	"strings"

	"xcpc-hub/server/internal/api"
	"xcpc-hub/server/internal/config"
	"xcpc-hub/server/internal/storage"
)

//go:embed all:webdist
var embeddedWeb embed.FS

func main() {
	cfg := config.Load()
	store, err := storage.Open(cfg.DBDriver, cfg.DBDsn, cfg.DefaultAdminUser, cfg.DefaultAdminPass)
	if err != nil {
		log.Fatalf("[XCPC-Hub] DB open failed: %v", err)
	}
	defer store.Close()

	srv, err := api.NewServer(cfg, store)
	if err != nil {
		log.Fatalf("[XCPC-Hub] Server init failed: %v", err)
	}
	if err := srv.NTP.Start(); err != nil {
		log.Printf("[XCPC-Hub] Embedded UDP NTP notice: %v (HTTP /api/v1/time still active)", err)
	}
	defer srv.NTP.Stop()

	mux := http.NewServeMux()
	srv.RegisterAllRoutes(mux)

	webSub, _ := fs.Sub(embeddedWeb, "webdist")
	fileSrv := http.FileServer(http.FS(webSub))

	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		p := strings.TrimPrefix(r.URL.Path, "/")
		if p == "" {
			p = "index.html"
		}
		if f, err := webSub.Open(p); err == nil {
			_ = f.Close()
			fileSrv.ServeHTTP(w, r)
			return
		}
		// SPA history fallback for /admin, /downloads, /team, /coach, /proctor, /photo, /screen, /rider
		r2 := *r
		u2 := *r.URL
		u2.Path = "/"
		r2.URL = &u2
		fileSrv.ServeHTTP(w, &r2)
	})

	log.Printf("[XCPC-Hub] Single-Binary Contest Hub listening on %s | API Center: http://localhost%s/api/docs", cfg.HTTPAddr, cfg.HTTPAddr)
	if err := http.ListenAndServe(cfg.HTTPAddr, srv.WithCORS(mux)); err != nil {
		log.Fatalf("[XCPC-Hub] HTTP server error: %v", err)
	}
}
