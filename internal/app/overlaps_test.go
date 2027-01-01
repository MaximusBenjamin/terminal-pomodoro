package app

import (
	"strings"
	"testing"
	"time"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/api"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/common"
)

// F24 on the screen. Like save_test.go these use only what the app and the api
// offered before, so they run on the old code too.

// savedBefore puts a session of another device on the server.
func (s *sessionServer) savedBefore(start time.Time, length time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.stored = append(s.stored, map[string]interface{}{"habit_id": 1.0,
		"actual_seconds": length.Seconds(), "start_time": start.UTC().Format(time.RFC3339)})
}

// B49: the timer's session is not saved over another one, and the screen says
// so until a key press.
func TestB49TimerSaveShowsTheMessage(t *testing.T) {
	s := signedIn(t)
	s.savedBefore(time.Now().Add(-10*time.Minute), 20*time.Minute)
	a := open(t, nil)
	a.stop()
	a.yes()
	a.wait(time.Second)
	if text := a.text(); s.count() != 1 || !strings.Contains(text, "was not saved: Maths ") {
		t.Errorf("%d sessions on the server, want 1 and a message:\n%s", s.count(), text)
	}
	a.key("j")
	if text := a.text(); strings.Contains(text, "was not saved") {
		t.Errorf("the message is still there after a key press:\n%s", text)
	}
}

// B51 (a, b, c): the messages of two cuts are both shown, by a window opened
// after the one that saved them was closed, until a key press there; a later
// window does not show them.
func TestB51CutMessagesStayUntilSeen(t *testing.T) {
	s := signedIn(t)
	now := time.Now().Truncate(time.Second)
	s.savedBefore(now.Add(-3*time.Hour), 40*time.Minute)
	s.savedBefore(now.Add(-6*time.Hour), time.Hour)
	c, err := api.NewClient()
	if err != nil {
		t.Fatal(err)
	}
	if err := c.KeepSessions([]api.NewSession{
		{HabitID: 1, ActualSeconds: 3600, Start: now.Add(-150 * time.Minute)},
		{HabitID: 1, ActualSeconds: 1800, Start: now.Add(-350 * time.Minute)},
	}); err != nil {
		t.Fatal(err)
	}
	c.SendPending() // and the window is gone before it showed anything

	shown := func(a *testApp) bool {
		text := a.text()
		return strings.Contains(text, "0.8h saved. The other 0.2h overlap Maths ") && strings.Contains(text, "was not saved: Maths ")
	}
	for range 2 {
		a := open(t, nil)
		a.wait(time.Second)
		if !shown(a) {
			t.Fatalf("want both messages:\n%s", a.text())
		}
	}
	a := open(t, nil)
	a.wait(time.Second)
	a.key("j")
	if text := a.text(); strings.Contains(text, "saved before") {
		t.Errorf("the messages are still there after a key press:\n%s", text)
	}
	b := open(t, nil)
	b.wait(time.Second)
	if text := b.text(); strings.Contains(text, "saved before") {
		t.Errorf("shown again after they were seen:\n%s", text)
	}
}

// A session typed in the Log that is cut is told of at once, not at the next
// round half a minute later.
func TestB49HandLoggedCutIsToldAtOnce(t *testing.T) {
	s := signedIn(t)
	now := time.Now().Truncate(time.Second)
	s.savedBefore(now.Add(-time.Hour), time.Hour)
	a := open(t, nil)
	if _, err := a.m.(Model).client.SaveNow(api.NewSession{HabitID: 1, ActualSeconds: 600, Start: now.Add(-30 * time.Minute)}); err != nil {
		t.Fatal(err)
	}
	a.send(common.StatsRefreshMsg{})
	a.wait(time.Second)
	if text := a.text(); !strings.Contains(text, "was not saved: Maths ") {
		t.Errorf("no message:\n%s", text)
	}
}
