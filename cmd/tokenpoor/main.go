package main

import (
	"fmt"
	"os"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/roks0n/tokenpoor/internal/config"
	"github.com/roks0n/tokenpoor/internal/engine"
	"github.com/roks0n/tokenpoor/internal/providers"
	"github.com/roks0n/tokenpoor/internal/tui"
)

func main() {
	home, err := os.UserHomeDir()
	if err != nil {
		fmt.Fprintln(os.Stderr, "tokenpoor:", err)
		os.Exit(1)
	}
	cfgPath, err := config.DefaultPath()
	if err != nil {
		fmt.Fprintln(os.Stderr, "tokenpoor:", err)
		os.Exit(1)
	}
	cfg, err := config.Load(cfgPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, "tokenpoor:", err)
		os.Exit(1)
	}
	env := engine.Env{
		CredentialRoot:   home,
		Ignore:           cfg.Ignore,
		ExtraCredentials: cfg.ExtraCredentials(),
		BalanceRefresh:   cfg.BalanceInterval(),
	}
	opts := tui.Options{QuotaInterval: cfg.QuotaInterval()}
	p := tea.NewProgram(tui.New(env, providers.All(), opts), tea.WithAltScreen())
	if _, err := p.Run(); err != nil {
		fmt.Fprintln(os.Stderr, "tokenpoor:", err)
		os.Exit(1)
	}
}
