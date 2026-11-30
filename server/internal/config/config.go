package config

import (
	"os"
	"strconv"
)

type Config struct {
	HTTPAddr            string   `json:"http_addr"`
	NTPAddr             string   `json:"ntp_addr"`
	UpstreamNTPServers  []string `json:"upstream_ntp_servers"`
	NTPSyncIntervalSec  int      `json:"ntp_sync_interval_sec"`
	DBDriver            string   `json:"db_driver"` // "sqlite" or "postgres"
	DBDsn               string   `json:"db_dsn"`
	DataDir             string   `json:"data_dir"`
	ScanSecret          string   `json:"scan_secret"`
	TokenSecret         string   `json:"token_secret"`
	SuperPasswordSecret string   `json:"super_password_secret"`
	MaxSeedersPerSubnet int      `json:"max_seeders_per_subnet"`
	ChunkSizeBytes      int      `json:"chunk_size_bytes"`
	DefaultAdminUser    string   `json:"default_admin_user"`
	DefaultAdminPass    string   `json:"default_admin_pass"`
}

func Load() *Config {
	return &Config{
		HTTPAddr:            envOr("XCPC_HTTP_ADDR", ":8080"),
		NTPAddr:             envOr("XCPC_NTP_ADDR", ":1123"),
		UpstreamNTPServers:  []string{"ntp.aliyun.com:123", "cn.pool.ntp.org:123", "time.windows.com:123"},
		NTPSyncIntervalSec:  envIntOr("XCPC_NTP_SYNC_SEC", 120),
		DBDriver:            envOr("XCPC_DB_DRIVER", "sqlite"),
		DBDsn:               envOr("XCPC_DB_DSN", "./data/xcpc_hub.db"),
		DataDir:             envOr("XCPC_DATA_DIR", "./data"),
		ScanSecret:          envOr("XCPC_SCAN_SECRET", "xcpc-scan-hmac-secret-2026"),
		TokenSecret:         envOr("XCPC_TOKEN_SECRET", "xcpc-jwt-token-secret-2026"),
		SuperPasswordSecret: envOr("XCPC_SUPER_PASS", "xcpc@super2026"),
		MaxSeedersPerSubnet: envIntOr("XCPC_P2P_SEEDERS", 2),
		ChunkSizeBytes:      envIntOr("XCPC_CHUNK_SIZE", 2*1024*1024),
		DefaultAdminUser:    envOr("XCPC_ADMIN_USER", "admin"),
		DefaultAdminPass:    envOr("XCPC_ADMIN_PASS", "admin123"),
	}
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func envIntOr(key string, fallback int) int {
	if v := os.Getenv(key); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return fallback
}
