// Ticket 07: the config file supplements Discovery without replacing it
// (ADR-0001) — ignore entries hide accounts, manual credential paths
// behave exactly like discovered ones.
package providers_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/roks0n/tokenpoor/internal/engine"
	"github.com/roks0n/tokenpoor/internal/providers"
)

func TestIgnoredAccountIsNotDiscovered(t *testing.T) {
	root := t.TempDir()
	writeOpencodeAuth(t, root, opencodeAuthBody)

	env := engine.Env{CredentialRoot: root, Ignore: []string{"opencode:default"}}
	if accounts := engine.Discover(env, providers.All()); len(accounts) != 0 {
		t.Fatalf("discovered %d accounts, want 0 (opencode:default is ignored)", len(accounts))
	}
}

func TestManualCredentialsPathBehavesLikeDiscovered(t *testing.T) {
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

	// The credential file lives somewhere Discovery would never look.
	vault := t.TempDir()
	writeClaudeCredentials(t, vault, "sk-ant-oat-VAULT", now.Add(4*time.Hour))
	manualPath := filepath.Join(vault, ".claude", ".credentials.json")

	env := engine.Env{
		CredentialRoot:   t.TempDir(), // empty: nothing auto-discoverable
		AnthropicBaseURL: server.URL,
		Now:              func() time.Time { return now },
		Getenv:           func(string) string { return "" },
		ExtraCredentials: map[string][]string{"anthropic": {manualPath}},
	}
	accounts := engine.Discover(env, providers.All())
	if len(accounts) != 1 {
		t.Fatalf("discovered %d accounts, want 1 manual", len(accounts))
	}
	if accounts[0].ID() == "anthropic:claude-subscription" {
		t.Errorf("manual account ID = %q, want it distinct from the default store's ID", accounts[0].ID())
	}
	snap, err := accounts[0].Fetch(context.Background())
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if snap.Plan != "Max 20x" || len(snap.Windows) != 3 {
		t.Errorf("manual account snapshot = plan %q, %d windows — want indistinguishable from discovered (Max 20x, 3)", snap.Plan, len(snap.Windows))
	}
}

func TestExtraPathDoesNotDuplicateDefaultStore(t *testing.T) {
	now := time.Date(2026, 8, 4, 12, 0, 0, 0, time.UTC)
	root := t.TempDir()
	writeClaudeCredentials(t, root, "sk-ant-oat-OK", now.Add(4*time.Hour))
	// Config lists the same path Discovery already scans.
	same := filepath.Join(root, ".claude", ".credentials.json")
	if _, err := os.Stat(same); err != nil {
		t.Fatal(err)
	}

	env := engine.Env{
		CredentialRoot:   root,
		Now:              func() time.Time { return now },
		ExtraCredentials: map[string][]string{"anthropic": {same}},
	}
	if accounts := engine.Discover(env, providers.All()); len(accounts) != 1 {
		t.Fatalf("discovered %d accounts, want 1 (same path must not duplicate)", len(accounts))
	}
}
