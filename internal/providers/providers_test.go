// Engine-seam tests: fixture credential files in a temp dir, fake HTTP
// servers for provider APIs, assertions on the Snapshots that come out.
// This harness is the prior art every later provider ticket reuses.
package providers_test

import (
	"context"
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

// Fixture accounts must not pick up a developer's real API keys.
func TestMain(m *testing.M) {
	for _, name := range []string{"OPENCODE_API_KEY", "OPENCODE_USAGE_KEY", "OPENCODE_GO_API_KEY"} {
		os.Unsetenv(name)
	}
	os.Exit(m.Run())
}

// Trimmed capture of GET /api/oauth/usage, observed 2026-08-04
// (docs/research/provider-endpoints.md).
const anthropicUsageBody = `{
  "five_hour": {"utilization": 2.0, "resets_at": "2026-08-05T00:59:59.317638+00:00"},
  "seven_day": {"utilization": 9.0, "resets_at": "2026-08-08T10:59:59.317659+00:00"},
  "limits": [
    {"kind": "session", "group": "session", "percent": 2, "severity": "normal", "resets_at": "2026-08-05T00:59:59.317638+00:00", "scope": null, "is_active": false},
    {"kind": "weekly_all", "group": "weekly", "percent": 9, "severity": "normal", "resets_at": "2026-08-08T10:59:59.317659+00:00", "scope": null, "is_active": true},
    {"kind": "weekly_scoped", "group": "weekly", "percent": 5, "severity": "normal", "resets_at": "2026-08-08T11:00:00.317961+00:00", "scope": {"model": {"id": null, "display_name": "Fable"}, "surface": null}, "is_active": false}
  ]
}`

const anthropicProfileBody = `{
  "account": {"uuid": "af71b066-0000-0000-0000-000000000000", "email": "dev@example.com", "has_claude_max": true, "has_claude_pro": false},
  "organization": {"rate_limit_tier": "default_claude_max_20x", "organization_type": "claude_max", "subscription_status": "active"}
}`

func writeClaudeCredentials(t *testing.T, root, accessToken string, expiresAt time.Time) {
	t.Helper()
	dir := filepath.Join(root, ".claude")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	body := fmt.Sprintf(`{"claudeAiOauth": {"accessToken": %q, "refreshToken": "sk-ant-ort-REDACTED", "expiresAt": %d, "scopes": ["user:profile"], "subscriptionType": "max", "rateLimitTier": "default_claude_max_5x"}}`,
		accessToken, expiresAt.UnixMilli())
	if err := os.WriteFile(filepath.Join(dir, ".credentials.json"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestAnthropicAccountSnapshotFromFixtures(t *testing.T) {
	now := time.Date(2026, 8, 4, 12, 0, 0, 0, time.UTC)

	var gotAuth, gotBeta string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotBeta = r.Header.Get("anthropic-beta")
		switch r.URL.Path {
		case "/api/oauth/usage":
			_, _ = w.Write([]byte(anthropicUsageBody))
		case "/api/oauth/profile":
			_, _ = w.Write([]byte(anthropicProfileBody))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	root := t.TempDir()
	writeClaudeCredentials(t, root, "sk-ant-oat-TESTTOKEN", now.Add(4*time.Hour))

	env := engine.Env{
		CredentialRoot:   root,
		AnthropicBaseURL: server.URL,
		Now:              func() time.Time { return now },
		Getenv:           func(string) string { return "" },
	}

	accounts := engine.Discover(env, providers.All())
	if len(accounts) != 1 {
		t.Fatalf("discovered %d accounts, want 1", len(accounts))
	}

	snap, err := accounts[0].Fetch(context.Background())
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}

	if gotAuth != "Bearer sk-ant-oat-TESTTOKEN" {
		t.Errorf("Authorization header = %q, want Bearer sk-ant-oat-TESTTOKEN", gotAuth)
	}
	if gotBeta == "" {
		t.Errorf("anthropic-beta header missing")
	}
	if snap.ProviderID != "anthropic" {
		t.Errorf("ProviderID = %q, want anthropic", snap.ProviderID)
	}
	if snap.AccountLabel != "dev@example.com" {
		t.Errorf("AccountLabel = %q, want dev@example.com", snap.AccountLabel)
	}
	// Plan comes from the live profile (authoritative), not the credential
	// file's stale rateLimitTier (research finding).
	if snap.Plan != "Max 20x" {
		t.Errorf("Plan = %q, want Max 20x", snap.Plan)
	}
	if !snap.FetchedAt.Equal(now) {
		t.Errorf("FetchedAt = %v, want %v", snap.FetchedAt, now)
	}

	if len(snap.Windows) != 3 {
		t.Fatalf("got %d windows, want 3: %+v", len(snap.Windows), snap.Windows)
	}
	wantWindows := []engine.Window{
		{Label: "Session", Percent: 2, ResetsAt: mustTime(t, "2026-08-05T00:59:59.317638+00:00"), Severity: "normal", Active: false},
		{Label: "Weekly (all models)", Percent: 9, ResetsAt: mustTime(t, "2026-08-08T10:59:59.317659+00:00"), Severity: "normal", Active: true},
		{Label: "Weekly (Fable)", Percent: 5, ResetsAt: mustTime(t, "2026-08-08T11:00:00.317961+00:00"), Severity: "normal", Active: false},
	}
	for i, want := range wantWindows {
		got := snap.Windows[i]
		if got.Label != want.Label || got.Percent != want.Percent || !got.ResetsAt.Equal(want.ResetsAt) || got.Severity != want.Severity || got.Active != want.Active {
			t.Errorf("window %d = %+v, want %+v", i, got, want)
		}
	}
}

func TestDiscoverFindsNothingInEmptyRoot(t *testing.T) {
	env := engine.Env{CredentialRoot: t.TempDir()}
	if accounts := engine.Discover(env, providers.All()); len(accounts) != 0 {
		t.Fatalf("discovered %d accounts in empty root, want 0", len(accounts))
	}
}

func mustTime(t *testing.T, s string) time.Time {
	t.Helper()
	ts, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		t.Fatal(err)
	}
	return ts
}
