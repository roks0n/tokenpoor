package tui

import (
	"testing"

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
