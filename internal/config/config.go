// Package config loads application settings from environment variables.
package config

import (
	"fmt"
	"os"
	"strings"
)

// Config holds runtime settings for the application.
type Config struct {
	// Addr is the address the HTTP server listens on, e.g. ":8080".
	Addr string
	// DBPath is the filesystem path to the SQLite database file.
	DBPath string
}

// Load reads configuration from the environment, applying defaults.
//
//	NEWSWIRE_ADDR     listen address        (default ":8080")
//	NEWSWIRE_DB_PATH  SQLite database file  (default "data/newswire.db")
func Load() (Config, error) {
	cfg := Config{
		Addr:   getenv("NEWSWIRE_ADDR", ":8080"),
		DBPath: getenv("NEWSWIRE_DB_PATH", "data/newswire.db"),
	}
	if err := cfg.validate(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

func (c Config) validate() error {
	if !strings.Contains(c.Addr, ":") {
		return fmt.Errorf("config: NEWSWIRE_ADDR %q must be in host:port form (e.g. \":8080\")", c.Addr)
	}
	return nil
}

func getenv(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}
