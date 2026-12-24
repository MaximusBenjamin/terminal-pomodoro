package timer

import (
	"fmt"
	"math/rand/v2"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/api"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/common"
)

var (
	alpha  = common.Habit{ID: 1, Name: "Alpha"}
	beta   = common.Habit{ID: 2, Name: "Beta"}
	gamma  = common.Habit{ID: 3, Name: "Gamma"}
	abc    = []common.Habit{alpha, beta, gamma}
	noon   = time.Date(2026, 12, 23, 12, 0, 0, 0, time.Local)
	length = func(s int) time.Duration { return time.Duration(s) * time.Second }
)

// clockedTimer is a model on three subjects, on a clock that moves only when
// the test moves it.
type clockedTimer struct {
	Model
	f     *fakeClient
	clock time.Time
	// counted is the subject of every second counted.
	counted []int
}

func newClocked(t *testing.T, planned int) *clockedTimer {
	c := &clockedTimer{f: &fakeClient{}, clock: noon}
	old := timeNow
	timeNow = func() time.Time { return c.clock }
	t.Cleanup(func() { timeNow = old })
	c.Model = Model{client: c.f, plannedMinutes: planned}
	c.SetHabits(abc)
	return c
}

func (c *clockedTimer) keys(keys ...string) *clockedTimer {
	for _, k := range keys {
		c.Model = press(c.Model, k)
		c.counted = c.counted[:min(len(c.counted), c.elapsed)] // "n" drops time
		if c.state == Idle {
			c.counted = nil
		}
	}
	return c
}

// tick lets n seconds be counted, as far as the timer runs.
func (c *clockedTimer) tick(n int) *clockedTimer {
	for range n {
		if !c.IsRunning() {
			c.clock = c.clock.Add(time.Second)
			continue
		}
		if at := c.secondStart.Add(time.Second); at.After(c.clock) {
			c.clock = at
		}
		before := c.elapsed
		c.Model, _ = c.Update(TickMsg{gen: c.tickGen})
		if c.elapsed > before {
			c.counted = append(c.counted, c.habit.ID)
		}
	}
	return c
}

// idle lets an hour without keyboard or mouse input be noticed.
func (c *clockedTimer) idle() *clockedTimer {
	c.Model = away(c.Model)
	return c
}

// split is the saved sessions as "Alpha 20, Beta 15".
func split(f *fakeClient) string {
	var s []string
	for i, x := range f.sessions {
		s = append(s, fmt.Sprintf("%s %d", abc[f.habits[i]-1].Name, x.actual))
	}
	return strings.Join(s, ", ")
}

func (c *clockedTimer) enter(text string) *clockedTimer {
	c.keys("e")
	for _, r := range text {
		c.keys(string(r))
	}
	return c.keys("enter")
}

// B33: each subject gets the time it was selected.
func TestB33SwitchingSubjectSplitsTheTime(t *testing.T) {
	for name, tc := range map[string]struct {
		planned int
		play    func(c *clockedTimer)
		want    string
	}{
		"one switch": {25, func(c *clockedTimer) {
			c.keys(" ").tick(20).keys("j").tick(15).keys("s", "y")
		}, "Alpha 20, Beta 15"},
		"no switch": {25, func(c *clockedTimer) {
			c.keys(" ").tick(20).keys("s", "y")
		}, "Alpha 20"},
		"a pause in between": {25, func(c *clockedTimer) {
			c.keys(" ").tick(20).keys(" ").tick(600).keys(" ").tick(5).keys("j").tick(15).keys("s", "y")
		}, "Alpha 25, Beta 15"},
		"switching while paused": {25, func(c *clockedTimer) {
			c.keys(" ").tick(20).keys(" ", "j").tick(600).keys(" ").tick(15).keys("s", "y")
		}, "Alpha 20, Beta 15"},
		"switching before the first second": {25, func(c *clockedTimer) {
			c.keys(" ", "j").tick(15).keys("s", "y")
		}, "Beta 15"},
		"there and back gives three": {25, func(c *clockedTimer) {
			c.keys(" ").tick(20).keys("j").tick(15).keys("k").tick(30).keys("s", "y")
		}, "Alpha 20, Beta 15, Alpha 30"},
		"a stray j then k": {25, func(c *clockedTimer) {
			c.keys(" ").tick(20).keys("j").tick(9).keys("k").tick(10).keys("s", "y")
		}, "Alpha 39"},
		"a stray j then k, then soon another subject": {25, func(c *clockedTimer) {
			c.keys(" ").tick(20).keys("j").tick(3).keys("k").tick(5).keys("j").tick(20).keys("s", "y")
		}, "Alpha 28, Beta 20"},
		"walking past a subject": {25, func(c *clockedTimer) {
			c.keys(" ").tick(20).keys("j").tick(2).keys("j").tick(15).keys("s", "y")
		}, "Alpha 20, Gamma 17"},
		"past a third subject at once": {25, func(c *clockedTimer) {
			c.keys(" ").tick(20).keys("j", "j").tick(15).keys("s", "y")
		}, "Alpha 20, Gamma 15"},
		"a short last part": {25, func(c *clockedTimer) {
			c.keys(" ").tick(20).keys("j").tick(9).keys("s", "y")
		}, "Alpha 29"},
		"a short run, switched as it stops": {25, func(c *clockedTimer) {
			c.keys(" ").tick(9).keys(" ", "j", "s", "y")
		}, "Alpha 9"},
		"a run shorter than a part": {25, func(c *clockedTimer) {
			c.keys(" ").tick(3).keys("j").tick(3).keys("s", "y")
		}, "Beta 6"},
		"typed shorter": {5, func(c *clockedTimer) {
			c.keys(" ").tick(200).keys("j").tick(200).keys("s").enter("4")
		}, "Alpha 200, Beta 40"},
		"typed shorter than the first part": {5, func(c *clockedTimer) {
			c.keys(" ").tick(200).keys("j").tick(200).keys("s").enter("2")
		}, "Alpha 120"},
		"typed longer": {5, func(c *clockedTimer) {
			c.keys(" ").tick(200).keys("j").tick(200).keys("s").enter("10")
		}, "Alpha 200, Beta 400"},
		"planned": {5, func(c *clockedTimer) {
			c.keys(" ").tick(295).keys("j").tick(200).keys("s", "p")
		}, "Alpha 300"},
		"confirmed only": {25, func(c *clockedTimer) {
			c.keys(" ").tick(1800).keys("j").tick(1800).idle().keys("y", "k").tick(900).idle().tick(600).keys("s", "c")
		}, "Alpha 1800, Beta 1800"},
		"unanswered time dropped, after a switch in it": {25, func(c *clockedTimer) {
			c.keys(" ").tick(3600).idle().keys("y").tick(100).keys("j").tick(900).idle().tick(600).keys("n", " ").tick(30).keys("s", "y")
		}, "Alpha 3600, Beta 30"},
	} {
		t.Run(name, func(t *testing.T) {
			c := newClocked(t, tc.planned)
			tc.play(c)
			if got := split(c.f); got != tc.want || c.state != Idle {
				t.Errorf("saved %q (state %v), want %q", got, c.state, tc.want)
			}
		})
	}
}

// B33: overtime is the part's own, the plan and "completed" are the run's, and
// a part starts when its first second is counted from.
func TestB33OvertimeAndStarts(t *testing.T) {
	c := newClocked(t, 5)
	c.keys(" ").tick(240).keys("j").tick(100).keys(" ").tick(900).keys("j", " ").tick(50).keys("s", "y")
	want := []saved{
		{5, 240, 0, true, noon},
		{5, 100, 40, true, noon.Add(length(240))},
		{5, 50, 50, true, noon.Add(length(1240))},
	}
	if split(c.f) != "Alpha 240, Beta 100, Gamma 50" {
		t.Fatalf("saved %q", split(c.f))
	}
	for i, got := range c.f.sessions {
		if w := want[i]; got.planned != w.planned || got.overtime != w.overtime || got.completed != w.completed || !got.start.Equal(w.start) {
			t.Errorf("session %d: %+v, want %+v", i, got, w)
		}
	}
}

// B33: with two or more sessions the save question shows what each gets.
func TestB33SplitAtTheSaveQuestion(t *testing.T) {
	c := newClocked(t, 25)
	c.keys(" ").tick(1500).keys("s")
	if strings.Contains(c.View(), "Alpha 25:00") {
		t.Errorf("one subject, yet a split:\n%s", c.View())
	}
	c = newClocked(t, 25)
	c.keys(" ").tick(1500).keys("j").tick(750).keys("s")
	if !strings.Contains(c.View(), "Alpha 25:00 · Beta 12:30") {
		t.Errorf("no split:\n%s", c.View())
	}
	// j and k do nothing to it.
	if c.keys("j"); !strings.Contains(c.View(), "Alpha 25:00 · Beta 12:30") || c.habit.ID != beta.ID {
		t.Errorf("j at the question:\n%s", c.View())
	}
	// What would be lost on closing is split too.
	if u := c.Unsaved(); len(u) != 2 || u[0].HabitID != alpha.ID || u[0].ActualSeconds != 1500 || u[1].ActualSeconds != 750 {
		t.Errorf("unsaved: %+v", u)
	}
}

// B33: picking a subject in Habits during a run splits it like j and k.
func TestB33SelectingASubjectSplits(t *testing.T) {
	c := newClocked(t, 25)
	c.keys(" ").tick(20)
	c.Model, _ = c.Update(common.HabitSelectedMsg{ID: gamma.ID})
	c.tick(15).keys("s", "y")
	if got := split(c.f); got != "Alpha 20, Gamma 15" {
		t.Errorf("saved %q", got)
	}
}

// B34: whatever is pressed, the sessions add up to the chosen length and each
// subject keeps the time it was selected.
func TestB34SplittingGenerated(t *testing.T) {
	const seed = 34
	r := rand.New(rand.NewPCG(seed, 0))
	ways := map[string]int{}
	split := 0
	for run := range 20000 {
		planned := 5 * (1 + r.IntN(3))
		c := newClocked(t, planned)
		c.keys([]string{"j", "k", "-"}[r.IntN(3)], " ")
		planned = c.plannedMinutes
		var log []string
		do := func(s string) { log = append(log, s) }
		for range 1 + r.IntN(10) {
			c.clock = c.clock.Add(time.Duration(r.IntN(900)) * time.Millisecond)
			switch n := r.IntN(12); {
			case n < 4:
				d := []int{r.IntN(12), r.IntN(60), r.IntN(400)}[r.IntN(3)]
				do(fmt.Sprint("tick ", d))
				c.tick(d)
			case n < 8:
				k := []string{"j", "k"}[r.IntN(2)]
				do(k)
				c.keys(k)
			case n < 11:
				do("space")
				c.keys(" ")
				if c.state == Paused {
					c.clock = c.clock.Add(time.Duration(r.IntN(100000)) * time.Millisecond)
				}
			case r.IntN(16) == 0: // long enough to be asked, and maybe to miss it
				do("tick 900, idle, tick 700, maybe y")
				c.tick(900).idle().tick([]int{0, 700}[r.IntN(2)])
				if c.asking && r.IntN(2) == 0 {
					c.keys("y")
				}
				if r.IntN(2) == 0 {
					do("k, tick 900, idle, tick 700, maybe n")
					c.keys("k").tick(900).idle().tick(700)
					if c.missed && r.IntN(2) == 0 {
						c.keys("n")
					}
				}
			}
		}
		if c.elapsed == 0 {
			c.tick(0).keys(" ")
			if !c.IsRunning() {
				c.keys(" ")
			}
			c.tick(1)
		}
		last, elapsed, confirmed := c.habit.ID, c.elapsed, c.lastAnswer
		missed, late := c.missed, c.stoppedLate()
		counted := append([]int(nil), c.counted...)
		c.keys("s")
		chosen, way := elapsed, "y"
		switch r.IntN(4) {
		case 1:
			if late && elapsed > planned*60 {
				chosen, way = planned*60, "p"
			}
		case 2:
			if missed && confirmed > 0 {
				chosen, way = confirmed, "c"
			}
		case 3:
			if late {
				minutes := 1 + r.IntN(2+elapsed/30)
				chosen, way = min(minutes, 120)*60, "e"
				c.enter(strconv.Itoa(chosen / 60))
			}
		}
		if way != "e" {
			c.keys(way)
		}
		ways[way]++
		if len(c.f.sessions) > 1 {
			split++
		}
		for len(counted) < chosen {
			counted = append(counted, last)
		}
		if msg := wrongSplit(c.f, counted[:chosen], planned); msg != "" {
			t.Fatalf("seed %d run %d (%s, save %q with %d): %s\nsaved %+v of %v",
				seed, run, strings.Join(log, ", "), way, chosen, msg, c.f.sessions, c.f.habits)
		}
	}
	t.Logf("seed %d, saved with %v, %d runs split", seed, ways, split)
	if ways["p"] == 0 || ways["c"] == 0 || ways["e"] == 0 || split < 1000 {
		t.Errorf("the generator does not reach every way of saving")
	}
}

// wrongSplit says what is wrong with the saved sessions of a run whose counted
// seconds, cut or filled to the chosen length, were on these subjects.
func wrongSplit(f *fakeClient, counted []int, planned int) string {
	type stretch struct{ habit, seconds int }
	var runs []stretch
	for _, h := range counted {
		if n := len(runs); n > 0 && runs[n-1].habit == h {
			runs[n-1].seconds++
		} else {
			runs = append(runs, stretch{h, 1})
		}
	}
	if len(f.sessions) == 0 {
		return "nothing saved"
	}
	total, overtime := 0, 0
	long, got, seen := map[int]int{}, map[int]int{}, map[int]bool{}
	allLong := true
	for _, s := range runs {
		seen[s.habit] = true
		if s.seconds >= 10 {
			long[s.habit] += s.seconds
		} else {
			allLong = false
		}
	}
	for i, s := range f.sessions {
		h := f.habits[i]
		total, overtime, got[h] = total+s.actual, overtime+s.overtime, got[h]+s.actual
		switch {
		case s.actual < 1 || s.actual > 7200 || s.overtime < 0 || s.overtime > s.actual:
			return fmt.Sprintf("session %d out of bounds", i)
		case s.planned != planned || s.completed != (len(counted) >= planned*60):
			return fmt.Sprintf("session %d: not the run's plan", i)
		case len(f.sessions) > 1 && s.actual < 10:
			return fmt.Sprintf("session %d is under 10 s", i)
		case !seen[h]:
			return fmt.Sprintf("session %d is on a subject that got no second", i)
		case i > 0 && f.habits[i-1] == h:
			return fmt.Sprintf("sessions %d and %d share a subject", i-1, i)
		case i > 0:
			// The server keeps whole seconds.
			prev := f.sessions[i-1]
			end := prev.start.Truncate(time.Second).Add(length(prev.actual))
			if at := s.start.Truncate(time.Second); !s.start.After(prev.start) || at.Before(end) {
				return fmt.Sprintf("session %d starts %v, session %d ends %v", i, at, i-1, end)
			}
		}
	}
	if total != len(counted) {
		return fmt.Sprintf("lengths add up to %d, not %d", total, len(counted))
	}
	if want := max(0, len(counted)-planned*60); overtime != want {
		return fmt.Sprintf("overtime adds up to %d, not %d", overtime, want)
	}
	for h, n := range long {
		if got[h] < n {
			return fmt.Sprintf("subject %d was selected %d s in stretches of 10 s or more, got %d", h, n, got[h])
		}
	}
	if allLong {
		if len(f.sessions) != len(runs) {
			return fmt.Sprintf("want %v", runs)
		}
		for i, s := range runs {
			if f.habits[i] != s.habit || f.sessions[i].actual != s.seconds {
				return fmt.Sprintf("want %v", runs)
			}
		}
	}
	return ""
}

// B33: killed after a switch, the split is what is offered and saved.
func TestB33KilledAfterASwitch(t *testing.T) {
	home(t)
	c, err := api.NewOfflineClient()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.AddHabit("Art", "#000000"); err != nil {
		t.Fatal(err)
	}
	killed(t, " ", "70s", "j", "40s") // on Art, the first in the list, then Maths
	m, client := open(t)
	offered(t, m, 110)
	if !strings.Contains(m.View(), "Art 1:10 · Maths 0:40") {
		t.Errorf("no split:\n%s", m.View())
	}
	m = press(m, "y")
	got := map[string]int{}
	for _, s := range sessionsOf(t, client) {
		got[s.HabitName] += s.ActualSecs
	}
	if m.state != Idle || len(sessionsOf(t, client)) != 2 || got["Art"] != 70 || got["Maths"] != 40 {
		t.Errorf("state %v, saved %v", m.state, got)
	}
}
