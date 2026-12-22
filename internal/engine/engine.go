// Package engine owns discovery and the Snapshot model: providers turn
// discovered credentials into Snapshots, the TUI renders Snapshots and
// knows nothing about HTTP or files (the primary seam, see spec).
package engine

import (
	"context"
	"net/http"
	"os"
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
	// OpenAIPlatformBaseURL overrides api.openai.com (admin billing API)
	// when non-empty — a different origin from the Codex backend.
	OpenAIPlatformBaseURL string
	// OpenCodeBaseURL overrides opencode.ai for both Go and Console.
	OpenCodeBaseURL string
	// ZAIBaseURL overrides api.z.ai when non-empty.
	ZAIBaseURL string
	// AntigravityBaseURL overrides local Antigravity language server
	// discovery when non-empty.
	AntigravityBaseURL string
	HTTPClient         *http.Client
	Now                func() time.Time
	// Getenv is injectable env-var lookup for key discovery.
	Getenv func(string) string
	// BalanceRefresh is the slow cadence for spend/balance fetches;
	// zero means the 60s default.
	BalanceRefresh time.Duration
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

func (e Env) GetenvFunc() func(string) string {
	if e.Getenv != nil {
		return e.Getenv
	}
	return os.Getenv
}

func (e Env) BalanceRefreshInterval() time.Duration {
	if e.BalanceRefresh == 0 {
		return 60 * time.Second
	}
	return e.BalanceRefresh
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
	Spend        *SpendStatus
	FetchedAt    time.Time
}

// Reason is a typed cause for data being unavailable — the TUI renders
// each reason as a truthful state, never a generic error.
type Reason string

const (
	ReasonTokenExpired Reason = "token_expired"
	// ReasonNoUsageAPI: the provider exposes no usable quota endpoint.
	ReasonNoUsageAPI  Reason = "no_usage_api"
	ReasonInvalidKey  Reason = "invalid_key"
	ReasonNoGoAccess  Reason = "no_go_access"
	ReasonNoUsageRead Reason = "no_usage_read"
	// ReasonNoPlanQuota: the key has no Coding Plan quota response.
	ReasonNoPlanQuota Reason = "no_plan_quota"
	// ReasonNoAdminKey: spend needs an org admin key and none was found.
	ReasonNoAdminKey Reason = "no_admin_key"
	// ReasonKeyNotAdmin: a candidate key was probed once and rejected.
	ReasonKeyNotAdmin Reason = "key_not_admin"
	// ReasonSpendFetchFailed: the billing endpoint errored and no prior
	// spend value exists to keep showing.
	ReasonSpendFetchFailed Reason = "spend_fetch_failed"
	// ReasonNotRunning: the provider reports quota through a local app or
	// daemon that is not currently running (e.g. Antigravity).
	ReasonNotRunning Reason = "not_running"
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
	case ReasonInvalidKey:
		return "API key rejected (401)"
	case ReasonNoGoAccess:
		return "key has no Go access"
	case ReasonNoUsageRead:
		return "key needs usage:read"
	case ReasonNoPlanQuota:
		return "no Coding Plan quota found for this API key"
	case ReasonNoAdminKey:
		return "no admin key found"
	case ReasonKeyNotAdmin:
		return "key lacks admin access"
	case ReasonSpendFetchFailed:
		return "spend fetch failed"
	case ReasonNotRunning:
		if u.CLI != "" {
			return "not running — open the app or run `" + u.CLI + "`"
		}
		return "not running"
	}
	return string(u.Reason)
}

// Money is an amount as the provider reported it (ADR-0003).
type Money struct {
	Amount   float64
	Currency string
}

// SpendStatus is month-to-date API spend, or the typed reason it can't
// be shown. Spend = real money only (see CONTEXT.md).
type SpendStatus struct {
	MonthToDate Money
	Unavailable *Unavailable
	// StaleAsOf is set only when a refresh failed after a successful fetch.
	StaleAsOf time.Time
}

// Product is one product within an account (e.g. opencode's Zen and Go).
// Each product can refresh independently of the others.
type Product struct {
	Name      string
	Windows   []Window
	Spend     *SpendStatus
	Err       error
	FetchedAt time.Time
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
