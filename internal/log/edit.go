package log

import (
	"fmt"
	"time"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/api"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/common"
)

// editPrefill writes a session back as text the parser reads to the same
// session: length, habit, start time and calendar date. Without the time and
// date, pressing enter would move the session to now. The length is in whole
// minutes, or in seconds under a minute.
func editPrefill(s api.SessionWithHabit) string {
	start := s.StartTime.Local()
	length := fmt.Sprintf("%dm", s.ActualSecs/60)
	if s.ActualSecs < 60 {
		length = fmt.Sprintf("%ds", s.ActualSecs)
	}
	return fmt.Sprintf("%s %s %s %s", length, s.HabitName,
		start.Format("15:04"), start.Format("2006-01-02"))
}

// editHabits is what an edit of s may name: its own subject, also when that is
// archived and so missing from habits, and the others. Its own comes first, so
// that it wins over another one of the same name.
func editHabits(s api.SessionWithHabit, habits []common.Habit) []common.Habit {
	out := []common.Habit{{ID: s.HabitID, Name: s.HabitName, Color: s.HabitColor}}
	for _, h := range habits {
		if h.ID != s.HabitID {
			out = append(out, h)
		}
	}
	return out
}

// applyEdit merges what was typed into the original session. The prefill
// shows whole minutes from a minute on, so a field left as shown keeps its
// exact original value (seconds included). Overtime moves with any change in
// length and stays between 0 and the new length.
func applyEdit(orig api.SessionWithHabit, parsed ParsedSession) (start time.Time, actual, overtime int) {
	start = parsed.StartTime
	origStart := orig.StartTime.Local()
	// Compared as typed: the repeated autumn hour is on the clock twice, and
	// the text cannot tell which one is meant.
	const typed = "2006-01-02 15:04"
	if start.Format(typed) == origStart.Format(typed) {
		start = origStart
	}

	actual = parsed.DurationSecs
	if actual == (orig.ActualSecs/60)*60 {
		actual = orig.ActualSecs
	}

	overtime = orig.Overtime + (actual - orig.ActualSecs)
	overtime = max(0, min(overtime, actual))
	return start, actual, overtime
}
