package api

import (
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
	"sync/atomic"
	"time"
)

// 05 §23 系统状态：服务运行时长、数据库（类型、延迟、大小）、存储空间（录像占用）、时钟服务、实时连接数、版本；异常时给处理建议。

// Version 可在构建时用 -ldflags "-X xcpc-hub/server/internal/api.Version=..." 覆盖。
var Version = "2.4.1"

var consoleWSConns atomic.Int64

func dirSize(p string) int64 {
	var n int64
	_ = filepath.Walk(p, func(_ string, info os.FileInfo, err error) error {
		if err == nil && info != nil && !info.IsDir() {
			n += info.Size()
		}
		return nil
	})
	return n
}

// sqliteFile 从 DSN 中取出 SQLite 文件路径。
func sqliteFile(dsn string) string {
	d := strings.TrimPrefix(dsn, "file:")
	if i := strings.IndexByte(d, '?'); i >= 0 {
		d = d[:i]
	}
	if d == "" || d == ":memory:" {
		return ""
	}
	return d
}

func (s *Server) dbSizeBytes() int64 {
	var n int64 = -1
	switch s.Store.Driver {
	case "mysql":
		_ = s.Store.DB.QueryRow(`SELECT COALESCE(SUM(data_length + index_length),0) FROM information_schema.tables WHERE table_schema = DATABASE()`).Scan(&n)
	case "postgres", "pgx":
		_ = s.Store.DB.QueryRow(`SELECT pg_database_size(current_database())`).Scan(&n)
	default:
		if f := sqliteFile(s.Store.RawDSN); f != "" {
			for _, suf := range []string{"", "-wal", "-shm"} {
				if fi, err := os.Stat(f + suf); err == nil {
					if n < 0 {
						n = 0
					}
					n += fi.Size()
				}
			}
		}
	}
	return n
}

func (s *Server) handleSystemOverview(w http.ResponseWriter, _ *http.Request) {
	db := s.Store.HealthStatus()
	ntp := s.NTP.Status()
	recDir := filepath.Join(s.Cfg.DataDir, "recordings")
	recBytes := dirSize(recDir)
	dataBytes := dirSize(s.Cfg.DataDir)
	total, free, diskOK := diskUsage(s.Cfg.DataDir)
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	build := map[string]string{"go": runtime.Version(), "os": runtime.GOOS + "/" + runtime.GOARCH}
	if bi, ok := debug.ReadBuildInfo(); ok {
		for _, st := range bi.Settings {
			if st.Key == "vcs.revision" {
				build["revision"] = st.Value
			}
			if st.Key == "vcs.time" {
				build["built_at"] = st.Value
			}
		}
	}
	if exe, err := os.Executable(); err == nil {
		if fi, err := os.Stat(exe); err == nil {
			build["binary_time"] = fi.ModTime().Format(time.RFC3339)
		}
	}

	// 异常与建议
	type issue struct {
		Level   string `json:"level"`
		Area    string `json:"area"`
		Message string `json:"message"`
		Advice  string `json:"advice"`
	}
	issues := []issue{}
	if !db.Healthy {
		issues = append(issues, issue{"danger", "db", "数据库无法连接", "检查数据库服务是否运行、网络是否通畅；SQLite 检查数据目录所在磁盘是否已满或被占用。"})
	} else if db.PingMs > 50 {
		issues = append(issues, issue{"warn", "db", "数据库响应偏慢", "检查数据库服务器负载和网络延迟；比赛中避免执行大批量导出。"})
	}
	if db.MaxOpenConns > 0 && db.InUse >= db.MaxOpenConns {
		issues = append(issues, issue{"warn", "db", "数据库连接已用满", "有请求在排队等待，检查是否有长时间运行的操作，必要时调大连接上限。"})
	}
	if diskOK && total > 0 {
		if free < 5<<30 || float64(free)/float64(total) < 0.05 {
			issues = append(issues, issue{"danger", "disk", "磁盘剩余空间不足", "清理或转移历史录像（监考录像会持续写入），或把数据目录迁到更大的磁盘。"})
		} else if float64(free)/float64(total) < 0.15 {
			issues = append(issues, issue{"warn", "disk", "磁盘剩余空间偏少", "赛前清理不需要的历史录像，比赛中留意剩余空间（监考录像会持续写入）。"})
		}
	}
	if !ntp.UpstreamOnline {
		issues = append(issues, issue{"warn", "ntp", "无法连接外部授时服务器，正在使用本机时钟", "校准服务器本机时间；所有客户端仍以本服务器为准，赛场内时间是一致的。"})
	} else if ntp.OffsetMs > 500 || ntp.OffsetMs < -500 {
		issues = append(issues, issue{"warn", "ntp", "服务器本机时钟偏差较大", "已自动按授时服务器修正；建议同步服务器系统时间。"})
	}

	respondJSON(w, http.StatusOK, map[string]any{
		"uptime_sec": int(time.Since(s.StartedAt).Seconds()),
		"started_at": s.StartedAt.Format(time.RFC3339),
		"version":    Version,
		"build":      build,
		"db": map[string]any{
			"driver": db.Driver, "target": db.Target, "healthy": db.Healthy, "ping_ms": db.PingMs,
			"open": db.OpenConnections, "in_use": db.InUse, "max_open": db.MaxOpenConns, "wait_count": db.WaitCount,
			"size_bytes": s.dbSizeBytes(),
		},
		"storage": map[string]any{
			"data_dir": s.Cfg.DataDir, "recording_bytes": recBytes, "data_bytes": dataBytes,
			"disk_total": total, "disk_free": free, "disk_known": diskOK,
		},
		"ntp": ntp,
		"connections": map[string]any{
			"devices":  len(s.CtrlHub.OnlineSnapshot()),
			"screens":  len(s.PresHub.ListClients()),
			"consoles": consoleWSConns.Load(),
		},
		"runtime": map[string]any{"goroutines": runtime.NumGoroutine(), "mem_bytes": ms.Sys},
		"issues":  issues,
	})
}
