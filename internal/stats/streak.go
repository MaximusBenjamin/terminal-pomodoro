package stats

import (
	"fmt"
	"time"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/api"
)

// StreakResult holds the current streak and leeway state.
type StreakResult struct {
	CurrentStreak   int // days studied in the current unbroken run
	LeewayUsedWeek  int // missed days consumed as leeway in the current ISO week
	LeewayRemaining int // leeway slots left this week
	LeewayPerWeek   int
	Since           time.Time // the first day of the current run
}

// The streak rule, shared with the iPhone app (StatsView.swift), the web and
// the stats endpoint (stats.ts) and the board SQL:
//
//   - A day counts when its time on habits that count for the streak reaches
//     the person's minimum (streak_min_minutes), or any time at all when the
//     minimum is 0. Archived habits always count.
//   - Today counts as soon as it qualifies; until then it neither breaks the
//     streak nor uses leeway.
//   - Walking back from yesterday, a day that does not count uses one leeway
//     day of its ISO week: the streak survives but the day adds nothing.
//     With no leeway left in that week, the streak ends.

// CalculateStreak applies the streak rule to seconds per effective day.
func CalculateStreak(daily map[string]int, minMinutes, leewayPerWeek int) StreakResult {
	return calculateStreakAt(daily, minMinutes, leewayPerWeek, api.EffectiveDate(time.Now().Local()))
}

func calculateStreakAt(daily map[string]int, minMinutes, leewayPerWeek int, today time.Time) StreakResult {
	need := max(1, minMinutes*60)
	counts := func(d time.Time) bool { return daily[d.Format("2006-01-02")] >= need }

	streak := 0
	var since time.Time
	if counts(today) {
		streak, since = 1, today
	}

	leewayUsed := make(map[string]int) // per ISO week "YYYY-Www"
	yearNow, weekNow := today.ISOWeek()
	for offset := 1; offset <= 366; offset++ {
		day := today.AddDate(0, 0, -offset)
		if counts(day) {
			streak, since = streak+1, day
			continue
		}
		// Key leeway by ISO year+week: the calendar year disagrees with the
		// ISO week near New Year.
		y, w := day.ISOWeek()
		weekKey := fmt.Sprintf("%d-W%02d", y, w)
		if leewayUsed[weekKey] >= leewayPerWeek {
			break
		}
		leewayUsed[weekKey]++
	}

	used := leewayUsed[fmt.Sprintf("%d-W%02d", yearNow, weekNow)]
	return StreakResult{
		CurrentStreak:   streak,
		LeewayUsedWeek:  used,
		LeewayRemaining: max(0, leewayPerWeek-used),
		LeewayPerWeek:   leewayPerWeek,
		Since:           since,
	}
}

// StreakAt applies the streak rule with today given (another person's
// effective day, for the friends board).
func StreakAt(daily map[string]int, minMinutes, leewayPerWeek int, today time.Time) StreakResult {
	return calculateStreakAt(daily, minMinutes, leewayPerWeek, today)
}
