// Ticket 03: every way a panel can lack live data must be a typed,
// truthful state — never a crash, never a lie.
package providers_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/roks0n/tokenpoor/internal/engine"
	"github.com/roks0n/tokenpoor/internal/providers"
)

func discoverOne(t *testing.T, env engine.Env) engine.Account {
	t.Helper()
	accounts := engine.Discover(env, providers.All())
	if len(accounts) != 1 {
		t.Fatalf("discovered %d accounts, want 1", len(accounts))
	}
	return accounts[0]
}

func TestExpiredTokenOnDiskReportsUnavailable(t *testing.T) {
	now := time.Date(2026, 8, 4, 12, 0, 0, 0, time.UTC)
	root := t.TempDir()
	writeClaudeCredentials(t, root, "sk-ant-oat-STALE", now.Add(-time.Hour))

	env := engine.Env{CredentialRoot: root, AnthropicBaseURL: "http://127.0.0.1:0", Now: func() time.Time { return now }}
	_, err := discoverOne(t, env).Fetch(context.Background())

	var unavail *engine.Unavailable
	if !errors.As(err, &unavail) {
		t.Fatalf("err = %v, want *engine.Unavailable", err)
	}
	if unavail.Reason != engine.ReasonTokenExpired {
		t.Errorf("Reason = %q, want %q", unavail.Reason, engine.ReasonTokenExpired)
	}
	if unavail.CLI != "claude" {
		t.Errorf("CLI = %q, want claude (the owning CLI to re-auth with)", unavail.CLI)
	}
}

func TestHTTP401ReportsTokenExpired(t *testing.T) {
	now := time.Date(2026, 8, 4, 12, 0, 0, 0, time.UTC)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"type":"error","error":{"type":"authentication_error"}}`))
	}))
	defer server.Close()

	root := t.TempDir()
	writeClaudeCredentials(t, root, "sk-ant-oat-REVOKED", now.Add(4*time.Hour))
	env := engine.Env{CredentialRoot: root, AnthropicBaseURL: server.URL, Now: func() time.Time { return now }}

	_, err := discoverOne(t, env).Fetch(context.Background())
	var unavail *engine.Unavailable
	if !errors.As(err, &unavail) || unavail.Reason != engine.ReasonTokenExpired {
		t.Fatalf("err = %v, want Unavailable token_expired", err)
	}
}

func TestServerErrorIsAnErrorNotACrash(t *testing.T) {
	now := time.Date(2026, 8, 4, 12, 0, 0, 0, time.UTC)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer server.Close()

	root := t.TempDir()
	writeClaudeCredentials(t, root, "sk-ant-oat-OK", now.Add(4*time.Hour))
	env := engine.Env{CredentialRoot: root, AnthropicBaseURL: server.URL, Now: func() time.Time { return now }}

	if _, err := discoverOne(t, env).Fetch(context.Background()); err == nil {
		t.Fatal("Fetch returned nil error on HTTP 500")
	}
}

func TestMalformedResponseIsAnErrorNotACrash(t *testing.T) {
	now := time.Date(2026, 8, 4, 12, 0, 0, 0, time.UTC)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`<html>not json`))
	}))
	defer server.Close()

	root := t.TempDir()
	writeClaudeCredentials(t, root, "sk-ant-oat-OK", now.Add(4*time.Hour))
	env := engine.Env{CredentialRoot: root, AnthropicBaseURL: server.URL, Now: func() time.Time { return now }}

	if _, err := discoverOne(t, env).Fetch(context.Background()); err == nil {
		t.Fatal("Fetch returned nil error on malformed body")
	}
}

func TestScannedLocationsListsCredentialStores(t *testing.T) {
	root := t.TempDir()
	env := engine.Env{CredentialRoot: root}
	locations := engine.ScannedLocations(env, providers.All())
	want := filepath.Join(root, ".claude", ".credentials.json")
	found := false
	for _, l := range locations {
		if l == want {
			found = true
		}
	}
	if !found {
		t.Fatalf("ScannedLocations = %v, want to include %s", locations, want)
	}
}
