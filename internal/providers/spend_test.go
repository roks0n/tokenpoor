// Ticket 06: Spend via admin keys — classify by prefix, probe once,
// never assume, never retry-storm a rejected key.
package providers_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/roks0n/tokenpoor/internal/engine"
)

// Belief-based fixtures: shapes per official docs, not yet verified
// against a live admin key (docs/research/provider-endpoints.md).
const anthropicCostBody = `{"data":[
  {"starting_at":"2026-08-01T00:00:00Z","results":[{"currency":"USD","amount":"10.50"}]},
  {"starting_at":"2026-08-02T00:00:00Z","results":[{"currency":"USD","amount":"2.25"}]}
],"has_more":false}`

const openaiCostBody = `{"object":"page","data":[
  {"object":"bucket","results":[{"object":"organization.costs.result","amount":{"value":3.5,"currency":"usd"}}]},
  {"object":"bucket","results":[{"object":"organization.costs.result","amount":{"value":1.25,"currency":"usd"}}]}
],"has_more":false}`

func anthropicServerWithCosts(t *testing.T, costHits *atomic.Int64, costStatus int) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/oauth/usage":
			_, _ = w.Write([]byte(anthropicUsageBody))
		case "/api/oauth/profile":
			_, _ = w.Write([]byte(anthropicProfileBody))
		case "/v1/organizations/cost_report":
			costHits.Add(1)
			if r.Header.Get("x-api-key") == "" || r.Header.Get("anthropic-version") == "" {
				t.Error("cost_report called without x-api-key/anthropic-version headers")
			}
			if costStatus != http.StatusOK {
				w.WriteHeader(costStatus)
				return
			}
			_, _ = w.Write([]byte(anthropicCostBody))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
}

func envWith(root, base string, now func() time.Time, vars map[string]string) engine.Env {
	return engine.Env{
		CredentialRoot:   root,
		AnthropicBaseURL: base,
		Now:              now,
		Getenv:           func(k string) string { return vars[k] },
	}
}

func TestAnthropicSpendWithAdminKey(t *testing.T) {
	now := time.Date(2026, 8, 4, 12, 0, 0, 0, time.UTC)
	var hits atomic.Int64
	server := anthropicServerWithCosts(t, &hits, http.StatusOK)
	defer server.Close()

	root := t.TempDir()
	writeClaudeCredentials(t, root, "sk-ant-oat-OK", now.Add(4*time.Hour))
	env := envWith(root, server.URL, func() time.Time { return now },
		map[string]string{"ANTHROPIC_ADMIN_KEY": "sk-ant-admin-TEST-spend1"})

	snap, err := discoverOne(t, env).Fetch(context.Background())
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if snap.Spend == nil || snap.Spend.Unavailable != nil {
		t.Fatalf("Spend = %+v, want available", snap.Spend)
	}
	if snap.Spend.MonthToDate.Amount != 12.75 || snap.Spend.MonthToDate.Currency != "USD" {
		t.Errorf("MonthToDate = %+v, want 12.75 USD", snap.Spend.MonthToDate)
	}
}

func TestRegularAPIKeyNeverLightsUpSpend(t *testing.T) {
	now := time.Date(2026, 8, 4, 12, 0, 0, 0, time.UTC)
	var hits atomic.Int64
	server := anthropicServerWithCosts(t, &hits, http.StatusOK)
	defer server.Close()

	root := t.TempDir()
	writeClaudeCredentials(t, root, "sk-ant-oat-OK", now.Add(4*time.Hour))
	env := envWith(root, server.URL, func() time.Time { return now },
		map[string]string{"ANTHROPIC_API_KEY": "sk-ant-api03-REGULAR"})

	snap, err := discoverOne(t, env).Fetch(context.Background())
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if snap.Spend == nil || snap.Spend.Unavailable == nil || snap.Spend.Unavailable.Reason != engine.ReasonNoAdminKey {
		t.Fatalf("Spend = %+v, want unavailable no_admin_key (regular key must never be used)", snap.Spend)
	}
	if hits.Load() != 0 {
		t.Errorf("cost endpoint hit %d times with only a regular key, want 0", hits.Load())
	}
}

func TestRejectedKeyIsProbedExactlyOnce(t *testing.T) {
	now := time.Date(2026, 8, 4, 12, 0, 0, 0, time.UTC)
	var hits atomic.Int64
	server := anthropicServerWithCosts(t, &hits, http.StatusForbidden)
	defer server.Close()

	root := t.TempDir()
	writeClaudeCredentials(t, root, "sk-ant-oat-OK", now.Add(4*time.Hour))
	env := envWith(root, server.URL, func() time.Time { return now },
		map[string]string{"ANTHROPIC_ADMIN_KEY": "sk-ant-admin-TEST-rejected"})

	for cycle := 1; cycle <= 3; cycle++ {
		snap, err := discoverOne(t, env).Fetch(context.Background())
		if err != nil {
			t.Fatalf("cycle %d: %v", cycle, err)
		}
		if snap.Spend == nil || snap.Spend.Unavailable == nil || snap.Spend.Unavailable.Reason != engine.ReasonKeyNotAdmin {
			t.Fatalf("cycle %d: Spend = %+v, want key_not_admin", cycle, snap.Spend)
		}
	}
	if hits.Load() != 1 {
		t.Errorf("rejected key probed %d times, want exactly 1", hits.Load())
	}
}

func TestSpendRefetchHonours60sCadence(t *testing.T) {
	current := time.Date(2026, 8, 4, 12, 0, 0, 0, time.UTC)
	var hits atomic.Int64
	server := anthropicServerWithCosts(t, &hits, http.StatusOK)
	defer server.Close()

	root := t.TempDir()
	writeClaudeCredentials(t, root, "sk-ant-oat-OK", current.Add(24*time.Hour))
	env := envWith(root, server.URL, func() time.Time { return current },
		map[string]string{"ANTHROPIC_ADMIN_KEY": "sk-ant-admin-TEST-cadence"})

	fetch := func() {
		if _, err := discoverOne(t, env).Fetch(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	fetch()
	current = current.Add(10 * time.Second)
	fetch() // within 60s: cached
	if hits.Load() != 1 {
		t.Fatalf("cost endpoint hit %d times within 60s, want 1", hits.Load())
	}
	current = current.Add(61 * time.Second)
	fetch() // past 60s: refetched
	if hits.Load() != 2 {
		t.Fatalf("cost endpoint hit %d times after 71s, want 2", hits.Load())
	}
}

func TestOpenAISpendWithAdminKey(t *testing.T) {
	now := time.Date(2026, 8, 4, 12, 0, 0, 0, time.UTC)
	codexSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(codexUsageBody))
	}))
	defer codexSrv.Close()
	var hits atomic.Int64
	platformSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/organization/costs" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		hits.Add(1)
		_, _ = w.Write([]byte(openaiCostBody))
	}))
	defer platformSrv.Close()

	root := t.TempDir()
	writeCodexAuth(t, root, fakeJWT(t, now.Add(4*time.Hour)), "acc-123")
	env := engine.Env{
		CredentialRoot:        root,
		OpenAIBaseURL:         codexSrv.URL,
		OpenAIPlatformBaseURL: platformSrv.URL,
		Now:                   func() time.Time { return now },
		Getenv: func(k string) string {
			if k == "OPENAI_ADMIN_KEY" {
				return "sk-admin-TEST-spend2"
			}
			return ""
		},
	}
	snap, err := discoverOne(t, env).Fetch(context.Background())
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if snap.Spend == nil || snap.Spend.Unavailable != nil {
		t.Fatalf("Spend = %+v, want available", snap.Spend)
	}
	if snap.Spend.MonthToDate.Amount != 4.75 || snap.Spend.MonthToDate.Currency != "USD" {
		t.Errorf("MonthToDate = %+v, want 4.75 USD", snap.Spend.MonthToDate)
	}
}
