// Ticket 08: Discovery is stateless and re-runs each refresh cycle, so
// the dashboard heals itself — this test pins that recovery contract.
package providers_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/roks0n/tokenpoor/internal/engine"
	"github.com/roks0n/tokenpoor/internal/providers"
)

func TestExpiredTokenRecoversAfterOwningCLIRefreshesIt(t *testing.T) {
	now := time.Date(2026, 8, 4, 12, 0, 0, 0, time.UTC)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/oauth/usage":
			_, _ = w.Write([]byte(anthropicUsageBody))
		case "/api/oauth/profile":
			_, _ = w.Write([]byte(anthropicProfileBody))
		}
	}))
	defer server.Close()

	root := t.TempDir()
	env := engine.Env{CredentialRoot: root, AnthropicBaseURL: server.URL, Now: func() time.Time { return now }, Getenv: func(string) string { return "" }}

	// Cycle 1: the stored token is expired.
	writeClaudeCredentials(t, root, "sk-ant-oat-STALE", now.Add(-time.Hour))
	_, err := discoverOne(t, env).Fetch(context.Background())
	var unavail *engine.Unavailable
	if !errors.As(err, &unavail) || unavail.Reason != engine.ReasonTokenExpired {
		t.Fatalf("cycle 1: err = %v, want token_expired", err)
	}

	// The owning CLI refreshes its own credential file (tokenpoor never
	// does, ADR-0004). Cycle 2 rediscovers and recovers, same process.
	writeClaudeCredentials(t, root, "sk-ant-oat-FRESH", now.Add(4*time.Hour))
	snap, err := discoverOne(t, env).Fetch(context.Background())
	if err != nil {
		t.Fatalf("cycle 2: Fetch after CLI refresh: %v", err)
	}
	if snap.Plan != "Max 20x" {
		t.Errorf("cycle 2: Plan = %q, want Max 20x", snap.Plan)
	}
}

func TestNewCredentialFileAppearsOnNextDiscovery(t *testing.T) {
	now := time.Date(2026, 8, 4, 12, 0, 0, 0, time.UTC)
	root := t.TempDir()
	env := engine.Env{CredentialRoot: root, Now: func() time.Time { return now }}

	if got := len(engine.Discover(env, providers.All())); got != 0 {
		t.Fatalf("cycle 1: %d accounts, want 0", got)
	}
	writeCodexAuth(t, root, fakeJWT(t, now.Add(4*time.Hour)), "acc-123")
	if got := len(engine.Discover(env, providers.All())); got != 1 {
		t.Fatalf("cycle 2: %d accounts, want 1 (new credential file must appear)", got)
	}
}
