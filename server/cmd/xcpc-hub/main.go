package main

import (
	"embed"
	"io/fs"
	"log"
	"net"
	"net/http"
	"strings"
	"time"

	"xcpc-hub/server/internal/api"
	"xcpc-hub/server/internal/config"
	"xcpc-hub/server/internal/storage"
)

//go:embed all:webdist
var embeddedWeb embed.FS

func main() {
	cfg := config.Load()
	store, err := storage.OpenWithOptions(cfg.DBDriver, cfg.DBDsn, cfg.DefaultAdminUser, cfg.DefaultAdminPass, storage.PoolOptions{
		MaxOpenConns:    cfg.DBMaxOpenConns,
		MaxIdleConns:    cfg.DBMaxIdleConns,
		ConnMaxLifetime: time.Duration(cfg.DBConnMaxLifetimeSec) * time.Second,
		ConnMaxIdleTime: time.Duration(cfg.DBConnMaxIdleTimeSec) * time.Second,
	})
	if err != nil {
		log.Fatalf("[XCPC-Hub] DB open failed: %v", err)
	}
	defer store.Close()
	log.Printf("[XCPC-Hub] Storage ready: driver=%s target=%s", store.Driver, storage.SanitizeDSN(store.Driver, store.RawDSN))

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
		// The Vue router handles direct requests to application routes such as /portal.
		r2 := *r
		u2 := *r.URL
		u2.Path = "/"
		r2.URL = &u2
		fileSrv.ServeHTTP(w, &r2)
	})

	listener, err := net.Listen("tcp", cfg.HTTPAddr)
	if err != nil {
		log.Fatalf("[XCPC-Hub] HTTP bind failed: %v", err)
	}
	host, port, _ := net.SplitHostPort(listener.Addr().String())
	if net.ParseIP(host).IsUnspecified() {
		host = "localhost"
	}
	origin := "http://" + net.JoinHostPort(host, port)
	log.Printf("[XCPC-Hub] Web: %s/ | API: %s/api/docs | Listening on %s", origin, origin, listener.Addr())
	if err := http.Serve(listener, srv.WithCORS(mux)); err != nil {
		log.Fatalf("[XCPC-Hub] HTTP server error: %v", err)
	}
}
