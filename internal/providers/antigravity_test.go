package providers_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/roks0n/tokenpoor/internal/engine"
	"github.com/roks0n/tokenpoor/internal/providers"
)

const antigravityUserStatusBody = `{
  "userStatus": {
    "name": "Dev User",
    "email": "dev@example.com",
    "userTier": {
      "id": "g1-ultra-tier",
      "name": "Google AI Ultra"
    },
    "planStatus": {
      "planInfo": {
        "planName": "Pro"
      }
    },
    "cascadeModelConfigData": {
      "clientModelConfigs": [
        {
          "label": "Gemini 3.1 Pro (High)",
          "modelOrAlias": {"model": "MODEL_GEMINI_3_1_PRO"},
          "quotaInfo": {"remainingFraction": 0.8, "resetTime": "2026-11-24T17:00:00Z"}
        },
        {
          "label": "Gemini 3.1 Pro (Low)",
          "modelOrAlias": {"model": "MODEL_GEMINI_3_1_PRO_LOW"},
          "quotaInfo": {"remainingFraction": 0.7, "resetTime": "2026-11-24T17:00:00Z"}
        },
        {
          "label": "Gemini 3 Flash",
          "modelOrAlias": {"model": "MODEL_GEMINI_3_FLASH"},
          "quotaInfo": {"remainingFraction": 1.0, "resetTime": "2026-11-24T17:00:00Z"}
        },
        {
          "label": "Claude Sonnet 4.6 (Thinking)",
          "modelOrAlias": {"model": "MODEL_CLAUDE_SONNET"},
          "quotaInfo": {"resetTime": "2026-11-24T16:30:00Z"}
        },
        {
          "label": "Autocomplete Internal",
          "modelOrAlias": {"model": "MODEL_INTERNAL"}
        }
      ]
    }
  }
}`

func writeAntigravityDir(t *testing.T, root string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(root, ".gemini", "antigravity"), 0o700); err != nil {
		t.Fatal(err)
	}
}

func TestAntigravityAccountSnapshotFromFixtures(t *testing.T) {
	now := time.Date(2026, 11, 24, 12, 0, 0, 0, time.UTC)

	var gotConnect, gotContentType, gotCSRF string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/exa.language_server_pb.LanguageServerService/GetUserStatus" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		gotConnect = r.Header.Get("Connect-Protocol-Version")
		gotContentType = r.Header.Get("Content-Type")
		gotCSRF = r.Header.Get("X-Codeium-Csrf-Token")
		_, _ = w.Write([]byte(antigravityUserStatusBody))
	}))
	defer server.Close()

	root := t.TempDir()
	writeAntigravityDir(t, root)

	env := engine.Env{
		CredentialRoot:     root,
		AntigravityBaseURL: server.URL,
		Now:                func() time.Time { return now },
		Getenv: func(k string) string {
			if k == "ANTIGRAVITY_CSRF_TOKEN" {
				return "test-csrf"
			}
			return ""
		},
	}

	account := discoverOne(t, env)
	if account.ID() != "antigravity:local" {
		t.Fatalf("ID = %q, want antigravity:local", account.ID())
	}
	snap, err := account.Fetch(context.Background())
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}

	if gotConnect != "1" || gotContentType != "application/json" || gotCSRF != "test-csrf" {
		t.Errorf("headers = connect:%q content-type:%q csrf:%q", gotConnect, gotContentType, gotCSRF)
	}
	if snap.ProviderID != "antigravity" {
		t.Errorf("ProviderID = %q, want antigravity", snap.ProviderID)
	}
	if snap.AccountLabel != "dev@example.com" {
		t.Errorf("AccountLabel = %q, want dev@example.com", snap.AccountLabel)
	}
	// userTier.name takes precedence over planStatus.planInfo.planName ("Pro").
	if snap.Plan != "Google AI Ultra" {
		t.Errorf("Plan = %q, want Google AI Ultra", snap.Plan)
	}
	if !snap.FetchedAt.Equal(now) {
		t.Errorf("FetchedAt = %v, want %v", snap.FetchedAt, now)
	}

	// (High) and (Low) deduplicate keeping highest usage (30%); proto3
	// omitted remainingFraction with resetTime renders as 100% exceeded;
	// entries without quotaInfo are skipped.
	wantWindows := []engine.Window{
		{Label: "Gemini 3.1 Pro", Percent: 30, ResetsAt: mustTime(t, "2026-11-24T17:00:00Z"), Severity: "normal"},
		{Label: "Gemini 3 Flash", Percent: 0, ResetsAt: mustTime(t, "2026-11-24T17:00:00Z"), Severity: "normal"},
		{Label: "Claude Sonnet 4.6", Percent: 100, ResetsAt: mustTime(t, "2026-11-24T16:30:00Z"), Severity: "exceeded"},
	}
	if len(snap.Windows) != len(wantWindows) {
		t.Fatalf("got %d windows, want %d: %+v", len(snap.Windows), len(wantWindows), snap.Windows)
	}
	for i, want := range wantWindows {
		got := snap.Windows[i]
		if got.Label != want.Label || got.Percent != want.Percent || !got.ResetsAt.Equal(want.ResetsAt) || got.Severity != want.Severity {
			t.Errorf("window %d = %+v, want %+v", i, got, want)
		}
	}
}

func TestAntigravityFallsBackToGetCommandModelConfigs(t *testing.T) {
	now := time.Date(2026, 11, 24, 12, 0, 0, 0, time.UTC)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/exa.language_server_pb.LanguageServerService/GetUserStatus":
			w.WriteHeader(http.StatusNotFound)
		case "/exa.language_server_pb.LanguageServerService/GetCommandModelConfigs":
			_, _ = w.Write([]byte(`{"clientModelConfigs":[
				{"label":"Gemini 3 Pro","quotaInfo":{"remainingFraction":0.5,"resetTime":"2026-11-24T18:00:00Z"}}
			]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".gemini", "antigravity-cli"), 0o700); err != nil {
		t.Fatal(err)
	}

	env := engine.Env{
		CredentialRoot:     root,
		AntigravityBaseURL: server.URL,
		Now:                func() time.Time { return now },
		Getenv:             func(string) string { return "" },
	}
	snap, err := discoverOne(t, env).Fetch(context.Background())
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if len(snap.Windows) != 1 || snap.Windows[0].Label != "Gemini 3 Pro" || snap.Windows[0].Percent != 50 {
		t.Fatalf("windows = %+v, want single Gemini 3 Pro at 50%%", snap.Windows)
	}
}

func TestAntigravityFallsBackToRetrieveUserQuotaSummary(t *testing.T) {
	now := time.Date(2026, 11, 24, 12, 0, 0, 0, time.UTC)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/exa.language_server_pb.LanguageServerService/GetUserStatus":
			_, _ = w.Write([]byte(`{"userStatus":{"email":"dev@example.com","userTier":{"name":"Google AI Pro"}}}`))
		case "/exa.language_server_pb.LanguageServerService/RetrieveUserQuotaSummary":
			_, _ = w.Write([]byte(`{"response":{"groups":[
				{"displayName":"Gemini Models","buckets":[
					{"bucketId":"gemini-5h","window":"5h","remainingFraction":0.6,"resetTime":"2026-11-24T15:00:00Z"},
					{"bucketId":"gemini-weekly","window":"weekly","remainingFraction":0.85,"resetTime":"2026-12-01T00:00:00Z"}
				]},
				{"displayName":"Claude and GPT models","buckets":[
					{"bucketId":"3p-5h","window":"5h","remainingFraction":0.9,"resetTime":"2026-11-24T15:00:00Z"}
				]}
			]}}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	root := t.TempDir()
	writeAntigravityDir(t, root)
	env := engine.Env{
		CredentialRoot:     root,
		AntigravityBaseURL: server.URL,
		Now:                func() time.Time { return now },
		Getenv:             func(string) string { return "" },
	}
	snap, err := discoverOne(t, env).Fetch(context.Background())
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if snap.Plan != "Google AI Pro" || snap.AccountLabel != "dev@example.com" {
		t.Errorf("header = plan %q label %q", snap.Plan, snap.AccountLabel)
	}
	want := []engine.Window{
		{Label: "Gemini (5h)", Percent: 40, ResetsAt: mustTime(t, "2026-11-24T15:00:00Z"), Severity: "normal"},
		{Label: "Gemini (weekly)", Percent: 15, ResetsAt: mustTime(t, "2026-12-01T00:00:00Z"), Severity: "normal"},
		{Label: "Claude/GPT (5h)", Percent: 10, ResetsAt: mustTime(t, "2026-11-24T15:00:00Z"), Severity: "normal"},
	}
	if len(snap.Windows) != len(want) {
		t.Fatalf("got %d windows, want %d: %+v", len(snap.Windows), len(want), snap.Windows)
	}
	for i := range want {
		if snap.Windows[i].Label != want[i].Label || snap.Windows[i].Percent != want[i].Percent || !snap.Windows[i].ResetsAt.Equal(want[i].ResetsAt) {
			t.Errorf("window %d = %+v, want %+v", i, snap.Windows[i], want[i])
		}
	}
}

func TestAntigravityHTTP401ReportsTokenExpired(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer server.Close()

	root := t.TempDir()
	writeAntigravityDir(t, root)
	env := engine.Env{
		CredentialRoot:     root,
		AntigravityBaseURL: server.URL,
		Getenv:             func(string) string { return "" },
	}

	_, err := discoverOne(t, env).Fetch(context.Background())
	var unavail *engine.Unavailable
	if !errors.As(err, &unavail) || unavail.Reason != engine.ReasonTokenExpired || unavail.CLI != "agy" {
		t.Fatalf("err = %v, want Unavailable token_expired via agy", err)
	}
}

func TestAntigravityRateLimitBackoff(t *testing.T) {
	now := time.Date(2026, 11, 24, 12, 0, 0, 0, time.UTC)
	var hits int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer server.Close()

	root := t.TempDir()
	writeAntigravityDir(t, root)
	env := engine.Env{
		CredentialRoot:     root,
		AntigravityBaseURL: server.URL,
		Now:                func() time.Time { return now },
		Getenv:             func(string) string { return "" },
	}

	_, err := discoverOne(t, env).Fetch(context.Background())
	var limited *engine.RateLimited
	if !errors.As(err, &limited) {
		t.Fatalf("first err = %v, want *engine.RateLimited", err)
	}
	// Second call during cooldown must not hit the server.
	now = now.Add(5 * time.Second)
	if _, err := discoverOne(t, env).Fetch(context.Background()); !errors.As(err, &limited) {
		t.Fatalf("cooldown err = %v, want *engine.RateLimited", err)
	}
	if hits != 1 {
		t.Errorf("server hits = %d, want 1", hits)
	}
}

func TestAntigravityIgnoreAndExtraCredentials(t *testing.T) {
	customDir := t.TempDir()
	env := engine.Env{
		CredentialRoot:   t.TempDir(),
		ExtraCredentials: map[string][]string{"antigravity": {customDir}},
		Getenv:           func(string) string { return "" },
	}
	if got := len(engine.Discover(env, providers.All())); got != 1 {
		t.Fatalf("discovered %d accounts with ExtraCredentials, want 1", got)
	}
	env.Ignore = []string{"antigravity:local"}
	if got := len(engine.Discover(env, providers.All())); got != 0 {
		t.Fatalf("discovered %d accounts when ignored, want 0", got)
	}
}
