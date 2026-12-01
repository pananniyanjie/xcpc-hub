package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadFromYAMLAndEnvPrecedence(t *testing.T) {
	yamlContent := `
# Sample contest config
server:
  http_addr: ":9090" # custom port
  ntp_addr: ":1234"
database:
  driver: "mysql"
  dsn: "xcpc:secret@tcp(10.0.0.5:3306)/xcpc_hub?parseTime=true"
  max_open_conns: 64
  max_idle_conns: 16
  conn_max_lifetime_sec: 600
  conn_max_idle_time_sec: 180
`
	cfgFile := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(cfgFile, []byte(yamlContent), 0o644); err != nil {
		t.Fatalf("write config.yaml: %v", err)
	}

	cfg := LoadFromFile(cfgFile)
	if cfg.HTTPAddr != ":9090" || cfg.NTPAddr != ":1234" {
		t.Fatalf("unexpected server config: %+v", cfg)
	}
	if cfg.DBDriver != "mysql" || cfg.DBMaxOpenConns != 64 || cfg.DBMaxIdleConns != 16 || cfg.DBConnMaxLifetimeSec != 600 {
		t.Fatalf("unexpected database config from yaml: %+v", cfg)
	}

	// Environment variables must override config file
	t.Setenv("XCPC_DB_DRIVER", "postgres")
	t.Setenv("XCPC_DB_MAX_OPEN_CONNS", "128")
	cfgOverride := LoadFromFile(cfgFile)
	if cfgOverride.DBDriver != "postgres" || cfgOverride.DBMaxOpenConns != 128 {
		t.Fatalf("env override failed: driver=%s max_open=%d", cfgOverride.DBDriver, cfgOverride.DBMaxOpenConns)
	}
}
