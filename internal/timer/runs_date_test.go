package timer

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/api"
)

// The question about a run tpom was closed during names its study day when
// that is not today, and still fits a window 40 wide.
func TestRecoveryQuestionNamesTheDay(t *testing.T) {
	old := timeNow
	t.Cleanup(func() { timeNow = old })
	on := func(year int, month time.Month, day, hour, min int) time.Time {
		return time.Date(year, month, day, hour, min, 0, 0, time.Local)
	}
	afternoon := on(2026, 12, 17, 15, 0)
	for _, tt := range []struct {
		now, until time.Time
		said       string
	}{
		{afternoon, on(2026, 12, 17, 10, 43), "10:43"},
		{afternoon, on(2026, 12, 16, 10, 43), "10:43 on 16 December"},
		{afternoon, on(2026, 12, 8, 10, 43), "10:43 on 8 December"},
		{afternoon, on(2025, 12, 17, 10, 43), "10:43 on 17 December 2025"},
		{afternoon, on(2026, 12, 17, 0, 30), "00:30 on 16 December"},
		{on(2026, 12, 17, 1, 30), on(2026, 12, 16, 23, 0), "23:00"},
	} {
		timeNow = func() time.Time { return tt.now }
		want := "tpom was closed during this session (until " + tt.said + "). Save it?"
		// The heights a window 40 wide gives the timer, short to tall.
		for height := 18; height <= 60; height++ {
			m := New(nil)
			m, _ = m.Update(tea.WindowSizeMsg{Width: 32, Height: height})
			m.waiting = []*api.Run{{Note: api.RunNote{Elapsed: 600, UpdatedAt: tt.until,
				Parts: []api.RunPart{{HabitID: 1, Start: tt.until.Add(-10 * time.Minute)}}}}}
			m.offer()
			if m.lastErr != want {
				t.Fatalf("asked %q, want %q", m.lastErr, want)
			}
			view := ansi.Strip(m.View())
			if got := strings.Join(strings.Fields(view), " "); !strings.Contains(got, want) || lipgloss.Width(view) > 34 {
				t.Errorf("window of 40, height %d, want %q whole:\n%s", height, want, view)
				break
			}
		}
	}
}
