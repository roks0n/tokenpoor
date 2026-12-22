// Package tui renders Snapshots. It never touches HTTP or the
// filesystem — that is the Engine's side of the seam.
package tui

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/roks0n/tokenpoor/internal/config"
	"github.com/roks0n/tokenpoor/internal/engine"
)

const (
	fetchTimeout  = 10 * time.Second
	countdownTick = time.Second
	barWidth      = 20
)

var (
	panelStyle = lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(lipgloss.Color("240")).
			Padding(0, 1)
	titleStyle = lipgloss.NewStyle().Bold(true)
	dimStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("245"))
)

type fetchResult struct {
	id   string
	snap engine.Snapshot
	err  error
}

type snapshotsMsg []fetchResult

type clockTickMsg time.Time

type refreshTickMsg time.Time

type Model struct {
	env           engine.Env
	providers     []engine.Provider
	quotaInterval time.Duration
	// snaps holds the last good Snapshot per account; errs the current
	// fetch failure, if any. Both can be set at once: stale data plus
	// the reason it is stale.
	snaps     map[string]engine.Snapshot
	errs      map[string]error
	order     []string
	fetched   bool
	locations []string
	now       time.Time
	width     int
}

// Options carries config-derived overrides; zero values mean defaults.
type Options struct {
	QuotaInterval time.Duration
}

func New(env engine.Env, providers []engine.Provider, opts Options) Model {
	quota := opts.QuotaInterval
	if quota == 0 {
		quota = config.DefaultQuotaInterval
	}
	return Model{
		env:           env,
		providers:     providers,
		quotaInterval: quota,
		snaps:         map[string]engine.Snapshot{},
		errs:          map[string]error{},
		locations:     engine.ScannedLocations(env, providers),
		now:           env.NowFunc()(),
	}
}

func (m Model) Init() tea.Cmd {
	return tea.Batch(fetchCmd(m.env, m.providers, m.quotaInterval), clockTick(), refreshTick(m.quotaInterval))
}

// fetchCmd discovers accounts and fetches every snapshot off the UI
// goroutine. Rediscovery on each cycle is deliberate: it is how a newly
// refreshed token or credential file appears without restarting.
func fetchCmd(env engine.Env, provs []engine.Provider, interval time.Duration) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), min(interval, fetchTimeout))
		defer cancel()
		accounts := engine.Discover(env, provs)
		// One goroutine per account: a slow provider must never delay
		// the others (spec, Implementation Decisions).
		results := make([]fetchResult, len(accounts))
		var wg sync.WaitGroup
		for i, acc := range accounts {
			wg.Add(1)
			go func() {
				defer wg.Done()
				snap, err := acc.Fetch(ctx)
				results[i] = fetchResult{id: acc.ID(), snap: snap, err: err}
			}()
		}
		wg.Wait()
		return snapshotsMsg(results)
	}
}

func clockTick() tea.Cmd {
	return tea.Tick(countdownTick, func(t time.Time) tea.Msg { return clockTickMsg(t) })
}

func refreshTick(interval time.Duration) tea.Cmd {
	return tea.Tick(interval, func(t time.Time) tea.Msg { return refreshTickMsg(t) })
}

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.KeyMsg:
		switch msg.String() {
		case "q", "ctrl+c":
			return m, tea.Quit
		case "r":
			// Force everything now: rescan (fetchCmd rediscovers) + refetch.
			return m, fetchCmd(m.env, m.providers, m.quotaInterval)
		}
	case tea.WindowSizeMsg:
		m.width = msg.Width
	case clockTickMsg:
		m.now = m.env.NowFunc()()
		return m, clockTick()
	case refreshTickMsg:
		return m, tea.Batch(fetchCmd(m.env, m.providers, m.quotaInterval), refreshTick(m.quotaInterval))
	case snapshotsMsg:
		m.fetched = true
		var order []string
		for _, r := range msg {
			order = append(order, r.id)
			if r.err == nil {
				keepStaleWindows(r.snap.Products, m.snaps[r.id].Products)
				m.snaps[r.id] = r.snap
				delete(m.errs, r.id)
			} else {
				m.errs[r.id] = r.err
			}
		}
		m.order = order
	}
	return m, nil
}

// A transient error on one product must not freeze its siblings. Drop old
// windows on an explicit access denial, or when the product disappears.
func keepStaleWindows(current, previous []engine.Product) {
	for i, p := range current {
		var unavailable *engine.Unavailable
		if p.Err == nil || errors.As(p.Err, &unavailable) {
			continue
		}
		for _, old := range previous {
			if old.Name == p.Name && len(old.Windows) > 0 {
				current[i].Windows = old.Windows
				current[i].FetchedAt = old.FetchedAt
				break
			}
		}
	}
}

func (m Model) View() string {
	if !m.fetched {
		return dimStyle.Render("tokenpoor — discovering accounts…") + "\n"
	}
	if len(m.order) == 0 {
		return panelStyle.Render(EmptyState(m.locations)) + "\n"
	}
	var panels []string
	for _, id := range m.order {
		panels = append(panels, m.renderPanel(id))
	}
	per := panelsPerRow(m.width)
	var rows []string
	for start := 0; start < len(panels); start += per {
		end := min(start+per, len(panels))
		rows = append(rows, lipgloss.JoinHorizontal(lipgloss.Top, panels[start:end]...))
	}
	footer := dimStyle.Render("r refresh · q quit")
	return strings.Join(rows, "\n") + "\n" + footer + "\n"
}

func (m Model) renderPanel(id string) string {
	snap, hasSnap := m.snaps[id]
	err := m.errs[id]

	if !hasSnap {
		// No data ever fetched for this account: the error is the panel.
		return panelStyle.Render(titleStyle.Render(id) + "\n" + errLine(err))
	}

	heading := providerTitle(snap.ProviderID)
	if snap.Plan != "" {
		heading += " — " + snap.Plan
	}
	title := titleStyle.Render(heading)
	if snap.AccountLabel != "" {
		title += dimStyle.Render("  " + snap.AccountLabel)
	}
	compact := compactMode(m.width)
	lines := []string{title}
	for _, w := range snap.Windows {
		lines = append(lines, renderWindow(w, m.now, compact))
	}
	for _, p := range snap.Products {
		lines = append(lines, renderProduct(p, m.now, compact))
	}
	if s := snap.Spend; s != nil {
		lines = append(lines, renderSpend("API spend (month)", s))
	}
	if err != nil {
		// Stale but honest: keep showing the last good data, labelled
		// with when it was fetched and why it stopped updating.
		lines = append(lines, dimStyle.Render("as of "+snap.FetchedAt.Format("15:04")+" — "+errLine(err)))
	}
	return panelStyle.Render(strings.Join(lines, "\n"))
}

// errLine renders typed unavailability as its own message and anything
// else as a plain fetch failure.
func errLine(err error) string {
	var unavail *engine.Unavailable
	if errors.As(err, &unavail) {
		return unavail.Error()
	}
	var limited *engine.RateLimited
	if errors.As(err, &limited) {
		return limited.Error()
	}
	return fmt.Sprintf("fetch failed: %v", err)
}

func renderSpend(label string, s *engine.SpendStatus) string {
	if s.Unavailable != nil {
		return fmt.Sprintf("%-20s %s", label, dimStyle.Render("unavailable — "+s.Unavailable.Error()))
	}
	line := fmt.Sprintf("%-20s %.2f %s", label, s.MonthToDate.Amount, s.MonthToDate.Currency)
	if !s.StaleAsOf.IsZero() {
		line += dimStyle.Render("  as of " + s.StaleAsOf.Format("15:04") + " — refresh failed")
	}
	return line
}

func renderProduct(p engine.Product, now time.Time, compact bool) string {
	if p.Spend != nil {
		return renderSpend(p.Name+" spend (month)", p.Spend)
	}
	if p.Err != nil && len(p.Windows) == 0 {
		return fmt.Sprintf("%-20s %s", p.Name, dimStyle.Render(errLine(p.Err)))
	}
	lines := []string{p.Name}
	for _, w := range p.Windows {
		lines = append(lines, renderWindow(w, now, compact))
	}
	if p.Err != nil {
		lines = append(lines, dimStyle.Render("as of "+p.FetchedAt.Format("15:04")+" — "+errLine(p.Err)))
	}
	return strings.Join(lines, "\n")
}

func renderWindow(w engine.Window, now time.Time, compact bool) string {
	reset := Countdown(w.ResetsAt, now)
	if reset != "" {
		reset = "resets " + reset
	}
	if compact {
		return fmt.Sprintf("%-12.12s %s %3.0f%% %s", w.Label, Bar(w.Percent, 10), w.Percent, dimStyle.Render(reset))
	}
	return fmt.Sprintf("%-20s %s %3.0f%%  %s", w.Label, Bar(w.Percent, barWidth), w.Percent, dimStyle.Render(reset))
}

// panelsPerRow: side-by-side panels only when the terminal is wide
// enough for whole panels (~70 cells each); otherwise stack.
func panelsPerRow(width int) int {
	n := width / 70
	if n < 1 {
		return 1
	}
	return n
}

// compactMode shrinks labels and bars instead of letting narrow
// terminals wrap lines into garbage. Unknown width keeps full layout.
func compactMode(width int) bool {
	return width > 0 && width < 70
}

func providerTitle(id string) string {
	switch id {
	case "anthropic":
		return "Anthropic"
	case "antigravity":
		return "Antigravity"
	case "openai":
		return "OpenAI"
	case "opencode":
		return "OpenCode"
	case "zai":
		return "Z.AI"
	}
	return id
}
