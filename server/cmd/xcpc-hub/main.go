package main

import (
	"context"
	"embed"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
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
	if store.AdminCreatedOnBoot {
		log.Printf("[XCPC-Hub] ================= 初始化管理员凭证 (首次启动) =================")
		log.Printf("[XCPC-Hub]   管理员账号: %s", cfg.DefaultAdminUser)
		log.Printf("[XCPC-Hub]   管理员密码: %s  (可通过 XCPC_ADMIN_PASS 环境变量自定义)", cfg.DefaultAdminPass)
		log.Printf("[XCPC-Hub]   API Token : %s", store.AdminToken())
		log.Printf("[XCPC-Hub] ==============================================================")
	} else {
		log.Printf("[XCPC-Hub] Admin account ready: user=%s (使用数据库中已保存密码) | API Token=%s", cfg.DefaultAdminUser, store.AdminToken())
	}

	srv, err := api.NewServer(cfg, store)
	if err != nil {
		log.Fatalf("[XCPC-Hub] Server init failed: %v", err)
	}
	if err := srv.NTP.Start(); err != nil {
		log.Printf("[XCPC-Hub] Embedded UDP NTP notice: %v (HTTP /api/v1/time still active)", err)
	}
	defer srv.NTP.Stop()

	bgCtx, bgCancel := context.WithCancel(context.Background())
	defer bgCancel()
	srv.StartAutoLifecycleLoop(bgCtx)
	srv.StartRecordingCloser(bgCtx)
	startPoolWatchdog(bgCtx, store.DB, cfg.DataDir)
	go srv.AutoPublishBuiltinPackages() // 首次发布随包考试端要计算约 200MB 文件的哈希，放后台避免拖慢启动

	mux := http.NewServeMux()
	srv.RegisterAllRoutes(mux)

	webSub, _ := fs.Sub(embeddedWeb, "webdist")
	fileSrv := http.FileServer(http.FS(webSub))

	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		// Unknown API / stream paths and non-GET requests must not fall back to the SPA:
		// returning index.html with 200 would hide wrong or removed endpoints from clients.
		if strings.HasPrefix(r.URL.Path, "/api/") || strings.HasPrefix(r.URL.Path, "/stream/") ||
			strings.HasPrefix(r.URL.Path, "/presentation/") || (r.Method != http.MethodGet && r.Method != http.MethodHead) {
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":"接口不存在"}`))
			return
		}
		p := strings.TrimPrefix(r.URL.Path, "/")
		if p == "" {
			p = "index.html"
		}
		if f, err := webSub.Open(p); err == nil {
			_ = f.Close()
			fileSrv.ServeHTTP(w, r)
			return
		}
		// The Vue router handles direct requests to application routes such as /console.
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
	accessAll := strings.EqualFold(os.Getenv("XCPC_ACCESS_LOG"), "all")
	log.Printf("[XCPC-Hub] 访问日志：记录失败请求、慢请求与设备连接%s；本机地址：%s", map[bool]string{true: "（全部请求）", false: ""}[accessAll], strings.Join(localIPv4s(), "、"))
	httpSrv := &http.Server{
		Handler:           api.WithAccessLog(srv.WithCORS(mux), accessAll),
		ReadHeaderTimeout: 15 * time.Second,
		ErrorLog:          log.New(os.Stderr, "[HTTP] ", log.LstdFlags),
	}
	if err := httpSrv.Serve(listener); err != nil {
		log.Fatalf("[XCPC-Hub] HTTP server error: %v", err)
	}
}

// localIPv4s 列出本机局域网地址，方便核对客户端填写的服务器地址。
func localIPv4s() []string {
	var out []string
	ifaces, _ := net.Interfaces()
	for _, ifc := range ifaces {
		if ifc.Flags&net.FlagUp == 0 || ifc.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, _ := ifc.Addrs()
		for _, a := range addrs {
			if ipn, ok := a.(*net.IPNet); ok && ipn.IP.To4() != nil {
				out = append(out, ipn.IP.String())
			}
		}
	}
	if len(out) == 0 {
		out = []string{"（未检测到）"}
	}
	return out
}
