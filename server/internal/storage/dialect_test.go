package storage

import (
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestMultiDBDialectTranslationAndSanitizeDSN(t *testing.T) {
	// 1. Credential redaction in DSN
	mysqlSafe := SanitizeDSN("mysql", "xcpc:SuperSecret99@tcp(10.30.0.10:3306)/xcpc_hub?parseTime=true")
	if strings.Contains(mysqlSafe, "SuperSecret99") || mysqlSafe != "mysql://tcp(10.30.0.10:3306)/xcpc_hub" {
		t.Fatalf("mysql DSN not properly sanitized: %q", mysqlSafe)
	}
	pgSafe := SanitizeDSN("postgres", "postgres://xcpc:SuperSecret99@10.30.0.10:5432/xcpc_hub?sslmode=disable")
	if strings.Contains(pgSafe, "SuperSecret99") || pgSafe != "postgres://10.30.0.10:5432/xcpc_hub" {
		t.Fatalf("postgres DSN not properly sanitized: %q", pgSafe)
	}

	// 2. DDL translation for MySQL & PostgreSQL
	ddl := `CREATE TABLE IF NOT EXISTS demo (seq INTEGER PRIMARY KEY AUTOINCREMENT, id TEXT NOT NULL, score REAL DEFAULT 0)`
	mysqlDDL := TranslateDDLForDriver("mysql", ddl)
	if !strings.Contains(mysqlDDL, "AUTO_INCREMENT") || !strings.Contains(mysqlDDL, "VARCHAR(191)") || !strings.Contains(mysqlDDL, "ENGINE=InnoDB") {
		t.Fatalf("unexpected MySQL DDL translation: %s", mysqlDDL)
	}
	pgDDL := TranslateDDLForDriver("postgres", ddl)
	if !strings.Contains(pgDDL, "BIGSERIAL PRIMARY KEY") || !strings.Contains(pgDDL, "DOUBLE PRECISION") {
		t.Fatalf("unexpected Postgres DDL translation: %s", pgDDL)
	}

	// 3. Query translation for MySQL & PostgreSQL
	upsert := `INSERT INTO teams (id, name) VALUES (?, ?) ON CONFLICT(id) DO UPDATE SET name=excluded.name`
	mysqlQ := TranslateQueryForDriver("mysql", upsert)
	if !strings.Contains(mysqlQ, "ON DUPLICATE KEY UPDATE name=VALUES(name)") {
		t.Fatalf("unexpected MySQL upsert translation: %s", mysqlQ)
	}
	pgQ := TranslateQueryForDriver("postgres", `INSERT OR IGNORE INTO teams (id, name) VALUES (?, ?)`)
	if !strings.Contains(pgQ, "$1, $2") || !strings.Contains(pgQ, "ON CONFLICT DO NOTHING") {
		t.Fatalf("unexpected Postgres query translation: %s", pgQ)
	}

	// 4. OpenWithOptions applies custom pool settings and HealthStatus reports clean metrics
	dbPath := filepath.Join(t.TempDir(), "pool.db")
	st, err := OpenWithOptions("sqlite", dbPath, "admin", "pass", PoolOptions{
		MaxOpenConns:    6,
		MaxIdleConns:    3,
		ConnMaxLifetime: 5 * time.Minute,
	})
	if err != nil {
		t.Fatalf("open with options: %v", err)
	}
	defer st.Close()
	hs := st.HealthStatus()
	if !hs.Healthy || hs.Driver != "sqlite" || hs.MaxOpenConns != 6 {
		t.Fatalf("unexpected DBHealthStatus: %+v", hs)
	}

	// 5. Unsupported driver rejected cleanly
	if _, err := OpenWithOptions("oracle", "dsn", "admin", "pass", PoolOptions{}); err == nil {
		t.Fatalf("expected unsupported driver to fail")
	}
}
