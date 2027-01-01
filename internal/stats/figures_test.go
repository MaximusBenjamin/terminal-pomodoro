package stats

import (
	"testing"
	"time"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/api"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/common"
)

func dataOf(ss []api.SessionWithHabit, habits []common.Habit, minMinutes int, now time.Time) *data {
	return newData(buildMine(ss, habits, "", minMinutes, 1, now), ss, habits, now)
}

func TestSentences(t *testing.T) {
	now := time.Date(2026, 12, 18, 19, 0, 0, 0, time.Local) // a Friday
	h := common.Habit{ID: 1, Name: "maths", CountsForStreak: true}
	make := func(daysAgoHours map[int]float64) *data {
		var ss []api.SessionWithHabit
		for ago, hours := range daysAgoHours {
			if hours > 0 {
				ss = append(ss, api.SessionWithHabit{HabitID: h.ID, HabitName: h.Name,
					StartTime: time.Date(2026, 12, 18-ago, 5, 0, 0, 0, time.Local), ActualSecs: int(hours * 3600)})
			}
		}
		return dataOf(ss, []common.Habit{h}, 30, now)
	}
	every := func(n int, h, today float64) map[int]float64 {
		m := map[int]float64{}
		for i := 1; i <= n; i++ {
			m[i] = h
		}
		m[0] = today
		return m
	}
	for _, c := range []struct {
		name            string
		d               *data
		day, all, s, wk string
	}{
		{"one day", make(map[int]float64{0: 2}), "", "98h until 100h", "", ""},
		{"best of everything", make(every(40, 2, 9)), "your best day yet", "11h until 100h", "your longest yet", "your best week yet"},
		{"over usual", make(map[int]float64{0: 2, 7: 1, 14: 1, 21: 1, 28: 1, 35: 1, 40: 8}), "1h 00m over a usual Friday", "85h until 100h", "", "1h 00m more than last week by now"},
		{"usual", make(every(40, 2, 2)), "a usual Friday", "18h until 100h", "your longest yet", "same as last week by now"},
		{"behind", make(every(40, 2, 0)), "", "20h until 100h", "safe today", "last week 14h 00m"},
	} {
		got := [4]string{c.d.todayLine(), c.d.totalLine(), c.d.streakLine(), c.d.weekLine()}
		if want := [4]string{c.day, c.all, c.s, c.wk}; got != want {
			t.Errorf("%s: got %q, want %q", c.name, got, want)
		}
	}
}

func TestSameNameIsOneSubject(t *testing.T) {
	old := common.Habit{ID: 9, Name: "math", Color: "#f7768e"}
	cur := common.Habit{ID: 1, Name: "Math", Color: "#7aa2f7", CountsForStreak: true}
	habits := []common.Habit{cur, subject(2, "art"), subject(3, "idle")}
	d := dataOf([]api.SessionWithHabit{studied(old, 30, 600), studied(cur, 0, 300), studied(habits[1], 0, 60)}, habits, 0, statsNow)
	if len(d.subjects) != 3 || d.subjects[0].name != "Math" || d.subjects[0].color != cur.Color || d.subjects[0].archived ||
		d.subjects[0].all != 15 || d.subjects[2].name != "idle" || d.subjects[2].all != 0 {
		t.Errorf("subjects = %+v", d.subjects)
	}
}

func TestSubjectWithoutCounting(t *testing.T) {
	d := dataOf([]api.SessionWithHabit{studied(aside, 0, 120), studied(counting, 1, 60), studied(counting, 2, 60)}, []common.Habit{counting, aside}, 30, statsNow)
	if d.total != 4 || d.streak.CurrentStreak != 2 || d.todayCounts || d.streakLine() != "safe today" {
		t.Errorf("total %v, streak %d, counts %v, %q", d.total, d.streak.CurrentStreak, d.todayCounts, d.streakLine())
	}
}

// The study day starts at 4:00, and a session at night is late in it.
func TestTheDayStartsAtFour(t *testing.T) {
	at := func(day, hour, min int) api.SessionWithHabit {
		return api.SessionWithHabit{HabitID: 1, StartTime: time.Date(2026, 12, day, hour, min, 0, 0, time.Local), ActualSecs: 600}
	}
	d := dataOf([]api.SessionWithHabit{at(16, 3, 59), at(16, 4, 0), at(17, 1, 30), at(17, 4, 0), at(20, 12, 0)}, nil, 0, statsNow)
	got := map[string]float64{}
	for _, s := range d.sessions {
		got[s.day.Format(dayKey)] += s.hours * 6
	}
	if len(d.sessions) != 3 || got["2026-12-15"] < .9 || got["2026-12-16"] < 1.9 {
		t.Errorf("days = %v", got)
	}
	if end := d.sessions[len(d.sessions)-1].end; end < 21 {
		t.Errorf("a session at 1:30 ends %v hours into its day", end)
	}
}

func TestNoSecondsAndNoName(t *testing.T) {
	d := dataOf([]api.SessionWithHabit{{HabitID: 7, StartTime: at(3, 10)}, {HabitID: 8, StartTime: at(0, 10), ActualSecs: 60}}, nil, 0, statsNow)
	if len(d.sessions) != 1 || len(d.subjects) != 1 || d.subjects[0].name != "No name" || d.week() != 1 {
		t.Errorf("sessions %d, subjects %+v", len(d.sessions), d.subjects)
	}
}

func TestNeverZeroMinutesUntilAMark(t *testing.T) {
	d := &data{total: 2000 - 1.0/3600}
	if got := d.totalLine(); got != "1m until 2,000h" {
		t.Errorf("got %q", got)
	}
}
