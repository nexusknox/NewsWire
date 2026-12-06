// Package config loads application settings from environment variables.
package config

import (
	"fmt"
	"net"
	"os"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// Limits for NEWSWIRE_FETCH_INTERVAL. Fetching more often than once a
// minute is impolite to feed publishers; less than daily defeats the point.
const (
	DefaultFetchInterval = 15 * time.Minute
	MinFetchInterval     = time.Minute
	MaxFetchInterval     = 24 * time.Hour
)

// Config holds runtime settings for the application.
type Config struct {
	// Addr is the address the HTTP server listens on, e.g. ":8080".
	Addr string
	// DBPath is the filesystem path to the SQLite database file.
	DBPath string
	// AdminUser and AdminPassword protect /admin with HTTP basic auth.
	// The admin interface is disabled while AdminPassword is empty.
	AdminUser     string
	AdminPassword string
	// FetchInterval is how often enabled sources are collected in the
	// background. Zero disables automatic collection.
	FetchInterval time.Duration
}

// Load reads configuration from the environment, applying defaults.
//
//	NEWSWIRE_ADDR            listen address        (default ":8080")
//	NEWSWIRE_DB_PATH         SQLite database file  (default "data/newswire.db")
//	NEWSWIRE_ADMIN_USER      admin username        (default "admin")
//	NEWSWIRE_ADMIN_PASSWORD  admin password        (no default; admin disabled if unset)
//	NEWSWIRE_FETCH_INTERVAL  background collection interval, e.g. "30m"
//	                         (default "15m", 1m–24h; "off" or "0" disables it)
func Load() (Config, error) {
	interval, err := parseFetchInterval(os.Getenv("NEWSWIRE_FETCH_INTERVAL"))
	if err != nil {
		return Config{}, err
	}
	cfg := Config{
		FetchInterval: interval,
		Addr:          getenv("NEWSWIRE_ADDR", ":8080"),
		DBPath:        getenv("NEWSWIRE_DB_PATH", "data/newswire.db"),
		AdminUser:     getenv("NEWSWIRE_ADMIN_USER", "admin"),
		AdminPassword: os.Getenv("NEWSWIRE_ADMIN_PASSWORD"), // not trimmed: spaces may be intentional
	}
	if err := cfg.validate(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

func (c Config) validate() error {
	_, port, err := net.SplitHostPort(c.Addr)
	if err != nil {
		return fmt.Errorf("config: NEWSWIRE_ADDR %q must be in host:port form (e.g. \":8080\" or \"127.0.0.1:8080\")", c.Addr)
	}
	if n, err := strconv.Atoi(port); err != nil || n < 1 || n > 65535 {
		return fmt.Errorf("config: NEWSWIRE_ADDR %q needs a port number from 1 to 65535", c.Addr)
	}
	return nil
}

// MinAdminPasswordLength is the shortest admin password not reported as
// weak at startup. Basic auth has no lockout, so length is the main defence
// against guessing.
const MinAdminPasswordLength = 12

// WeakAdminPassword reports whether the admin interface is enabled with a
// password shorter than MinAdminPasswordLength.
func (c Config) WeakAdminPassword() bool {
	return c.AdminPassword != "" && utf8.RuneCountInString(c.AdminPassword) < MinAdminPasswordLength
}

func getenv(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

// parseFetchInterval reads a Go duration such as "15m" or "1h30m".
func parseFetchInterval(raw string) (time.Duration, error) {
	raw = strings.TrimSpace(raw)
	switch strings.ToLower(raw) {
	case "":
		return DefaultFetchInterval, nil
	case "0", "off":
		return 0, nil
	}
	d, err := time.ParseDuration(raw)
	if err != nil {
		return 0, fmt.Errorf("config: NEWSWIRE_FETCH_INTERVAL %q is not a duration such as \"15m\" or \"1h\"", raw)
	}
	if d < MinFetchInterval || d > MaxFetchInterval {
		return 0, fmt.Errorf("config: NEWSWIRE_FETCH_INTERVAL must be between %s and %s (or \"off\"), got %s", MinFetchInterval, MaxFetchInterval, raw)
	}
	return d, nil
}
