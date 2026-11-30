package storage

import (
	"crypto/sha256"
	"database/sql"
	_ "embed"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

//go:embed migrations/001_init.sql
var initSQL string

type Store struct {
	DB     *sql.DB
	Driver string
}

func Open(driver, dsn, defaultAdminUser, defaultAdminPass string) (*Store, error) {
	if driver == "sqlite" {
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
	}

	db, err := sql.Open(driver, dsn)
	if err != nil {
		return nil, fmt.Errorf("sql open: %w", err)
	}
	if driver == "sqlite" {
		db.SetMaxOpenConns(4)
		db.SetMaxIdleConns(4)
	} else {
		db.SetMaxOpenConns(32)
		db.SetMaxIdleConns(8)
	}

	if err := db.Ping(); err != nil {
		return nil, fmt.Errorf("db ping: %w", err)
	}

	s := &Store{DB: db, Driver: driver}
	if err := s.migrate(); err != nil {
		return nil, err
	}
	if err := s.seedDefaults(defaultAdminUser, defaultAdminPass); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *Store) migrate() error {
	stmts := strings.Split(initSQL, ";")
	for _, raw := range stmts {
		stmt := strings.TrimSpace(raw)
		if stmt == "" {
			continue
		}
		if _, err := s.DB.Exec(stmt); err != nil {
			return fmt.Errorf("migrate stmt [%s]: %w", stmt[:minInt(len(stmt), 60)], err)
		}
	}
	return nil
}

func HashPassword(plain string) string {
	sum := sha256.Sum256([]byte("xcpc-salt-v1:" + plain))
	return hex.EncodeToString(sum[:])
}

func (s *Store) seedDefaults(adminUser, adminPass string) error {
	now := time.Now().Format(time.RFC3339)
	defaultAccounts := []struct {
		id, user, pass, role, name, token string
	}{
		{"usr_admin", adminUser, adminPass, "admin", "系统总控管理员", "tok_admin_default_2026"},
		{"usr_pres_admin", "presadmin", "presadmin123", "presAdmin", "ICPC 播控管理员", "tok_presadmin_default_2026"},
		{"usr_presentation", "presentation", "pres123", "presentation", "ICPC 大屏展示账号", "tok_pres_default_2026"},
		{"usr_balloon", "balloon", "balloon123", "balloon", "气球与打印协同员", "tok_balloon_default_2026"},
		{"usr_proctor", "proctor", "proctor123", "proctor", "默认全场监考员", "tok_proctor_default_2026"},
		{"usr_coach_demo", "coach", "coach123", "coach", "示范高校带队教练", "tok_coach_default_2026"},
		{"usr_public", "public", "public", "public", "公开只读访问账号", "tok_public_default_2026"},
	}

	for _, a := range defaultAccounts {
		_, err := s.DB.Exec(`
			INSERT OR IGNORE INTO portal_users (id, username, password_hash, role, contest_id, org_id, team_id, room_scopes, api_token, display_name, created_at)
			VALUES (?, ?, ?, ?, '', '', '', '[]', ?, ?, ?)
		`, a.id, a.user, HashPassword(a.pass), a.role, a.token, a.name, now)
		if err != nil {
			return fmt.Errorf("seed user %s: %w", a.user, err)
		}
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
