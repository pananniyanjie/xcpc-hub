package storage

import (
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	_ "embed"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "github.com/go-sql-driver/mysql"
	_ "github.com/lib/pq"
	_ "modernc.org/sqlite"
)

//go:embed migrations/001_init.sql
var initSQL string

type Store struct {
	DB     *sql.DB
	Driver string
	RawDSN string
}

func Open(driver, dsn, defaultAdminUser, defaultAdminPass string) (*Store, error) {
	return OpenWithOptions(driver, dsn, defaultAdminUser, defaultAdminPass, PoolOptions{})
}

func OpenWithOptions(driver, dsn, defaultAdminUser, defaultAdminPass string, opts PoolOptions) (*Store, error) {
	driver = strings.ToLower(strings.TrimSpace(driver))
	if driver == "" {
		driver = "sqlite"
	}
	rawDSN := dsn

	switch driver {
	case "sqlite":
		if dsn != ":memory:" && !strings.HasPrefix(dsn, "file:") {
			if err := os.MkdirAll(filepath.Dir(dsn), 0755); err != nil {
				return nil, fmt.Errorf("mkdir db dir: %w", err)
			}
		}
		sep := "?"
		if strings.Contains(dsn, "?") {
			sep = "&"
		}
		dsn = dsn + sep + "_pragma=journal_mode(WAL)&_pragma=busy_timeout(8000)&_pragma=synchronous(NORMAL)&_pragma=foreign_keys(ON)"
	case "mysql", "postgres":
		// Pure-Go MySQL (go-sql-driver/mysql) or PostgreSQL (lib/pq) DSN used directly
	default:
		return nil, fmt.Errorf("unsupported db driver %q (supported: sqlite, mysql, postgres)", driver)
	}

	db, err := sql.Open(driver, dsn)
	if err != nil {
		return nil, fmt.Errorf("sql open (%s): %w", driver, err)
	}

	maxOpen := opts.MaxOpenConns
	maxIdle := opts.MaxIdleConns
	if maxOpen <= 0 {
		if driver == "sqlite" {
			maxOpen = 4
		} else {
			maxOpen = 32
		}
	}
	if maxIdle <= 0 {
		if driver == "sqlite" {
			maxIdle = 4
		} else {
			maxIdle = 8
		}
	}
	db.SetMaxOpenConns(maxOpen)
	db.SetMaxIdleConns(maxIdle)
	if opts.ConnMaxLifetime > 0 {
		db.SetConnMaxLifetime(opts.ConnMaxLifetime)
	} else if driver != "sqlite" {
		db.SetConnMaxLifetime(5 * time.Minute)
	}
	if opts.ConnMaxIdleTime > 0 {
		db.SetConnMaxIdleTime(opts.ConnMaxIdleTime)
	} else if driver != "sqlite" {
		db.SetConnMaxIdleTime(2 * time.Minute)
	}

	if err := db.Ping(); err != nil {
		return nil, fmt.Errorf("db ping (%s %s): %w", driver, SanitizeDSN(driver, rawDSN), err)
	}

	s := &Store{DB: db, Driver: driver, RawDSN: rawDSN}
	if err := s.migrate(); err != nil {
		return nil, err
	}
	if err := s.seedDefaults(defaultAdminUser, defaultAdminPass); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *Store) HealthStatus() DBHealthStatus {
	t0 := time.Now()
	err := s.DB.Ping()
	pingMs := float64(time.Since(t0).Microseconds()) / 1000.0
	st := s.DB.Stats()
	return DBHealthStatus{
		Driver:          s.Driver,
		Target:          SanitizeDSN(s.Driver, s.RawDSN),
		Healthy:         err == nil,
		PingMs:          pingMs,
		OpenConnections: st.OpenConnections,
		InUse:           st.InUse,
		Idle:            st.Idle,
		MaxOpenConns:    st.MaxOpenConnections,
		WaitCount:       st.WaitCount,
	}
}

func (s *Store) migrate() error {
	stmts := strings.Split(initSQL, ";")
	for _, raw := range stmts {
		stmt := strings.TrimSpace(raw)
		if stmt == "" {
			continue
		}
		stmt = TranslateDDLForDriver(s.Driver, stmt)
		if _, err := s.DB.Exec(stmt); err != nil {
			return fmt.Errorf("migrate stmt [%s]: %w", stmt[:minInt(len(stmt), 60)], err)
		}
	}
	// Idempotent schema upgrades for existing databases
	alterStmts := []string{
		`ALTER TABLE policy_profiles ADD COLUMN network_enforce_mode TEXT NOT NULL DEFAULT 'MANDATORY'`,
		`ALTER TABLE policy_profiles ADD COLUMN allowed_domains TEXT NOT NULL DEFAULT '["acm.creative3605.com"]'`,
		`ALTER TABLE policy_profiles ADD COLUMN policy_version INTEGER NOT NULL DEFAULT 1`,
	}
	for _, alt := range alterStmts {
		_, _ = s.DB.Exec(alt)
	}
	return nil
}

func HashPassword(plain string) string {
	sum := sha256.Sum256([]byte("xcpc-salt-v1:" + plain))
	return hex.EncodeToString(sum[:])
}

func GenerateSecureToken() string {
	b := make([]byte, 24)
	_, _ = rand.Read(b)
	return "tok_" + hex.EncodeToString(b)
}

var legacyHardcodedTokens = []string{
	"tok_admin_default_2026",
	"tok_presadmin_default_2026",
	"tok_pres_default_2026",
	"tok_balloon_default_2026",
	"tok_proctor_default_2026",
	"tok_coach_default_2026",
	"tok_public_default_2026",
}

// revokeLegacyHardcodedTokens rotates any legacy fixed tokens in existing databases
// so upgraded deployments immediately reject publicly known default tokens.
func (s *Store) revokeLegacyHardcodedTokens() error {
	for _, legacy := range legacyHardcodedTokens {
		var id string
		if err := s.DB.QueryRow(`SELECT id FROM portal_users WHERE api_token = ?`, legacy).Scan(&id); err == nil && id != "" {
			if _, err := s.DB.Exec(`UPDATE portal_users SET api_token = ? WHERE id = ?`, GenerateSecureToken(), id); err != nil {
				return fmt.Errorf("revoke legacy token for %s: %w", id, err)
			}
		}
	}
	return nil
}

func (s *Store) AdminToken() string {
	var tok string
	_ = s.DB.QueryRow(`SELECT api_token FROM portal_users WHERE id = 'usr_admin' LIMIT 1`).Scan(&tok)
	return tok
}

func (s *Store) seedDefaults(adminUser, adminPass string) error {
	now := time.Now().Format(time.RFC3339)

	adminToken := strings.TrimSpace(os.Getenv("XCPC_ADMIN_TOKEN"))
	if adminToken == "" {
		adminToken = GenerateSecureToken()
	}

	_, err := s.DB.Exec(TranslateQueryForDriver(s.Driver, `
		INSERT OR IGNORE INTO portal_users (id, username, password_hash, role, contest_id, org_id, team_id, room_scopes, api_token, display_name, created_at)
		VALUES ('usr_admin', ?, ?, 'admin', '', '', '', '[]', ?, '系统总控管理员', ?)
	`), adminUser, HashPassword(adminPass), adminToken, now)
	if err != nil {
		return fmt.Errorf("seed admin user: %w", err)
	}

	demoMode := strings.ToLower(strings.TrimSpace(os.Getenv("XCPC_ENABLE_DEMO_ACCOUNTS")))
	if demoMode == "1" || demoMode == "true" || demoMode == "yes" {
		demoAccounts := []struct {
			id, user, pass, role, name string
		}{
			{"usr_pres_admin", "presadmin", "presadmin123", "presAdmin", "ICPC 播控管理员"},
			{"usr_presentation", "presentation", "pres123", "presentation", "ICPC 大屏展示账号"},
			{"usr_balloon", "balloon", "balloon123", "balloon", "气球与打印协同员"},
			{"usr_proctor", "proctor", "proctor123", "proctor", "默认全场监考员"},
			{"usr_coach_demo", "coach", "coach123", "coach", "示范高校带队教练"},
			{"usr_public", "public", "public", "public", "公开只读访问账号"},
		}
		for _, a := range demoAccounts {
			_, err := s.DB.Exec(`
				INSERT OR IGNORE INTO portal_users (id, username, password_hash, role, contest_id, org_id, team_id, room_scopes, api_token, display_name, created_at)
				VALUES (?, ?, ?, ?, '', '', '', '[]', ?, ?, ?)
			`, a.id, a.user, HashPassword(a.pass), a.role, GenerateSecureToken(), a.name, now)
			if err != nil {
				return fmt.Errorf("seed demo user %s: %w", a.user, err)
			}
		}
	}

	if err := s.revokeLegacyHardcodedTokens(); err != nil {
		return err
	}

	_, _ = s.DB.Exec(`INSERT OR IGNORE INTO buildings (id, name, address) VALUES ('b_main', '数字技术实训大楼', '主赛区')`)
	return nil
}

func (s *Store) Close() error {
	return s.DB.Close()
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
