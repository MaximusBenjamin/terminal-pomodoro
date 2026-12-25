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
	// counted is the subject of every second counted, and at when it ended.
	counted []int
	at      []time.Time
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
		c.at = c.at[:len(c.counted)]
		if c.state == Idle {
			c.counted, c.at = nil, nil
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
			c.at = append(c.at, c.clock)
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
			c.keys(" ").tick(20).keys(" ").tick(240).keys(" ").tick(5).keys("j").tick(15).keys("s", "y")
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

// pass moves the clock without counting: a pause, or the computer asleep.
func (c *clockedTimer) pass(d time.Duration) *clockedTimer {
	c.clock = c.clock.Add(d)
	return c
}

// B48: a pause or a sleep of 5 minutes or longer begins a new session, so what
// is stored is when the timer really ran.
func TestB48LongPauseBeginsANewSession(t *testing.T) {
	const half, short, long = 1800, 4*time.Minute + 59*time.Second, 5 * time.Minute
	pause := func(c *clockedTimer, d time.Duration) { c.keys(" ").pass(d).keys(" ") }
	for name, tc := range map[string]struct {
		play   func(c *clockedTimer)
		want   string
		starts []int // seconds after noon
	}{
		"pause 4:59": {func(c *clockedTimer) {
			c.keys(" ").tick(half)
			pause(c, short)
			c.tick(half)
		}, "Alpha 3600", []int{0}},
		"pause 5:00": {func(c *clockedTimer) {
			c.keys(" ").tick(half)
			pause(c, long)
			c.tick(half)
		}, "Alpha 1800, Alpha 1800", []int{0, half + 300}},
		"short pauses add up to nothing": {func(c *clockedTimer) {
			c.keys(" ").tick(600)
			pause(c, short)
			c.tick(600)
			pause(c, short)
			c.tick(600)
		}, "Alpha 1800", []int{0}},
		"asleep 5 minutes": {func(c *clockedTimer) {
			c.keys(" ").tick(half).pass(long + time.Second).tick(half)
		}, "Alpha 1800, Alpha 1800", []int{0, half + 300}},
		"asleep 4:59": {func(c *clockedTimer) {
			c.keys(" ").tick(half).pass(short + time.Second).tick(half)
		}, "Alpha 3600", []int{0}},
		"space just after waking, before the next tick": {func(c *clockedTimer) {
			c.keys(" ").tick(half).pass(time.Hour).keys(" ", " ").tick(half)
		}, "Alpha 1800, Alpha 1800", []int{0, half + 3600 - 1}},
		"asleep before the first second": {func(c *clockedTimer) {
			c.keys(" ").pass(time.Hour).tick(half)
		}, "Alpha 1800", []int{3600 - 1}},
		"paused before the first second": {func(c *clockedTimer) {
			c.keys(" ")
			pause(c, time.Hour)
			c.tick(half)
		}, "Alpha 1800", []int{3600}},
		"missed question, answered y": {func(c *clockedTimer) {
			c.keys(" ").tick(half).idle().tick(600).pass(long).keys("y").tick(half)
		}, "Alpha 2400, Alpha 1800", []int{0, 2400 + 300}},
		"missed question, answered y soon": {func(c *clockedTimer) {
			c.keys(" ").tick(half).idle().tick(600).pass(short - 600*time.Second).keys("y").tick(half)
		}, "Alpha 4200", []int{0}},
		"missed question, time dropped": {func(c *clockedTimer) {
			c.keys(" ").tick(half).idle().keys("y").tick(900).idle().tick(600).keys("n", " ").tick(half)
		}, "Alpha 1800, Alpha 1800", []int{0, half + 1500}},
		"5 s, then the long pause": {func(c *clockedTimer) {
			c.keys(" ").tick(5)
			pause(c, time.Hour)
			c.tick(half)
		}, "Alpha 1805", []int{3600}},
		"the long pause, then 5 s": {func(c *clockedTimer) {
			c.keys(" ").tick(half)
			pause(c, time.Hour)
			c.tick(5)
		}, "Alpha 1805", []int{0}},
		"two short stretches, then a long one": {func(c *clockedTimer) {
			c.keys(" ").tick(5)
			pause(c, time.Hour)
			c.tick(3)
			pause(c, time.Hour)
			c.tick(half)
		}, "Alpha 1808", []int{7200}},
		"a short stretch joins another subject across the pause": {func(c *clockedTimer) {
			c.keys(" ").tick(5)
			pause(c, time.Hour)
			c.keys("j").tick(half)
		}, "Beta 1805", []int{3600}},
		"j during the long pause": {func(c *clockedTimer) {
			c.keys(" ").tick(half).keys(" ", "j").pass(time.Hour).keys(" ").tick(half)
		}, "Alpha 1800, Beta 1800", []int{0, half + 3600}},
		"j and back during the long pause": {func(c *clockedTimer) {
			c.keys(" ").tick(half).keys(" ", "j", "k").pass(time.Hour).keys(" ").tick(half)
		}, "Alpha 1800, Alpha 1800", []int{0, half + 3600}},
		"a short stretch on each side joins the long one": {func(c *clockedTimer) {
			c.keys(" ").tick(8)
			pause(c, time.Hour)
			c.tick(51)
			pause(c, time.Hour)
			c.tick(3)
		}, "Alpha 62", []int{3600}},
		"a pause of 5:00 after a joined short stretch": {func(c *clockedTimer) {
			c.keys(" ").tick(9)
			pause(c, 45*time.Minute)
			c.tick(83)
			pause(c, long)
			c.tick(58)
		}, "Alpha 92, Alpha 58", []int{2700, 9 + 2700 + 83 + 300}},
		"the run still counts to 2 hours": {func(c *clockedTimer) {
			c.keys(" ").tick(3600)
			pause(c, time.Hour)
			c.tick(4000)
		}, "Alpha 3600, Alpha 3600", []int{0, 7200}},
	} {
		t.Run(name, func(t *testing.T) {
			c := newClocked(t, 25)
			tc.play(c)
			if c.state != Confirming {
				c.keys("s")
			}
			c.keys("y")
			if got := split(c.f); got != tc.want || c.state != Idle {
				t.Fatalf("saved %q (state %v), want %q", got, c.state, tc.want)
			}
			for i, s := range c.f.sessions {
				if want := noon.Add(length(tc.starts[i])); !s.start.Truncate(time.Second).Equal(want) {
					t.Errorf("session %d starts %v, want %v", i, s.start.Format("15:04:05"), want.Format("15:04:05"))
				}
			}
		})
	}
}

// B48: the save question shows the two halves as it shows a switch.
func TestB48SplitAtTheSaveQuestion(t *testing.T) {
	c := newClocked(t, 25)
	c.keys(" ").tick(1500).keys(" ").pass(time.Hour).keys(" ").tick(750).keys("s")
	if !strings.Contains(c.View(), "Alpha 25:00 · Alpha 12:30") {
		t.Errorf("no split:\n%s", c.View())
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

// breakOf is a pause or a sleep of up to an hour: often short, often close to
// 5 minutes.
func breakOf(r *rand.Rand) time.Duration {
	ms := []int{r.IntN(100_000), r.IntN(400_000), 295_000 + r.IntN(20_000), r.IntN(3_600_000)}[r.IntN(4)]
	return time.Duration(ms) * time.Millisecond
}

// B34 and B48: whatever is pressed, and however long the pauses and sleeps of
// the computer are, the sessions add up to the chosen length, each subject keeps
// the time it was selected, and no session lies outside the time the timer ran.
func TestB34SplittingGenerated(t *testing.T) {
	const seed = 34
	r := rand.New(rand.NewPCG(seed, 0))
	ways := map[string]int{}
	split, breaks := 0, 0
	for run := range 20000 {
		planned := 5 * (1 + r.IntN(3))
		c := newClocked(t, planned)
		c.keys([]string{"j", "k", "-"}[r.IntN(3)], " ")
		planned = c.plannedMinutes
		var log []string
		do := func(s string) { log = append(log, s) }
		for range 1 + r.IntN(10) {
			c.clock = c.clock.Add(time.Duration(r.IntN(900)) * time.Millisecond)
			switch n := r.IntN(13); {
			case n < 4:
				d := []int{r.IntN(12), r.IntN(12), r.IntN(20), r.IntN(90), r.IntN(400)}[r.IntN(5)]
				do(fmt.Sprint("tick ", d))
				c.tick(d)
			case n < 8:
				k := []string{"j", "k"}[r.IntN(2)]
				do(k)
				c.keys(k)
			case n < 11:
				do("space")
				c.keys(" ")
				if c.state == Paused { // up to an hour, often under 5 minutes
					c.clock = c.clock.Add(breakOf(r))
				}
			case n == 11: // the computer sleeps
				d := breakOf(r)
				do(fmt.Sprint("sleep ", d))
				c.clock = c.clock.Add(d)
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
		counted, at := append([]int(nil), c.counted...), append([]time.Time(nil), c.at...)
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
		ran := len(counted)
		for len(counted) < chosen { // a longer time typed follows the last second
			counted = append(counted, last)
			at = append(at, at[len(at)-1].Add(time.Second))
		}
		for i := 1; i < chosen; i++ {
			if longBreakBefore(at, i) {
				breaks++
				break
			}
		}
		msg := wrongSplit(c.f, counted[:chosen], at[:chosen], planned)
		if msg == "" && chosen <= ran {
			msg = outside(c.f, at[:chosen])
		}
		if msg != "" {
			t.Fatalf("seed %d run %d (%s, save %q with %d): %s\nsaved %+v of %v",
				seed, run, strings.Join(log, ", "), way, chosen, msg, c.f.sessions, c.f.habits)
		}
	}
	t.Logf("seed %d, saved with %v, %d runs split, %d with a long break", seed, ways, split, breaks)
	if ways["p"] == 0 || ways["c"] == 0 || ways["e"] == 0 || split < 1000 || breaks < 500 {
		t.Errorf("the generator does not reach every way of saving")
	}
}

// longBreakBefore reports whether 5 minutes or more lie between counted second
// i-1 and i, each a second long and ending at its time in at.
func longBreakBefore(at []time.Time, i int) bool {
	return at[i].Sub(at[i-1])-time.Second >= 5*time.Minute
}

// wrongSplit says what is wrong with the saved sessions of a run whose counted
// seconds, cut or filled to the chosen length, were on these subjects and ended
// at these times.
func wrongSplit(f *fakeClient, counted []int, at []time.Time, planned int) string {
	// A stretch is on one subject, without a long break.
	type stretch struct{ habit, seconds int }
	var runs []stretch
	for i, h := range counted {
		if n := len(runs); n > 0 && runs[n-1].habit == h && !longBreakBefore(at, i) {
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
		case i > 0:
			// The server keeps whole seconds.
			prev := f.sessions[i-1]
			end := prev.start.Truncate(time.Second).Add(length(prev.actual))
			start := s.start.Truncate(time.Second)
			if !s.start.After(prev.start) || start.Before(end) {
				return fmt.Sprintf("session %d starts %v, session %d ends %v", i, start, i-1, end)
			}
			// Neighbours on one subject lie 5 minutes or more apart.
			if f.habits[i-1] == h && s.start.Sub(prev.start.Add(length(prev.actual))) < 5*time.Minute {
				return fmt.Sprintf("sessions %d and %d share a subject", i-1, i)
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
		// Each stretch is made of whole sessions of its subject.
		i := 0
		for _, r := range runs {
			for left := r.seconds; left > 0; i++ {
				if i == len(f.sessions) || f.habits[i] != r.habit || f.sessions[i].actual > left {
					return fmt.Sprintf("want %v", runs)
				}
				left -= f.sessions[i].actual
			}
		}
	}
	return ""
}

// outside says which session lies outside the time the timer ran by more than
// its short pauses and the stretches under 10 s joined to it: one on each side,
// each across a long break, makes under 20 s.
func outside(f *fakeClient, at []time.Time) string {
	for i, s := range f.sessions {
		end := s.start.Add(length(s.actual))
		var ran, short time.Duration
		last := noon // the run began here
		for _, to := range at {
			from := to.Add(-time.Second)
			if d := minTime(to, end).Sub(maxTime(from, s.start)); d > 0 {
				ran += d
			}
			if from.Sub(last) < 5*time.Minute {
				if d := minTime(from, end).Sub(maxTime(last, s.start)); d > 0 {
					short += d
				}
			}
			last = to
		}
		if out := length(s.actual) - ran - short; out >= 20*time.Second {
			return fmt.Sprintf("session %d (%v, %d s) lies %v outside the time the timer ran", i, s.start.Format("15:04:05"), s.actual, out)
		}
	}
	return ""
}

func minTime(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

func maxTime(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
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
