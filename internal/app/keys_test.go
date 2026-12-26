package app

import (
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/common"
)

// While the Log asks about deleting, q, h and l neither quit nor leave it.
func TestLogDeleteQuestionKeepsItsKeys(t *testing.T) {
	m := studying(t)
	m.setTab(common.LogTab)
	asked := keys(m, "d")
	for _, key := range []string{"q", "h", "l"} {
		next, cmd := send(asked, key)
		if am := next.(Model); am.activeTab != common.LogTab || !am.log.IsConfirming() {
			t.Errorf("%s: tab %v, asking %v", key, am.activeTab, am.log.IsConfirming())
		}
		if cmd != nil {
			if _, quit := cmd().(tea.QuitMsg); quit {
				t.Errorf("%s quits", key)
			}
		}
	}
	// Once answered they work again.
	answered := keys(asked, "x")
	if got := keys(answered, "h").(Model).activeTab; got != common.HabitsTab {
		t.Errorf("h leads to %v", got)
	}
	if got := keys(answered, "l").(Model).activeTab; got != common.SettingsTab {
		t.Errorf("l leads to %v", got)
	}
	if _, cmd := send(answered, "q"); cmd == nil {
		t.Error("q does nothing")
	} else if _, quit := cmd().(tea.QuitMsg); !quit {
		t.Error("q does not quit")
	}
}
