package config

import (
	"bufio"
	"encoding/json"
	"os"
	"strconv"
	"strings"
)

type Config struct {
	HTTPAddr             string   `json:"http_addr"`
	NTPAddr              string   `json:"ntp_addr"`
	UpstreamNTPServers   []string `json:"upstream_ntp_servers"`
	NTPSyncIntervalSec   int      `json:"ntp_sync_interval_sec"`
	DBDriver             string   `json:"db_driver"` // "sqlite" (default), "mysql", "postgres"
	DBDsn                string   `json:"db_dsn"`
	DBMaxOpenConns       int      `json:"db_max_open_conns"`
	DBMaxIdleConns       int      `json:"db_max_idle_conns"`
	DBConnMaxLifetimeSec int      `json:"db_conn_max_lifetime_sec"`
	DBConnMaxIdleTimeSec int      `json:"db_conn_max_idle_time_sec"`
	DataDir              string   `json:"data_dir"`
	ScanSecret           string   `json:"scan_secret"`
	TokenSecret          string   `json:"token_secret"`
	SuperPasswordSecret  string   `json:"super_password_secret"`
	MaxSeedersPerSubnet  int      `json:"max_seeders_per_subnet"`
	ChunkSizeBytes       int      `json:"chunk_size_bytes"`
	DefaultAdminUser     string   `json:"default_admin_user"`
	DefaultAdminPass     string   `json:"default_admin_pass"`
	ConfigFileLoaded     string   `json:"config_file_loaded,omitempty"`
}

func defaultConfig() *Config {
	return &Config{
		HTTPAddr:             ":8080",
		NTPAddr:              ":1123",
		UpstreamNTPServers:   []string{"ntp.aliyun.com:123", "cn.pool.ntp.org:123", "time.windows.com:123"},
		NTPSyncIntervalSec:   120,
		DBDriver:             "sqlite",
		DBDsn:                "./data/xcpc_hub.db",
		DBMaxOpenConns:       0, // auto: 4 for sqlite, 32 for mysql/postgres
		DBMaxIdleConns:       0, // auto: 4 for sqlite, 8 for mysql/postgres
		DBConnMaxLifetimeSec: 300,
		DBConnMaxIdleTimeSec: 120,
		DataDir:              "./data",
		ScanSecret:           "xcpc-scan-hmac-secret-2026",
		TokenSecret:          "xcpc-jwt-token-secret-2026",
		SuperPasswordSecret:  "xcpc@super2026",
		MaxSeedersPerSubnet:  2,
		ChunkSizeBytes:       2 * 1024 * 1024,
		DefaultAdminUser:     "admin",
		DefaultAdminPass:     "admin123",
	}
}

// Load resolves configuration with precedence: defaults -> config file -> XCPC_* env vars.
func Load() *Config {
	cfgPath := strings.TrimSpace(os.Getenv("XCPC_CONFIG_FILE"))
	if cfgPath == "" {
		for _, candidate := range []string{"./config.yaml", "./config.yml", "./config.json"} {
			if _, err := os.Stat(candidate); err == nil {
				cfgPath = candidate
				break
			}
		}
	}
	return LoadFromFile(cfgPath)
}

// LoadFromFile loads defaults, overlays the given JSON/YAML file (if non-empty and readable),
// and finally overlays XCPC_* environment variables.
func LoadFromFile(path string) *Config {
	cfg := defaultConfig()
	if path != "" {
		if raw, err := os.ReadFile(path); err == nil {
			if strings.HasSuffix(strings.ToLower(path), ".json") {
				_ = json.Unmarshal(raw, cfg)
			} else {
				applySimpleYAML(cfg, string(raw))
			}
			cfg.ConfigFileLoaded = path
		}
	}

	// Environment variables always override file values (12-factor)
	overrideStr(&cfg.HTTPAddr, "XCPC_HTTP_ADDR")
	overrideStr(&cfg.NTPAddr, "XCPC_NTP_ADDR")
	overrideInt(&cfg.NTPSyncIntervalSec, "XCPC_NTP_SYNC_SEC")
	overrideStr(&cfg.DBDriver, "XCPC_DB_DRIVER")
	overrideStr(&cfg.DBDsn, "XCPC_DB_DSN")
	overrideInt(&cfg.DBMaxOpenConns, "XCPC_DB_MAX_OPEN_CONNS")
	overrideInt(&cfg.DBMaxIdleConns, "XCPC_DB_MAX_IDLE_CONNS")
	overrideInt(&cfg.DBConnMaxLifetimeSec, "XCPC_DB_CONN_MAX_LIFETIME_SEC")
	overrideInt(&cfg.DBConnMaxIdleTimeSec, "XCPC_DB_CONN_MAX_IDLE_TIME_SEC")
	overrideStr(&cfg.DataDir, "XCPC_DATA_DIR")
	overrideStr(&cfg.ScanSecret, "XCPC_SCAN_SECRET")
	overrideStr(&cfg.TokenSecret, "XCPC_TOKEN_SECRET")
	overrideStr(&cfg.SuperPasswordSecret, "XCPC_SUPER_PASS")
	overrideInt(&cfg.MaxSeedersPerSubnet, "XCPC_P2P_SEEDERS")
	overrideInt(&cfg.ChunkSizeBytes, "XCPC_CHUNK_SIZE")
	overrideStr(&cfg.DefaultAdminUser, "XCPC_ADMIN_USER")
	overrideStr(&cfg.DefaultAdminPass, "XCPC_ADMIN_PASS")

	cfg.DBDriver = normalizeDriver(cfg.DBDriver)
	return cfg
}

func normalizeDriver(d string) string {
	switch strings.ToLower(strings.TrimSpace(d)) {
	case "mysql", "mariadb":
		return "mysql"
	case "postgres", "postgresql", "pg":
		return "postgres"
	default:
		return "sqlite"
	}
}

func applySimpleYAML(cfg *Config, content string) {
	scanner := bufio.NewScanner(strings.NewReader(content))
	section := ""
	for scanner.Scan() {
		rawLine := scanner.Text()
		trimmed := strings.TrimSpace(rawLine)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		// Strip trailing inline comments outside quotes
		if idx := indexUnquotedHash(trimmed); idx >= 0 {
			trimmed = strings.TrimSpace(trimmed[:idx])
		}
		colon := strings.IndexByte(trimmed, ':')
		if colon <= 0 {
			continue
		}
		indent := len(rawLine) - len(strings.TrimLeft(rawLine, " \t"))
		key := strings.ToLower(strings.TrimSpace(trimmed[:colon]))
		val := unquoteYAML(strings.TrimSpace(trimmed[colon+1:]))
		if val == "" {
			if indent == 0 {
				section = key
			}
			continue
		}
		fullKey := key
		if indent > 0 && section != "" {
			fullKey = section + "." + key
		} else {
			section = ""
		}

		switch fullKey {
		case "http_addr", "server.http_addr":
			cfg.HTTPAddr = val
		case "ntp_addr", "server.ntp_addr":
			cfg.NTPAddr = val
		case "ntp_sync_interval_sec", "server.ntp_sync_interval_sec":
			assignInt(&cfg.NTPSyncIntervalSec, val)
		case "db_driver", "database.driver":
			cfg.DBDriver = val
		case "db_dsn", "database.dsn":
			cfg.DBDsn = val
		case "db_max_open_conns", "database.max_open_conns":
			assignInt(&cfg.DBMaxOpenConns, val)
		case "db_max_idle_conns", "database.max_idle_conns":
			assignInt(&cfg.DBMaxIdleConns, val)
		case "db_conn_max_lifetime_sec", "database.conn_max_lifetime_sec":
			assignInt(&cfg.DBConnMaxLifetimeSec, val)
		case "db_conn_max_idle_time_sec", "database.conn_max_idle_time_sec":
			assignInt(&cfg.DBConnMaxIdleTimeSec, val)
		case "data_dir", "server.data_dir":
			cfg.DataDir = val
		case "scan_secret", "security.scan_secret":
			cfg.ScanSecret = val
		case "token_secret", "security.token_secret":
			cfg.TokenSecret = val
		case "super_password_secret", "security.super_password_secret":
			cfg.SuperPasswordSecret = val
		case "max_seeders_per_subnet", "p2p.max_seeders_per_subnet":
			assignInt(&cfg.MaxSeedersPerSubnet, val)
		case "chunk_size_bytes", "p2p.chunk_size_bytes":
			assignInt(&cfg.ChunkSizeBytes, val)
		case "default_admin_user", "admin.username":
			cfg.DefaultAdminUser = val
		case "default_admin_pass", "admin.password":
			cfg.DefaultAdminPass = val
		}
	}
}

func indexUnquotedHash(s string) int {
	inSingle, inDouble := false, false
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '\'':
			if !inDouble {
				inSingle = !inSingle
			}
		case '"':
			if !inSingle {
				inDouble = !inDouble
			}
		case '#':
			if !inSingle && !inDouble {
				return i
			}
		}
	}
	return -1
}

func unquoteYAML(s string) string {
	if len(s) >= 2 {
		if (s[0] == '"' && s[len(s)-1] == '"') || (s[0] == '\'' && s[len(s)-1] == '\'') {
			return s[1 : len(s)-1]
		}
	}
	return s
}

func assignInt(dst *int, raw string) {
	if n, err := strconv.Atoi(raw); err == nil {
		*dst = n
	}
}

func overrideStr(dst *string, key string) {
	if v := os.Getenv(key); v != "" {
		*dst = v
	}
}

func overrideInt(dst *int, key string) {
	if v := os.Getenv(key); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			*dst = n
		}
	}
}
