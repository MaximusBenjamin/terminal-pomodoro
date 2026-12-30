package welcome

import (
	"strings"
	"testing"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/api"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/common"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/setup"
	tea "github.com/charmbracelet/bubbletea"
)

// onComputer puts the test on a computer whose zone is tz.
func onComputer(t *testing.T, tz string, fromClock bool) {
	t.Helper()
	was := setup.ComputerZone
	setup.ComputerZone = func() (string, bool) { return tz, fromClock }
	t.Cleanup(func() { setup.ComputerZone = was })
}

// A new account is not asked for the zone when the computer knows it: one
// question fewer, the zone saved before the last one, and said at the end.
func TestSignUpTakesTheComputersZone(t *testing.T) {
	for _, c := range []struct {
		tz        string
		fromClock bool
		said      string
	}{
		{"Asia/Tokyo", false, "Time zone: Asia/Tokyo, from this computer. Change it in Settings."},
		{"Etc/GMT-1", true, "Time zone: UTC+1 (no summer time), from this computer's clock. Change it in Settings."},
	} {
		onComputer(t, c.tz, c.fromClock)
		w := newWorld()
		m := toSubjects(w)
		if !strings.Contains(m.View(), "2 of 4") {
			t.Fatalf("four questions:\n%s", m.View())
		}
		m = keys(typeText(m, "maths"), "enter")
		if !strings.Contains(flat(m), "Days start at 4:00.") {
			t.Errorf("nothing about 4:00 at the goal:\n%s", m.View())
		}
		m = keys(m, "enter")
		if view := flat(m); !strings.Contains(view, boardQuestion) || !strings.Contains(view, "4 of 4") {
			t.Fatalf("after the goal:\n%s", m.View())
		}
		// Quitting here keeps the zone.
		if w.account.saved["timezone"] != c.tz || w.account.saved["setup_done"] != nil {
			t.Errorf("saved before the last question: %v", w.account.saved)
		}
		// Back goes to the goal, forward again to the board.
		m = keys(m, "esc")
		if !strings.Contains(flat(m), "Daily goal") || !strings.Contains(m.View(), "3 of 4") {
			t.Fatalf("esc:\n%s", m.View())
		}
		m = keys(m, "enter", "enter")
		if m.outcome != Ready || w.account.saved["timezone"] != c.tz || w.account.saved["setup_done"] != true {
			t.Fatalf("outcome %d saved %v", m.outcome, w.account.saved)
		}
		if !strings.Contains(m.Notice(), c.said) || !strings.Contains(m.Notice(), "Account created for") {
			t.Errorf("notice %q, want %q", m.Notice(), c.said)
		}
	}
}

// A half finished sign-up, with the name and subjects already there, has
// three questions.
func TestResumedSignUpDoesNotAskTheZone(t *testing.T) {
	onComputer(t, "Asia/Tokyo", false)
	w := newWorld()
	name := "Nina"
	w.account.profile = api.Profile{DisplayName: &name, Timezone: "Europe/Amsterdam", DailyGoalMinutes: 180}
	w.account.habits = []common.Habit{{ID: 1, Name: "maths"}}
	m := NewSetup(w.deps(), w.account)
	m = run(m, m.Init()())
	if !strings.Contains(m.View(), "1 of 3") {
		t.Fatalf("resumed:\n%s", m.View())
	}
	m = keys(m, "enter", "enter", "enter") // name, goal, board
	if m.outcome != Ready || w.account.saved["timezone"] != "Asia/Tokyo" {
		t.Fatalf("outcome %d saved %v", m.outcome, w.account.saved)
	}
}

// Offline nothing about the zone is asked, saved or said.
func TestOfflineSetupSaysNothingAboutTheZone(t *testing.T) {
	onComputer(t, "Asia/Tokyo", false)
	w := newWorld()
	m := keys(typeText(keys(New(w.deps(), false), "o"), "art"), "enter", "enter")
	if m.outcome != Ready || w.local.saved["timezone"] != nil || strings.Contains(m.Notice(), "Time zone") {
		t.Fatalf("outcome %d saved %v notice %q", m.outcome, w.local.saved, m.Notice())
	}
}

// toZoneQuestion is a new account on a computer that does not know its zone.
func toZoneQuestion(t *testing.T, w *world) Model {
	t.Helper()
	onComputer(t, "", false)
	m := keys(typeText(toSubjects(w), "maths"), "enter", "enter") // subjects, goal
	if view := flat(m); !strings.Contains(view, "Time zone") || !strings.Contains(view, "4 of 5") {
		t.Fatalf("no time zone question:\n%s", m.View())
	}
	return m
}

// When the computer cannot tell, the question is asked, and takes what people
// write. The next screen says what was understood.
func TestZoneQuestionTakesWhatPeopleWrite(t *testing.T) {
	for typed, c := range map[string]struct{ tz, said string }{
		"uk":               {"Europe/London", "Time zone: Europe/London."},
		"United Kingdom":   {"Europe/London", "Time zone: Europe/London."},
		"NEW york":         {"America/New_York", "Time zone: America/New_York."},
		"europe/amsterdam": {"Europe/Amsterdam", "Time zone: Europe/Amsterdam."},
		"gmt + 1":          {"Etc/GMT-1", "Time zone: UTC+1. A fixed offset has no summer time."},
		"UTC-5":            {"Etc/GMT+5", "Time zone: UTC-5. A fixed offset has no summer time."},
		"":                 {"Europe/Amsterdam", "Time zone: Europe/Amsterdam."}, // enter keeps the shown default
	} {
		w := newWorld()
		w.account.profile.Timezone = "Europe/Amsterdam"
		m := toZoneQuestion(t, w)
		if typed != "" {
			m = typeText(m, typed)
		}
		m = run(m, tea.WindowSizeMsg{Width: 60, Height: 20})
		m = keys(m, "enter")
		if view := flat(m); !strings.Contains(view, c.said) || !strings.Contains(view, boardQuestion) || !strings.Contains(view, "ctrl+c quit") {
			t.Errorf("%q: want %q:\n%s", typed, c.said, m.View())
		}
		if w.account.saved["timezone"] != c.tz {
			t.Errorf("%q: saved %v, want %s", typed, w.account.saved, c.tz)
		}
		// Going back shows the answer, and enter keeps it.
		m = keys(m, "esc")
		if !strings.Contains(flat(m), "Enter keeps "+setup.ZoneLabel(c.tz)+".") {
			t.Errorf("%q: back:\n%s", typed, m.View())
		}
		m = keys(m, "enter", "enter")
		if m.outcome != Ready || w.account.saved["timezone"] != c.tz || strings.Contains(m.Notice(), "from this computer") {
			t.Errorf("%q: saved %v notice %q", typed, w.account.saved, m.Notice())
		}
	}
}

func TestZoneQuestionSaysWhatToTypeInstead(t *testing.T) {
	for typed, want := range map[string]string{
		"usa":      "United States has more than one time zone: type a city, such as new york,",
		"gmt+5:30": "Only whole hours work as an offset",
		"nowhere":  "Not a time zone tpom knows",
		"auto":     "cannot be read",
	} {
		w := newWorld()
		m := keys(typeText(toZoneQuestion(t, w), typed), "enter")
		if view := flat(m); !strings.Contains(view, want) || !strings.Contains(view, "4 of 5") || w.account.saved["timezone"] != nil {
			t.Errorf("%q: want %q, saved %v:\n%s", typed, want, w.account.saved, m.View())
		}
	}
}

// toEditedZone is Settings, p, up to the time zone question, for an account
// whose saved zone is Asia/Tokyo.
func toEditedZone(t *testing.T, w *world, size tea.WindowSizeMsg) Model {
	t.Helper()
	name := "Max"
	w.account.profile = api.Profile{DisplayName: &name, Timezone: "Asia/Tokyo", DailyGoalMinutes: 240, SetupDone: true}
	m := NewEdit(w.deps(), w.account)
	m = run(run(m, size), m.Init()())
	m = keys(m, "enter", "enter") // name, goal
	if !strings.Contains(flat(m), "Time zone") {
		t.Fatalf("Settings does not ask the zone:\n%s", m.View())
	}
	return m
}

// Going through Settings to change the goal keeps the saved zone, whatever zone
// the computer is in, also after going back to the question.
func TestChangingTheGoalKeepsTheZone(t *testing.T) {
	for _, here := range []string{"", "Asia/Tokyo", "Europe/Amsterdam", "Etc/GMT-1", "UTC"} {
		for _, saved := range []string{"Asia/Tokyo", "America/New_York", "Etc/GMT+5", "UTC"} {
			onComputer(t, here, strings.HasPrefix(here, "Etc/"))
			w := newWorld()
			name := "Max"
			w.account.profile = api.Profile{DisplayName: &name, Timezone: saved, DailyGoalMinutes: 240, SetupDone: true}
			m := NewEdit(w.deps(), w.account)
			m = run(m, m.Init()())
			m = keys(typeText(keys(m, "enter"), "3"), "enter") // name, goal
			m = keys(m, "enter", "esc", "enter", "enter")      // zone, back, zone, board
			if m.outcome != Ready || w.account.saved["timezone"] != saved || w.account.saved["daily_goal_minutes"] != 180 {
				t.Errorf("computer %q, zone %q: saved %v", here, saved, w.account.saved)
			}
		}
	}
}

// From Settings the zone is asked: auto is this computer's, anything else what
// was typed, and enter keeps the saved one.
func TestEditingTheZone(t *testing.T) {
	for _, size := range boardSizes {
		for typed, want := range map[string]string{"auto": "Europe/Amsterdam", "Tokyo": "Asia/Tokyo", "london": "Europe/London", "utc+2": "Etc/GMT-2"} {
			onComputer(t, "Europe/Amsterdam", false)
			w := newWorld()
			m := toEditedZone(t, w, size)
			view := flat(m)
			for _, s := range []string{"Enter keeps Asia/Tokyo.", "Type auto for this computer's, Europe/Amsterdam.", "ctrl+c quit"} {
				if !strings.Contains(view, s) {
					t.Fatalf("%v: no %q:\n%s", size, s, m.View())
				}
			}
			m = keys(typeText(m, typed), "enter")
			if !strings.Contains(flat(m), "Time zone: "+setup.ZoneLabel(want)+".") {
				t.Errorf("%v %q: not said:\n%s", size, typed, m.View())
			}
			// Back: the answer just given is the default now.
			m = keys(m, "esc")
			if !strings.Contains(flat(m), "Enter keeps "+setup.ZoneLabel(want)+".") {
				t.Errorf("%v %q: back:\n%s", size, typed, m.View())
			}
			m = keys(m, "enter", "enter")
			if m.outcome != Ready || w.account.saved["timezone"] != want || strings.Contains(m.Notice(), "Time zone") {
				t.Errorf("%v %q: saved %v notice %q", size, typed, w.account.saved, m.Notice())
			}
		}
	}
}

// A computer that cannot tell does not offer auto.
func TestEditingTheZoneOnAComputerThatCannotTell(t *testing.T) {
	onComputer(t, "", false)
	w := newWorld()
	m := toEditedZone(t, w, boardSizes[0])
	if view := flat(m); !strings.Contains(view, "Enter keeps Asia/Tokyo.") || strings.Contains(view, "auto") {
		t.Fatalf("default:\n%s", m.View())
	}
	m = keys(m, "enter", "enter")
	if m.outcome != Ready || w.account.saved["timezone"] != "Asia/Tokyo" {
		t.Fatalf("saved %v", w.account.saved)
	}
}
