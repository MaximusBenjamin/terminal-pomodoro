package app

import (
	"strings"
	"testing"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/common"
)

// The line about the saved session goes with any key, also one that changes
// the tab and never reaches the timer.
func TestSavedLineGoesWithATabSwitch(t *testing.T) {
	a := newTestApp(t)
	a.send(common.PendingMsg{Saved: true, Sent: 1, Session: "Maths 25:00"})
	if !strings.Contains(a.m.View(), "Saved: Maths 25:00") {
		t.Fatalf("not said:\n%s", a.m.View())
	}
	a.key("l")
	a.key("h")
	if strings.Contains(a.m.View(), "Saved:") {
		t.Errorf("still said:\n%s", a.m.View())
	}
}
