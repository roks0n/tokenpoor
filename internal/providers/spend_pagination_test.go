package providers_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

// Live capture 2026-08-04: cost_report buckets are per-day with
// has_more/next_page — a month spans multiple pages, all must be summed.
func TestAnthropicSpendFollowsPagination(t *testing.T) {
	now := time.Date(2026, 8, 4, 12, 0, 0, 0, time.UTC)
	var costHits atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/oauth/usage":
			_, _ = w.Write([]byte(anthropicUsageBody))
		case "/api/oauth/profile":
			_, _ = w.Write([]byte(anthropicProfileBody))
		case "/v1/organizations/cost_report":
			costHits.Add(1)
			if r.URL.Query().Get("page") == "tok-2" {
				_, _ = w.Write([]byte(`{"data":[{"results":[{"currency":"USD","amount":"2.00"}]}],"has_more":false,"next_page":null}`))
				return
			}
			_, _ = w.Write([]byte(`{"data":[{"results":[{"currency":"USD","amount":"1.50"}]}],"has_more":true,"next_page":"tok-2"}`))
		}
	}))
	defer server.Close()

	root := t.TempDir()
	writeClaudeCredentials(t, root, "sk-ant-oat-OK", now.Add(4*time.Hour))
	env := envWith(root, server.URL, func() time.Time { return now },
		map[string]string{"ANTHROPIC_ADMIN_KEY": "sk-ant-admin-TEST-paged"})

	snap, err := discoverOne(t, env).Fetch(context.Background())
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}
	if snap.Spend == nil || snap.Spend.Unavailable != nil {
		t.Fatalf("Spend = %+v, want available", snap.Spend)
	}
	if snap.Spend.MonthToDate.Amount != 3.50 {
		t.Errorf("MonthToDate = %v, want 3.50 (both pages summed)", snap.Spend.MonthToDate.Amount)
	}
	if costHits.Load() != 2 {
		t.Errorf("cost endpoint hit %d times, want 2 (one per page)", costHits.Load())
	}
}
