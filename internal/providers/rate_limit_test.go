package providers_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/roks0n/tokenpoor/internal/engine"
	"github.com/roks0n/tokenpoor/internal/providers"
)

// A 429 on the usage endpoint must not turn into a retry storm: the
// origin goes into a cooldown, subsequent ticks are answered from the
// gate without touching the network, and the wait grows on repeated
// throttling. State lives in the engine registry, so rediscovering the
// account each cycle (as the TUI does) must not reset it.
func TestAnthropicRateLimitBackoff(t *testing.T) {
	now := time.Date(2026, 8, 4, 12, 0, 0, 0, time.UTC)

	var mu sync.Mutex
	var hits int
	usageStatus := http.StatusTooManyRequests
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/oauth/usage":
			mu.Lock()
			hits++
			status := usageStatus
			mu.Unlock()
			if status != http.StatusOK {
				w.WriteHeader(status)
				return
			}
			_, _ = w.Write([]byte(anthropicUsageBody))
		case "/api/oauth/profile":
			_, _ = w.Write([]byte(anthropicProfileBody))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	root := t.TempDir()
	writeClaudeCredentials(t, root, "sk-ant-oat-TESTTOKEN", now.Add(24*time.Hour))

	env := engine.Env{
		CredentialRoot:   root,
		AnthropicBaseURL: server.URL,
		Now:              func() time.Time { return now },
		Getenv:           func(string) string { return "" },
	}

	// fetch rediscovers, mirroring the TUI's per-cycle discovery.
	fetch := func() error {
		accounts := engine.Discover(env, providers.All())
		if len(accounts) != 1 {
			t.Fatalf("discovered %d accounts, want 1", len(accounts))
		}
		_, err := accounts[0].Fetch(context.Background())
		return err
	}
	hitCount := func() int {
		mu.Lock()
		defer mu.Unlock()
		return hits
	}

	// First tick: hits the endpoint, gets 429, opens a 30s cooldown.
	err := fetch()
	var limited *engine.RateLimited
	if !errors.As(err, &limited) {
		t.Fatalf("first fetch error = %v, want *engine.RateLimited", err)
	}
	if want := now.Add(30 * time.Second); !limited.RetryAt.Equal(want) {
		t.Errorf("RetryAt = %v, want %v", limited.RetryAt, want)
	}
	if hitCount() != 1 {
		t.Fatalf("server hits = %d after first tick, want 1", hitCount())
	}

	// Next tick, still inside the cooldown: answered from the gate, no
	// network call.
	now = now.Add(10 * time.Second)
	if err := fetch(); !errors.As(err, &limited) {
		t.Fatalf("in-cooldown fetch error = %v, want *engine.RateLimited", err)
	}
	if hitCount() != 1 {
		t.Fatalf("server hits = %d during cooldown, want 1 (no new call)", hitCount())
	}

	// Cooldown elapses: the endpoint is probed again, 429s again, and the
	// wait doubles to 60s.
	now = now.Add(21 * time.Second) // now = start + 31s, past the 30s until
	if err := fetch(); !errors.As(err, &limited) {
		t.Fatalf("post-cooldown fetch error = %v, want *engine.RateLimited", err)
	}
	if hitCount() != 2 {
		t.Fatalf("server hits = %d after cooldown, want 2", hitCount())
	}
	if want := now.Add(60 * time.Second); !limited.RetryAt.Equal(want) {
		t.Errorf("second RetryAt = %v, want %v (exponential)", limited.RetryAt, want)
	}

	// Endpoint recovers. Once past the 60s cooldown, the fetch succeeds
	// and the gate is cleared for next time.
	mu.Lock()
	usageStatus = http.StatusOK
	mu.Unlock()
	now = now.Add(61 * time.Second)
	if err := fetch(); err != nil {
		t.Fatalf("recovery fetch error = %v, want success", err)
	}
	if hitCount() != 3 {
		t.Fatalf("server hits = %d after recovery, want 3", hitCount())
	}
}

// A Retry-After header overrides the exponential default so we honour the
// server's own pacing.
func TestAnthropicRateLimitRespectsRetryAfter(t *testing.T) {
	now := time.Date(2026, 8, 4, 12, 0, 0, 0, time.UTC)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/oauth/usage" {
			w.Header().Set("Retry-After", strconv.Itoa(120))
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer server.Close()

	root := t.TempDir()
	writeClaudeCredentials(t, root, "sk-ant-oat-RETRYAFTER", now.Add(24*time.Hour))

	env := engine.Env{
		CredentialRoot:   root,
		AnthropicBaseURL: server.URL,
		Now:              func() time.Time { return now },
		Getenv:           func(string) string { return "" },
	}

	accounts := engine.Discover(env, providers.All())
	_, err := accounts[0].Fetch(context.Background())
	var limited *engine.RateLimited
	if !errors.As(err, &limited) {
		t.Fatalf("fetch error = %v, want *engine.RateLimited", err)
	}
	if want := now.Add(120 * time.Second); !limited.RetryAt.Equal(want) {
		t.Errorf("RetryAt = %v, want %v (from Retry-After)", limited.RetryAt, want)
	}
}
