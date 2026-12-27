package timer

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/api"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/common"
)

// A subject name wider than the window is cut: it takes one line, so the
// question and the keys are where they are with a short name.
func TestLongSubjectNameInANarrowWindow(t *testing.T) {
	face := func(name string, remote bool, width, height int) string {
		m := New(nil)
		m, _ = m.Update(tea.WindowSizeMsg{Width: width, Height: height})
		m.habit = common.Habit{ID: 1, Name: name, Color: "#ff9e64"}
		m.habits = []common.Habit{m.habit}
		if remote {
			m.remote = &common.LiveState{Active: true, State: "paused", HabitID: 1, PlannedMinutes: 25,
				Source: "ios", UpdatedAt: time.Now()}
		} else {
			m.waiting = []*api.Run{{Note: api.RunNote{Elapsed: 600, UpdatedAt: timeNow(),
				Parts: []api.RunPart{{HabitID: 1, Start: timeNow().Add(-10 * time.Minute)}}}}}
			m.offer()
		}
		return ansi.Strip(m.View())
	}
	// 40 characters, the most allowed.
	for _, name := range []string{"Advanced Algebraic Topology for Students", strings.Repeat("代数", 20)} {
		for _, remote := range []bool{false, true} {
			// What the app gives the timer in windows 32 to 80 wide.
			for width := 24; width <= 72; width++ {
				for height := 4; height <= 40; height++ {
					short, long := face("m", remote, width, height), face(name, remote, width, height)
					cut := lipgloss.Width(name) > width+2
					if lipgloss.Width(long) > width+2 || lipgloss.Height(long) != lipgloss.Height(short) ||
						strings.Contains(long, "discard") != strings.Contains(short, "discard") ||
						cut && !strings.Contains(long, "…") {
						t.Fatalf("%q, mirrored %v, %dx%d:\n%s\nwith a short name:\n%s", name, remote, width, height, long, short)
					}
				}
			}
		}
	}
}
