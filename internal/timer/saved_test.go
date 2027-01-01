package timer

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/api"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/common"
)

// saveRun runs for d, stops and saves, and hands over the answer to the save.
func saveRun(c *clockedTimer, d time.Duration) tea.Cmd {
	c.keys(" ").tick(secs(d)).keys("s")
	m, cmd := c.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("y")})
	c.Model, cmd = m.Update(cmd())
	return cmd
}

// A saved session is said once, by subject and time, until the next key or a
// few seconds have gone.
func TestSavedSessionIsSaid(t *testing.T) {
	c := newClocked(t, 25)
	c.f.result = api.PendingResult{Sent: 1}
	c.habit = abc[0]
	want := "Saved: " + c.habit.Name + " <0.1h"
	if cmd := saveRun(c, time.Minute); cmd == nil || !strings.Contains(c.View(), want) || c.lastErr != "" {
		t.Fatalf("no %q (%q):\n%s", want, c.lastErr, c.View())
	}
	for _, key := range []string{" ", "j", "+", "x", "esc"} {
		d := *c
		d.Model = press(c.Model, key)
		if strings.Contains(d.View(), "Saved:") {
			t.Errorf("still said after %q", key)
		}
	}
	first := c.saidGen
	if c.Model, _ = c.Update(savedGoneMsg{gen: first}); strings.Contains(c.View(), "Saved:") {
		t.Errorf("still said after its time:\n%s", c.View())
	}
	saveRun(c, time.Minute)
	if c.Model, _ = c.Update(savedGoneMsg{gen: first}); !strings.Contains(c.View(), "Saved:") {
		t.Errorf("the next line went with the first one's time:\n%s", c.View())
	}
}

// A run on two subjects says both.
func TestSavedSessionsOfASplitRun(t *testing.T) {
	c := newClocked(t, 25)
	c.f.result = api.PendingResult{Sent: 2}
	c.habit = abc[0]
	c.keys(" ").tick(120).keys("j").tick(60).keys("s")
	c.Model = send(c.Model, "y")
	want := "Saved: " + abc[0].Name + " <0.1h · " + abc[1].Name + " <0.1h"
	if !strings.Contains(c.View(), want) {
		t.Errorf("no %q:\n%s", want, c.View())
	}
}

// Nothing is called saved that still waits, was refused or was cut, that was
// sent in the background, or whose answer comes during the next run.
func TestNotSaidAsSaved(t *testing.T) {
	for name, result := range map[string]api.PendingResult{
		"waiting": {Left: 1},
		"refused": {Refused: []common.Refused{{}}},
		"cut":     {Sent: 1, Overlaps: []common.Overlap{{}}},
	} {
		c := newClocked(t, 25)
		c.f.result = result
		saveRun(c, time.Minute)
		if strings.Contains(c.View(), "Saved:") {
			t.Errorf("%s:\n%s", name, c.View())
		}
		if name == "waiting" && c.lastErr != offlineText {
			t.Errorf("waiting: %q", c.lastErr)
		}
	}
	idle := Model{client: &fakeClient{}}
	if got, _ := idle.Update(common.PendingMsg{Sent: 1}); strings.Contains(got.View(), "Saved:") {
		t.Errorf("a background send:\n%s", got.View())
	}
	c := newClocked(t, 25)
	c.keys(" ").tick(60).keys("s")
	m, cmd := c.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("y")})
	m, _ = press(m, " ").Update(cmd())
	m = press(press(m, "s"), "x")
	if strings.Contains(m.View(), "Saved:") {
		t.Errorf("answered in the next run:\n%s", m.View())
	}
}
