package timer

import (
	"io"
	"math/rand/v2"
	"os"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/api"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/common"
	tea "github.com/charmbracelet/bubbletea"
)

type saved struct {
	planned, actual, overtime int
	completed                 bool
	start                     time.Time
}

type fakeClient struct {
	sessions []saved
	habits   []int // the subject of each of sessions
	keepErr  error // KeepSessions fails with this
	result   api.PendingResult
	sends    int
	taken    bool // a timer runs in another window
	// writes counts the writes of the live status, which run side by side.
	writes   atomic.Int32
	switched atomic.Int32 // the subject last written to it
}

func (f *fakeClient) ListHabits() ([]common.Habit, error) { return nil, nil }

func (f *fakeClient) GetLiveState() (*common.LiveState, error)     { return nil, nil }
func (f *fakeClient) StartLiveState(int, int, time.Time) error     { f.writes.Add(1); return nil }
func (f *fakeClient) PatchLiveState(string, *time.Time, int) error { f.writes.Add(1); return nil }
func (f *fakeClient) HeartbeatLiveState() error                    { f.writes.Add(1); return nil }
func (f *fakeClient) ClearLiveState() error                        { f.writes.Add(1); return nil }
func (f *fakeClient) PutLiveState(string, int, int, time.Time, int) error {
	f.writes.Add(1)
	return nil
}
func (f *fakeClient) SwitchLiveHabit(id int) error {
	f.writes.Add(1)
	f.switched.Store(int32(id))
	return nil
}

func (f *fakeClient) NewRun(time.Time) *api.Run { return nil }
func (f *fakeClient) FreeRuns() []*api.Run      { return nil }
func (f *fakeClient) FinishSaving(*api.Run)     {}
func (f *fakeClient) LockRunning() (func(), bool) {
	return func() {}, !f.taken
}

func (f *fakeClient) KeepSessions(sessions []api.NewSession) error {
	if f.keepErr != nil {
		return f.keepErr
	}
	for _, s := range sessions {
		f.habits = append(f.habits, s.HabitID)
		f.sessions = append(f.sessions, saved{s.PlannedMinutes, s.ActualSeconds, s.OvertimeSeconds, s.Completed, s.Start})
	}
	return nil
}

func (f *fakeClient) SendPending() api.PendingResult {
	f.sends++
	return f.result
}

func press(m Model, key string) Model {
	msg := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(key)}
	switch key {
	case "enter":
		msg = tea.KeyMsg{Type: tea.KeyEnter}
	case "esc":
		msg = tea.KeyMsg{Type: tea.KeyEsc}
	}
	m, _ = m.Update(msg)
	return m
}

// run delivers one tick per second of d.
func run(m Model, d time.Duration) Model {
	for i := 0; i < secs(d); i++ {
		m, _ = m.Update(TickMsg{gen: m.tickGen})
	}
	return m
}

// away is m after an hour without keyboard or mouse input.
func away(m Model) Model {
	m, _ = m.Update(idleMsg{idle: time.Hour})
	return m
}

// started returns a running timer with the given planned minutes.
func started(planned int) (Model, *fakeClient) {
	f := &fakeClient{}
	m := Model{client: f, plannedMinutes: planned, habit: common.Habit{ID: 1}}
	return press(m, " "), f
}

func TestNoQuestionWhenPlannedTimeRunsOut(t *testing.T) {
	m, _ := started(25)
	m = run(m, 2*time.Hour-time.Second)
	if m.asking || !m.IsRunning() {
		t.Fatalf("asking=%v state=%v, want a running timer and no question, well past the planned time", m.asking, m.state)
	}
}

func TestUnansweredPausesAndStopsCounting(t *testing.T) {
	m, _ := started(25)
	// Left running for an hour after the question.
	m = run(away(run(m, idleAsk)), time.Hour)
	if m.state != Paused || !m.missed {
		t.Fatalf("state=%v missed=%v, want paused after a missed question", m.state, m.missed)
	}
	if m.elapsed != secs(idleAsk+answerWindow) || m.lastAnswer != 0 {
		t.Fatalf("elapsed=%d lastAnswer=%d", m.elapsed, m.lastAnswer)
	}
	if m = press(m, " "); m.state != Paused {
		t.Fatal("space resumed without a choice")
	}
}

// missedAfterAnswer answers the question at 30:00 and misses the next one.
func missedAfterAnswer() (Model, *fakeClient) {
	m, f := started(25)
	m = press(away(run(m, 30*time.Minute)), "y")
	return run(away(run(m, 20*time.Minute)), time.Hour), f
}

func TestMissedCheckChoices(t *testing.T) {
	confirmed := secs(30 * time.Minute)
	all := confirmed + secs(20*time.Minute+answerWindow)

	m, _ := missedAfterAnswer()
	if m.elapsed != all || m.lastAnswer != confirmed {
		t.Fatalf("elapsed=%d lastAnswer=%d", m.elapsed, m.lastAnswer)
	}

	yes := press(m, "y")
	if yes.state != Overtime || yes.lastAnswer != all || yes.missed {
		t.Fatalf("y: state=%v lastAnswer=%d", yes.state, yes.lastAnswer)
	}

	no := press(m, "n")
	if no.state != Paused || no.elapsed != confirmed || no.missed {
		t.Fatalf("n: state=%v elapsed=%d", no.state, no.elapsed)
	}
	no = run(press(no, " "), time.Minute)
	if no.elapsed != confirmed+60 {
		t.Fatalf("n then resume: elapsed=%d", no.elapsed)
	}

	for key, want := range map[string]int{"c": confirmed, "p": 25 * 60, "y": all} {
		m, f := missedAfterAnswer()
		press(press(m, "s"), key)
		if len(f.sessions) != 1 || f.sessions[0].actual != want {
			t.Fatalf("stop then %s: saved %+v, want %d s", key, f.sessions, want)
		}
	}
}

func TestPausedTimeIsNotCountedOrAsked(t *testing.T) {
	m, _ := started(25)
	m = press(run(m, 10*time.Minute), " ")
	m = run(m, 6*time.Hour)
	if m.elapsed != secs(10*time.Minute) || m.asking || m.missed {
		t.Fatalf("elapsed=%d asking=%v missed=%v", m.elapsed, m.asking, m.missed)
	}
	// Resuming counts as an answer, so idle time asks again only 15 minutes of
	// timer time after it; the 6 paused hours count for nothing.
	m = run(press(m, " "), idleAsk-time.Second)
	if away(m).asking {
		t.Fatal("asked before 15 min of timer time since the resume")
	}
	m = away(run(m, time.Second))
	if !m.asking || m.elapsed != secs(10*time.Minute+idleAsk) {
		t.Fatalf("elapsed=%d asking=%v", m.elapsed, m.asking)
	}
}

func TestIdleOnlyAsksSooner(t *testing.T) {
	idle := func(m Model, d time.Duration) Model {
		m, _ = m.Update(idleMsg{idle: d})
		return m
	}

	m, _ := started(60)
	m = run(m, 20*time.Minute)
	if idle(m, idleAsk-time.Second).asking {
		t.Fatal("asked below the idle threshold")
	}
	m = idle(m, 3*time.Hour)
	if !m.asking || m.elapsed != secs(20*time.Minute) {
		t.Fatalf("asking=%v elapsed=%d, want a question and no time removed", m.asking, m.elapsed)
	}
	m = press(m, "y")
	// Idle time older than the last answer must not ask again.
	if idle(run(m, time.Minute), time.Hour).asking {
		t.Fatal("asked again right after an answer")
	}
}

func TestStopLate(t *testing.T) {
	m, f := started(25)
	begun := m.startedAt
	m = press(run(m, 35*time.Minute), "s")
	press(m, "p")
	got := f.sessions[0]
	if got.actual != 25*60 || got.overtime != 0 || !got.completed || !got.start.Equal(begun) {
		t.Fatalf("planned: %+v", got)
	}

	m, f = started(25)
	m = press(press(run(m, 35*time.Minute), "s"), "e")
	for _, r := range "1:30" {
		m = press(m, string(r))
	}
	if m = press(m, "enter"); m.state != Idle {
		t.Fatalf("state=%v after entering a time", m.state)
	}
	if got := f.sessions[0]; got.actual != 90*60 || got.overtime != 65*60 {
		t.Fatalf("entered: %+v", got)
	}
}

func TestStopOnTimeOffersOnlySaveOrDiscard(t *testing.T) {
	m, f := started(25)
	m = press(run(m, 10*time.Minute), "s")
	m = press(press(press(m, "p"), "e"), "c")
	if m.state != Confirming || m.entering || len(f.sessions) != 0 {
		t.Fatalf("state=%v entering=%v saved=%v", m.state, m.entering, f.sessions)
	}
	press(m, "y")
	if got := f.sessions[0]; got.actual != 10*60 || got.completed {
		t.Fatalf("saved %+v", got)
	}
}

func TestParseStudyTime(t *testing.T) {
	for in, want := range map[string]int{"90": 5400, "90m": 5400, "1h30m": 5400, "1:30": 5400, "2h": 7200} {
		if got, ok := parseStudyTime(in); !ok || got != want {
			t.Errorf("%q = %d, %v", in, got, ok)
		}
	}
	for _, in := range []string{"", "0", "-5", "abc", "1:75", "1:5", "25h", "17h", "16:01", "999999999999"} {
		if got, ok := parseStudyTime(in); ok {
			t.Errorf("%q accepted as %d", in, got)
		}
	}
}

func TestEscOnTheSavePromptKeepsTheSession(t *testing.T) {
	m, f := started(25)
	m = run(m, 10*time.Minute)
	m = press(m, "s")
	m = press(m, "esc")
	if !m.IsConfirming() || m.lastErr == "" {
		t.Fatalf("esc should keep the prompt and say what to press: confirming=%v err=%q", m.IsConfirming(), m.lastErr)
	}
	m = press(m, "y")
	if len(f.sessions) != 1 || f.sessions[0].actual != 600 {
		t.Errorf("saved %+v, want the 10 minutes", f.sessions)
	}
}

func TestUnsavedIsTheSessionInProgressOrAwaitingSave(t *testing.T) {
	m, _ := started(25)
	m = run(m, 3*time.Minute)
	if s := m.Unsaved(); len(s) != 1 || s[0].ActualSeconds != 180 {
		t.Fatalf("running: %+v", s)
	}
	m = press(m, "s")
	if s := m.Unsaved(); len(s) != 1 || s[0].ActualSeconds != 180 {
		t.Fatalf("at the save prompt: %+v", s)
	}
	m = press(m, "x")
	if len(m.Unsaved()) != 0 {
		t.Fatal("discarded, still unsaved")
	}
}

// limit is the longest a run may count. The tests of it use only what the timer
// had before, so that they run on the old code too.
const limit = 2 * time.Hour

// rung runs cmd and the commands of its batch, and counts the bells.
func rung(t *testing.T, cmd tea.Cmd) int {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout := os.Stdout
	os.Stdout = w
	defer func() { os.Stdout = stdout }()
	var exec func(tea.Cmd)
	exec = func(cmd tea.Cmd) {
		if cmd == nil {
			return
		}
		if batch, ok := cmd().(tea.BatchMsg); ok {
			for _, c := range batch {
				exec(c)
			}
		}
	}
	exec(cmd)
	w.Close()
	out, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	return strings.Count(string(out), "\a")
}

// B44: at 2:00:00 counted the run stops as with s, after overtime or, with a
// plan of 2 hours, without any.
func TestB44TwoHoursStopsTheRun(t *testing.T) {
	for planned, before := range map[int]TimerState{25: Overtime, 120: Running} {
		s := &slowLive{wait: func() {}}
		m := press(Model{client: s, plannedMinutes: planned, habit: common.Habit{ID: 1}, width: 72, height: 22}, " ")
		m = run(m, limit-time.Second)
		if m.state != before {
			t.Fatalf("plan %d: state %v a second before the limit, want %v", planned, m.state, before)
		}
		m, cmd := m.Update(TickMsg{gen: m.tickGen})
		if m.state != Confirming || m.elapsed != secs(limit) || m.missed {
			t.Fatalf("plan %d: state %v, elapsed %d, missed %v, want the save question at 2 h", planned, m.state, m.elapsed, m.missed)
		}
		if n := rung(t, cmd); n != 3 {
			t.Errorf("plan %d: %d bells", planned, n)
		}
		if w := s.writes(); w[len(w)-1] != "idle" {
			t.Errorf("plan %d: live status writes %v, want idle last", planned, w)
		}
		view := m.View()
		if !showsBig(view, "2:00:00") || !strings.Contains(view, "save this session?") ||
			!strings.Contains(view, "A session lasts at most 2 hours.") {
			t.Errorf("plan %d:\n%s", planned, view)
		}
		if m = run(m, time.Hour); m.elapsed != secs(limit) {
			t.Errorf("plan %d: counted on to %d", planned, m.elapsed)
		}
	}
}

// B44: paused time does not count.
func TestB44PausedTimeDoesNotCount(t *testing.T) {
	m, _ := started(25)
	m = press(run(m, time.Hour), " ")
	m = press(run(m, 3*time.Hour), " ")
	if m = run(m, time.Hour-time.Second); !m.IsRunning() {
		t.Fatalf("state %v at %d s counted", m.state, m.elapsed)
	}
	if m = run(m, time.Second); m.state != Confirming || m.elapsed != secs(limit) {
		t.Fatalf("state %v, elapsed %d", m.state, m.elapsed)
	}
}

// B44: a question open when the run stops counts as missed: the same choices are
// offered, also when its answer time ran out on that very second.
func TestB44OpenQuestionCountsAsMissed(t *testing.T) {
	for _, asked := range []time.Duration{110 * time.Minute, 115 * time.Minute} {
		stopped := func() (Model, *fakeClient) {
			m, f := started(25)
			m = press(away(run(m, time.Hour)), "y")
			m = away(run(m, asked-time.Hour))
			return run(m, limit-asked), f
		}
		m, _ := stopped()
		if m.state != Confirming || m.elapsed != secs(limit) || !m.missed || m.lastAnswer != 3600 {
			t.Fatalf("asked at %v: state %v, elapsed %d, missed %v, answered at %d", asked, m.state, m.elapsed, m.missed, m.lastAnswer)
		}
		var keys []string
		for _, k := range m.helpKeys() {
			keys = append(keys, k.key)
		}
		if !slices.Equal(keys, []string{"y", "c", "p", "e", "x"}) {
			t.Errorf("asked at %v: keys %v", asked, keys)
		}
		if !strings.Contains(m.View(), "1:00:00 confirmed · 1:00:00 unanswered") {
			t.Errorf("asked at %v:\n%s", asked, m.View())
		}
		for way, want := range map[string]int{"y": 7200, "c": 3600, "p": 1500, "e": 5400, "x": 0} {
			m, f := stopped()
			m = press(m, way)
			if way == "e" {
				for _, r := range "1:30" {
					m = press(m, string(r))
				}
				m = press(m, "enter")
			}
			got := 0
			for _, s := range f.sessions {
				got += s.actual
			}
			if m.state != Idle || got != want {
				t.Errorf("asked at %v, %s: state %v, saved %d s, want %d", asked, way, m.state, got, want)
			}
		}
	}
}

// B44: a typed study time is at most 2 hours.
func TestB44TypedTimeIsAtMostTwoHours(t *testing.T) {
	m, f := started(25)
	m = press(run(m, limit), "e")
	enter := func(text string) {
		m.entry = ""
		for _, r := range text {
			m = press(m, string(r))
		}
		m = press(m, "enter")
	}
	for _, text := range []string{"2:01", "121", "3h"} {
		enter(text)
		if m.state != Confirming || m.lastErr != "Enter at most 2 hours: minutes, 1h30m or 1:30" || len(f.sessions) != 0 {
			t.Fatalf("%q: state %v, %q, saved %v", text, m.state, m.lastErr, f.sessions)
		}
	}
	enter("2:00")
	if m.state != Idle || len(f.sessions) != 1 || f.sessions[0].actual != 7200 {
		t.Errorf("2:00: state %v, %q, saved %+v", m.state, m.lastErr, f.sessions)
	}
}

// B44: choosing a subject elsewhere does not change the one at the save question.
func TestB44SubjectStaysAtTheSaveQuestion(t *testing.T) {
	m := loaded(Model{client: &fakeClient{}, plannedMinutes: 25}, art, maths)
	m = run(press(m, " "), limit)
	if m, _ = m.Update(common.HabitSelectedMsg{ID: maths.ID}); m.state != Confirming || m.habit != art {
		t.Errorf("state %v, subject %q", m.state, m.habit.Name)
	}
}

// B44: whatever is pressed, a run never counts past 2 hours and the plan stays
// within 5 to 120 minutes.
func TestB44GeneratedKeysNeverPassTwoHours(t *testing.T) {
	const seed = 44
	keys := []string{" ", " ", "s", "j", "k", "+", "+", "-", "r", "x", "y", "c", "p", "n", "idle", "tick", "tick", "tick"}
	stops := 0
	for row := range 5000 {
		r := rand.New(rand.NewPCG(seed, uint64(row)))
		f := &fakeClient{}
		m := loaded(Model{client: f, plannedMinutes: []int{5, 25, 120}[r.IntN(3)]}, art, maths)
		var pressed []string
		for range 40 {
			k := keys[r.IntN(len(keys))]
			pressed = append(pressed, k)
			before := m.state
			switch k {
			case "tick":
				m = run(m, time.Duration(1+r.IntN(5000))*time.Second)
				if before != Confirming && m.state == Confirming {
					stops++
				}
			case "idle":
				m = away(m)
			default:
				m = press(m, k)
			}
			if m.elapsed > 7200 || (m.IsActive() && m.elapsed == 7200) || m.plannedMinutes < 5 || m.plannedMinutes > 120 {
				t.Fatalf("seed %d row %d: state %v, %d s of %d min after %q", seed, row, m.state, m.elapsed, m.plannedMinutes, pressed)
			}
		}
		for _, s := range f.sessions {
			if s.actual > 7200 {
				t.Fatalf("seed %d row %d: saved %+v after %q", seed, row, s, pressed)
			}
		}
	}
	t.Logf("seed %d: 5000 rows, stopped at 2 h %d times", seed, stops)
	if stops < 500 {
		t.Errorf("the generator stopped at 2 h only %d times", stops)
	}
}

// B45: r does nothing in the Timer. At the save question it gets the answer of
// any other key.
func TestB45NoReset(t *testing.T) {
	at := func(keys []string, d time.Duration) Model {
		m := Model{client: &fakeClient{}, plannedMinutes: 25, habit: common.Habit{ID: 1}}
		for _, k := range keys {
			m = press(m, k)
		}
		return run(m, d)
	}
	for name, m := range map[string]Model{
		"idle":            at(nil, 0),
		"just started":    at([]string{" "}, 0),
		"running":         at([]string{" "}, time.Minute),
		"paused":          press(at([]string{" "}, time.Minute), " "),
		"overtime":        at([]string{" "}, 30*time.Minute),
		"asking":          away(at([]string{" "}, idleAsk)),
		"missed":          at([]string{" "}, 0),
		"at the question": press(at([]string{" "}, time.Minute), "s"),
	} {
		if name == "missed" {
			m = run(away(run(m, idleAsk)), answerWindow)
		}
		after, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("r")})
		if after.state != m.state || after.elapsed != m.elapsed || after.asking != m.asking || after.missed != m.missed || cmd != nil {
			t.Errorf("%s: r made state %v of %v, %d s of %d, a command %v", name, after.state, m.state, after.elapsed, m.elapsed, cmd != nil)
		}
		if m.state != Confirming && after.View() != m.View() {
			t.Errorf("%s: r changed the screen:\n%s", name, after.View())
		}
		for _, k := range m.helpKeys() {
			if k.key == "r" || strings.Contains(k.desc, "reset") {
				t.Errorf("%s: the keys offer %s %s", name, k.key, k.desc)
			}
		}
	}
}
