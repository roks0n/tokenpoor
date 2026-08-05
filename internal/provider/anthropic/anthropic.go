// Package anthropic reads the Claude Code credential store and fetches
// subscription usage from the (undocumented, unstable) OAuth endpoints.
// See docs/research/provider-endpoints.md.
package anthropic

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/roks0n/tokenpoor/internal/engine"
)

const (
	defaultBaseURL = "https://api.anthropic.com"
	// The beta header the Claude Code OAuth endpoints require.
	oauthBeta = "oauth-2025-04-20"
)

type Provider struct{}

type credentialsFile struct {
	ClaudeAiOauth struct {
		AccessToken string `json:"accessToken"`
		ExpiresAt   int64  `json:"expiresAt"` // epoch milliseconds
	} `json:"claudeAiOauth"`
}

func credentialsPath(env engine.Env) string {
	return filepath.Join(env.CredentialRoot, ".claude", ".credentials.json")
}

func (Provider) Locations(env engine.Env) []string {
	return []string{credentialsPath(env)}
}

func (Provider) Discover(env engine.Env) []engine.Account {
	defaultPath := credentialsPath(env)
	var accounts []engine.Account
	for _, path := range engine.CredentialPaths(env, "anthropic", defaultPath) {
		raw, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		var creds credentialsFile
		if err := json.Unmarshal(raw, &creds); err != nil || creds.ClaudeAiOauth.AccessToken == "" {
			continue
		}
		id := "anthropic:claude-subscription"
		if path != defaultPath {
			id = "anthropic:" + path
		}
		accounts = append(accounts, &account{
			env:         env,
			id:          id,
			accessToken: creds.ClaudeAiOauth.AccessToken,
			expiresAt:   time.UnixMilli(creds.ClaudeAiOauth.ExpiresAt),
		})
	}
	return accounts
}

type account struct {
	env         engine.Env
	id          string
	accessToken string
	expiresAt   time.Time
}

func (a *account) ID() string { return a.id }

// Response shapes per docs/research/provider-endpoints.md (observed
// 2026-08-04). The limits[] array is the general form; the legacy
// five_hour/seven_day fields are ignored.
type usageResponse struct {
	Limits []struct {
		Kind     string   `json:"kind"`
		Percent  float64  `json:"percent"`
		Severity string   `json:"severity"`
		ResetsAt jsonTime `json:"resets_at"`
		IsActive bool     `json:"is_active"`
		Scope    *struct {
			Model *struct {
				DisplayName string `json:"display_name"`
			} `json:"model"`
		} `json:"scope"`
	} `json:"limits"`
}

type profileResponse struct {
	Account struct {
		Email string `json:"email"`
	} `json:"account"`
	Organization struct {
		RateLimitTier string `json:"rate_limit_tier"`
	} `json:"organization"`
}

func (a *account) Fetch(ctx context.Context) (engine.Snapshot, error) {
	// The on-disk expiry is authoritative enough to skip a doomed call;
	// recovery happens when the owning CLI refreshes it (ADR-0004).
	if !a.expiresAt.IsZero() && a.env.NowFunc()().After(a.expiresAt) {
		return engine.Snapshot{}, &engine.Unavailable{Reason: engine.ReasonTokenExpired, CLI: "claude"}
	}
	var usage usageResponse
	if err := a.get(ctx, "/api/oauth/usage", &usage); err != nil {
		return engine.Snapshot{}, err
	}
	var profile profileResponse
	if err := a.get(ctx, "/api/oauth/profile", &profile); err != nil {
		return engine.Snapshot{}, err
	}

	snap := engine.Snapshot{
		ProviderID:   "anthropic",
		AccountLabel: profile.Account.Email,
		Plan:         planName(profile.Organization.RateLimitTier),
		Spend:        a.spend(ctx),
		FetchedAt:    a.env.NowFunc()(),
	}
	for _, l := range usage.Limits {
		snap.Windows = append(snap.Windows, engine.Window{
			Label:    windowLabel(l.Kind, scopeModel(l.Scope)),
			Percent:  l.Percent,
			ResetsAt: l.ResetsAt.Time,
			Severity: l.Severity,
			Active:   l.IsActive,
		})
	}
	return snap, nil
}

func (a *account) get(ctx context.Context, path string, out any) error {
	base := a.env.AnthropicBaseURL
	if base == "" {
		base = defaultBaseURL
	}
	// These OAuth endpoints throttle; a 429 puts the origin+path into a
	// cooldown so we stop hammering on the next 10s tick (ADR: undocumented,
	// unstable endpoints — be a polite client). Keyed by origin so tests
	// on distinct servers, and distinct real origins, stay isolated.
	gate := base + path
	if until, blocked := engine.RateLimitedUntil(a.env, gate); blocked {
		return &engine.RateLimited{Endpoint: "anthropic " + path, RetryAt: until}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+path, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+a.accessToken)
	req.Header.Set("anthropic-beta", oauthBeta)
	resp, err := a.env.Client().Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized {
		return &engine.Unavailable{Reason: engine.ReasonTokenExpired, CLI: "claude"}
	}
	if resp.StatusCode == http.StatusTooManyRequests {
		retryAt := engine.NoteRateLimit(a.env, gate, engine.ParseRetryAfter(resp.Header, a.env.NowFunc()()))
		return &engine.RateLimited{Endpoint: "anthropic " + path, RetryAt: retryAt}
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("anthropic %s: HTTP %d", path, resp.StatusCode)
	}
	engine.ClearRateLimit(gate)
	return json.NewDecoder(resp.Body).Decode(out)
}

// planName maps the organization rate-limit tier to the Plan shown in the
// panel; unknown tiers pass through raw rather than being guessed at.
func planName(tier string) string {
	switch tier {
	case "default_claude_max_20x":
		return "Max 20x"
	case "default_claude_max_5x":
		return "Max 5x"
	case "default_claude_pro":
		return "Pro"
	}
	return tier
}

func windowLabel(kind, model string) string {
	switch kind {
	case "session":
		return "Session"
	case "weekly_all":
		return "Weekly (all models)"
	case "weekly_scoped":
		if model != "" {
			return "Weekly (" + model + ")"
		}
		return "Weekly (scoped)"
	}
	return kind
}

func scopeModel(scope *struct {
	Model *struct {
		DisplayName string `json:"display_name"`
	} `json:"model"`
}) string {
	if scope == nil || scope.Model == nil {
		return ""
	}
	return scope.Model.DisplayName
}
