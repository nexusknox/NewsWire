package config

import (
	"testing"
	"time"
)

func TestLoadDefaults(t *testing.T) {
	t.Setenv("NEWSWIRE_ADDR", "")
	t.Setenv("NEWSWIRE_DB_PATH", "")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Addr != ":8080" || cfg.DBPath != "data/newswire.db" {
		t.Fatalf("unexpected defaults: %+v", cfg)
	}
	if cfg.AdminUser != "admin" || cfg.AdminPassword != "" {
		t.Fatalf("unexpected admin defaults: user=%q password set=%v", cfg.AdminUser, cfg.AdminPassword != "")
	}
}

func TestLoadAdminCredentials(t *testing.T) {
	t.Setenv("NEWSWIRE_ADMIN_USER", "editor")
	t.Setenv("NEWSWIRE_ADMIN_PASSWORD", "s3cret")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.AdminUser != "editor" || cfg.AdminPassword != "s3cret" {
		t.Fatalf("admin credentials not applied: user=%q", cfg.AdminUser)
	}
}

func TestLoadFromEnv(t *testing.T) {
	t.Setenv("NEWSWIRE_ADDR", "127.0.0.1:9000")
	t.Setenv("NEWSWIRE_DB_PATH", "/tmp/x.db")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Addr != "127.0.0.1:9000" || cfg.DBPath != "/tmp/x.db" {
		t.Fatalf("env not applied: %+v", cfg)
	}
}

func TestLoadRejectsBadAddr(t *testing.T) {
	for _, addr := range []string{"8080", "localhost:http", "localhost:0", ":70000", "a:b:c"} {
		t.Setenv("NEWSWIRE_ADDR", addr)
		if _, err := Load(); err == nil {
			t.Errorf("NEWSWIRE_ADDR=%q: expected an error", addr)
		}
	}
	for _, addr := range []string{":8080", "127.0.0.1:9000", "[::1]:8080"} {
		t.Setenv("NEWSWIRE_ADDR", addr)
		if _, err := Load(); err != nil {
			t.Errorf("NEWSWIRE_ADDR=%q: %v", addr, err)
		}
	}
}

func TestWeakAdminPassword(t *testing.T) {
	for pass, weak := range map[string]bool{
		"":                  false, // admin disabled, nothing to warn about
		"short":             true,
		"elevenchars":       true,
		"twelve-chars":      false,
		"a much longer one": false,
	} {
		if got := (Config{AdminPassword: pass}).WeakAdminPassword(); got != weak {
			t.Errorf("WeakAdminPassword(%q) = %v, want %v", pass, got, weak)
		}
	}
}

func TestFetchInterval(t *testing.T) {
	cases := []struct {
		raw  string
		want time.Duration
	}{
		{"", DefaultFetchInterval},
		{"  ", DefaultFetchInterval},
		{"30m", 30 * time.Minute},
		{"1h30m", 90 * time.Minute},
		{"1m", time.Minute},
		{"24h", 24 * time.Hour},
		{"off", 0},
		{"OFF", 0},
		{"0", 0},
	}
	for _, c := range cases {
		t.Setenv("NEWSWIRE_FETCH_INTERVAL", c.raw)
		cfg, err := Load()
		if err != nil {
			t.Fatalf("%q: %v", c.raw, err)
		}
		if cfg.FetchInterval != c.want {
			t.Errorf("%q: got %s, want %s", c.raw, cfg.FetchInterval, c.want)
		}
	}
}

func TestFetchIntervalRejectsBadValues(t *testing.T) {
	for _, raw := range []string{"15", "soon", "30s", "25h", "-5m"} {
		t.Setenv("NEWSWIRE_FETCH_INTERVAL", raw)
		if _, err := Load(); err == nil {
			t.Errorf("%q: expected error", raw)
		}
	}
}
