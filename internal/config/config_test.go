package config

import "testing"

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
	t.Setenv("NEWSWIRE_ADDR", "8080")
	if _, err := Load(); err == nil {
		t.Fatal("expected error for address without port separator")
	}
}
