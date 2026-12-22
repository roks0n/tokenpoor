// Package opencode fetches Go quotas and Zen workspace spend.
package opencode

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/roks0n/tokenpoor/internal/engine"
)

const (
	goUsagePath = "/inference/go/v1/usage"
	exportPath  = "/console/api/v2/usage/export"
)

type Provider struct{}

func authPath(env engine.Env) string {
	return filepath.Join(env.CredentialRoot, ".local", "share", "opencode", "auth.json")
}

func (Provider) Locations(env engine.Env) []string {
	return []string{authPath(env), "$OPENCODE_API_KEY", "$OPENCODE_USAGE_KEY", "$OPENCODE_GO_API_KEY"}
}

type entry struct {
	Key string `json:"key"`
}

// Decode only OpenCode's own entries. The store can include a second
// copy of the Codex login, which belongs to the OpenAI provider.
type credentials struct {
	Zen entry `json:"opencode"`
	Go  entry `json:"opencode-go"`
}

func readCredentials(path string) credentials {
	raw, err := os.ReadFile(path)
	var keys credentials
	if err != nil || json.Unmarshal(raw, &keys) != nil {
		return credentials{}
	}
	return keys
}

func (Provider) Discover(env engine.Env) []engine.Account {
	defaultPath := authPath(env)
	getenv := env.GetenvFunc()
	base := env.OpenCodeBaseURL
	if base == "" {
		base = "https://opencode.ai"
	}
	var accounts []engine.Account
	for _, path := range engine.CredentialPaths(env, "opencode", defaultPath) {
		keys := readCredentials(path)
		id := "opencode:" + path
		if path == defaultPath {
			id = "opencode:default"
			shared := getenv("OPENCODE_API_KEY")
			keys.Zen.Key = cmp.Or(getenv("OPENCODE_USAGE_KEY"), shared, keys.Zen.Key)
			keys.Go.Key = cmp.Or(getenv("OPENCODE_GO_API_KEY"), shared, keys.Go.Key)
		}
		if keys.Zen.Key != "" || keys.Go.Key != "" {
			accounts = append(accounts, &account{
				env: env, base: base, id: id, zenKey: keys.Zen.Key, goKey: keys.Go.Key,
			})
		}
	}
	return accounts
}

type account struct {
	env    engine.Env
	base   string
	id     string
	zenKey string
	goKey  string
}

func (a *account) ID() string { return a.id }

func (a *account) Fetch(ctx context.Context) (engine.Snapshot, error) {
	// A slow workspace export must leave Go the full request deadline.
	var wg sync.WaitGroup
	var spend *engine.SpendStatus
	if a.zenKey != "" {
		wg.Go(func() { spend = a.spend(ctx) })
	}
	goProduct := engine.Product{Name: "Go"}
	if a.goKey != "" {
		goProduct.Windows, goProduct.Err = a.windows(ctx)
		goProduct.FetchedAt = a.env.NowFunc()()
	}
	wg.Wait()
	snap := engine.Snapshot{ProviderID: "opencode", FetchedAt: a.env.NowFunc()()}
	if spend != nil {
		snap.Products = append(snap.Products, engine.Product{Name: "Zen", Spend: spend})
	}
	if a.goKey != "" {
		snap.Products = append(snap.Products, goProduct)
	}
	return snap, nil
}

func (a *account) get(ctx context.Context, path, query, key string) (*http.Response, error) {
	gate := a.base + path + "|" + key
	if until, blocked := engine.RateLimitedUntil(a.env, gate); blocked {
		return nil, &engine.RateLimited{Endpoint: path, RetryAt: until}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, a.base+path+query, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+key)
	resp, err := a.env.Client().Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode == http.StatusOK {
		engine.ClearRateLimit(gate)
		return resp, nil
	}
	resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusTooManyRequests:
		delay := engine.ParseRetryAfter(resp.Header, a.env.NowFunc()())
		return nil, &engine.RateLimited{Endpoint: path, RetryAt: engine.NoteRateLimit(a.env, gate, delay)}
	case http.StatusUnauthorized:
		return nil, &engine.Unavailable{Reason: engine.ReasonInvalidKey}
	case http.StatusForbidden:
		if path == goUsagePath {
			return nil, &engine.Unavailable{Reason: engine.ReasonNoGoAccess}
		}
		return nil, &engine.Unavailable{Reason: engine.ReasonNoUsageRead}
	default:
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
}

func (a *account) windows(ctx context.Context) ([]engine.Window, error) {
	resp, err := a.get(ctx, goUsagePath, "", a.goKey)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var data struct {
		Usage map[string]struct {
			Percent  *int      `json:"percent"`
			ResetsAt time.Time `json:"resetsAt"`
			Status   string    `json:"status"`
		} `json:"usage"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&data); err != nil {
		return nil, errors.New("invalid Go usage response")
	}
	var windows []engine.Window
	for _, field := range []struct{ key, label string }{
		{"rolling", "Session (5h)"}, {"weekly", "Weekly"}, {"monthly", "Monthly"},
	} {
		m := data.Usage[field.key]
		if m.Percent == nil || *m.Percent < 0 || *m.Percent > 100 || m.ResetsAt.IsZero() {
			return nil, fmt.Errorf("invalid %s usage", field.key)
		}
		windows = append(windows, engine.Window{
			Label: field.label, Percent: float64(*m.Percent), ResetsAt: m.ResetsAt, Severity: m.Status,
		})
	}
	return windows, nil
}
