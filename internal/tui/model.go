// Package tui renders Snapshots. It never touches HTTP or the
// filesystem — that is the Engine's side of the seam.
package tui

import (
	"context"
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/roks0n/tokenpoor/internal/engine"
)

const (
	quotaRefreshInterval = 10 * time.Second
	countdownTick        = time.Second
	barWidth             = 20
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
	env       engine.Env
	providers []engine.Provider
	results   map[string]fetchResult
	order     []string
	now       time.Time
	width     int
}

func New(env engine.Env, providers []engine.Provider) Model {
	return Model{
		env:       env,
		providers: providers,
		results:   map[string]fetchResult{},
		now:       env.NowFunc()(),
	}
}

func (m Model) Init() tea.Cmd {
	return tea.Batch(fetchCmd(m.env, m.providers), clockTick(), refreshTick())
}

// fetchCmd discovers accounts and fetches every snapshot off the UI
// goroutine. Rediscovery on each cycle is deliberate: it is how a newly
// refreshed token or credential file appears without restarting.
func fetchCmd(env engine.Env, provs []engine.Provider) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), quotaRefreshInterval)
		defer cancel()
		var results []fetchResult
		for _, acc := range engine.Discover(env, provs) {
			snap, err := acc.Fetch(ctx)
			results = append(results, fetchResult{id: acc.ID(), snap: snap, err: err})
		}
		return snapshotsMsg(results)
	}
}

func clockTick() tea.Cmd {
	return tea.Tick(countdownTick, func(t time.Time) tea.Msg { return clockTickMsg(t) })
}

func refreshTick() tea.Cmd {
	return tea.Tick(quotaRefreshInterval, func(t time.Time) tea.Msg { return refreshTickMsg(t) })
}

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.KeyMsg:
		switch msg.String() {
		case "q", "ctrl+c":
			return m, tea.Quit
		}
	case tea.WindowSizeMsg:
		m.width = msg.Width
	case clockTickMsg:
		m.now = m.env.NowFunc()()
		return m, clockTick()
	case refreshTickMsg:
		return m, tea.Batch(fetchCmd(m.env, m.providers), refreshTick())
	case snapshotsMsg:
		seen := map[string]bool{}
		var order []string
		for _, r := range msg {
			m.results[r.id] = r
			order = append(order, r.id)
			seen[r.id] = true
		}
		m.order = order
	}
	return m, nil
}

func (m Model) View() string {
	if len(m.order) == 0 {
		return dimStyle.Render("tokenpoor — discovering accounts…") + "\n"
	}
	var panels []string
	for _, id := range m.order {
		panels = append(panels, m.renderPanel(m.results[id]))
	}
	footer := dimStyle.Render("q quit")
	return strings.Join(panels, "\n") + "\n" + footer + "\n"
}

func (m Model) renderPanel(r fetchResult) string {
	if r.err != nil {
		title := titleStyle.Render(r.id)
		return panelStyle.Render(title + "\n" + fmt.Sprintf("fetch failed: %v", r.err))
	}
	s := r.snap
	title := titleStyle.Render(providerTitle(s.ProviderID) + " — " + s.Plan)
	if s.AccountLabel != "" {
		title += dimStyle.Render("  " + s.AccountLabel)
	}
	lines := []string{title}
	for _, w := range s.Windows {
		lines = append(lines, renderWindow(w, m.now))
	}
	return panelStyle.Render(strings.Join(lines, "\n"))
}

func renderWindow(w engine.Window, now time.Time) string {
	reset := Countdown(w.ResetsAt, now)
	if reset != "" {
		reset = "resets " + reset
	}
	return fmt.Sprintf("%-20s %s %3.0f%%  %s", w.Label, Bar(w.Percent, barWidth), w.Percent, dimStyle.Render(reset))
}

func providerTitle(id string) string {
	switch id {
	case "anthropic":
		return "Anthropic"
	}
	return id
}
