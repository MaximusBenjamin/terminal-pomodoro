package timer

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/api"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/common"
	tea "github.com/charmbracelet/bubbletea"
)

// send presses key and runs the command it returns, as Bubble Tea would.
func send(m Model, key string) Model {
	m, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(key)})
	if cmd != nil {
		m, _ = m.Update(cmd())
	}
	return m
}

// B24: y keeps the session and is done; sending is left to the command.
func TestB24SaveDoesNotSendInTheKeyHandler(t *testing.T) {
	m, f := started(25)
	m = press(run(m, time.Minute), "s")
	m, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("y")})
	if len(f.sessions) != 1 || f.sends != 0 || m.state != Idle || cmd == nil {
		t.Fatalf("after y: %d kept, %d sends, state %v", len(f.sessions), f.sends, m.state)
	}
	if msg, ok := cmd().(common.PendingMsg); !ok || !msg.Saved || f.sends != 1 {
		t.Errorf("the command answered %+v after %d sends", msg, f.sends)
	}
}

// B24: when the session can be kept nowhere, it stays at the question.
func TestB24FailedKeepStaysAtTheQuestion(t *testing.T) {
	m, f := started(25)
	f.keepErr = errors.New("disk full")
	m = press(press(run(m, time.Minute), "s"), "y")
	if m.state != Confirming || !strings.Contains(m.lastErr, "Could not save session (try again, or x to discard): disk full") || f.sends != 0 {
		t.Fatalf("state %v, %q, %d sends", m.state, m.lastErr, f.sends)
	}
	f.keepErr = nil
	if m = press(m, "y"); m.state != Idle || len(f.sessions) != 1 || m.lastErr != "" {
		t.Errorf("trying again: state %v, %d kept, %q", m.state, len(f.sessions), m.lastErr)
	}
}

// B24: the offline text counts the sessions waiting. It comes with the answer
// to a save, not with a background send, and not into a new run.
func TestB24OfflineText(t *testing.T) {
	const three = "Offline: 3 sessions kept on this computer, will save when back online"
	m, f := started(25)
	f.result = api.PendingResult{Left: 3}
	if got := send(press(run(m, time.Minute), "s"), "y"); got.lastErr != three {
		t.Errorf("after a save: %q", got.lastErr)
	} else if got, _ = got.Update(common.PendingMsg{Left: 1}); got.lastErr != offlineText {
		t.Errorf("one left: %q", got.lastErr)
	}
	idle := Model{client: f}
	if got, _ := idle.Update(common.PendingMsg{Left: 2}); got.lastErr != "" {
		t.Errorf("a background send said %q", got.lastErr)
	}
	m, cmd := press(run(m, time.Minute), "s").Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("y")})
	m = press(m, " ") // the next run starts before the answer
	if m, _ = m.Update(cmd()); m.lastErr != "" {
		t.Errorf("in the next run: %q", m.lastErr)
	}
}

// The line about waiting sessions gives the reason and changes with it.
func TestWaitingTextFollowsTheReason(t *testing.T) {
	m := Model{client: &fakeClient{}}
	say := func(msg common.PendingMsg, want string) {
		t.Helper()
		if m, _ = m.Update(msg); m.lastErr != want {
			t.Errorf("%+v: %q, want %q", msg, m.lastErr, want)
		}
	}
	say(common.PendingMsg{Left: 1, Saved: true, Reason: "made up"},
		"Not sent yet (made up). The session is kept on this computer.")
	say(common.PendingMsg{Left: 3, Reason: "You signed out in another window."},
		"Not sent yet (You signed out in another window.) 3 sessions are kept on this computer.")
	say(common.PendingMsg{Left: 1}, offlineText)
	say(common.PendingMsg{Left: 1, Reason: "made up"}, "Not sent yet (made up). The session is kept on this computer.")
	say(common.PendingMsg{Sent: 1}, "")
}
