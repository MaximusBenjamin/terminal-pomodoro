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
	sessions []session // oldest first; yours only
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
	from        time.Time // the first day with hours; zero without any
	whose       string    // "your" or "their", in the sentences
	// told: made from what the server tells about a person: the hours of each
	// day, of each subject this week and all time, and the two streaks. Not
	// their sessions, clock or streak rule.
	told bool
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
	week        float64 // this week; only when told
	last        time.Time
}

// topics collects subjects. Those with the same name are one, in the active
// one's name, colour and state.
type topics struct {
	byName map[string]*topic
	list   []*topic
}

func (ts *topics) add(name, color string, archived bool) *topic {
	name = cmp.Or(clean(name), "No name")
	k := strings.ToLower(name)
	t := ts.byName[k]
	if t == nil {
		t = &topic{name: name, color: color, archived: archived}
		ts.byName[k] = t
		ts.list = append(ts.list, t)
	} else if t.archived && !archived {
		t.name, t.color, t.archived = name, color, false
	}
	return t
}

// bySize is the subjects, most hours first, then by name.
func (ts *topics) bySize() []*topic {
	slices.SortStableFunc(ts.list, func(a, b *topic) int {
		return cmp.Or(cmp.Compare(seconds(b.all), seconds(a.all)), byTitle(a.name, b.name))
	})
	return ts.list
}

// intoDay is how many hours of its study day, which starts at 4:00, t is in.
func intoDay(t time.Time) float64 {
	t = t.Local()
	return float64((t.Hour()*60+t.Minute()+20*60)%(24*60)) / 60
}

func newData(m mine, ss []api.SessionWithHabit, habits []common.Habit, now time.Time) *data {
	d := &data{days: m.days, today: m.today, clock: intoDay(now), total: m.total,
		streak: m.streak, longest: m.longest, todayCounts: m.todayCounts,
		runFrom: m.runFrom, runTo: m.runTo, whose: "your"}

	subjects := topics{byName: map[string]*topic{}}
	active := map[int]*topic{}
	for _, h := range habits {
		active[h.ID] = subjects.add(h.Name, h.Color, false)
	}
	of := []*topic{} // the subject of each session
	for _, s := range ss {
		day := keyDate(dayOf(s.StartTime))
		if s.ActualSecs <= 0 || day.After(d.today) {
			continue // nothing studied, or a clock that ran ahead
		}
		t := active[s.HabitID]
		if t == nil {
			t = subjects.add(s.HabitName, s.HabitColor, true)
		}
		hours := float64(s.ActualSecs) / 3600
		t.all += hours
		if day.After(t.last) {
			t.last = day
		}
		d.sessions = append(d.sessions, session{day: day, hours: hours, end: intoDay(s.StartTime) + hours})
		of = append(of, t)
	}

	place := map[*topic]int{}
	for i, t := range subjects.bySize() {
		place[t] = i
		d.subjects = append(d.subjects, *t)
	}
	for i, t := range of {
		d.sessions[i].subject = place[t]
	}
	slices.SortStableFunc(d.sessions, func(a, b session) int { return a.day.Compare(b.day) })
	if len(d.sessions) > 0 {
		d.from = d.sessions[0].day
	}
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
