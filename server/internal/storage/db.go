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

//go:embed migrations/002_upgrade.sql
var upgradeSQL string

type Store struct {
	DB                 *sql.DB
	Driver             string
	RawDSN             string
	AdminCreatedOnBoot bool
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
			// WAL 下读可并发；连接太少时大屏、控制台、考试端轮询叠加容易排队
			maxOpen = 8
		} else {
			maxOpen = 32
		}
	}
	if maxIdle <= 0 {
		if driver == "sqlite" {
			maxIdle = 8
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
	for _, blob := range []string{initSQL, upgradeSQL} {
		stmts := strings.Split(blob, ";")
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
	}
	// Idempotent schema upgrades for existing databases
	alterStmts := []string{
		`ALTER TABLE policy_profiles ADD COLUMN network_enforce_mode TEXT NOT NULL DEFAULT 'MANDATORY'`,
		`ALTER TABLE policy_profiles ADD COLUMN allowed_domains TEXT NOT NULL DEFAULT '["acm.creative3605.com"]'`,
		`ALTER TABLE policy_profiles ADD COLUMN policy_version INTEGER NOT NULL DEFAULT 1`,
		`ALTER TABLE contests ADD COLUMN control_mode TEXT NOT NULL DEFAULT 'AUTO'`,
		`ALTER TABLE contests ADD COLUMN end_of_updates_at TEXT DEFAULT NULL`,
		`ALTER TABLE problems ADD COLUMN test_data_count INTEGER DEFAULT NULL`,
		// Portal users extensions (Doc 02)
		`ALTER TABLE portal_users ADD COLUMN phone TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE portal_users ADD COLUMN status TEXT NOT NULL DEFAULT 'active'`,
		`ALTER TABLE portal_users ADD COLUMN default_home TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE portal_users ADD COLUMN last_login_at TEXT NOT NULL DEFAULT ''`,
		// Contests extensions (Docs 05, 07, 13, 14, 15)
		`ALTER TABLE contests ADD COLUMN contest_type TEXT NOT NULL DEFAULT 'provincial'`,
		`ALTER TABLE contests ADD COLUMN organizer TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE contests ADD COLUMN location TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE contests ADD COLUMN logo_url TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE contests ADD COLUMN participation_mode TEXT NOT NULL DEFAULT 'team'`,
		`ALTER TABLE contests ADD COLUMN team_size_min INTEGER NOT NULL DEFAULT 1`,
		`ALTER TABLE contests ADD COLUMN team_size_max INTEGER NOT NULL DEFAULT 3`,
		`ALTER TABLE contests ADD COLUMN affiliation_level TEXT NOT NULL DEFAULT 'school'`,
		`ALTER TABLE contests ADD COLUMN rule_type TEXT NOT NULL DEFAULT 'ICPC'`,
		`ALTER TABLE contests ADD COLUMN ce_penalty INTEGER NOT NULL DEFAULT 0`,
		`ALTER TABLE contests ADD COLUMN star_in_rank INTEGER NOT NULL DEFAULT 1`,
		`ALTER TABLE contests ADD COLUMN coach_view_all_org INTEGER NOT NULL DEFAULT 0`,
		`ALTER TABLE contests ADD COLUMN coach_live_enabled INTEGER NOT NULL DEFAULT 0`,
		`ALTER TABLE contests ADD COLUMN coach_live_period TEXT NOT NULL DEFAULT 'running'`,
		`ALTER TABLE contests ADD COLUMN coach_live_delay_sec INTEGER NOT NULL DEFAULT 60`,
		`ALTER TABLE contests ADD COLUMN registration_config TEXT NOT NULL DEFAULT '{}'`,
		`ALTER TABLE contests ADD COLUMN print_config TEXT NOT NULL DEFAULT '{"max_team_pages":20,"max_single_pages":10,"cover_page":true,"issuer":"local"}'`,
		`ALTER TABLE contests ADD COLUMN balloon_config TEXT NOT NULL DEFAULT '{"scope_id":"","timeout_min":10,"issuer":"local"}'`,
		`ALTER TABLE contests ADD COLUMN room_extensions TEXT NOT NULL DEFAULT '{}'`,
		`ALTER TABLE contests ADD COLUMN screen_effects TEXT NOT NULL DEFAULT '{"particles":true,"first_blood":true,"flip_num":true}'`,
		`ALTER TABLE contests ADD COLUMN client_admin_pin TEXT NOT NULL DEFAULT '888888'`,
		`ALTER TABLE contests ADD COLUMN notice_read_sec INTEGER NOT NULL DEFAULT 15`,
		// Organizations extensions (Doc 14 §A)
		`ALTER TABLE organizations ADD COLUMN institution_id TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE organizations ADD COLUMN display_name TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE organizations ADD COLUMN name_en TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE organizations ADD COLUMN short_name_en TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE organizations ADD COLUMN aliases TEXT NOT NULL DEFAULT '[]'`,
		`ALTER TABLE organizations ADD COLUMN logo_dark TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE organizations ADD COLUMN brand_color TEXT NOT NULL DEFAULT '#3370FF'`,
		`ALTER TABLE organizations ADD COLUMN city TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE organizations ADD COLUMN overrides TEXT NOT NULL DEFAULT '{}'`,
		// Groups extensions (Doc 14 §B)
		`ALTER TABLE groups ADD COLUMN dimension_id TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE groups ADD COLUMN color TEXT NOT NULL DEFAULT '#667085'`,
		// Teams extensions (Docs 05, 06, 13, 14)
		`ALTER TABLE teams ADD COLUMN registration_status TEXT NOT NULL DEFAULT 'approved'`,
		`ALTER TABLE teams ADD COLUMN reject_reason TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE teams ADD COLUMN coach_user_id TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE teams ADD COLUMN participation_way TEXT NOT NULL DEFAULT 'offline'`,
		`ALTER TABLE teams ADD COLUMN verdict_status TEXT NOT NULL DEFAULT 'normal'`,
		`ALTER TABLE teams ADD COLUMN verdict_reason TEXT NOT NULL DEFAULT ''`,
		// Team photos extensions (Doc 14 §C)
		`ALTER TABLE team_photos ADD COLUMN status TEXT NOT NULL DEFAULT 'approved'`,
		`ALTER TABLE team_photos ADD COLUMN reject_reason TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE team_photos ADD COLUMN kind TEXT NOT NULL DEFAULT 'group'`,
		`ALTER TABLE team_photos ADD COLUMN crops TEXT NOT NULL DEFAULT '{}'`,
		`ALTER TABLE team_photos ADD COLUMN usage_primary TEXT NOT NULL DEFAULT '["resolver","ceremony"]'`,
		`ALTER TABLE team_photos ADD COLUMN is_public INTEGER NOT NULL DEFAULT 1`,
		`ALTER TABLE team_photos ADD COLUMN album_id TEXT NOT NULL DEFAULT ''`,
		// Proctor alerts triage & verdict extensions (Doc 06 §3)
		`ALTER TABLE proctor_alerts ADD COLUMN triage_note TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE proctor_alerts ADD COLUMN ignore_reason TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE proctor_alerts ADD COLUMN mute_similar INTEGER NOT NULL DEFAULT 0`,
		`ALTER TABLE proctor_alerts ADD COLUMN verdict_action TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE proctor_alerts ADD COLUMN verdict_reason TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE proctor_alerts ADD COLUMN verdict_by TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE proctor_alerts ADD COLUMN verdict_at TEXT NOT NULL DEFAULT ''`,
		// Floor tickets extensions (Doc 05 §4, S2-12)
		`ALTER TABLE floor_tickets ADD COLUMN accepted_at TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE floor_tickets ADD COLUMN resolution TEXT NOT NULL DEFAULT ''`,
		// Broadcasts extensions (Doc 05 §5)
		`ALTER TABLE broadcasts ADD COLUMN broadcast_type TEXT NOT NULL DEFAULT 'notice'`,
		`ALTER TABLE broadcasts ADD COLUMN problem_id TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE broadcasts ADD COLUMN target_rooms TEXT NOT NULL DEFAULT '[]'`,
		`ALTER TABLE broadcasts ADD COLUMN target_teams TEXT NOT NULL DEFAULT '[]'`,
		`ALTER TABLE broadcasts ADD COLUMN require_ack INTEGER NOT NULL DEFAULT 0`,
		// Certificates extensions (Doc 05 §17)
		`ALTER TABLE certificates ADD COLUMN status TEXT NOT NULL DEFAULT 'valid'`,
		`ALTER TABLE certificates ADD COLUMN revoke_reason TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE certificates ADD COLUMN template_id TEXT NOT NULL DEFAULT 'classic'`,
		// Balloon tasks extensions (Doc 14 §B.2)
		`ALTER TABLE balloon_tasks ADD COLUMN first_blood_tracks TEXT NOT NULL DEFAULT '[]'`,
		`ALTER TABLE balloon_tasks ADD COLUMN fail_reason TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE balloon_tasks ADD COLUMN delivered_by TEXT NOT NULL DEFAULT ''`,
		// 考试端策略页（P2）：告警级别、网络策略是否单独保存、版本记录
		`ALTER TABLE policy_rules ADD COLUMN severity TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE policy_profiles ADD COLUMN network_saved INTEGER NOT NULL DEFAULT 0`,
		`UPDATE policy_profiles SET network_saved = 1 WHERE name = '考场网络白名单策略' AND network_saved = 0`,
		// 转播与外部工具（P2）：工具账号停用
		`ALTER TABLE tool_accounts ADD COLUMN disabled INTEGER NOT NULL DEFAULT 0`,
		`ALTER TABLE certificates ADD COLUMN verify_count INTEGER NOT NULL DEFAULT 0`,
		`ALTER TABLE certificates ADD COLUMN replaced_by TEXT NOT NULL DEFAULT ''`,
		`CREATE TABLE IF NOT EXISTS ceremony_state (
			contest_id TEXT PRIMARY KEY,
			resolver_step INTEGER NOT NULL DEFAULT 0,
			award_batch INTEGER NOT NULL DEFAULT 0,
			batch_size INTEGER NOT NULL DEFAULT 6,
			message_json TEXT NOT NULL DEFAULT '',
			rev TEXT NOT NULL DEFAULT '',
			updated_at TEXT NOT NULL DEFAULT ''
		)`,
		`ALTER TABLE paired_screens ADD COLUMN resolution TEXT NOT NULL DEFAULT ''`,
		// 指令回执附件（B-01 截屏）
		`ALTER TABLE command_receipts ADD COLUMN attachment TEXT NOT NULL DEFAULT ''`,
		// 设备凭据（B-04）：考试端首次拉取启动配置时签发，只存哈希
		`CREATE TABLE IF NOT EXISTS device_credentials (
			client_id TEXT PRIMARY KEY,
			token_hash TEXT NOT NULL,
			contest_id TEXT NOT NULL DEFAULT '',
			issued_at TEXT NOT NULL DEFAULT ''
		)`,
		// 操作日志（P4）：结果（ok / denied）
		`ALTER TABLE audit_logs ADD COLUMN result TEXT NOT NULL DEFAULT 'ok'`,
		// 客户端分发（P4）：发布记录与灰度范围
		`CREATE TABLE IF NOT EXISTS client_releases (
			app_id TEXT NOT NULL,
			version TEXT NOT NULL,
			notes TEXT NOT NULL DEFAULT '',
			scope TEXT NOT NULL DEFAULT 'all',
			room_ids TEXT NOT NULL DEFAULT '[]',
			published_by TEXT NOT NULL DEFAULT '',
			published_at TEXT NOT NULL DEFAULT '',
			PRIMARY KEY (app_id, version)
		)`,
		// 评测系统对接（P4）：上游队伍映射
		`CREATE TABLE IF NOT EXISTS upstream_team_map (
			contest_id TEXT NOT NULL,
			upstream_id TEXT NOT NULL,
			upstream_name TEXT NOT NULL DEFAULT '',
			team_id TEXT NOT NULL DEFAULT '',
			manual INTEGER NOT NULL DEFAULT 0,
			PRIMARY KEY (contest_id, upstream_id)
		)`,
		// 大屏播控（P3）：屏组、节目单、素材库、紧急广播
		`ALTER TABLE paired_screens ADD COLUMN group_id TEXT NOT NULL DEFAULT ''`,
		// 大屏凭据（18 L-03）：只存哈希
		`ALTER TABLE paired_screens ADD COLUMN token_hash TEXT NOT NULL DEFAULT ''`,
		// 榜单计算按提交关联评测结果；缺少此索引时每个提交都会全表扫描评测表（回放时服务器卡顿）
		`CREATE INDEX IF NOT EXISTS idx_judgements_submission ON judgements(contest_id, submission_id)`,
		`CREATE INDEX IF NOT EXISTS idx_submissions_team ON submissions(contest_id, team_id)`,
		`CREATE INDEX IF NOT EXISTS idx_submissions_time ON submissions(contest_id, submit_time)`,
		`CREATE INDEX IF NOT EXISTS idx_balloon_tasks_submission ON balloon_tasks(contest_id, submission_id)`,
		// 可自定义的打印模板（座位贴纸、代码打印封面）
		`CREATE TABLE IF NOT EXISTS print_templates (contest_id TEXT NOT NULL, kind TEXT NOT NULL, template_json TEXT NOT NULL DEFAULT '{}', updated_at TEXT NOT NULL DEFAULT '', PRIMARY KEY (contest_id, kind))`,
		`ALTER TABLE contests ADD COLUMN screen_emergency TEXT NOT NULL DEFAULT ''`,
		`CREATE TABLE IF NOT EXISTS screen_groups (
			id TEXT PRIMARY KEY,
			contest_id TEXT NOT NULL,
			name TEXT NOT NULL DEFAULT '',
			visibility TEXT NOT NULL DEFAULT 'public',
			mode TEXT NOT NULL DEFAULT 'auto',
			manual_scene TEXT NOT NULL DEFAULT '',
			manual_asset TEXT NOT NULL DEFAULT '',
			paused INTEGER NOT NULL DEFAULT 0,
			paused_idx INTEGER NOT NULL DEFAULT 0,
			rot_epoch INTEGER NOT NULL DEFAULT 0,
			rundown_json TEXT NOT NULL DEFAULT '',
			events_json TEXT NOT NULL DEFAULT '',
			insert_json TEXT NOT NULL DEFAULT '',
			sort_order INTEGER NOT NULL DEFAULT 0,
			created_at TEXT NOT NULL DEFAULT ''
		)`,
		// 大屏数据来源（空=全部 | group:<分组值> | scope:<范围>）与事件计算方式（separate 单独 | merged 合并）
		`ALTER TABLE screen_groups ADD COLUMN data_source TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE screen_groups ADD COLUMN event_calc TEXT NOT NULL DEFAULT 'separate'`,
		// 手动接管开始时间与是否已提醒（接管超过 10 分钟提醒导播，16 §3）
		`ALTER TABLE screen_groups ADD COLUMN manual_since TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE screen_groups ADD COLUMN manual_reminded INTEGER NOT NULL DEFAULT 0`,
		`CREATE TABLE IF NOT EXISTS screen_assets (
			id TEXT PRIMARY KEY,
			contest_id TEXT NOT NULL,
			kind TEXT NOT NULL,
			name TEXT NOT NULL DEFAULT '',
			url TEXT NOT NULL DEFAULT '',
			text TEXT NOT NULL DEFAULT '',
			size INTEGER NOT NULL DEFAULT 0,
			duration INTEGER NOT NULL DEFAULT 0,
			sponsor_tier TEXT NOT NULL DEFAULT '',
			created_at TEXT NOT NULL DEFAULT ''
		)`,
		`CREATE TABLE IF NOT EXISTS photo_requests (
			id TEXT PRIMARY KEY,
			contest_id TEXT NOT NULL,
			team_id TEXT NOT NULL,
			reason TEXT NOT NULL DEFAULT '',
			done INTEGER NOT NULL DEFAULT 0,
			created_at TEXT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS award_history (
			id TEXT PRIMARY KEY,
			contest_id TEXT NOT NULL,
			action TEXT NOT NULL,
			summary TEXT NOT NULL DEFAULT '',
			snapshot_json TEXT NOT NULL DEFAULT '',
			actor TEXT NOT NULL DEFAULT '',
			created_at TEXT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS policy_history (
			id TEXT PRIMARY KEY,
			contest_id TEXT NOT NULL,
			room_id TEXT NOT NULL DEFAULT '',
			kind TEXT NOT NULL,
			version INTEGER NOT NULL DEFAULT 0,
			summary TEXT NOT NULL DEFAULT '',
			snapshot_json TEXT NOT NULL DEFAULT '{}',
			actor TEXT NOT NULL DEFAULT '',
			created_at TEXT NOT NULL
		)`,
		// 可命名的网络策略方案（如“比赛中”“热身赛”“全部放行”），可一键切换到全部机房或指定机房
		`CREATE TABLE IF NOT EXISTS network_policy_presets (
			id TEXT PRIMARY KEY,
			contest_id TEXT NOT NULL,
			name TEXT NOT NULL,
			enforce_mode TEXT NOT NULL DEFAULT 'MANDATORY',
			allowed_domains TEXT NOT NULL DEFAULT '[]',
			allowed_urls TEXT NOT NULL DEFAULT '[]',
			allowed_cidrs TEXT NOT NULL DEFAULT '[]',
			updated_by TEXT NOT NULL DEFAULT '',
			updated_at TEXT NOT NULL
		)`,
		// 全局系统键值设置（如全局统一维护密码 maintenance_pin）
		`CREATE TABLE IF NOT EXISTS system_kv (
			k TEXT PRIMARY KEY,
			v TEXT NOT NULL DEFAULT '',
			updated_at TEXT NOT NULL DEFAULT ''
		)`,
		// 机房启用/禁用开关（#3）
		`ALTER TABLE rooms ADD COLUMN enabled INTEGER NOT NULL DEFAULT 1`,
		// 网络管控引擎模式与网页身份元素核验规则（#7, #17）
		`ALTER TABLE policy_profiles ADD COLUMN enforce_backend TEXT NOT NULL DEFAULT 'auto'`,
		`ALTER TABLE policy_profiles ADD COLUMN dom_check_json TEXT NOT NULL DEFAULT '{}'`,
		`ALTER TABLE network_policy_presets ADD COLUMN enforce_backend TEXT NOT NULL DEFAULT 'auto'`,
		`ALTER TABLE devices ADD COLUMN guard_backend TEXT NOT NULL DEFAULT ''`,
		// 大屏双视觉样式与高光事件重播（#25）
		`ALTER TABLE screen_groups ADD COLUMN theme_style TEXT NOT NULL DEFAULT 'classic'`,
		`ALTER TABLE screen_groups ADD COLUMN replay_json TEXT NOT NULL DEFAULT '{}'`,
		// 影像中心照片直播（#10）
		`ALTER TABLE team_photos ADD COLUMN is_live INTEGER NOT NULL DEFAULT 0`,
		`ALTER TABLE team_photos ADD COLUMN live_published_at TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE contests ADD COLUMN photo_live_config TEXT NOT NULL DEFAULT '{"enabled":false,"auto_publish":false,"allow_download":true,"title":""}'`,
	}
	for _, alt := range alterStmts {
		// 列表中的 CREATE TABLE 需按数据库方言转换（如 MySQL 的 TEXT 主键）
		_, _ = s.DB.Exec(TranslateDDLForDriver(s.Driver, alt))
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

	res, err := s.DB.Exec(TranslateQueryForDriver(s.Driver, `
		INSERT OR IGNORE INTO portal_users (id, username, password_hash, role, contest_id, org_id, team_id, room_scopes, api_token, display_name, created_at)
		VALUES ('usr_admin', ?, ?, 'admin', '', '', '', '[]', ?, '系统总控管理员', ?)
	`), adminUser, HashPassword(adminPass), adminToken, now)
	if err != nil {
		return fmt.Errorf("seed admin user: %w", err)
	}
	if aff, _ := res.RowsAffected(); aff > 0 {
		s.AdminCreatedOnBoot = true
	}

	if DemoModeEnabled() {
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
	if err := s.seedBuiltinRolesAndMigrateUsers(); err != nil {
		return err
	}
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

// DemoModeEnabled reports whether demo accounts should exist and be shown on the login page.
// Enabled by XCPC_ENABLE_DEMO_ACCOUNTS=1|true|yes or the --demo startup flag.
func DemoModeEnabled() bool {
	v := strings.ToLower(strings.TrimSpace(os.Getenv("XCPC_ENABLE_DEMO_ACCOUNTS")))
	if v == "1" || v == "true" || v == "yes" {
		return true
	}
	for _, arg := range os.Args[1:] {
		if arg == "--demo" || arg == "-demo" {
			return true
		}
	}
	return false
}
