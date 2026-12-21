// Package config loads runtime configuration from environment variables.
package config

import (
	"os"
	"strconv"
	"strings"
)

type Config struct {
	Addr           string
	DBPath         string
	MediaDir       string
	BaseURL        string // public origin, no trailing slash
	CookieSecure   bool
	TrustedProxy   bool // trust CF-Connecting-IP / X-Forwarded-For
	PageSize       int
	MaxUploadBytes int64
	AdminEmail     string // optional bootstrap admin
	AdminPassword  string // optional bootstrap admin password
}

func env(key, def string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return def
}

func envBool(key string, def bool) bool {
	v := strings.TrimSpace(strings.ToLower(os.Getenv(key)))
	switch v {
	case "1", "true", "yes", "on":
		return true
	case "0", "false", "no", "off":
		return false
	}
	return def
}

// Load reads configuration from the environment with local-dev friendly defaults.
func Load() Config {
	base := strings.TrimRight(env("APP_BASE_URL", "http://localhost:8080"), "/")
	pageSize, _ := strconv.Atoi(env("APP_PAGE_SIZE", "24"))
	if pageSize < 1 || pageSize > 96 {
		pageSize = 24
	}
	maxMB, _ := strconv.Atoi(env("APP_MAX_UPLOAD_MB", "10"))
	if maxMB < 1 {
		maxMB = 10
	}
	return Config{
		Addr:           env("APP_ADDR", ":8080"),
		DBPath:         env("APP_DB_PATH", "data/catalog.db"),
		MediaDir:       env("APP_MEDIA_DIR", "data/media"),
		BaseURL:        base,
		CookieSecure:   envBool("APP_COOKIE_SECURE", strings.HasPrefix(base, "https://")),
		TrustedProxy:   envBool("APP_TRUSTED_PROXY", false),
		PageSize:       pageSize,
		MaxUploadBytes: int64(maxMB) << 20,
		AdminEmail:     strings.TrimSpace(os.Getenv("ADMIN_EMAIL")),
		AdminPassword:  os.Getenv("ADMIN_PASSWORD"),
	}
}
