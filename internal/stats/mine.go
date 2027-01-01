package stats

import (
	"fmt"
	"time"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/api"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/common"
)

// The Stats tab is worked out here from your sessions so it also works
// offline, with your own streak rule and leeway.

// dayKey is the layout of day keys.
const dayKey = "2006-01-02"

// dayOf is the effective day (4:00 start, local clock) a session belongs
// to, as a key.
func dayOf(t time.Time) string { return api.EffectiveDate(t.Local()).Format(dayKey) }

// keyDate turns a day key into the UTC midnight the pages use.
func keyDate(k string) time.Time {
	t, _ := time.Parse(dayKey, k)
	return t
}

// mine is your hours and streaks.
type mine struct {
	days    map[string]float64
	total   float64
	streak  StreakResult
	longest int
	today   time.Time // UTC midnight of today's key
	// todayCounts: today already counts for the streak.
	todayCounts bool
	// runFrom and runTo are the days of the longest streak; no runTo, it is
	// still running.
	runFrom, runTo time.Time
}

// buildMine works your hours and streaks out from all your sessions, your
// active habits and your streak rule.
func buildMine(ss []api.SessionWithHabit, habits []common.Habit, minMinutes, leeway int, now time.Time) mine {
	todayKey := dayOf(now)
	counts := make(map[int]bool, len(habits))
	for _, h := range habits {
		counts[h.ID] = h.CountsForStreak
	}
	m := mine{today: keyDate(todayKey), days: map[string]float64{}}
	first := todayKey
	streakSecs := map[string]int{}
	for _, s := range ss {
		k := dayOf(s.StartTime)
		if k > todayKey {
			continue // a clock that ran ahead
		}
		h := float64(s.ActualSecs) / 3600
		m.days[k] += h
		m.total += h
		if c, active := counts[s.HabitID]; c || !active {
			// Archived habits always count, as on the board.
			streakSecs[k] += s.ActualSecs
			first = min(first, k)
		}
	}
	m.streak = calculateStreakAt(streakSecs, minMinutes, leeway, api.EffectiveDate(now.Local()))
	m.todayCounts = streakSecs[todayKey] >= max(1, minMinutes*60)
	m.longest, m.runFrom, m.runTo = longestRun(streakSecs, minMinutes, leeway, keyDate(first), m.today)
	if st := m.streak; st.CurrentStreak > 0 && st.CurrentStreak >= m.longest {
		m.longest, m.runFrom, m.runTo = st.CurrentStreak, st.Since, time.Time{}
	}
	return m
}

// longestRun is the longest run under the streak rule (see streak.go)
// between first and today, with its first and last day (of equal runs the
// newest), walking forward: a day that does not count uses a leeway day of its
// ISO week, or ends the run. Before the first day that counts there is no run
// to keep alive, so none is used, as on the board.
func longestRun(daily map[string]int, minMinutes, leeway int, first, today time.Time) (best int, from, to time.Time) {
	need := max(1, minMinutes*60)
	run := 0
	var start time.Time
	used := map[string]int{}
	for d := first; !d.After(today); d = d.AddDate(0, 0, 1) {
		if daily[d.Format(dayKey)] >= need {
			if run == 0 {
				start = d
			}
			run++
			if run >= best {
				best, from, to = run, start, d
			}
			continue
		}
		if d.Equal(today) {
			break // today can still count
		}
		if best == 0 {
			continue
		}
		y, w := d.ISOWeek()
		wk := fmt.Sprintf("%d-W%02d", y, w)
		if used[wk] < leeway {
			used[wk]++
			continue
		}
		// The run ends, and the next one starts with all its leeway, as
		// the server works it out for profiles.
		run = 0
		used = map[string]int{}
	}
	return best, from, to
}
