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
	HTTPClient       *http.Client
	Now              func() time.Time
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
	FetchedAt    time.Time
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
}

// Discover runs every registered provider against the environment.
func Discover(env Env, providers []Provider) []Account {
	var accounts []Account
	for _, p := range providers {
		accounts = append(accounts, p.Discover(env)...)
	}
	return accounts
}
