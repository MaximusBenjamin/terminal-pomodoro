package stats

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/api"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/common"
)

// data is what the pages are drawn from.
type data struct {
	sessions []session // oldest first
	days     map[string]float64
	today    time.Time // UTC midnight of today's key
	clock    float64   // hours into today's study day
	subjects []topic   // most hours first
	total    float64
	streak   StreakResult
	longest  int
	// runFrom and runTo are as in mine.
	runFrom, runTo time.Time
	// todayCounts: today already counts for the streak.
	todayCounts bool
}

type session struct {
	day     time.Time
	subject int
	hours   float64
	end     float64 // hours into its study day
}

// topic is a subject, or several with the same name.
type topic struct {
	name, color string
	archived    bool
	all         float64
	last        time.Time
}

// intoDay is how many hours of its study day, which starts at 4:00, t is in.
func intoDay(t time.Time) float64 {
	t = t.Local()
	return float64((t.Hour()*60+t.Minute()+20*60)%(24*60)) / 60
}

func newData(m mine, ss []api.SessionWithHabit, habits []common.Habit, now time.Time) *data {
	d := &data{days: m.profile.Days, today: m.today, clock: intoDay(now), total: m.profile.TotalHours,
		streak: m.streak, longest: m.profile.BestStreak, todayCounts: m.todayCounts,
		runFrom: m.runFrom, runTo: m.runTo}

	// Subjects with the same name are one, in the active one's name, colour
	// and state.
	byName := map[string]*topic{}
	var subjects []*topic
	add := func(name, color string, archived bool) *topic {
		name = cmp.Or(clean(name), "No name")
		k := strings.ToLower(name)
		t := byName[k]
		if t == nil {
			t = &topic{name: name, color: color, archived: archived}
			byName[k] = t
			subjects = append(subjects, t)
		} else if t.archived && !archived {
			t.name, t.color, t.archived = name, color, false
		}
		return t
	}
	active := map[int]*topic{}
	for _, h := range habits {
		active[h.ID] = add(h.Name, h.Color, false)
	}
	of := []*topic{} // the subject of each session
	for _, s := range ss {
		day := keyDate(dayOf(s.StartTime))
		if s.ActualSecs <= 0 || day.After(d.today) {
			continue // nothing studied, or a clock that ran ahead
		}
		t := active[s.HabitID]
		if t == nil {
			t = add(s.HabitName, s.HabitColor, true)
		}
		hours := float64(s.ActualSecs) / 3600
		t.all += hours
		if day.After(t.last) {
			t.last = day
		}
		d.sessions = append(d.sessions, session{day: day, hours: hours, end: intoDay(s.StartTime) + hours})
		of = append(of, t)
	}

	sorted := slices.Clone(subjects)
	slices.SortStableFunc(sorted, func(a, b *topic) int {
		return cmp.Or(cmp.Compare(seconds(b.all), seconds(a.all)), byTitle(a.name, b.name))
	})
	place := map[*topic]int{}
	for i, t := range sorted {
		place[t] = i
		d.subjects = append(d.subjects, *t)
	}
	for i, t := range of {
		d.sessions[i].subject = place[t]
	}
	slices.SortStableFunc(d.sessions, func(a, b session) int { return a.day.Compare(b.day) })
	return d
}

// byTitle is habitLess as a comparison.
func byTitle(a, b string) int {
	switch {
	case habitLess(a, b):
		return -1
	case habitLess(b, a):
		return 1
	}
	return 0
}
