package app

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/common"
)

// Cases B44 and B45 in the whole app. These use only what the app offered
// before the 2 hour limit, so they run on the old code too.

const twoHours = 2 * 60 * 60

// stoppedByItself says what is wrong when the Timer does not show the question
// of a run that reached 2 hours.
func stoppedByItself(m tea.Model) string {
	screen := onScreen(m, 24)
	for _, want := range []string{"save this session?", "A session lasts at most 2 hours.", "y save"} {
		if !strings.Contains(words(screen), want) {
			return screen
		}
	}
	return ""
}

func TestB44TimerTabComesUp(t *testing.T) {
	for tab := common.TimerTab; tab <= common.SettingsTab; tab++ {
		m, wait := ticks(t, studying(t))
		a := m.(Model)
		a.StartOn(tab)
		m = wait(a, twoHours)
		if got := m.(Model).Tab(); got != common.TimerTab {
			t.Errorf("from tab %d: on tab %d", tab, got)
		}
		if wrong := stoppedByItself(m); wrong != "" {
			t.Errorf("from tab %d:\n%s", tab, wrong)
		}
		for _, size := range [][2]int{{40, 10}, {40, 12}, {80, 10}} {
			small := sized(m, size[0], size[1])
			screen := words(onScreen(small, size[1]))
			if !strings.Contains(screen, "at most 2 hours.") || fits(small.View(), size[0], size[1]) != "" {
				t.Errorf("%dx%d:\n%s", size[0], size[1], ansi.Strip(small.View()))
			}
		}
	}
}

// B44: nobody there, and the window is closed later: one session of 2 hours.
func TestB44ClosedLaterSavesTwoHours(t *testing.T) {
	m, wait := ticks(t, studying(t))
	m = wait(m, twoHours+60*60)
	if s := m.(Model).SessionToSave(); len(s) != 1 || s[0].ActualSeconds != twoHours {
		t.Errorf("to save: %+v", s)
	}
}

// B44: someone typing or answering a question on another tab keeps it. The tab
// bar says so, and afterwards h and l lead to the Timer.
func TestB44TypingKeepsTheTab(t *testing.T) {
	for name, c := range map[string]struct {
		tab   common.Tab
		open  []string // the keys that open it
		shown string   // what stays on screen
		close string
		// letters is set where h and l are typed into a field.
		letters bool
	}{
		"logging by hand":      {common.LogTab, []string{"a", "3", "0", "m"}, "30m", "esc", true},
		"editing a session":    {common.LogTab, []string{"e"}, "[esc] cancel", "esc", true},
		"the Log's delete":     {common.LogTab, []string{"d"}, "Delete \"", "x", false},
		"adding a todo":        {common.TodoTab, []string{"a", "o", "k"}, "> ok", "esc", true},
		"the Todo delete":      {common.TodoTab, []string{"d"}, "Delete \"", "x", false},
		"adding a subject":     {common.HabitsTab, []string{"a", "o", "k"}, "New: > ok", "esc", true},
		"the archive question": {common.HabitsTab, []string{"d"}, "Archive \"", "x", false},
	} {
		for _, away := range []string{"h", "l"} {
			m, wait := ticks(t, studying(t))
			a := m.(Model)
			a.StartOn(c.tab)
			m = keys(a, c.open...)
			if screen := words(onScreen(m, 24)); !strings.Contains(screen, c.shown) {
				t.Fatalf("%s: not open:\n%s", name, onScreen(m, 24))
			}
			m = wait(m, twoHours)
			if screen := words(onScreen(m, 24)); m.(Model).Tab() != c.tab || !strings.Contains(screen, c.shown) ||
				!strings.Contains(screen, "2:00:00 not saved") {
				t.Errorf("%s: after 2 h on tab %d:\n%s", name, m.(Model).Tab(), onScreen(m, 24))
				continue
			}
			if c.letters {
				if m = keys(m, "h", "l"); m.(Model).Tab() != c.tab {
					t.Errorf("%s: h and l left the field", name)
				}
			}
			m = keys(m, c.close)
			if m.(Model).Tab() != c.tab || !m.(Model).timer.IsConfirming() {
				t.Errorf("%s: %s left tab %d or the save question", name, c.close, c.tab)
			}
			m = keys(m, away)
			if got := m.(Model).Tab(); got != common.TimerTab {
				t.Errorf("%s: %s then leads to tab %d, not the Timer", name, away, got)
			}
			if wrong := stoppedByItself(m); wrong != "" {
				t.Errorf("%s:\n%s", name, wrong)
			}
		}
	}
}

// B44: the sign-out question of Settings keeps its tab too.
func TestB44SignOutQuestionKeepsTheTab(t *testing.T) {
	m, wait := ticks(t, opened(t, listServer(t, 1, shortTodo)))
	a := m.(Model)
	a.StartOn(common.SettingsTab)
	m = keys(a, "o")
	if !m.(Model).settings.IsConfirming() {
		t.Fatal("no sign out question")
	}
	m = wait(m, twoHours)
	if got := m.(Model); got.Tab() != common.SettingsTab || !got.settings.IsConfirming() || !got.timer.IsConfirming() {
		t.Fatalf("on tab %d:\n%s", got.Tab(), onScreen(m, 24))
	}
	if m = keys(m, "n", "l"); m.(Model).Tab() != common.TimerTab {
		t.Errorf("l leads to tab %d, not the Timer", m.(Model).Tab())
	}
}

// B45: the Board keeps its r.
func TestB45BoardStillRefreshes(t *testing.T) {
	m := keys(boardOf(t, 80, 24), "esc")
	if _, cmd := send(m, "r"); cmd == nil {
		t.Error("r on the Board does nothing")
	}
}
