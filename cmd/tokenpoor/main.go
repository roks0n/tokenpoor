package main

import (
	"fmt"
	"os"

	tea "github.com/charmbracelet/bubbletea"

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
	env := engine.Env{CredentialRoot: home}
	p := tea.NewProgram(tui.New(env, providers.All()), tea.WithAltScreen())
	if _, err := p.Run(); err != nil {
		fmt.Fprintln(os.Stderr, "tokenpoor:", err)
		os.Exit(1)
	}
}
