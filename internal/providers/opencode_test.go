package providers_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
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
  "opencode-go": {"type": "api", "key": "sk-TESTGO"},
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

const goUsage = `{"usage":{
  "rolling":{"status":"ok","percent":0,"resetsAt":"2026-09-01T04:30:00.000Z"},
  "weekly":{"status":"rate-limited","percent":100,"resetsAt":"2026-09-07T00:00:00.000Z"},
  "monthly":{"status":"ok","percent":38,"resetsAt":"2026-09-15T12:00:00.000Z"}
}}`

const exportHeader = "day,user_name,provider,cost_micro_cents,cost_usd\r\n"

func opencodeEnv(t *testing.T, auth string, handler http.HandlerFunc) engine.Env {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	root := t.TempDir()
	if auth != "" {
		writeOpencodeAuth(t, root, auth)
	}
	return engine.Env{CredentialRoot: root, OpenCodeBaseURL: server.URL, Getenv: func(string) string { return "" }}
}

func opencodeProducts(t *testing.T, env engine.Env, count int) []engine.Product {
	t.Helper()
	snap, err := discoverOne(t, env).Fetch(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if snap.ProviderID != "opencode" || len(snap.Products) != count {
		t.Fatalf("want OpenCode with %d products, got %+v", count, snap)
	}
	return snap.Products
}

func TestOpencodeUsageAndWorkspaceSpend(t *testing.T) {
	env := opencodeEnv(t, opencodeAuthBody, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("unexpected method %s", r.Method)
		}
		switch r.URL.RequestURI() {
		case "/inference/go/v1/usage":
			if r.Header.Get("Authorization") != "Bearer sk-TESTGO" {
				t.Error("wrong Go credential")
			}
			io.WriteString(w, goUsage)
		case "/console/api/v2/usage/export?range=90d":
			if r.Header.Get("Authorization") != "Bearer sk-TESTZEN" {
				t.Error("wrong Zen credential")
			}
			io.WriteString(w, exportHeader+
				"2026-08-31,\"Team, A\",opencode,125000000,1.25\r\n"+
				"2026-08-01,B,opencode,25000000,0.25\r\n"+
				"2026-08-01,B,opencode,0,0.00\r\n"+
				"2026-08-01,B,other,300000000,3.00\r\n"+
				"2026-07-31,B,opencode,400000000,4.00\r\n")
		default:
			t.Errorf("unexpected request %s", r.URL)
			w.WriteHeader(404)
		}
	})
	// September locally, still the 31st of August in UTC.
	now := mustTime(t, "2026-09-01T01:30:00+02:00")
	env.Now = func() time.Time { return now }
	products := opencodeProducts(t, env, 2)
	zen, goPlan := products[0], products[1]
	if zen.Name != "Zen" || zen.Spend == nil || zen.Spend.Unavailable != nil ||
		zen.Spend.MonthToDate != (engine.Money{Amount: 1.50, Currency: "USD"}) {
		t.Fatalf("Zen spend = %+v, want 1.50 USD", zen.Spend)
	}
	want := []engine.Window{
		{Label: "Session (5h)", Percent: 0, ResetsAt: mustTime(t, "2026-09-01T04:30:00Z"), Severity: "ok"},
		{Label: "Weekly", Percent: 100, ResetsAt: mustTime(t, "2026-09-07T00:00:00Z"), Severity: "rate-limited"},
		{Label: "Monthly", Percent: 38, ResetsAt: mustTime(t, "2026-09-15T12:00:00Z"), Severity: "ok"},
	}
	if goPlan.Name != "Go" || goPlan.Err != nil || len(goPlan.Windows) != len(want) {
		t.Fatalf("Go = %+v", goPlan)
	}
	for i, w := range goPlan.Windows {
		if w != want[i] {
			t.Errorf("window %d = %+v, want %+v", i, w, want[i])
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
	env := opencodeEnv(t, `{"opencode":{"type":"api","key":"sk-TESTZEN"}}`, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/console/api/v2/usage/export" || r.Header.Get("Authorization") != "Bearer oc_sk_read" {
			t.Error("expected only a workspace export with the dedicated key")
		}
		io.WriteString(w, exportHeader)
	})
	env.Getenv = func(name string) string {
		if name == "OPENCODE_USAGE_KEY" {
			return "oc_sk_read"
		}
		return ""
	}
	zen := opencodeProducts(t, env, 1)[0]
	if zen.Name != "Zen" || zen.Spend == nil || zen.Spend.Unavailable != nil || zen.Spend.MonthToDate != (engine.Money{Currency: "USD"}) {
		t.Fatalf("empty export should give zero USD: %+v", zen.Spend)
	}
}

func TestOpencodeExportPermissionDoesNotBlockGo(t *testing.T) {
	var exports atomic.Int64
	env := opencodeEnv(t, opencodeAuthBody, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/inference/go/v1/usage" {
			io.WriteString(w, goUsage)
			return
		}
		exports.Add(1)
		w.WriteHeader(http.StatusForbidden)
	})
	now := mustTime(t, "2026-08-31T23:00:00Z")
	env.Now = func() time.Time { return now }
	for range 2 {
		p := opencodeProducts(t, env, 2)
		s := p[0].Spend
		if s == nil || s.Unavailable == nil || s.Unavailable.Reason != engine.ReasonNoUsageRead || len(p[1].Windows) != 3 {
			t.Fatalf("expected permission error and live Go windows, got %+v", p)
		}
		now = now.Add(5 * time.Minute)
	}
	if exports.Load() != 1 {
		t.Errorf("denied export probed %d times", exports.Load())
	}
}

func TestOpencodeSharedKey(t *testing.T) {
	for _, tc := range []struct {
		name, auth, goKey, zenKey string
	}{
		{"environment only", "", "", ""},
		{"overrides saved keys", opencodeAuthBody, "", ""},
		{"separate Zen key", opencodeAuthBody, "", "zen"},
		{"separate Go key", opencodeAuthBody, "go", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := opencodeEnv(t, tc.auth, func(w http.ResponseWriter, r *http.Request) {
				var want string
				switch r.URL.Path {
				case "/inference/go/v1/usage":
					want = tc.goKey
					io.WriteString(w, goUsage)
				case "/console/api/v2/usage/export":
					want = tc.zenKey
					io.WriteString(w, exportHeader)
				default:
					t.Errorf("unexpected request %s", r.URL)
				}
				if want == "" {
					want = "shared"
				}
				if r.Header.Get("Authorization") != "Bearer "+want {
					t.Errorf("wrong key for %s", r.URL.Path)
				}
			})
			keys := map[string]string{
				"OPENCODE_API_KEY":    "shared",
				"OPENCODE_GO_API_KEY": tc.goKey,
				"OPENCODE_USAGE_KEY":  tc.zenKey,
			}
			env.Getenv = func(name string) string { return keys[name] }
			p := opencodeProducts(t, env, 2)
			if p[0].Spend == nil || p[0].Spend.Unavailable != nil || len(p[1].Windows) != 3 {
				t.Fatalf("expected Zen and Go: %+v", p)
			}
		})
	}
}

func TestOpencodeGoKeyFromEnvironment(t *testing.T) {
	env := opencodeEnv(t, `{}`, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer oc_sk_go" || r.URL.Path != "/inference/go/v1/usage" {
			t.Error("expected Go usage with the environment key")
		}
		io.WriteString(w, goUsage)
	})
	env.Getenv = func(name string) string {
		if name == "OPENCODE_GO_API_KEY" {
			return "oc_sk_go"
		}
		return ""
	}
	if p := opencodeProducts(t, env, 1)[0]; p.Name != "Go" || len(p.Windows) != 3 {
		t.Fatalf("expected Go only: %+v", p)
	}
}

func TestOpencodeGoBackoffDoesNotBlockZen(t *testing.T) {
	var goHits, exports atomic.Int64
	env := opencodeEnv(t, opencodeAuthBody, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/inference/go/v1/usage" {
			if goHits.Add(1) == 1 {
				w.Header().Set("Retry-After", "120")
				w.WriteHeader(http.StatusTooManyRequests)
				return
			}
			io.WriteString(w, goUsage)
			return
		}
		exports.Add(1)
		io.WriteString(w, exportHeader)
	})
	now := mustTime(t, "2026-08-31T23:00:00Z")
	env.Now = func() time.Time { return now }
	retry := now.Add(2 * time.Minute)
	for range 2 {
		p := opencodeProducts(t, env, 2)
		var limited *engine.RateLimited
		if !errors.As(p[1].Err, &limited) || !limited.RetryAt.Equal(retry) || p[0].Spend.Unavailable != nil {
			t.Fatalf("expected Go backoff and live Zen: %+v", p)
		}
		now = now.Add(time.Minute)
	}
	if goHits.Load() != 1 || exports.Load() != 2 {
		t.Fatalf("Go got %d calls, Zen %d", goHits.Load(), exports.Load())
	}
	if got := opencodeProducts(t, env, 2)[1]; got.Err != nil || len(got.Windows) != 3 {
		t.Fatalf("Go did not recover: %+v", got)
	}
}

func TestOpencodeGoOnlyFailures(t *testing.T) {
	for _, tc := range []struct {
		status int
		reason engine.Reason
	}{{401, engine.ReasonInvalidKey}, {403, engine.ReasonNoGoAccess}, {200, ""}} {
		t.Run(http.StatusText(tc.status), func(t *testing.T) {
			env := opencodeEnv(t, `{"opencode-go":{"type":"api","key":"sk-TESTGO"}}`, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				io.WriteString(w, `{"usage":{"rolling":{"resetsAt":"2026-09-01T04:30:00Z"}}}`)
			})
			p := opencodeProducts(t, env, 1)[0]
			if p.Name != "Go" || p.Err == nil || len(p.Windows) != 0 {
				t.Fatalf("expected unavailable Go, got %+v", p)
			}
			var denied *engine.Unavailable
			if tc.reason != "" && (!errors.As(p.Err, &denied) || denied.Reason != tc.reason) {
				t.Fatalf("Go error = %v, want %s", p.Err, tc.reason)
			}
		})
	}
}

func TestOpencodeSpendCacheAndMonthBoundary(t *testing.T) {
	var hits atomic.Int64
	env := opencodeEnv(t, `{"opencode":{"key":"sk-ZEN"}}`, func(w http.ResponseWriter, r *http.Request) {
		switch hits.Add(1) {
		case 1:
			io.WriteString(w, exportHeader+"2026-08-31,A,opencode,100000000,1.00\r\n")
		case 2:
			io.WriteString(w, exportHeader+"2026-08-31,A,opencode,invalid,1.00\r\n")
		case 3:
			if r.URL.Query().Get("range") != "7d" {
				t.Error("expected 7d export at the start of the month")
			}
			w.WriteHeader(503)
		default:
			io.WriteString(w, exportHeader+"2026-08-31,A,opencode,100000000,1.00\r\n")
		}
	})
	now := mustTime(t, "2026-08-31T23:58:50Z")
	env.Now = func() time.Time { return now }
	fetch := func() *engine.SpendStatus { return opencodeProducts(t, env, 1)[0].Spend }
	first := now
	fetch()
	now = now.Add(10 * time.Second)
	if s := fetch(); hits.Load() != 1 || s.MonthToDate.Amount != 1 {
		t.Fatalf("expected cached $1: %+v", s)
	}
	now = now.Add(50 * time.Second)
	if s := fetch(); s.MonthToDate.Amount != 1 || !s.StaleAsOf.Equal(first) {
		t.Fatalf("malformed export should preserve stale spend: %+v", s)
	}
	now = now.Add(10 * time.Second)
	if s := fetch(); s.Unavailable == nil || s.Unavailable.Reason != engine.ReasonSpendFetchFailed {
		t.Fatalf("failed September export should not show August spend: %+v", s)
	}
	now = now.Add(time.Minute)
	if s := fetch(); s.MonthToDate.Amount != 0 || !s.StaleAsOf.IsZero() || s.Unavailable != nil {
		t.Fatalf("expected no August spend in September: %+v", s)
	}
}
