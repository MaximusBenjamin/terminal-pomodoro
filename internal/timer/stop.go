package timer

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/common"
)

// stoppedLate reports whether to offer the planned or a hand-entered time.
func (m Model) stoppedLate() bool {
	return m.missed || m.overtime() >= secs(lateAfter)
}

func (m Model) handleConfirm(msg tea.KeyMsg) (Model, tea.Cmd) {
	if m.entering {
		return m.handleEntry(msg)
	}
	switch msg.String() {
	case "y":
		return m.save(m.elapsed)
	case "c":
		if m.missed && m.lastAnswer > 0 {
			return m.save(m.lastAnswer)
		}
	case "p":
		if m.stoppedLate() && m.elapsed > m.plannedMinutes*60 {
			return m.save(m.plannedMinutes * 60)
		}
	case "e":
		if m.stoppedLate() {
			m.entering = true
			m.entry = ""
			m.lastErr = ""
		}
	case "x":
		// Discard - reset without saving. Esc does nothing here: it means
		// "back" elsewhere, and must not throw a session away.
		m.reset()
	default:
		// Any other key (esc, a tab switch): say what is expected.
		m.lastErr = "Save or discard this session first: y save, x discard."
	}
	return m, nil
}

// handleEntry reads the real study time typed by the user.
func (m Model) handleEntry(msg tea.KeyMsg) (Model, tea.Cmd) {
	switch msg.Type {
	case tea.KeyEsc:
		m.entering = false
		m.lastErr = ""
	case tea.KeyBackspace:
		if len(m.entry) > 0 {
			m.entry = m.entry[:len(m.entry)-1]
		}
	case tea.KeyRunes:
		m.entry += string(msg.Runes)
	case tea.KeyEnter:
		seconds, ok := parseStudyTime(m.entry)
		if !ok {
			m.lastErr = "Enter at most 2 hours: minutes, 1h30m or 1:30"
			return m, nil
		}
		return m.save(seconds)
	}
	return m, nil
}

// maxSession is the longest run, and so the longest session.
const maxSession = 2 * time.Hour

// clampPlan brings planned minutes within 5 and the longest session.
func clampPlan(minutes int) int {
	return min(max(minutes, 5), int(maxSession/time.Minute))
}

// offlineText says that a saved session is still waiting for a connection.
var offlineText = common.WaitingText(1, "")

// parseStudyTime accepts minutes ("90"), a duration ("1h30m") or h:mm ("1:30")
// and returns seconds. Anything under a minute or over the longest session is
// rejected.
func parseStudyTime(s string) (int, bool) {
	s = strings.ToLower(strings.ReplaceAll(s, " ", ""))
	var d time.Duration
	if h, min, found := strings.Cut(s, ":"); found {
		hours, errH := strconv.Atoi(h)
		minutes, errM := strconv.Atoi(min)
		if errH != nil || errM != nil || hours < 0 || hours > int(maxSession/time.Hour) || len(min) != 2 || minutes < 0 || minutes > 59 {
			return 0, false
		}
		d = time.Duration(hours)*time.Hour + time.Duration(minutes)*time.Minute
	} else if minutes, err := strconv.Atoi(s); err == nil {
		if minutes < 0 || minutes > int(maxSession/time.Minute) {
			return 0, false
		}
		d = time.Duration(minutes) * time.Minute
	} else {
		d, err = time.ParseDuration(s)
		if err != nil {
			return 0, false
		}
	}
	if d < time.Minute || d > maxSession {
		return 0, false
	}
	return secs(d), true
}

// save keeps the sessions of a run of the given length, starting when the timer
// did, on this computer, and returns a command that sends them.
func (m Model) save(seconds int) (Model, tea.Cmd) {
	if seconds <= 0 {
		m.reset()
		return m, nil
	}

	// Saved exactly once: noted as being saved, kept, then the note goes.
	sessions := m.split(seconds)
	m.Saving(sessions)
	if err := m.client.KeepSessions(sessions); err != nil {
		// Neither this computer nor the server took it: keep the session on
		// screen so it is not lost; the same keys try again, x discards it.
		m.entering = false
		m.lastErr = "Could not save session (try again, or x to discard): " + err.Error()
		return m, nil
	}

	what := strings.Join(m.named(sessions, hours), " · ")
	m.Forget()
	m.reset()
	client := m.client
	return m, func() tea.Msg {
		msg := client.SendPending().Msg()
		msg.Saved, msg.Session = true, what
		return msg
	}
}

// saidFor is how long the timer says what it saved.
const saidFor = 5 * time.Second

type savedGoneMsg struct{ gen int }

// Unsay takes the line about the saved session away: a key was pressed.
func (m *Model) Unsay() { m.said = "" }

func hours(s int) string { return common.Hours(float64(s) / 3600) }

// clock formats seconds as m:ss or h:mm:ss.
func clock(s int) string {
	if s >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", s/3600, s/60%60, s%60)
	}
	return fmt.Sprintf("%d:%02d", s/60, s%60)
}
