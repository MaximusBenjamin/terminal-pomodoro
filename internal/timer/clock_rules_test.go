package timer

import (
	"errors"
	"math/rand/v2"
	"strings"
	"testing"
	"time"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/api"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/common"
)

// B12 for every second up to past the longest session.
func TestB12ClockAtEverySecond(t *testing.T) {
	m := Model{client: &fakeClient{}, state: Confirming}
	for s := 0; s <= 961*60; s++ {
		m.elapsed = s
		if !showsBig(m.renderBigTime(), wantClock(s)) {
			t.Fatalf("at %d s: want %s\n%s", s, wantClock(s), m.renderBigTime())
		}
	}
}

// B15 over generated runs: however the pauses fall, the seconds counted plus the
// unfinished one are the time the timer ran. The clock is made up: time passes
// by moving secondStart back.
func TestB15GeneratedPausesLoseNoTime(t *testing.T) {
	for seed := range uint64(3000) {
		r := rand.New(rand.NewPCG(seed, 15))
		m, _ := started(960)
		var ran time.Duration
		pauses := 1 + r.IntN(40)
		for range pauses {
			// Run for length, delivering each tick when it falls due. Whole
			// milliseconds, kept off the second boundary so that the few
			// microseconds the test itself takes cannot matter.
			length := time.Duration(r.IntN(3000)) * time.Millisecond
			ran += length
			into := m.spent // how far into the current second
			for into+length >= time.Second {
				length -= time.Second - into
				into = 0
				m, _ = m.Update(TickMsg{gen: m.tickGen})
			}
			if into+length > 990*time.Millisecond {
				ran -= into + length - 990*time.Millisecond
				length = 990*time.Millisecond - into
			}
			m.secondStart = time.Now().Add(-into - length)
			m = press(m, " ") // pause
			if m.state != Paused {
				t.Fatalf("seed %d: state %v after space", seed, m.state)
			}
			m = press(m, " ") // resume
		}
		counted := time.Duration(m.elapsed)*time.Second + m.spent
		if d := (counted - ran).Abs(); d > time.Duration(pauses)*time.Millisecond {
			t.Fatalf("seed %d: counted %v of %v running after %d pauses", seed, counted, ran, pauses)
		}
	}
}

// B15: the unfinished second is at most 999 ms, however late the tick is.
func TestB15UnfinishedSecondIsAtMost999ms(t *testing.T) {
	m, _ := started(25)
	m.secondStart = time.Now().Add(-time.Hour) // a tick that never came
	if m = press(m, " "); m.spent != 999*time.Millisecond {
		t.Fatalf("kept %v of a second", m.spent)
	}
	if m = press(m, " "); m.elapsed != 0 {
		t.Fatalf("counted %d s", m.elapsed)
	}
}

// B15: setting the computer's clock changes nothing, as the second is measured
// with Go's monotonic reading (printed as "m=+…").
func TestB15SecondIsMeasuredMonotonically(t *testing.T) {
	m, _ := started(25)
	check := func(when string) {
		t.Helper()
		if !strings.Contains(m.secondStart.String(), " m=") {
			t.Errorf("%s: no monotonic reading in %v", when, m.secondStart)
		}
	}
	check("start")
	m = run(m, time.Second)
	check("tick")
	m = press(press(m, " "), " ")
	check("resume")
}

// flakyClient saves, keeps for later or refuses, as the generator says.
type flakyClient struct {
	fakeClient
	r *rand.Rand
}

func (c *flakyClient) CreateSession(int, int, int, int, bool, time.Time) error {
	return [...]error{nil, api.ErrQueued, errors.New("refused")}[c.r.IntN(3)]
}

// B14 and B13 over generated key presses: a run in progress never shows a
// warning, an idle timer shows at most the offline text, and the plan stays
// within 5 to 960.
func TestB14B13GeneratedKeysLeaveNoStaleWarning(t *testing.T) {
	keys := []string{" ", " ", "s", "r", "x", "y", "c", "p", "e", "n", "esc", "enter", "1", "h", "j", "+", "+", "-", "tick", "tick", "tick", "sent"}
	for seed := range uint64(4000) {
		r := rand.New(rand.NewPCG(seed, 14))
		m := Model{client: &flakyClient{r: r}, plannedMinutes: []int{5, 25, 950, 960}[r.IntN(4)]}
		m.SetHabits([]common.Habit{art, maths})
		var pressed []string
		for range 120 {
			k := keys[r.IntN(len(keys))]
			pressed = append(pressed, k)
			switch k {
			case "tick":
				m = run(m, time.Duration(1+r.IntN(200))*time.Second)
			case "sent":
				m, _ = m.Update(common.PendingMsg{Sent: 1, Left: r.IntN(2)})
			default:
				m = press(m, k)
			}
			switch {
			case m.plannedMinutes < 5 || m.plannedMinutes > 960:
				t.Fatalf("seed %d: planned %d after %q", seed, m.plannedMinutes, pressed)
			case m.IsActive() && m.lastErr != "":
				t.Fatalf("seed %d: a run shows %q after %q", seed, m.lastErr, pressed)
			case m.state == Idle && m.lastErr != "" && m.lastErr != offlineText:
				t.Fatalf("seed %d: idle shows %q after %q", seed, m.lastErr, pressed)
			}
		}
	}
}

// B14: the offline text goes only when nothing waits, and no other text goes
// with it.
func TestB14PendingClearsOnlyTheOfflineText(t *testing.T) {
	for _, c := range []struct {
		text, want string
		left       int
	}{
		{offlineText, "", 0},
		{offlineText, offlineText, 1},
		{"Could not save session", "Could not save session", 0},
	} {
		m := Model{client: &fakeClient{}, lastErr: c.text}
		if m, _ = m.Update(common.PendingMsg{Left: c.left}); m.lastErr != c.want {
			t.Errorf("%q with %d left: %q", c.text, c.left, m.lastErr)
		}
	}
}
