package timer

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/common"
	tea "github.com/charmbracelet/bubbletea"
)

var (
	art   = common.Habit{ID: 1, Name: "Art"}
	maths = common.Habit{ID: 2, Name: "Maths"}
	zoo   = common.Habit{ID: 3, Name: "Zoology"}
)

func loaded(m Model, habits ...common.Habit) Model {
	m, _ = m.Update(common.HabitsLoadedMsg{Habits: habits})
	return m
}

func TestB8IdleTimerFollowsTheList(t *testing.T) {
	m := Model{client: &fakeClient{}, plannedMinutes: 25}
	m = press(m, " ")
	if m.IsActive() || !strings.Contains(m.View(), "no subjects yet: add one in Habits") {
		t.Fatalf("a timer without subjects: state=%v\n%s", m.state, m.View())
	}
	m = loaded(m, maths)
	if m.habit != maths {
		t.Fatalf("the first subject is not selected: %+v", m.habit)
	}
	m = loaded(m, art, maths)
	if m.habit != maths || m.habitIdx != 1 {
		t.Fatalf("the current subject was not kept: %+v at %d", m.habit, m.habitIdx)
	}
	m = loaded(m, art, zoo)
	if m.habit != art {
		t.Fatalf("after its subject left, the idle timer has %+v, want Art", m.habit)
	}
	m, _ = m.Update(common.HabitsLoadedMsg{Err: errors.New("made up")})
	if m.habit != art || len(m.habits) != 2 {
		t.Fatalf("a failed load changed the list: %+v %v", m.habit, m.habits)
	}
	m = loaded(m)
	if m.habit.ID != 0 {
		t.Fatalf("no subjects left, but the timer has %+v", m.habit)
	}
}

// While running, paused and at the save question the subject stays when it
// leaves the list, the session is saved on it, and only then it goes.
func TestB9RunKeepsItsArchivedSubject(t *testing.T) {
	for name, keys := range map[string][]string{
		"running": nil, "paused": {" "}, "asking": {"s"}, "reset": {"r"},
	} {
		for _, end := range []string{"y", "x"} {
			f := &fakeClient{}
			m := loaded(Model{client: f, plannedMinutes: 25}, maths)
			m = press(m, " ")
			m = run(m, 2*time.Minute)
			for _, k := range keys {
				m = press(m, k)
			}
			m = loaded(m, art, zoo)
			if m.habit != maths {
				t.Fatalf("%s: the run has %+v, want Maths", name, m.habit)
			}
			if id, _, _, _, ok := m.Unsaved(); !ok || id != maths.ID {
				t.Fatalf("%s: unsaved session is on %d (ok=%v), want Maths", name, id, ok)
			}
			if m.state != Confirming {
				m = press(m, "s")
			}
			m, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(end)})
			if end == "y" {
				msg, ok := cmd().(common.PendingMsg)
				if !ok || !msg.Saved || len(f.sessions) != 1 || f.habits[0] != maths.ID {
					t.Fatalf("%s: answered %+v (%d sessions on %v), want one on Maths", name, msg, len(f.sessions), f.habits)
				}
			}
			if m.state != Idle || m.habit != art {
				t.Fatalf("%s then %s: state=%v subject=%+v, want idle on Art", name, end, m.state, m.habit)
			}
		}
	}
}

// j and k leave a subject that is no longer listed for the first and last.
func TestB9LeavingAnArchivedSubject(t *testing.T) {
	for key, want := range map[string]common.Habit{"j": art, "k": zoo} {
		m := loaded(Model{client: &fakeClient{}, plannedMinutes: 25}, maths)
		m = press(m, " ")
		m = loaded(m, art, common.Habit{ID: 4, Name: "Latin"}, zoo)
		m = press(m, key)
		if m.habit != want {
			t.Errorf("%s went to %+v, want %s", key, m.habit, want.Name)
		}
		m = press(press(m, "s"), "x")
		if m.habit != want {
			t.Errorf("%s: after the run the choice %s was lost: %+v", key, want.Name, m.habit)
		}
	}
}
