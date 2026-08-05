// Package openai reads the Codex CLI credential store and fetches the
// ChatGPT subscription's rate-limit windows from the (undocumented,
// unstable) Codex backend. See docs/research/provider-endpoints.md.
package openai

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/roks0n/tokenpoor/internal/engine"
)

const defaultBaseURL = "https://chatgpt.com/backend-api"

type Provider struct{}

func authPath(env engine.Env) string {
	return filepath.Join(env.CredentialRoot, ".codex", "auth.json")
}

func (Provider) Locations(env engine.Env) []string {
	return []string{authPath(env)}
}

type authFile struct {
	Tokens struct {
		AccessToken string `json:"access_token"`
		AccountID   string `json:"account_id"`
	} `json:"tokens"`
}

func (Provider) Discover(env engine.Env) []engine.Account {
	defaultPath := authPath(env)
	var accounts []engine.Account
	for _, path := range engine.CredentialPaths(env, "openai", defaultPath) {
		raw, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		var auth authFile
		if err := json.Unmarshal(raw, &auth); err != nil || auth.Tokens.AccessToken == "" {
			continue
		}
		id := "openai:chatgpt-subscription"
		if path != defaultPath {
			id = "openai:" + path
		}
		accounts = append(accounts, &account{
			env:         env,
			id:          id,
			accessToken: auth.Tokens.AccessToken,
			accountID:   auth.Tokens.AccountID,
			expiresAt:   jwtExpiry(auth.Tokens.AccessToken),
		})
	}
	return accounts
}

// jwtExpiry reads the exp claim from the access token's payload, locally
// and without verification — it only gates a doomed network call. A
// malformed token yields zero time (no local gate; the API's 401 decides).
func jwtExpiry(token string) time.Time {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return time.Time{}
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return time.Time{}
	}
	var claims struct {
		Exp int64 `json:"exp"`
	}
	if err := json.Unmarshal(payload, &claims); err != nil || claims.Exp == 0 {
		return time.Time{}
	}
	return time.Unix(claims.Exp, 0)
}

type account struct {
	env         engine.Env
	id          string
	accessToken string
	accountID   string
	expiresAt   time.Time
}

func (a *account) ID() string { return a.id }

// Response shape per the live capture in docs/research/provider-endpoints.md.
type usageResponse struct {
	Email     string `json:"email"`
	PlanType  string `json:"plan_type"`
	RateLimit struct {
		LimitReached    bool    `json:"limit_reached"`
		PrimaryWindow   *window `json:"primary_window"`
		SecondaryWindow *window `json:"secondary_window"`
	} `json:"rate_limit"`
}

type window struct {
	UsedPercent        float64 `json:"used_percent"`
	LimitWindowSeconds int64   `json:"limit_window_seconds"`
	ResetAt            int64   `json:"reset_at"` // epoch seconds
}

func (a *account) Fetch(ctx context.Context) (engine.Snapshot, error) {
	if !a.expiresAt.IsZero() && a.env.NowFunc()().After(a.expiresAt) {
		return engine.Snapshot{}, &engine.Unavailable{Reason: engine.ReasonTokenExpired, CLI: "codex"}
	}

	base := a.env.OpenAIBaseURL
	if base == "" {
		base = defaultBaseURL
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/wham/usage", nil)
	if err != nil {
		return engine.Snapshot{}, err
	}
	req.Header.Set("Authorization", "Bearer "+a.accessToken)
	req.Header.Set("chatgpt-account-id", a.accountID)

	resp, err := a.env.Client().Do(req)
	if err != nil {
		return engine.Snapshot{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized {
		return engine.Snapshot{}, &engine.Unavailable{Reason: engine.ReasonTokenExpired, CLI: "codex"}
	}
	if resp.StatusCode != http.StatusOK {
		return engine.Snapshot{}, fmt.Errorf("codex /wham/usage: HTTP %d", resp.StatusCode)
	}
	var usage usageResponse
	if err := json.NewDecoder(resp.Body).Decode(&usage); err != nil {
		return engine.Snapshot{}, err
	}

	snap := engine.Snapshot{
		ProviderID:   "openai",
		AccountLabel: usage.Email,
		Plan:         planName(usage.PlanType),
		Spend:        a.spend(ctx),
		FetchedAt:    a.env.NowFunc()(),
	}
	for _, w := range []*window{usage.RateLimit.PrimaryWindow, usage.RateLimit.SecondaryWindow} {
		if w == nil {
			continue
		}
		snap.Windows = append(snap.Windows, engine.Window{
			Label:    windowLabel(w.LimitWindowSeconds),
			Percent:  w.UsedPercent,
			ResetsAt: time.Unix(w.ResetAt, 0),
			Severity: severity(w.UsedPercent),
		})
	}
	return snap, nil
}

func planName(planType string) string {
	switch planType {
	case "plus":
		return "Plus"
	case "pro":
		return "Pro"
	case "team":
		return "Team"
	case "free":
		return "Free"
	}
	return planType
}

func windowLabel(seconds int64) string {
	switch seconds {
	case 604800:
		return "Weekly"
	case 18000:
		return "Session (5h)"
	}
	return fmt.Sprintf("Window (%dh)", seconds/3600)
}

func severity(usedPercent float64) string {
	if usedPercent >= 100 {
		return "exceeded"
	}
	return "normal"
}
