package log

import (
	"fmt"
	"time"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/api"
)

// editPrefill writes a session back as text the parser reads to the same
// session: length, habit, start time and calendar date. Without the time and
// date, pressing enter would move the session to now.
func editPrefill(s api.SessionWithHabit) string {
	start := s.StartTime.Local()
	return fmt.Sprintf("%dm %s %s %s", s.ActualSecs/60, s.HabitName,
		start.Format("15:04"), start.Format("2006-01-02"))
}

// applyEdit merges what was typed into the original session. The prefill
// shows whole minutes, so a field left as shown keeps its exact original
// value (seconds included). Overtime moves with any change in length and
// stays between 0 and the new length.
func applyEdit(orig api.SessionWithHabit, parsed ParsedSession) (start time.Time, actual, overtime int) {
	start = parsed.StartTime
	origStart := orig.StartTime.Local()
	if start.Equal(origStart.Truncate(time.Minute)) {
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
