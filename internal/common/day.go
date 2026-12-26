package common

import "time"

// StudyDay is the day t belongs to, at midnight in t's zone. A day begins when
// the clock shows 4:00, also on the nights the clock changes, as in the
// database.
func StudyDay(t time.Time) time.Time {
	year, month, day := t.Date()
	if t.Hour() < 4 {
		day--
	}
	return time.Date(year, month, day, 0, 0, 0, 0, t.Location())
}
