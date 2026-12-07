package api

import (
	"bufio"
	"errors"
	"log"
	"net"
	"net/http"
	"runtime/debug"
	"strings"
	"time"
)

// 访问日志：客户端常说“连不上服务器”而服务器没有任何输出，无从排查。
// 这里记录所有失败请求（4xx / 5xx）、慢请求（>2s）、处理崩溃，以及设备接口（考试端、启动器、气球端等）的每次请求，
// 正常的页面轮询不记录，避免刷屏。设置环境变量 XCPC_ACCESS_LOG=all 可记录全部请求。

type statusRecorder struct {
	http.ResponseWriter
	status int
	bytes  int
}

func (r *statusRecorder) WriteHeader(code int) {
	if r.status == 0 {
		r.status = code
	}
	r.ResponseWriter.WriteHeader(code)
}

func (r *statusRecorder) Write(b []byte) (int, error) {
	if r.status == 0 {
		r.status = http.StatusOK
	}
	n, err := r.ResponseWriter.Write(b)
	r.bytes += n
	return n, err
}

func (r *statusRecorder) Flush() {
	if f, ok := r.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

// Hijack 让 WebSocket 升级继续可用。
func (r *statusRecorder) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	if h, ok := r.ResponseWriter.(http.Hijacker); ok {
		r.status = http.StatusSwitchingProtocols
		return h.Hijack()
	}
	return nil, nil, errors.New("hijack not supported")
}

func (r *statusRecorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }

// 设备侧接口：这些请求来自考试端 / 启动器 / 打印端 / 大屏，失败时最需要线索。
// 设备侧接口：这些请求来自考试端 / 启动器 / 打印端 / 大屏，失败时最需要线索。
// 只记录“连接建立类”请求（启动配置、分发清单、大屏注册），高频的分片上传与轮询只在失败时记录。
func isDevicePath(p string) bool {
	return strings.HasSuffix(p, "/client-bootstrap") || strings.HasPrefix(p, "/api/v1/p2p/manifests/") ||
		p == "/api/v1/screens/register" || strings.HasSuffix(p, "/checkin/advance")
}

func remoteIP(r *http.Request) string {
	if f := strings.TrimSpace(strings.Split(r.Header.Get("X-Forwarded-For"), ",")[0]); f != "" {
		return f
	}
	if host, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
		return host
	}
	return r.RemoteAddr
}

// WithAccessLog 包装整个服务的处理器。
func WithAccessLog(next http.Handler, all bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w}
		defer func() {
			if v := recover(); v != nil {
				if v == http.ErrAbortHandler {
					panic(v)
				}
				log.Printf("[请求崩溃] %s %s 来自 %s：%v\n%s", r.Method, r.URL.Path, remoteIP(r), v, debug.Stack())
				if rec.status == 0 {
					http.Error(rec, `{"error":"服务器内部错误，已记录日志"}`, http.StatusInternalServerError)
				}
				return
			}
			dur := time.Since(start)
			st := rec.status
			if st == 0 {
				st = http.StatusOK
			}
			path := r.URL.Path
			if st == http.StatusSwitchingProtocols && !all {
				return // WebSocket 的连接 / 断开在各自通道里单独记录
			}
			slow := dur > 2*time.Second && !strings.Contains(path, "/event-feed") && !strings.HasSuffix(path, "/ws")
			if !all && st < 400 && !slow && !isDevicePath(path) {
				return
			}
			if !all && st == http.StatusNotFound && !strings.HasPrefix(path, "/api/") {
				return // 静态资源 404（浏览器探测 favicon 等）
			}
			tag := "请求"
			switch {
			case st >= 500:
				tag = "服务器错误"
			case st == 401 || st == 403:
				tag = "拒绝访问"
			case st >= 400:
				tag = "请求失败"
			case slow:
				tag = "慢请求"
			}
			ua := r.UserAgent()
			if len(ua) > 60 {
				ua = ua[:60] + "…"
			}
			log.Printf("[%s] %d %s %s %s 来自 %s · %s", tag, st, r.Method, path, dur.Round(time.Millisecond), remoteIP(r), ua)
		}()
		next.ServeHTTP(rec, r)
	})
}

// hostOnly 从 RemoteAddr（"1.2.3.4:5678" 或 "[fe80::1]:5678"）取出地址部分；IPv6 不能按冒号切分。
func hostOnly(addr string) string {
	if host, _, err := net.SplitHostPort(addr); err == nil {
		return host
	}
	return strings.Trim(addr, "[]")
}
