package timer

import (
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// "Still studying?" check intervals. askEvery and answerWindow are measured in
// timer time, so they stand still while the timer is paused. There is no extra
// question when the planned time runs out: going well past it is normal, so
// only the 2-hour rule (or computer idle time) asks.
const (
	askEvery     = 2 * time.Hour    // never go longer than this without asking
	answerWindow = 10 * time.Minute // unanswered for this long pauses the timer
	idleAsk      = 15 * time.Minute // no key press or mouse move: ask sooner
	idlePoll     = time.Minute      // how often the computer's idle time is read
	lateAfter    = time.Minute      // overtime from which stopping offers more choices
)

func secs(d time.Duration) int { return int(d / time.Second) }

// idleMsg reports how long the computer has had no keyboard or mouse input.
type idleMsg struct{ idle time.Duration }

func idleCmd() tea.Cmd {
	return func() tea.Msg {
		d, ok := systemIdle()
		if !ok {
			return nil
		}
		return idleMsg{idle: d}
	}
}

// checkDue reports whether the timed question should be asked now. It does not
// look at the computer's idle time: a game keeps the keyboard and mouse busy.
func (m Model) checkDue() bool {
	return m.elapsed-m.lastAnswer >= secs(askEvery)
}

// ask raises the question. The timer keeps counting until it is missed.
func (m *Model) ask() tea.Cmd {
	m.asking = true
	m.askedFor = 0
	return playBells()
}

// answered records that the user is at the timer: everything up to now counts.
func (m *Model) answered() {
	m.lastAnswer = m.elapsed
	m.asking = false
	m.missed = false
}

// handleIdle only ever brings the question forward. It never removes time.
func (m Model) handleIdle(msg idleMsg) (Model, tea.Cmd) {
	if !m.IsRunning() || m.asking {
		return m, nil
	}
	if msg.idle < idleAsk || m.elapsed-m.lastAnswer < secs(idleAsk) {
		return m, nil
	}
	cmd := m.ask()
	return m, cmd
}

// resume continues a paused timer and publishes the new running segment.
func (m Model) resume() (Model, tea.Cmd) {
	if !m.takeRunning() {
		return m, nil
	}
	m.lastErr = ""
	m.answered()
	now := timeNow()
	m.secondStart = now.Add(-m.spent)
	// A part with no second yet is counted from here, not from before the pause.
	if n := len(m.parts); n > 0 && m.parts[n-1].from == m.elapsed {
		m.switchPart()
	}
	m.segmentStart = now
	m.segmentBaseElapsed = m.elapsed
	state := "running"
	if m.remaining() > 0 {
		m.state = Running
	} else {
		m.state = Overtime
		state = "overtime"
	}
	m.tickGen++
	// The whole row: another window's timer may have written it since.
	client, habitID, planned, base := m.client, m.habit.ID, m.plannedMinutes, m.elapsed
	return m, tea.Batch(tickCmd(time.Second-m.spent, m.tickGen), m.publish(func() error {
		return client.PutLiveState(state, habitID, planned, now, base)
	}))
}

// dropUnconfirmed removes the time since the last answer after a missed check,
// leaving the timer paused.
func (m Model) dropUnconfirmed() Model {
	m.elapsed = m.lastAnswer
	m.missed = false
	// The parts begun in that time go with it; the current subject stays.
	n := len(m.parts)
	for n > 1 && m.parts[n-1].from >= m.elapsed {
		n--
	}
	m.parts = m.parts[:n]
	if n > 0 && m.parts[n-1].habit.ID != m.habit.ID {
		m.switchPart()
	}
	return m
}

// NeedsAnswer reports whether a "Still studying?" question is open or was missed.
func (m Model) NeedsAnswer() bool {
	return (m.asking && m.IsRunning()) || (m.missed && m.state == Paused)
}
