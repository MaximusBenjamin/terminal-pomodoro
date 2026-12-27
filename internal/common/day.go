package common

import "time"

// StudyDay is the day t belongs to in t's zone. A day begins when the clock
// shows 4:00, also on the nights the clock changes, as in the database. The day
// is a date held as midnight UTC, not an instant: in some zones the clocks jump
// over midnight.
func StudyDay(t time.Time) time.Time {
	year, month, day := t.Date()
	if t.Hour() < 4 {
		day--
	}
	return time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
}

// OtherDay is the study day of t as written beside its clock time, with the
// year when that is another one, and "" when it is today's.
func OtherDay(t, now time.Time) string {
	day, today := StudyDay(t.Local()), StudyDay(now.Local())
	switch {
	case day.Equal(today):
		return ""
	case day.Year() == today.Year():
		return day.Format("2 January")
	}
	return day.Format("2 January 2006")
}
