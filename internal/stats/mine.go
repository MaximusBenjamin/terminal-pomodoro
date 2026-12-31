package stats

import (
	"fmt"
	"sort"
	"time"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/api"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/common"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/profile"
)

// The Stats tab is your own profile, worked out here from your sessions so
// it also works offline, with your own streak rule and leeway.

const dayKey = profile.DayKey

// dayOf is the effective day (4:00 start, local clock) a session belongs
// to, as a key.
func dayOf(t time.Time) string { return api.EffectiveDate(t.Local()).Format(dayKey) }

// keyDate turns a day key into the UTC midnight the profile package uses.
func keyDate(k string) time.Time {
	t, _ := time.Parse(dayKey, k)
	return t
}

// mine is everything the Stats tab shows.
type mine struct {
	profile api.UserProfile
	streak  StreakResult
	today   time.Time // UTC midnight of today's key
	// todayCounts: today already counts for the streak.
	todayCounts bool
}

// buildMine works your profile out from all your sessions (newest first),
// your active habits, your name and streak rule.
func buildMine(ss []api.SessionWithHabit, habits []common.Habit, name string, minMinutes, leeway int, now time.Time) mine {
	todayKey := dayOf(now)
	today := keyDate(todayKey)
	weekFrom := today.AddDate(0, 0, -((int(today.Weekday()) + 6) % 7)).Format(dayKey)
	monthFrom := today.AddDate(0, 0, -29).Format(dayKey)

	active := make(map[int]common.Habit, len(habits))
	for _, h := range habits {
		active[h.ID] = h
	}
	p := api.UserProfile{DisplayName: name, IsMe: true, TodayKey: todayKey, Days: map[string]float64{}, ByHour: make([]float64, 24)}
	streakSecs := map[string]int{}
	subs := map[int]*api.ProfileSubject{}
	ss = append([]api.SessionWithHabit(nil), ss...)
	sort.SliceStable(ss, func(i, j int) bool { return ss[i].StartTime.After(ss[j].StartTime) })
	for _, s := range ss {
		k := dayOf(s.StartTime)
		if k > todayKey {
			continue // a clock that ran ahead
		}
		h := float64(s.ActualSecs) / 3600
		p.Days[k] += h
		p.TotalHours += h
		p.SessionCount++
		p.ByHour[s.StartTime.Local().Hour()] += h
		if a, ok := active[s.HabitID]; !ok || a.CountsForStreak {
			// Archived habits always count, as on the board.
			streakSecs[k] += s.ActualSecs
		}
		sub := subs[s.HabitID]
		if sub == nil {
			sub = &api.ProfileSubject{Name: s.HabitName, Color: s.HabitColor}
			if a, ok := active[s.HabitID]; ok {
				sub.Name, sub.Color = a.Name, a.Color
			} else {
				sub.Archived = true
			}
			subs[s.HabitID] = sub
		}
		sub.Hours += h
		sub.Sessions++
		if k >= weekFrom {
			sub.WeekHours += h
		}
		if k >= monthFrom {
			sub.MonthHours += h
		}
		if k > sub.LastDay {
			sub.LastDay = k
		}
		if len(p.Recent) < profile.Rows {
			p.Recent = append(p.Recent, api.ProfileSession{Subject: sub.Name, Color: sub.Color,
				Start: s.StartTime.Local().Format("2006-01-02T15:04"), Day: k, Seconds: s.ActualSecs})
		}
	}
	for k, h := range p.Days {
		if h <= 0 {
			continue
		}
		p.DaysStudied++
		if p.FirstDay == "" || k < p.FirstDay {
			p.FirstDay = k
		}
		if p.BestDay == nil || h > p.BestDay.Hours {
			p.BestDay = &api.ProfileDay{Day: k, Hours: h}
		}
	}
	for _, s := range subs {
		p.Subjects = append(p.Subjects, *s)
	}
	sort.SliceStable(p.Subjects, func(i, j int) bool {
		if p.Subjects[i].Hours != p.Subjects[j].Hours {
			return p.Subjects[i].Hours > p.Subjects[j].Hours
		}
		return habitLess(p.Subjects[i].Name, p.Subjects[j].Name)
	})

	st := calculateStreakAt(streakSecs, minMinutes, leeway, api.EffectiveDate(now.Local()))
	p.CurrentStreak = st.CurrentStreak
	if first, ok := time.Parse(dayKey, p.FirstDay); ok == nil {
		p.BestStreak = max(st.CurrentStreak, longestStreak(streakSecs, minMinutes, leeway, first, today))
	}
	return mine{profile: p, streak: st, today: today, todayCounts: streakSecs[todayKey] >= max(1, minMinutes*60)}
}

// longestStreak is the longest run under the streak rule (see streak.go)
// between first and today, walking forward: a day that does not count
// uses a leeway day of its ISO week, or ends the run. Before the first day
// that counts there is no run to keep alive, so none is used, as on the board.
func longestStreak(daily map[string]int, minMinutes, leeway int, first, today time.Time) int {
	need := max(1, minMinutes*60)
	best, run := 0, 0
	used := map[string]int{}
	for d := first; !d.After(today); d = d.AddDate(0, 0, 1) {
		if daily[d.Format(dayKey)] >= need {
			run++
			best = max(best, run)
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
	return best
}
