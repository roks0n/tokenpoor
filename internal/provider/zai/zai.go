// Package zai discovers a Z.AI API key and fetches Coding Plan quotas.
package zai

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/roks0n/tokenpoor/internal/engine"
)

const (
	defaultBaseURL = "https://api.z.ai"
	quotaPath      = "/api/monitor/usage/quota/limit"
)

type Provider struct{}

func (Provider) Locations(engine.Env) []string { return []string{"$ZAI_API_KEY", "$Z_AI_API_KEY"} }

func (Provider) Discover(env engine.Env) []engine.Account {
	getenv := env.GetenvFunc()
	key := getenv("ZAI_API_KEY")
	if key == "" {
		key = getenv("Z_AI_API_KEY")
	}
	if key == "" {
		return nil
	}
	return []engine.Account{&account{env: env, key: key}}
}

type account struct {
	env engine.Env
	key string
}

func (*account) ID() string { return "zai:api" }

type limit struct {
	Type       string   `json:"type"`
	Percentage *float64 `json:"percentage"`
}

type quotaResponse struct {
	Data *struct {
		Limits []limit `json:"limits"`
	} `json:"data"`
	Limits []limit `json:"limits"`
}

func (a *account) Fetch(ctx context.Context) (engine.Snapshot, error) {
	base := a.env.ZAIBaseURL
	if base == "" {
		base = defaultBaseURL
	}
	gate := base + quotaPath
	if until, blocked := engine.RateLimitedUntil(a.env, gate); blocked {
		return engine.Snapshot{}, &engine.RateLimited{Endpoint: "z.ai quota", RetryAt: until}
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, gate, nil)
	if err != nil {
		return engine.Snapshot{}, err
	}
	// Z.AI's official Coding Plan plugin sends the plan key raw here;
	// this monitor endpoint does not use the public API's Bearer scheme.
	req.Header.Set("Authorization", a.key)
	req.Header.Set("Accept-Language", "en-US,en")
	req.Header.Set("Content-Type", "application/json")
	resp, err := a.env.Client().Do(req)
	if err != nil {
		return engine.Snapshot{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusTooManyRequests {
		retryAt := engine.NoteRateLimit(a.env, gate, engine.ParseRetryAfter(resp.Header, a.env.NowFunc()()))
		return engine.Snapshot{}, &engine.RateLimited{Endpoint: "z.ai quota", RetryAt: retryAt}
	}
	if resp.StatusCode != http.StatusOK {
		return engine.Snapshot{}, fmt.Errorf("z.ai quota: HTTP %d", resp.StatusCode)
	}

	var quota quotaResponse
	if err := json.NewDecoder(resp.Body).Decode(&quota); err != nil {
		return engine.Snapshot{}, err
	}
	limits := quota.Limits
	if quota.Data != nil {
		limits = quota.Data.Limits
	}

	snap := engine.Snapshot{ProviderID: "zai", FetchedAt: a.env.NowFunc()()}
	for _, kind := range []struct {
		typeName string
		label    string
	}{{"TOKENS_LIMIT", "Session (5h)"}, {"TIME_LIMIT", "MCP tools (month)"}} {
		for _, l := range limits {
			if l.Type == kind.typeName && l.Percentage != nil {
				snap.Windows = append(snap.Windows, engine.Window{Label: kind.label, Percent: *l.Percentage})
				break
			}
		}
	}
	if len(snap.Windows) == 0 {
		return engine.Snapshot{}, &engine.Unavailable{Reason: engine.ReasonNoPlanQuota}
	}
	engine.ClearRateLimit(gate)
	return snap, nil
}
