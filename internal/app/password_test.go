package app

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/api"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/common"
)

// While the new password is typed, q, h and l are letters: nothing quits or
// changes tab.
func TestTypingAPasswordKeepsTheTab(t *testing.T) {
	newAccount(t)
	a, err := api.NewClient()
	if err != nil {
		t.Fatal(err)
	}
	var m tea.Model = sized(New(a), 80, 24)
	m = keys(m, "h") // Settings
	m = keys(m, "n")
	for _, key := range []string{"q", "h", "l", "1"} {
		next, cmd := send(m, key)
		m = next
		if cmd != nil {
			if _, quit := cmd().(tea.QuitMsg); quit {
				t.Fatalf("%q quits", key)
			}
		}
		am := m.(Model)
		if am.Tab() != common.SettingsTab || am.quitConfirm {
			t.Fatalf("%q left the form:\n%s", key, ansi.Strip(am.View()))
		}
	}
	if view := ansi.Strip(m.View()); !strings.Contains(view, "••••") {
		t.Errorf("not typed:\n%s", view)
	}
}
