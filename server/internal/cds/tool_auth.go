package cds

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"strings"
	"time"
)

// 外部工具账号：来源网段限制 + 连接日志（原型 console-integrations.html “连接日志”）。

// UniqID 生成带时间前缀的唯一编号（Windows 上时钟精度较粗，单靠纳秒时间戳会重复）。
func UniqID(prefix string) string {
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	return fmt.Sprintf("%s_%d_%s", prefix, time.Now().UnixNano(), hex.EncodeToString(b))
}

func requestIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// IPAllowed 判断 ip 是否落在 cidrs（JSON 数组，元素可为单个地址或网段）之内；列表为空表示不限制。
func IPAllowed(cidrsJSON, ip string) bool {
	var list []string
	_ = json.Unmarshal([]byte(cidrsJSON), &list)
	if len(list) == 0 {
		return true
	}
	addr := net.ParseIP(ip)
	if addr == nil {
		return false
	}
	for _, c := range list {
		c = strings.TrimSpace(c)
		if c == "" {
			continue
		}
		if !strings.Contains(c, "/") {
			if p := net.ParseIP(c); p != nil && p.Equal(addr) {
				return true
			}
			continue
		}
		if _, n, err := net.ParseCIDR(c); err == nil && n.Contains(addr) {
			return true
		}
	}
	return false
}

// LogToolEvent 写入一条外部工具连接日志。kind: connect | auth_failed | denied | expired
func (e *Engine) LogToolEvent(username, kind, ip, detail string) {
	var cid, tt, name string
	if e.Store.DB.QueryRow(`SELECT contest_id, tool_type, name FROM tool_accounts WHERE username = ?`, username).Scan(&cid, &tt, &name) != nil {
		return
	}
	_, _ = e.Store.DB.Exec(`INSERT INTO integration_logs (id, contest_id, tool_type, account_name, event_kind, ip_addr, detail, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		UniqID("ilog"), cid, tt, name, kind, ip, detail, time.Now().Format(time.RFC3339))
}

// toolAuthCheck 在工具账号凭据正确后调用：校验停用状态与来源网段，并记录连接日志（同一账号 10 分钟内只记一次连接）。
func (e *Engine) toolAuthCheck(r *http.Request, username string) bool {
	var cidrs, last string
	var disabled int
	_ = e.Store.DB.QueryRow(`SELECT COALESCE(allowed_cidrs,'[]'), COALESCE(last_connected_at,''), COALESCE(disabled,0) FROM tool_accounts WHERE username = ?`, username).Scan(&cidrs, &last, &disabled)
	ip := requestIP(r)
	if disabled == 1 {
		e.LogToolEvent(username, "denied", ip, "账号已停用")
		return false
	}
	if !IPAllowed(cidrs, ip) {
		e.LogToolEvent(username, "denied", ip, "来源地址不在允许范围内")
		return false
	}
	if t, err := time.Parse(time.RFC3339, last); err != nil || time.Since(t) > 10*time.Minute {
		e.LogToolEvent(username, "connect", ip, r.URL.Path)
	}
	return true
}
