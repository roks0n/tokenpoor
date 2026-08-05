// Package opencode reads opencode's credential store.
//
// TODO(upstream): both products report "no usage API available yet"
// because, as of 2026-08, opencode has no API-key-accessible usage or
// balance endpoint. The console's Go page (rolling/weekly/monthly
// usage) is fed by a cookie-authenticated SolidStart server function
// ("use server" + withActor reading LiteTable usage rows) — wrong
// credential (browser session, not the auth.json API key) and not a
// stable API (server-function RPC ids change per deploy). Scraping it
// would break ADR-0003/0004. Unblocks when opencode ships something
// like `GET /zen/go/v1/usage` authenticated by the API key (z.ai's
// /api/monitor/usage/quota/limit is the precedent); then implement
// Fetch here and delete this note. Details:
// docs/research/provider-endpoints.md.
package opencode

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"

	"github.com/roks0n/tokenpoor/internal/engine"
)

type Provider struct{}

func authPath(env engine.Env) string {
	return filepath.Join(env.CredentialRoot, ".local", "share", "opencode", "auth.json")
}

func (Provider) Locations(env engine.Env) []string {
	return []string{authPath(env)}
}

// entry is one provider record in auth.json (keyed by provider id).
type entry struct {
	Type string `json:"type"`
	Key  string `json:"key"`
}

func (Provider) Discover(env engine.Env) []engine.Account {
	defaultPath := authPath(env)
	var accounts []engine.Account
	for _, path := range engine.CredentialPaths(env, "opencode", defaultPath) {
		id := "opencode:default"
		if path != defaultPath {
			id = "opencode:" + path
		}
		if acc := discoverOne(env, path, id); acc != nil {
			accounts = append(accounts, acc)
		}
	}
	return accounts
}

func discoverOne(env engine.Env, path, id string) engine.Account {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var entries map[string]entry
	if err := json.Unmarshal(raw, &entries); err != nil {
		return nil
	}
	// Only opencode's own products become products of this account. Other
	// entries (e.g. the duplicated ChatGPT OAuth login) are ignored: their
	// owning provider's store is the source of truth, and duplicating
	// them here would render the same account twice.
	var products []engine.Product
	if e, ok := entries["opencode"]; ok && e.Key != "" {
		products = append(products, product("Zen"))
	}
	if e, ok := entries["opencode-go"]; ok && e.Key != "" {
		products = append(products, product("Go"))
	}
	if len(products) == 0 {
		return nil
	}
	return &account{env: env, id: id, products: products}
}

func product(name string) engine.Product {
	return engine.Product{
		Name:        name,
		Unavailable: &engine.Unavailable{Reason: engine.ReasonNoUsageAPI},
	}
}

type account struct {
	env      engine.Env
	id       string
	products []engine.Product
}

func (a *account) ID() string { return a.id }

func (a *account) Fetch(ctx context.Context) (engine.Snapshot, error) {
	// No endpoint to call yet: the snapshot's truth is the product list.
	return engine.Snapshot{
		ProviderID: "opencode",
		Products:   a.products,
		FetchedAt:  a.env.NowFunc()(),
	}, nil
}
