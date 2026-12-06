package main

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime/pprof"
	"time"
)

// startPoolWatchdog 监视数据库连接池：所有连接都被占用且仍有请求在排队超过 15 秒，
// 说明有代码占着连接不放（查询未关闭 / 事务未结束 / 嵌套查询互相等待），整个服务会表现为“无响应”。
// 这时把全部 goroutine 堆栈写入 data/diag/，便于定位。
func startPoolWatchdog(ctx context.Context, db *sql.DB, dataDir string) {
	go func() {
		t := time.NewTicker(5 * time.Second)
		defer t.Stop()
		var lastWait int64
		stuck := 0
		lastDump := time.Time{}
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
			st := db.Stats()
			exhausted := st.MaxOpenConnections > 0 && st.InUse >= st.MaxOpenConnections
			if exhausted && st.WaitCount > lastWait {
				stuck++
			} else if !exhausted {
				stuck = 0
			}
			lastWait = st.WaitCount
			if stuck < 3 || time.Since(lastDump) < 5*time.Minute {
				continue
			}
			lastDump = time.Now()
			dir := filepath.Join(dataDir, "diag")
			_ = os.MkdirAll(dir, 0755)
			path := filepath.Join(dir, fmt.Sprintf("db-pool-stuck-%s.txt", time.Now().Format("20060102-150405")))
			if f, err := os.Create(path); err == nil {
				fmt.Fprintf(f, "db stats: %+v\n\n", st)
				_ = pprof.Lookup("goroutine").WriteTo(f, 2)
				f.Close()
			}
			log.Printf("[数据库] 连接池已耗尽超过 15 秒（占用 %d/%d，排队 %d 次），服务可能无响应；诊断信息已写入 %s", st.InUse, st.MaxOpenConnections, st.WaitCount, path)
		}
	}()
}
