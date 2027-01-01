package timer

import (
	"slices"
	"strings"
	"time"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/api"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/common"
)

// A run is split where its subject changes and after a long break, and each part
// is saved as a session of its own.

// timeNow is the clock of the count; tests move it.
var timeNow = time.Now

// minPart is the shortest part that is saved by itself, in seconds.
const minPart = 10

// longBreak is a pause, or a sleep of the computer, after which the run goes on
// as a new session: what is stored is then when the timer really ran.
const longBreak = 5 * time.Minute

// part is the stretch of a run on one subject: from the counted second from,
// which is counted from start. The first part has no start of its own: it
// starts when the timer did.
type part struct {
	habit common.Habit
	from  int
	start time.Time
}

// runParts is the parts of the run, the first one begun with the timer.
func (m Model) runParts() []part {
	parts := slices.Clone(m.parts)
	if len(parts) == 0 {
		parts = []part{{habit: m.habit}}
	}
	parts[0].start = m.startedAt
	return parts
}

// switchPart begins a part for the current subject, from the second now being
// counted. A part with no second yet makes way for it.
func (m *Model) switchPart() {
	kept := m.parts
	if n := len(kept); n > 0 && kept[n-1].from == m.elapsed {
		kept = kept[:n-1]
	}
	m.parts = append(slices.Clip(kept), part{m.habit, m.elapsed, m.secondStart})
}

// apart reports whether a long break or more lies between a's counted seconds
// and the start of b. Clock times: the monotonic reading can stand still while
// the computer sleeps.
func apart(a, b api.NewSession) bool {
	end := a.Start.Round(0).Add(time.Duration(a.ActualSeconds) * time.Second)
	return b.Start.Round(0).Sub(end) >= longBreak
}

// split is the sessions of the run saved with this length. The parts are filled
// from the first on, and the last also takes what was not counted. A part under
// 10 seconds joins the next one, the last one the one before it, and neighbours
// on one subject are one unless a long break lies between them.
func (m Model) split(seconds int) []api.NewSession {
	// What each part gets; one that gets nothing has no say.
	parts := m.runParts()
	var filled []api.NewSession
	rest := seconds
	for i, p := range parts {
		n := rest
		if i+1 < len(parts) {
			n = min(rest, parts[i+1].from-p.from)
		}
		rest -= n
		if n > 0 {
			filled = append(filled, api.NewSession{HabitID: p.habit.ID, ActualSeconds: n, Start: p.start})
		}
	}

	var sessions []api.NewSession
	var short api.NewSession // too short so far: it joins the next part
	for i, s := range filled {
		if short.ActualSeconds > 0 {
			// Across a long break it stays with the longer of the two: just before
			// s, in the break, or after short.
			if !apart(short, s) || s.ActualSeconds <= short.ActualSeconds {
				s.Start = short.Start
			} else {
				s.Start = s.Start.Add(-time.Duration(short.ActualSeconds) * time.Second)
			}
			s.ActualSeconds += short.ActualSeconds
			short = api.NewSession{}
		}
		switch last := len(sessions) - 1; {
		case last >= 0 && sessions[last].HabitID == s.HabitID && !apart(sessions[last], s):
			sessions[last].ActualSeconds += s.ActualSeconds
		case s.ActualSeconds < minPart && i+1 < len(filled):
			short = s
		case s.ActualSeconds < minPart && last >= 0:
			sessions[last].ActualSeconds += s.ActualSeconds
		default:
			sessions = append(sessions, s)
		}
	}

	// The plan and "completed" are the run's; overtime is what of each session
	// lies beyond the plan.
	planned, end := m.plannedMinutes*60, 0
	for i := range sessions {
		s := &sessions[i]
		end += s.ActualSeconds
		s.PlannedMinutes = m.plannedMinutes
		s.OvertimeSeconds = min(s.ActualSeconds, max(0, end-planned))
		s.Completed = seconds >= planned
	}
	return sessions
}

// renderSplit shows what each subject gets if all the time is saved, when the
// run has more than one session.
func (m Model) renderSplit() string {
	sessions := m.split(m.elapsed)
	if len(sessions) < 2 {
		return ""
	}
	texts := m.named(sessions, clock)
	for i, t := range texts {
		texts[i] = common.MutedStyle.Render(t)
	}
	return wrap(texts, common.MutedStyle.Render(" · "), m.width)
}

// named is each session's subject and time, as length writes it.
func (m Model) named(sessions []api.NewSession, length func(seconds int) string) []string {
	texts := make([]string, len(sessions))
	for i, s := range sessions {
		name := m.habit.Name
		for _, p := range m.runParts() {
			if p.habit.ID == s.HabitID {
				name = p.habit.Name
			}
		}
		texts[i] = strings.TrimSpace(name + " " + length(s.ActualSeconds))
	}
	return texts
}
