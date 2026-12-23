package timer

import (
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
}

func (f *fakeClient) ListHabits() ([]common.Habit, error) { return nil, nil }

func (f *fakeClient) GetLiveState() (*common.LiveState, error)     { return nil, nil }
func (f *fakeClient) StartLiveState(int, int, time.Time) error     { return nil }
func (f *fakeClient) PatchLiveState(string, *time.Time, int) error { return nil }
func (f *fakeClient) HeartbeatLiveState() error                    { return nil }
func (f *fakeClient) ClearLiveState() error                        { return nil }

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

// started returns a running timer with the given planned minutes.
func started(planned int) (Model, *fakeClient) {
	f := &fakeClient{}
	m := Model{client: f, plannedMinutes: planned, habit: common.Habit{ID: 1}}
	return press(m, " "), f
}

func TestNoQuestionWhenPlannedTimeRunsOut(t *testing.T) {
	m, _ := started(25)
	m = run(m, 2*time.Hour-time.Second)
	if m.asking {
		t.Fatal("asked before 2 h, well past the planned time")
	}
	m = run(m, time.Second)
	if !m.asking || !m.IsRunning() {
		t.Fatalf("asking=%v state=%v, want an open question on a running timer at 2 h", m.asking, m.state)
	}
}

func TestAsksAtLeastEveryTwoHours(t *testing.T) {
	m, _ := started(300)
	for i := 1; i <= 2; i++ {
		m = run(m, 2*time.Hour-time.Second)
		if m.asking {
			t.Fatalf("round %d: asked too early", i)
		}
		m = run(m, time.Second)
		if !m.asking {
			t.Fatalf("round %d: not asked at 2 h", i)
		}
		m = press(m, "y")
		if m.asking || m.lastAnswer != i*secs(2*time.Hour) {
			t.Fatalf("round %d: asking=%v lastAnswer=%d", i, m.asking, m.lastAnswer)
		}
	}
}

func TestAnsweringAnIdleQuestionRestartsTheTwoHours(t *testing.T) {
	m, _ := started(25)
	m = run(m, 45*time.Minute)
	m, _ = m.Update(idleMsg{idle: time.Hour})
	if !m.asking {
		t.Fatal("idle did not ask")
	}
	m = press(m, "y")
	m = run(m, 2*time.Hour-time.Second)
	if m.asking {
		t.Fatal("asked again too early")
	}
	if m = run(m, time.Second); !m.asking {
		t.Fatal("not asked 2 h after the answer")
	}
}

func TestUnansweredPausesAndStopsCounting(t *testing.T) {
	m, _ := started(25)
	// Left running for hours, as while gaming: no idle reports are needed.
	m = run(m, 5*time.Hour)
	if m.state != Paused || !m.missed {
		t.Fatalf("state=%v missed=%v, want paused after a missed question", m.state, m.missed)
	}
	if m.elapsed != secs(2*time.Hour+10*time.Minute) || m.lastAnswer != 0 {
		t.Fatalf("elapsed=%d lastAnswer=%d", m.elapsed, m.lastAnswer)
	}
	if m = press(m, " "); m.state != Paused {
		t.Fatal("space resumed without a choice")
	}
}

// missedAfterAnswer answers the question at 2:00:00 and misses the next one.
func missedAfterAnswer() (Model, *fakeClient) {
	m, f := started(25)
	m = press(run(m, 2*time.Hour), "y")
	return run(m, 3*time.Hour), f
}

func TestMissedCheckChoices(t *testing.T) {
	confirmed := secs(2 * time.Hour)
	all := confirmed + secs(2*time.Hour+10*time.Minute)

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
	// Resuming counts as an answer, so the next question is 2 h of timer time
	// after the resume; the 6 paused hours count for nothing.
	m = run(press(m, " "), 2*time.Hour-time.Second)
	if m.asking {
		t.Fatal("asked before 2 h of timer time since the resume")
	}
	m = run(m, time.Second)
	if !m.asking || m.elapsed != secs(10*time.Minute+2*time.Hour) {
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

func TestARunTpomWasClosedDuringIsOfferedForSaving(t *testing.T) {
	f := &fakeClient{}
	m := Model{client: f, plannedMinutes: 25, habits: []common.Habit{{ID: 1}, {ID: 7, Name: "art"}}}
	now := time.Now()
	ls := &common.LiveState{State: "running", Active: true, Source: "terminal", HabitID: 7, PlannedMinutes: 50,
		StartedAt: now.Add(-40 * time.Minute), UpdatedAt: now.Add(-10 * time.Minute)}

	// Another terminal still running (fresh heartbeat): left alone.
	fresh := *ls
	fresh.UpdatedAt = now.Add(-5 * time.Second)
	if got, _ := m.handleRemoteLive(remoteLiveMsg{ls: &fresh, ok: true}); got.IsConfirming() {
		t.Fatal("a run with a fresh heartbeat was taken over")
	}

	m, _ = m.handleRemoteLive(remoteLiveMsg{ls: ls, ok: true})
	if !m.IsConfirming() || m.elapsed != 30*60 || m.habit.ID != 7 || m.plannedMinutes != 50 {
		t.Fatalf("confirming=%v elapsed=%d habit=%d planned=%d", m.IsConfirming(), m.elapsed, m.habit.ID, m.plannedMinutes)
	}
	m = press(m, "y")
	if len(f.sessions) != 1 || f.sessions[0].actual != 1800 {
		t.Fatalf("saved %+v, want 30 minutes", f.sessions)
	}
	if end := f.sessions[0].start.Add(30 * time.Minute); end.Sub(ls.UpdatedAt).Abs() > time.Second {
		t.Errorf("session ends %v, want at the last heartbeat %v", end, ls.UpdatedAt)
	}
}

func TestUnsavedIsTheSessionInProgressOrAwaitingSave(t *testing.T) {
	m, _ := started(25)
	m = run(m, 3*time.Minute)
	if _, _, s, _, ok := m.Unsaved(); !ok || s != 180 {
		t.Fatalf("running: %d %v", s, ok)
	}
	m = press(m, "s")
	if _, _, s, _, ok := m.Unsaved(); !ok || s != 180 {
		t.Fatalf("at the save prompt: %d %v", s, ok)
	}
	m = press(m, "x")
	if _, _, _, _, ok := m.Unsaved(); ok {
		t.Fatal("discarded, still unsaved")
	}
}
