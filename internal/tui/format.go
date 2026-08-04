package tui

import (
	"fmt"
	"strings"
	"time"
)

// Countdown renders the time until a reset in the two most significant
// units, zai-usage-resets style. Past deadlines render as "now"; zero
// times (no reset reported) render empty.
func Countdown(until, now time.Time) string {
	if until.IsZero() {
		return ""
	}
	d := until.Sub(now)
	if d <= 0 {
		return "now"
	}
	switch {
	case d >= 24*time.Hour:
		days := int(d / (24 * time.Hour))
		hours := int(d % (24 * time.Hour) / time.Hour)
		return fmt.Sprintf("%dd %02dh", days, hours)
	case d >= time.Hour:
		hours := int(d / time.Hour)
		mins := int(d % time.Hour / time.Minute)
		return fmt.Sprintf("%dh %02dm", hours, mins)
	default:
		mins := int(d / time.Minute)
		secs := int(d % time.Minute / time.Second)
		return fmt.Sprintf("%dm %02ds", mins, secs)
	}
}

// EmptyState explains exactly what Discovery looked for, so a first run
// that finds nothing is self-diagnosing.
func EmptyState(locations []string) string {
	var b strings.Builder
	b.WriteString("no LLM accounts found\n\nDiscovery scanned:\n")
	for _, l := range locations {
		b.WriteString("  · " + l + "\n")
	}
	b.WriteString("\nlog in with a supported CLI (claude, codex, opencode) and tokenpoor will pick it up")
	return b.String()
}

// Bar renders a fixed-width usage bar for a 0-100 percentage.
func Bar(percent float64, width int) string {
	if percent < 0 {
		percent = 0
	}
	if percent > 100 {
		percent = 100
	}
	filled := int(percent / 100 * float64(width))
	return "[" + strings.Repeat("█", filled) + strings.Repeat("·", width-filled) + "]"
}
