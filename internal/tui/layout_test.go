package tui

import (
	"regexp"
	"testing"
	"time"

	"github.com/roks0n/tokenpoor/internal/engine"
)

var ansiRE = regexp.MustCompile(`\x1b\[[0-9;]*m`)

func stripANSI(s string) string { return ansiRE.ReplaceAllString(s, "") }

func sampleNow() time.Time { return time.Date(2026, 8, 4, 12, 0, 0, 0, time.UTC) }

func sampleWindow() engine.Window {
	return engine.Window{
		Label:    "Weekly (all models)",
		Percent:  100,
		ResetsAt: sampleNow().Add(3*24*time.Hour + 11*time.Hour),
		Severity: "exceeded",
	}
}

func TestPanelsPerRow(t *testing.T) {
	cases := []struct {
		width int
		want  int
	}{
		{0, 1},   // unknown size: stack
		{60, 1},  // narrow side pane
		{80, 1},  // classic terminal
		{140, 2}, // wide: side by side
		{210, 3}, // very wide
	}
	for _, c := range cases {
		if got := panelsPerRow(c.width); got != c.want {
			t.Errorf("panelsPerRow(%d) = %d, want %d", c.width, got, c.want)
		}
	}
}

func TestCompactModeKicksInWhenNarrow(t *testing.T) {
	if compactMode(80) {
		t.Error("compactMode(80) = true, want false")
	}
	if !compactMode(60) {
		t.Error("compactMode(60) = false, want true (bars must shrink, not wrap)")
	}
	if compactMode(0) {
		t.Error("compactMode(0) = true, want false (unknown size keeps full layout)")
	}
}

func TestWindowLineFitsNarrowTerminals(t *testing.T) {
	w := sampleWindow()
	if got := len([]rune(stripANSI(renderWindow(w, sampleNow(), true)))); got > 56 {
		t.Errorf("compact window line is %d cells, want <= 56 to fit a 60-col pane", got)
	}
}
