package tui

import (
	"strings"
	"testing"
	"testing/synctest"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/roks0n/tokenpoor/internal/engine"
)

func TestRKeyForcesImmediateRefresh(t *testing.T) {
	m := New(engine.Env{CredentialRoot: t.TempDir()}, nil, Options{})
	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'r'}})
	if cmd == nil {
		t.Fatal("pressing r returned no command; want an immediate rescan+refetch")
	}
}

func TestQuotaRefreshSchedule(t *testing.T) {
	for _, tc := range []struct {
		opts Options
		want time.Duration
	}{
		{Options{}, time.Minute},
		{Options{QuotaInterval: 3 * time.Minute}, 3 * time.Minute},
	} {
		synctest.Test(t, func(t *testing.T) {
			m := New(engine.Env{}, nil, tc.opts)
			start := time.Now()
			_, cmd := m.Update(refreshTickMsg(start))
			for _, run := range cmd().(tea.BatchMsg) {
				if _, ok := run().(refreshTickMsg); ok {
					if elapsed := time.Since(start); elapsed != tc.want {
						t.Errorf("next refresh after %s, want %s", elapsed, tc.want)
					}
					return
				}
			}
			t.Fatal("no refresh scheduled")
		})
	}
}

func TestOpenCodePanelRefreshesProductsIndependently(t *testing.T) {
	now := sampleNow()
	m := New(engine.Env{Now: func() time.Time { return now }}, nil, Options{})
	render := func(spend float64, plan engine.Product) string {
		t.Helper()
		snap := engine.Snapshot{
			ProviderID: "opencode",
			Products: []engine.Product{
				{Name: "Zen", Spend: &engine.SpendStatus{MonthToDate: engine.Money{Amount: spend, Currency: "USD"}}},
				plan,
			},
		}
		updated, _ := m.Update(snapshotsMsg{{id: "opencode:default", snap: snap}})
		m = updated.(Model)
		return stripANSI(m.View())
	}
	live := engine.Product{Name: "Go", FetchedAt: now, Windows: []engine.Window{
		{Label: "Session (5h)", Percent: 30, ResetsAt: now.Add(time.Hour)},
	}}
	view := render(2.50, live)
	for _, text := range []string{"OpenCode", "Zen spend (month)", "2.50 USD", "Go", "Session (5h)", "30%", "resets 1h 00m"} {
		if !strings.Contains(view, text) {
			t.Errorf("missing %q:\n%s", text, view)
		}
	}
	view = render(3, engine.Product{Name: "Go", Err: &engine.RateLimited{RetryAt: now.Add(2 * time.Minute)}})
	for _, text := range []string{"3.00 USD", "30%", "as of 12:00", "rate limited"} {
		if !strings.Contains(view, text) {
			t.Errorf("missing %q during backoff:\n%s", text, view)
		}
	}
	view = render(4, engine.Product{Name: "Go", Err: &engine.Unavailable{Reason: engine.ReasonNoGoAccess}})
	if strings.Contains(view, "30%") || !strings.Contains(view, "no Go access") || !strings.Contains(view, "4.00 USD") {
		t.Fatalf("unexpected panel after Go access denial:\n%s", view)
	}
}
