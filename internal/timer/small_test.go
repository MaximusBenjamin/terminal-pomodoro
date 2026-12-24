package timer

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/common"
)

// B41: a timer mirrored from a phone, in a 40x10 window: the app gives it 32x2
// and shows 4 lines of 34.
func TestB41MirroredTimerInASmallWindow(t *testing.T) {
	m, _ := started(25)
	m.state = Idle
	m.habits = []common.Habit{{ID: 7, Name: "Maths", Color: "#ff9e64"}}
	m.remote = &common.LiveState{Active: true, State: "paused", HabitID: 7, PlannedMinutes: 25,
		ElapsedBaseSeconds: 775, Source: "ios", UpdatedAt: time.Now()}
	m, _ = m.Update(tea.WindowSizeMsg{Width: 32, Height: 2})
	view := ansi.Strip(m.View())
	if !strings.Contains(view, "12:05 · Maths · ⟲ paused on ios") || lipgloss.Width(view) > 34 || lipgloss.Height(view) > 4 {
		t.Errorf("mirrored timer:\n%s", view)
	}
}
