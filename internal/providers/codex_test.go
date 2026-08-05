package providers_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/roks0n/tokenpoor/internal/engine"
	"github.com/roks0n/tokenpoor/internal/providers"
)

// Trimmed live capture of GET /wham/usage, observed 2026-08-04
// (docs/research/provider-endpoints.md). reset_at is epoch seconds.
const codexUsageBody = `{
  "email": "dev@example.com",
  "plan_type": "plus",
  "rate_limit": {
    "allowed": false, "limit_reached": true,
    "primary_window": {"used_percent": 100, "limit_window_seconds": 604800, "reset_after_seconds": 299867, "reset_at": 1786175577},
    "secondary_window": null
  },
  "credits": {"has_credits": false, "balance": "0"}
}`

// fakeJWT builds an unsigned JWT whose payload carries only exp — the
// single claim the provider reads locally.
func fakeJWT(t *testing.T, exp time.Time) string {
	t.Helper()
	seg := func(v any) string {
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		return base64.RawURLEncoding.EncodeToString(b)
	}
	header := seg(map[string]string{"alg": "none"})
	payload := seg(map[string]int64{"exp": exp.Unix()})
	return header + "." + payload + ".sig"
}

func writeCodexAuth(t *testing.T, root, accessToken, accountID string) {
	t.Helper()
	dir := filepath.Join(root, ".codex")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	body := fmt.Sprintf(`{"auth_mode": "chatgpt", "OPENAI_API_KEY": null, "tokens": {"id_token": "x.y.z", "access_token": %q, "refresh_token": "rt.1.REDACTED", "account_id": %q}, "last_refresh": "2026-08-04T12:00:00Z"}`,
		accessToken, accountID)
	if err := os.WriteFile(filepath.Join(dir, "auth.json"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestCodexAccountSnapshotFromFixtures(t *testing.T) {
	now := time.Date(2026, 8, 4, 12, 0, 0, 0, time.UTC)

	var gotAuth, gotAccount string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/wham/usage" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		gotAuth = r.Header.Get("Authorization")
		gotAccount = r.Header.Get("chatgpt-account-id")
		_, _ = w.Write([]byte(codexUsageBody))
	}))
	defer server.Close()

	root := t.TempDir()
	token := fakeJWT(t, now.Add(4*time.Hour))
	writeCodexAuth(t, root, token, "acc-123")

	env := engine.Env{CredentialRoot: root, OpenAIBaseURL: server.URL, Now: func() time.Time { return now }, Getenv: func(string) string { return "" }}
	snap, err := discoverOne(t, env).Fetch(context.Background())
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}

	if gotAuth != "Bearer "+token {
		t.Errorf("Authorization = %q, want bearer of the auth.json access_token", gotAuth)
	}
	if gotAccount != "acc-123" {
		t.Errorf("chatgpt-account-id = %q, want acc-123", gotAccount)
	}
	if snap.ProviderID != "openai" {
		t.Errorf("ProviderID = %q, want openai", snap.ProviderID)
	}
	if snap.AccountLabel != "dev@example.com" {
		t.Errorf("AccountLabel = %q, want dev@example.com", snap.AccountLabel)
	}
	if snap.Plan != "Plus" {
		t.Errorf("Plan = %q, want Plus", snap.Plan)
	}
	if len(snap.Windows) != 1 {
		t.Fatalf("got %d windows, want 1: %+v", len(snap.Windows), snap.Windows)
	}
	w := snap.Windows[0]
	if w.Label != "Weekly" {
		t.Errorf("Label = %q, want Weekly (604800s window)", w.Label)
	}
	if w.Percent != 100 {
		t.Errorf("Percent = %v, want 100", w.Percent)
	}
	if !w.ResetsAt.Equal(time.Unix(1786175577, 0)) {
		t.Errorf("ResetsAt = %v, want %v", w.ResetsAt, time.Unix(1786175577, 0))
	}
	if w.Severity != "exceeded" {
		t.Errorf("Severity = %q, want exceeded (limit_reached)", w.Severity)
	}
}

func TestCodexExpiredJWTReportsUnavailable(t *testing.T) {
	now := time.Date(2026, 8, 4, 12, 0, 0, 0, time.UTC)
	root := t.TempDir()
	writeCodexAuth(t, root, fakeJWT(t, now.Add(-time.Hour)), "acc-123")

	env := engine.Env{CredentialRoot: root, OpenAIBaseURL: "http://127.0.0.1:0", Now: func() time.Time { return now }}
	_, err := discoverOne(t, env).Fetch(context.Background())

	var unavail *engine.Unavailable
	if !errors.As(err, &unavail) || unavail.Reason != engine.ReasonTokenExpired || unavail.CLI != "codex" {
		t.Fatalf("err = %v, want Unavailable token_expired via codex", err)
	}
}

func TestBothProvidersDiscoveredSideBySide(t *testing.T) {
	now := time.Date(2026, 8, 4, 12, 0, 0, 0, time.UTC)
	root := t.TempDir()
	writeClaudeCredentials(t, root, "sk-ant-oat-OK", now.Add(4*time.Hour))
	writeCodexAuth(t, root, fakeJWT(t, now.Add(4*time.Hour)), "acc-123")

	env := engine.Env{CredentialRoot: root, Now: func() time.Time { return now }}
	if got := len(engine.Discover(env, providers.All())); got != 2 {
		t.Fatalf("discovered %d accounts, want 2", got)
	}
}
