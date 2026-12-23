package timer

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/api"
	tea "github.com/charmbracelet/bubbletea"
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
			m.lastErr = "Enter minutes, 1h30m or 1:30"
			return m, nil
		}
		return m.save(seconds)
	}
	return m, nil
}

// maxSession is the longest session the database accepts (sessions_sane).
const maxSession = 16 * time.Hour

// clampPlan brings planned minutes within 5 and the longest session.
func clampPlan(minutes int) int {
	return min(max(minutes, 5), int(maxSession/time.Minute))
}

// offlineText says that a saved session is still waiting for the server.
const offlineText = "Offline: session kept on this computer, will save when back online"

// offline is offlineText for n waiting sessions.
func offline(n int) string {
	if n > 1 {
		return fmt.Sprintf("Offline: %d sessions kept on this computer, will save when back online", n)
	}
	return offlineText
}

// parseStudyTime accepts minutes ("90"), a duration ("1h30m") or h:mm ("1:30")
// and returns seconds. Anything under a minute or over 16 hours (the longest
// session the database accepts) is rejected.
func parseStudyTime(s string) (int, bool) {
	s = strings.ToLower(strings.ReplaceAll(s, " ", ""))
	var d time.Duration
	if h, min, found := strings.Cut(s, ":"); found {
		hours, errH := strconv.Atoi(h)
		minutes, errM := strconv.Atoi(min)
		if errH != nil || errM != nil || hours < 0 || hours > 16 || len(min) != 2 || minutes < 0 || minutes > 59 {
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

// save keeps a session of the given length, starting when the timer did, on
// this computer, and returns a command that sends it.
func (m Model) save(seconds int) (Model, tea.Cmd) {
	if seconds <= 0 {
		m.reset()
		return m, nil
	}

	// Saved exactly once: noted as being saved, kept, then the note goes.
	sessions := []api.NewSession{m.session(seconds)}
	m.Saving(sessions)
	if err := m.client.KeepSessions(sessions); err != nil {
		// Neither this computer nor the server took it: keep the session on
		// screen so it is not lost; the same keys try again, x discards it.
		m.entering = false
		m.lastErr = "Could not save session (try again, or x to discard): " + err.Error()
		return m, nil
	}

	m.Forget()
	m.reset()
	client := m.client
	return m, func() tea.Msg {
		msg := client.SendPending().Msg()
		msg.Saved = true
		return msg
	}
}

// session is the run as a session of the given length.
func (m Model) session(seconds int) api.NewSession {
	return api.NewSession{
		HabitID:         m.habit.ID,
		PlannedMinutes:  m.plannedMinutes,
		ActualSeconds:   seconds,
		OvertimeSeconds: max(0, seconds-m.plannedMinutes*60),
		Completed:       seconds >= m.plannedMinutes*60,
		Start:           m.startedAt,
	}
}

// clock formats seconds as m:ss or h:mm:ss.
func clock(s int) string {
	if s >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", s/3600, s/60%60, s%60)
	}
	return fmt.Sprintf("%d:%02d", s/60, s%60)
}
