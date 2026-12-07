package storage

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"
)

type PoolOptions struct {
	MaxOpenConns    int
	MaxIdleConns    int
	ConnMaxLifetime time.Duration
	ConnMaxIdleTime time.Duration
}

type DBHealthStatus struct {
	Driver          string  `json:"driver"`
	Target          string  `json:"target"`
	Healthy         bool    `json:"healthy"`
	PingMs          float64 `json:"ping_ms"`
	OpenConnections int     `json:"open_connections"`
	InUse           int     `json:"in_use"`
	Idle            int     `json:"idle"`
	MaxOpenConns    int     `json:"max_open_conns"`
	WaitCount       int64   `json:"wait_count"`
}

// SanitizeDSN removes passwords and userinfo so database targets can be safely displayed
// in logs, /api/v1/system/db-status, and Command Center System View.
func SanitizeDSN(driver, dsn string) string {
	d := strings.ToLower(strings.TrimSpace(driver))
	switch d {
	case "mysql":
		// Format: [user[:password]@][net[(addr)]]/dbname[?param1=value1]
		s := dsn
		if at := strings.IndexByte(s, '@'); at >= 0 {
			s = s[at+1:]
		}
		if q := strings.IndexByte(s, '?'); q >= 0 {
			s = s[:q]
		}
		return "mysql://" + s
	case "postgres":
		if u, err := url.Parse(dsn); err == nil && u.Host != "" {
			return fmt.Sprintf("postgres://%s%s", u.Host, u.Path)
		}
		return "postgres://(configured)"
	default:
		if q := strings.IndexByte(dsn, '?'); q >= 0 {
			return dsn[:q]
		}
		return dsn
	}
}

var (
	reSQLiteAutoInc   = regexp.MustCompile(`(?i)INTEGER\s+PRIMARY\s+KEY\s+AUTOINCREMENT`)
	reTextKeyCol      = regexp.MustCompile(`(?i)(\b(?:id|code|contest_id|room_id|seat_id|team_id|org_id|client_id|machine_fp|username|api_token|icpc_id|seat_code|scan_code|submission_id|problem_id|award_id|app_id|sha256|device_id|fingerprint|token|token_hash|command_id|broadcast_id|group_id|slug|kind|pair_code|user_id|role_id)\s+)TEXT\b`)
	reOnConflictDoUpd = regexp.MustCompile(`(?is)ON\s+CONFLICT\s*\([^)]+\)\s*DO\s+UPDATE\s+SET\s+`)
	reExcludedCol     = regexp.MustCompile(`(?i)\bexcluded\.([a-zA-Z0-9_]+)`)
)

// TranslateDDLForDriver converts the canonical SQLite DDL statement to MySQL 8 or PostgreSQL DDL.
func TranslateDDLForDriver(driver, stmt string) string {
	switch strings.ToLower(strings.TrimSpace(driver)) {
	case "mysql":
		s := reSQLiteAutoInc.ReplaceAllString(stmt, "BIGINT PRIMARY KEY AUTO_INCREMENT")
		s = reTextKeyCol.ReplaceAllString(s, "${1}VARCHAR(191)")
		s = strings.ReplaceAll(s, " REAL ", " DOUBLE ")
		s = strings.ReplaceAll(s, " REAL,", " DOUBLE,")
		upper := strings.ToUpper(strings.TrimSpace(s))
		if strings.HasPrefix(upper, "CREATE TABLE") && !strings.Contains(upper, "ENGINE=") {
			s = strings.TrimRight(s, " \t\r\n") + " ENGINE=InnoDB DEFAULT CHARSET=utf8mb4"
		}
		return s
	case "postgres":
		s := reSQLiteAutoInc.ReplaceAllString(stmt, "BIGSERIAL PRIMARY KEY")
		s = strings.ReplaceAll(s, " REAL ", " DOUBLE PRECISION ")
		s = strings.ReplaceAll(s, " REAL,", " DOUBLE PRECISION,")
		return s
	default:
		return stmt
	}
}

// TranslateQueryForDriver translates SQLite upsert/placeholder syntax to MySQL or PostgreSQL.
func TranslateQueryForDriver(driver, query string) string {
	switch strings.ToLower(strings.TrimSpace(driver)) {
	case "mysql":
		q := strings.Replace(query, "INSERT OR IGNORE INTO", "INSERT IGNORE INTO", 1)
		q = strings.Replace(q, "INSERT OR REPLACE INTO", "REPLACE INTO", 1)
		if reOnConflictDoUpd.MatchString(q) {
			q = reOnConflictDoUpd.ReplaceAllString(q, "ON DUPLICATE KEY UPDATE ")
			q = reExcludedCol.ReplaceAllString(q, "VALUES($1)")
		}
		return q
	case "postgres":
		q := query
		if strings.Contains(q, "INSERT OR IGNORE INTO") {
			q = strings.Replace(q, "INSERT OR IGNORE INTO", "INSERT INTO", 1) + " ON CONFLICT DO NOTHING"
		}
		return rebindPostgresPlaceholders(q)
	default:
		return query
	}
}

func rebindPostgresPlaceholders(q string) string {
	var b strings.Builder
	b.Grow(len(q) + 16)
	idx := 1
	inSingle := false
	for i := 0; i < len(q); i++ {
		ch := q[i]
		if ch == '\'' {
			inSingle = !inSingle
			b.WriteByte(ch)
			continue
		}
		if ch == '?' && !inSingle {
			fmt.Fprintf(&b, "$%d", idx)
			idx++
			continue
		}
		b.WriteByte(ch)
	}
	return b.String()
}
