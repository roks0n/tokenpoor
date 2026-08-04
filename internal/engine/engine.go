// Package engine owns discovery and the Snapshot model: providers turn
// discovered credentials into Snapshots, the TUI renders Snapshots and
// knows nothing about HTTP or files (the primary seam, see spec).
package engine

import (
	"context"
	"net/http"
	"time"
)

// Env is the injectable environment: tests point CredentialRoot at a temp
// dir and BaseURLs at fake servers; main uses real values.
type Env struct {
	// CredentialRoot is the directory credential stores are resolved
	// against (normally the user's home directory).
	CredentialRoot string
	// AnthropicBaseURL overrides the Anthropic API origin when non-empty.
	AnthropicBaseURL string
	// OpenAIBaseURL overrides the Codex backend origin when non-empty.
	OpenAIBaseURL string
	HTTPClient    *http.Client
	Now           func() time.Time
	// Ignore hides discovered accounts by ID (config ignore entries).
	Ignore []string
	// ExtraCredentials maps provider id to manual credential file paths
	// from the config; they behave exactly like discovered ones.
	ExtraCredentials map[string][]string
}

// CredentialPaths is the store-scan list for one provider: its default
// path plus any manual config entries, deduplicated.
func CredentialPaths(env Env, providerID, defaultPath string) []string {
	paths := []string{defaultPath}
	seen := map[string]bool{defaultPath: true}
	for _, p := range env.ExtraCredentials[providerID] {
		if !seen[p] {
			paths = append(paths, p)
			seen[p] = true
		}
	}
	return paths
}

func (e Env) Client() *http.Client {
	if e.HTTPClient != nil {
		return e.HTTPClient
	}
	return http.DefaultClient
}

func (e Env) NowFunc() func() time.Time {
	if e.Now != nil {
		return e.Now
	}
	return time.Now
}

// Window is one provider-reported limit window. Only official numbers,
// never estimates (ADR-0003).
type Window struct {
	Label    string
	Percent  float64
	ResetsAt time.Time
	Severity string
	Active   bool
}

// Snapshot is everything tokenpoor knows about one account at one moment.
type Snapshot struct {
	ProviderID   string
	AccountLabel string
	Plan         string
	Windows      []Window
	Products     []Product
	FetchedAt    time.Time
}

// Reason is a typed cause for data being unavailable — the TUI renders
// each reason as a truthful state, never a generic error.
type Reason string

const (
	ReasonTokenExpired Reason = "token_expired"
	// ReasonNoUsageAPI: the provider exposes no API-key-accessible usage
	// or balance endpoint at all (e.g. opencode as of 2026-08).
	ReasonNoUsageAPI Reason = "no_usage_api"
)

// Unavailable is returned by Fetch when the account exists but live data
// cannot be produced. It is a state, not a failure: tokenpoor never fixes
// it itself (ADR-0004) — it tells the user which CLI owns the fix.
type Unavailable struct {
	Reason Reason
	// CLI is the owning tool to re-auth with (e.g. "claude", "codex").
	CLI string
}

func (u *Unavailable) Error() string {
	switch u.Reason {
	case ReasonTokenExpired:
		return "token expired — re-auth by running `" + u.CLI + "`"
	case ReasonNoUsageAPI:
		return "no usage API available yet"
	}
	return string(u.Reason)
}

// Product is one product within an account (e.g. opencode's Zen and Go).
// It either has live data in its windows or a typed reason it doesn't.
type Product struct {
	Name        string
	Windows     []Window
	Unavailable *Unavailable
}

// Account is a discovered credential that can be fetched.
type Account interface {
	// ID is stable across rescans (used to correlate panels).
	ID() string
	Fetch(ctx context.Context) (Snapshot, error)
}

// Provider discovers accounts from the environment's credential stores.
// Discovery is strictly read-only (ADR-0004).
type Provider interface {
	Discover(env Env) []Account
	// Locations reports the credential-store paths this provider scans,
	// so the empty state can be self-diagnosing.
	Locations(env Env) []string
}

// ScannedLocations lists every path Discovery looks at.
func ScannedLocations(env Env, providers []Provider) []string {
	var locations []string
	for _, p := range providers {
		locations = append(locations, p.Locations(env)...)
	}
	return locations
}

// Discover runs every registered provider against the environment,
// dropping accounts the config ignores.
func Discover(env Env, providers []Provider) []Account {
	ignored := map[string]bool{}
	for _, id := range env.Ignore {
		ignored[id] = true
	}
	var accounts []Account
	for _, p := range providers {
		for _, a := range p.Discover(env) {
			if !ignored[a.ID()] {
				accounts = append(accounts, a)
			}
		}
	}
	return accounts
}
