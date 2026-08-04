package providers_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/roks0n/tokenpoor/internal/engine"
	"github.com/roks0n/tokenpoor/internal/providers"
)

// Mirrors the observed ~/.local/share/opencode/auth.json: provider ids as
// keys; the "openai" oauth entry duplicates the Codex ChatGPT login
// (docs/research/provider-endpoints.md).
const opencodeAuthBody = `{
  "opencode":    {"type": "api", "key": "sk-TESTZEN"},
  "opencode-go": {"type": "api", "key": "sk-TESTZEN"},
  "openai":      {"type": "oauth", "refresh": "rt.1.X", "access": "eyJ.X.X", "expires": 1786123705776, "accountId": "acc-123"}
}`

func writeOpencodeAuth(t *testing.T, root, body string) {
	t.Helper()
	dir := filepath.Join(root, ".local", "share", "opencode")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "auth.json"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestOpencodeProductsReportNoUsageAPI(t *testing.T) {
	now := time.Date(2026, 8, 4, 12, 0, 0, 0, time.UTC)
	root := t.TempDir()
	writeOpencodeAuth(t, root, opencodeAuthBody)

	env := engine.Env{CredentialRoot: root, Now: func() time.Time { return now }}
	snap, err := discoverOne(t, env).Fetch(context.Background())
	if err != nil {
		t.Fatalf("Fetch: %v (no-usage-API is a product state, not an error)", err)
	}
	if snap.ProviderID != "opencode" {
		t.Errorf("ProviderID = %q, want opencode", snap.ProviderID)
	}
	if len(snap.Products) != 2 {
		t.Fatalf("got %d products, want 2 (Zen, Go): %+v", len(snap.Products), snap.Products)
	}
	wantNames := []string{"Zen", "Go"}
	for i, p := range snap.Products {
		if p.Name != wantNames[i] {
			t.Errorf("product %d = %q, want %q", i, p.Name, wantNames[i])
		}
		if p.Unavailable == nil || p.Unavailable.Reason != engine.ReasonNoUsageAPI {
			t.Errorf("product %q Unavailable = %+v, want reason %q", p.Name, p.Unavailable, engine.ReasonNoUsageAPI)
		}
	}
}

func TestOpencodeStoreDoesNotCreateASecondOpenAIAccount(t *testing.T) {
	now := time.Date(2026, 8, 4, 12, 0, 0, 0, time.UTC)
	root := t.TempDir()
	writeOpencodeAuth(t, root, opencodeAuthBody)
	writeCodexAuth(t, root, fakeJWT(t, now.Add(4*time.Hour)), "acc-123")

	env := engine.Env{CredentialRoot: root, Now: func() time.Time { return now }}
	accounts := engine.Discover(env, providers.All())
	if len(accounts) != 2 {
		ids := make([]string, len(accounts))
		for i, a := range accounts {
			ids[i] = a.ID()
		}
		t.Fatalf("discovered %d accounts %v, want 2 (codex + opencode; the opencode store's openai entry must not add a panel)", len(accounts), ids)
	}
}

func TestOpencodeZenOnlyYieldsOneProduct(t *testing.T) {
	root := t.TempDir()
	writeOpencodeAuth(t, root, `{"opencode": {"type": "api", "key": "sk-TESTZEN"}}`)

	env := engine.Env{CredentialRoot: root}
	snap, err := discoverOne(t, env).Fetch(context.Background())
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if len(snap.Products) != 1 || snap.Products[0].Name != "Zen" {
		t.Fatalf("products = %+v, want just Zen", snap.Products)
	}
}
