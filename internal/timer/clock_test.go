package timer

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/api"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/common"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// wantClock is what the big digits should read for a time in seconds.
func wantClock(s int) string {
	if s < 100*60 {
		return fmt.Sprintf("%02d:%02d", s/60, s%60)
	}
	return fmt.Sprintf("%d:%02d:%02d", s/3600, s/60%60, s%60)
}

// bigRows spells text ("1:40:00") in the big digits, one string per line.
func bigRows(text string) [3]string {
	var rows [3]string
	for row := range rows {
		var parts []string
		for _, r := range text {
			if r == ':' {
				parts = append(parts, bigColon[row])
			} else {
				parts = append(parts, bigDigits[r-'0'][row])
			}
		}
		rows[row] = strings.TrimSpace(strings.Join(parts, " "))
	}
	return rows
}

// showsBig reports whether the view's big digits read exactly text.
func showsBig(view, text string) bool {
	lines := strings.Split(ansi.Strip(view), "\n")
	want := bigRows(text)
	for i := 0; i+2 < len(lines); i++ {
		if strings.TrimSpace(lines[i]) == want[0] && strings.TrimSpace(lines[i+1]) == want[1] &&
			strings.TrimSpace(lines[i+2]) == want[2] {
			return true
		}
	}
	return false
}

// B12: the big digits read the real time, counting down, in overtime, paused,
// at the save question and mirrored from a phone, and fit 40 columns.
func TestB12ClockShowsTheRealTime(t *testing.T) {
	const most = 960 * 60
	for _, s := range []int{0, 59, 59 * 60, 99*60 + 59, 100 * 60, 129*60 + 59, 600 * 60, most} {
		cases := map[string]Model{
			"counting down":   {state: Running, plannedMinutes: 960, elapsed: most - s},
			"paused":          {state: Paused, plannedMinutes: 960, elapsed: most - s},
			"overtime":        {state: Overtime, elapsed: s},
			"paused overtime": {state: Paused, elapsed: s},
			"save question":   {state: Confirming, plannedMinutes: 25, elapsed: s},
			"mirrored overtime": {remote: &common.LiveState{
				State: "overtime", PlannedMinutes: 0, ElapsedBaseSeconds: s, Source: "ios"}},
		}
		if s > 0 {
			cases["mirrored"] = Model{remote: &common.LiveState{
				State: "paused", PlannedMinutes: 960, ElapsedBaseSeconds: most - s, Source: "ios"}}
		}
		for name, m := range cases {
			// An 80x24 terminal and a 40 column one (the app takes 8 off).
			for _, width := range []int{72, 32} {
				m.client, m.width, m.height = &fakeClient{}, width, 22
				m.habit = common.Habit{ID: 1, Name: "Maths"}
				view := m.View()
				if !showsBig(view, wantClock(s)) {
					t.Errorf("%s at %d s: want %s\n%s", name, s, wantClock(s), view)
				}
				if w := lipgloss.Width(view); w > width {
					t.Errorf("%s at %d s: %d columns wide, want at most %d", name, s, w, width)
				}
			}
		}
	}
}

// B13: + stops at 960 minutes, and a session of that plan can be saved.
func TestB13PlanStopsAtTheMaximum(t *testing.T) {
	f := &fakeClient{}
	m := Model{client: f, plannedMinutes: 25, habit: common.Habit{ID: 1}}
	for range 400 {
		m = press(m, "+")
	}
	if m.plannedMinutes != 960 {
		t.Fatalf("planned %d minutes after 400 presses of +, want 960", m.plannedMinutes)
	}
	m = press(run(press(m, " "), 2*time.Second), "s")
	press(m, "y")
	if len(f.sessions) != 1 || f.sessions[0].planned != 960 || f.sessions[0].actual != 2 {
		t.Fatalf("saved %+v, want 2 s of a 960 minute plan", f.sessions)
	}
	if m = press(press(m, "x"), "-"); m.plannedMinutes != 955 {
		t.Errorf("planned %d after one -, want 955", m.plannedMinutes)
	}
}

// B13: a plan taken over from the server is brought within 5 to 960.
func TestB13PlanFromTheServerIsBroughtWithinRange(t *testing.T) {
	for from, want := range map[int]int{1: 5, 5: 5, 50: 50, 960: 960, 961: 960, 1440: 960, 100000: 960} {
		now := time.Now()
		m := Model{client: &fakeClient{}, plannedMinutes: 25, habits: []common.Habit{{ID: 1}}}
		m, _ = m.handleRemoteLive(remoteLiveMsg{ok: true, ls: &common.LiveState{
			State: "running", Active: true, Source: "terminal", HabitID: 1, PlannedMinutes: from,
			StartedAt: now.Add(-40 * time.Minute), UpdatedAt: now.Add(-10 * time.Minute)}})
		if !m.IsConfirming() || m.plannedMinutes != want {
			t.Errorf("plan %d from the server: confirming=%v planned=%d, want %d", from, m.IsConfirming(), m.plannedMinutes, want)
		}
	}
}

// offlineClient keeps every session for later, as with no connection.
type offlineClient struct{ fakeClient }

func (c *offlineClient) CreateSession(int, int, int, int, bool, time.Time) error {
	return api.ErrQueued
}

// B14: no warning is left after Esc at the question and then discarding, nor in
// the next run.
func TestB14DiscardAndStartLeaveNoWarning(t *testing.T) {
	m, _ := started(25)
	m = press(press(press(run(m, time.Minute), "s"), "esc"), "x")
	if m.lastErr != "" || strings.Contains(m.View(), "⚠") {
		t.Errorf("after discarding: %q", m.lastErr)
	}
	if m = press(m, " "); m.lastErr != "" || strings.Contains(m.View(), "⚠") {
		t.Errorf("in the next run: %q", m.lastErr)
	}
}

// B14: a session kept for later says so once it is saved, and the next run does
// not.
func TestB14OfflineWarningShowsAfterSavingAndNotInTheNextRun(t *testing.T) {
	m := Model{client: &offlineClient{}, plannedMinutes: 25, habit: common.Habit{ID: 1}}
	m = press(press(run(press(m, " "), time.Minute), "s"), "y")
	if m.state != Idle || !strings.Contains(m.View(), "Offline: session kept on this computer") {
		t.Fatalf("after an offline save: state=%v %q", m.state, m.lastErr)
	}
	if m = press(m, " "); strings.Contains(m.View(), "Offline:") {
		t.Errorf("the next run still says %q", m.lastErr)
	}
}

// live drives a model in real time, running its commands as Bubble Tea does.
type live struct {
	m    Model
	msgs chan tea.Msg
}

func (l *live) exec(cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	go func() {
		switch msg := cmd().(type) {
		case nil:
		case tea.BatchMsg:
			for _, c := range msg {
				l.exec(c)
			}
		default:
			l.msgs <- msg
		}
	}()
}

func (l *live) send(msg tea.Msg) {
	var cmd tea.Cmd
	l.m, cmd = l.m.Update(msg)
	l.exec(cmd)
}

func (l *live) space() { l.send(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(" ")}) }

func (l *live) wait(d time.Duration) {
	deadline := time.After(d)
	for {
		select {
		case msg := <-l.msgs:
			l.send(msg)
		case <-deadline:
			return
		}
	}
}

// B15: pausing every 0.9 s does not lose the time run: 17.5 s of running with
// real ticks, about 19.5 s in all.
func TestB15QuickPausesKeepTheTime(t *testing.T) {
	t.Parallel()
	l := &live{m: Model{client: &fakeClient{}, plannedMinutes: 25, habit: common.Habit{ID: 1}},
		msgs: make(chan tea.Msg, 100)}
	var ran time.Duration
	l.space()
	for range 19 {
		began := time.Now()
		l.wait(900 * time.Millisecond)
		l.space() // pause
		ran += time.Since(began)
		l.wait(100 * time.Millisecond)
		l.space() // resume
	}
	// End in the middle of a second: whole seconds are recorded.
	began := time.Now()
	l.wait(400 * time.Millisecond)
	l.space()
	ran += time.Since(began)
	counted := time.Duration(l.m.elapsed) * time.Second
	t.Logf("running for %v, counted %v", ran, counted)
	if (counted - ran).Abs() > time.Second {
		t.Errorf("counted %v of %v running", counted, ran)
	}
}
