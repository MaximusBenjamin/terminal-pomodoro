package board

import (
	"cmp"
	"slices"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/api"
)

// levelFor is the level total hours give, and its title: level n starts at
// 2.5·n·(n-1) hours (5h for level 2, 50h for 5, 225h for 10, 950h for 20).
func levelFor(hours float64) (n int, title string) {
	n = 1
	for 2.5*float64(n+1)*float64(n) <= hours {
		n++
	}
	switch {
	case n >= 30:
		return n, "Legend"
	case n >= 20:
		return n, "Master"
	case n >= 15:
		return n, "Expert"
	case n >= 10:
		return n, "Scholar"
	case n >= 6:
		return n, "Student"
	case n >= 3:
		return n, "Apprentice"
	}
	return n, "Novice"
}

// topSubject is the name of the subject with the most hours this month, or
// all time; "" without any.
func topSubject(subjects []api.ProfileSubject) string {
	if len(subjects) == 0 {
		return ""
	}
	s := slices.Clone(subjects)
	slices.SortStableFunc(s, func(a, b api.ProfileSubject) int {
		return cmp.Or(cmp.Compare(roundH(b.MonthHours), roundH(a.MonthHours)), cmp.Compare(b.Hours, a.Hours))
	})
	return s[0].Name
}
