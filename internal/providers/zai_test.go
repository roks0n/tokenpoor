package providers_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/roks0n/tokenpoor/internal/engine"
	"github.com/roks0n/tokenpoor/internal/providers"
)

func TestZAIAccountSnapshotFromAPIKey(t *testing.T) {
	now := time.Date(2026, 8, 6, 12, 0, 0, 0, time.UTC)
	var auth string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth = r.Header.Get("Authorization")
		_, _ = w.Write([]byte(`{"data":{"limits":[
			{"type":"TOKENS_LIMIT","percentage":15},
			{"type":"TIME_LIMIT","percentage":25,"currentValue":1000,"usage":4000}]}}`))
	}))
	defer server.Close()

	env := engine.Env{
		CredentialRoot: t.TempDir(),
		ZAIBaseURL:     server.URL,
		Now:            func() time.Time { return now },
		Getenv: func(name string) string {
			if name == "ZAI_API_KEY" {
				return "zai-test-key"
			}
			return ""
		},
	}
	account := discoverOne(t, env)
	if account.ID() != "zai:api" {
		t.Fatalf("ID = %q, want zai:api", account.ID())
	}
	snap, err := account.Fetch(context.Background())
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if auth != "zai-test-key" {
		t.Errorf("Authorization = %q, want raw Coding Plan key", auth)
	}
	if snap.ProviderID != "zai" || len(snap.Windows) != 2 {
		t.Fatalf("snapshot = %+v", snap)
	}
	if snap.Windows[0].Label != "Session (5h)" || snap.Windows[0].Percent != 15 {
		t.Errorf("session window = %+v", snap.Windows[0])
	}
	if snap.Windows[1].Label != "MCP tools (month)" || snap.Windows[1].Percent != 25 {
		t.Errorf("MCP window = %+v", snap.Windows[1])
	}
}

func TestZAIDiscoveryNeedsAPIKey(t *testing.T) {
	env := engine.Env{CredentialRoot: t.TempDir(), Getenv: func(string) string { return "" }}
	if accounts := engine.Discover(env, providers.All()); len(accounts) != 0 {
		t.Fatalf("discovered %d accounts without a key", len(accounts))
	}
}
