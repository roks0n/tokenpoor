package config

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func write(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestMissingFileIsZeroConfigNotAnError(t *testing.T) {
	cfg, err := Load(filepath.Join(t.TempDir(), "nope", "config.toml"))
	if err != nil {
		t.Fatalf("Load on missing file: %v", err)
	}
	if got := cfg.QuotaInterval(); got != 10*time.Second {
		t.Errorf("default QuotaInterval = %v, want 10s", got)
	}
	if got := cfg.BalanceInterval(); got != 60*time.Second {
		t.Errorf("default BalanceInterval = %v, want 60s", got)
	}
	if got := cfg.RescanInterval(); got != 5*time.Minute {
		t.Errorf("default RescanInterval = %v, want 5m", got)
	}
}

func TestLoadParsesEverything(t *testing.T) {
	path := write(t, `
ignore = ["opencode:default"]

[intervals]
quota = "3s"
balance = "2m"
rescan = "10m"

[[accounts]]
provider = "anthropic"
credentials_path = "/vault/claude-creds.json"
`)
	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Ignore) != 1 || cfg.Ignore[0] != "opencode:default" {
		t.Errorf("Ignore = %v", cfg.Ignore)
	}
	if got := cfg.QuotaInterval(); got != 3*time.Second {
		t.Errorf("QuotaInterval = %v, want 3s", got)
	}
	if got := cfg.BalanceInterval(); got != 2*time.Minute {
		t.Errorf("BalanceInterval = %v, want 2m", got)
	}
	if got := cfg.RescanInterval(); got != 10*time.Minute {
		t.Errorf("RescanInterval = %v, want 10m", got)
	}
	if len(cfg.Accounts) != 1 || cfg.Accounts[0].Provider != "anthropic" || cfg.Accounts[0].CredentialsPath != "/vault/claude-creds.json" {
		t.Errorf("Accounts = %+v", cfg.Accounts)
	}
}

func TestMalformedFileNamesTheProblem(t *testing.T) {
	path := write(t, `ignore = [unclosed`)
	if _, err := Load(path); err == nil {
		t.Fatal("Load on malformed file returned nil error")
	}
}

func TestBadDurationIsAnError(t *testing.T) {
	path := write(t, "[intervals]\nquota = \"fast\"\n")
	if _, err := Load(path); err == nil {
		t.Fatal("Load with unparseable duration returned nil error")
	}
}
