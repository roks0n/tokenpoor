// Package config loads tokenpoor's only writable file (ADR-0001,
// ADR-0004): an optional TOML file that supplements Discovery — ignore
// entries, manual credential paths, and refresh-interval overrides.
// No file at all is the default experience and fully supported.
package config

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/BurntSushi/toml"
)

const (
	defaultQuotaInterval   = 10 * time.Second
	defaultBalanceInterval = 60 * time.Second
	defaultRescanInterval  = 5 * time.Minute
)

// ManualAccount points a provider module at a credential file Discovery
// wouldn't find on its own (password manager export, unusual path).
type ManualAccount struct {
	Provider        string `toml:"provider"`
	CredentialsPath string `toml:"credentials_path"`
}

type rawIntervals struct {
	Quota   string `toml:"quota"`
	Balance string `toml:"balance"`
	Rescan  string `toml:"rescan"`
}

type Config struct {
	Ignore    []string        `toml:"ignore"`
	Accounts  []ManualAccount `toml:"accounts"`
	Intervals rawIntervals    `toml:"intervals"`

	quota, balance, rescan time.Duration
}

// DefaultPath is the XDG config location.
func DefaultPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "tokenpoor", "config.toml"), nil
}

// Load reads the config file. A missing file yields the zero config and
// no error; a malformed file yields an error naming the problem.
func Load(path string) (Config, error) {
	var cfg Config
	raw, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return cfg, nil
	}
	if err != nil {
		return cfg, fmt.Errorf("config %s: %w", path, err)
	}
	if err := toml.Unmarshal(raw, &cfg); err != nil {
		return cfg, fmt.Errorf("config %s: %w", path, err)
	}
	for _, f := range []struct {
		name  string
		value string
		out   *time.Duration
	}{
		{"intervals.quota", cfg.Intervals.Quota, &cfg.quota},
		{"intervals.balance", cfg.Intervals.Balance, &cfg.balance},
		{"intervals.rescan", cfg.Intervals.Rescan, &cfg.rescan},
	} {
		if f.value == "" {
			continue
		}
		d, err := time.ParseDuration(f.value)
		if err != nil {
			return cfg, fmt.Errorf("config %s: %s: %w", path, f.name, err)
		}
		*f.out = d
	}
	return cfg, nil
}

func (c Config) QuotaInterval() time.Duration {
	if c.quota == 0 {
		return defaultQuotaInterval
	}
	return c.quota
}

func (c Config) BalanceInterval() time.Duration {
	if c.balance == 0 {
		return defaultBalanceInterval
	}
	return c.balance
}

func (c Config) RescanInterval() time.Duration {
	if c.rescan == 0 {
		return defaultRescanInterval
	}
	return c.rescan
}

// ExtraCredentials groups manual accounts by provider id, in the shape
// engine.Env carries.
func (c Config) ExtraCredentials() map[string][]string {
	if len(c.Accounts) == 0 {
		return nil
	}
	m := map[string][]string{}
	for _, a := range c.Accounts {
		if a.Provider != "" && a.CredentialsPath != "" {
			m[a.Provider] = append(m[a.Provider], a.CredentialsPath)
		}
	}
	return m
}
