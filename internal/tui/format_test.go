package tui

import (
	"strings"
	"testing"
	"time"
)

func TestCountdown(t *testing.T) {
	now := time.Date(2026, 8, 4, 12, 0, 0, 0, time.UTC)
	cases := []struct {
		name  string
		until time.Time
		want  string
	}{
		{"days and hours", now.Add(6*24*time.Hour + 4*time.Hour + 2*time.Minute), "6d 04h"},
		{"hours and minutes", now.Add(2*time.Hour + 5*time.Minute), "2h 05m"},
		{"minutes and seconds", now.Add(4*time.Minute + 12*time.Second), "4m 12s"},
		{"under a minute", now.Add(42 * time.Second), "0m 42s"},
		{"already past", now.Add(-time.Second), "now"},
		{"zero time", time.Time{}, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := Countdown(c.until, now); got != c.want {
				t.Errorf("Countdown = %q, want %q", got, c.want)
			}
		})
	}
}

func TestEmptyStateListsScannedLocations(t *testing.T) {
	got := EmptyState([]string{"/home/x/.claude/.credentials.json", "/home/x/.codex/auth.json"})
	for _, want := range []string{"no LLM accounts found", "/home/x/.claude/.credentials.json", "/home/x/.codex/auth.json"} {
		if !strings.Contains(got, want) {
			t.Errorf("EmptyState missing %q in:\n%s", want, got)
		}
	}
}

func TestBar(t *testing.T) {
	cases := []struct {
		name    string
		percent float64
		width   int
		want    string
	}{
		{"empty", 0, 10, "[··········]"},
		{"partial rounds down to nearest cell", 42, 10, "[████······]"},
		{"full", 100, 10, "[██████████]"},
		{"over 100 clamps", 130, 10, "[██████████]"},
		{"negative clamps", -5, 10, "[··········]"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := Bar(c.percent, c.width); got != c.want {
				t.Errorf("Bar(%v, %d) = %q, want %q", c.percent, c.width, got, c.want)
			}
		})
	}
}
