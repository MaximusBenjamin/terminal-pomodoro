package stats

import (
	"fmt"
	"sort"
	"strings"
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
	return mine{profile: p, streak: st, today: today}
}

// longestStreak is the longest run under the streak rule (see streak.go)
// between first and today, walking forward: a day that does not count
// uses a leeway day of its ISO week, or ends the run.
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

// subjectWeek is one subject's hours in the week shown.
type subjectWeek struct {
	name, color string
	archived    bool
	daily       [7]float64
	week, all   float64
}

// weekOf is the week starting monday (a day key): its days as bars stacked
// by subject, and its subjects: your active ones, and archived ones you
// studied that week.
func weekOf(ss []api.SessionWithHabit, habits []common.Habit, m mine, monday time.Time) ([7]profile.DayBar, []subjectWeek) {
	byName := map[string]*subjectWeek{}
	var order []*subjectWeek
	add := func(name, color string, archived bool) *subjectWeek {
		k := strings.ToLower(name)
		if s := byName[k]; s != nil {
			return s
		}
		s := &subjectWeek{name: name, color: color, archived: archived}
		byName[k] = s
		order = append(order, s)
		return s
	}
	for _, h := range habits {
		add(h.Name, h.Color, false)
	}
	for _, s := range m.profile.Subjects {
		if sw := byName[strings.ToLower(s.Name)]; sw != nil {
			sw.all = s.Hours
		}
	}
	active := map[int]common.Habit{}
	for _, h := range habits {
		active[h.ID] = h
	}
	for _, s := range ss {
		k := dayOf(s.StartTime)
		i := int(keyDate(k).Sub(monday).Hours() / 24)
		if i < 0 || i > 6 {
			continue
		}
		name, color, archived := s.HabitName, s.HabitColor, true
		if a, ok := active[s.HabitID]; ok {
			name, color, archived = a.Name, a.Color, false
		}
		sw := add(name, color, archived)
		if archived && sw.all == 0 {
			for _, p := range m.profile.Subjects {
				if p.Name == name {
					sw.all = p.Hours
				}
			}
		}
		h := float64(s.ActualSecs) / 3600
		sw.daily[i] += h
		sw.week += h
	}
	// Most studied first, in the week and then all time; the bars stack
	// in the same order, bottom up.
	sort.SliceStable(order, func(i, j int) bool {
		a, b := order[i], order[j]
		if a.week != b.week {
			return a.week > b.week
		}
		if a.all != b.all {
			return a.all > b.all
		}
		return habitLess(a.name, b.name)
	})
	var days [7]profile.DayBar
	for i := range days {
		d := monday.AddDate(0, 0, i)
		days[i] = profile.DayBar{Name: d.Format("Mon"), Today: d.Equal(m.today), Future: d.After(m.today)}
		for _, s := range order {
			if s.daily[i] > 0 {
				days[i].Segs = append(days[i].Segs, profile.Seg{Hours: s.daily[i], Style: colorStyle(s.color)})
			}
		}
		if len(days[i].Segs) == 0 {
			days[i].Segs = []profile.Seg{{Style: colorStyle("")}}
		}
	}
	out := make([]subjectWeek, 0, len(order))
	for _, s := range order {
		if !s.archived || s.week > 0 {
			out = append(out, *s)
		}
	}
	return days, out
}
