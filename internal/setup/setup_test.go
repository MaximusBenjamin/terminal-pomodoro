package setup

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/api"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/common"
)

type fake struct {
	profile api.Profile
	habits  []common.Habit
	saved   map[string]interface{}
	added   []string
	colours []string
	joined  string
	saveErr error
}

func (f *fake) GetProfile() (api.Profile, error)           { return f.profile, nil }
func (f *fake) ListHabits() ([]common.Habit, error)        { return f.habits, nil }
func (f *fake) SaveProfile(m map[string]interface{}) error { f.saved = m; return f.saveErr }
func (f *fake) AddHabit(name, colour string) (int, error) {
	f.added = append(f.added, name)
	f.colours = append(f.colours, colour)
	return len(f.added), nil
}

func TestNewAccountSetup(t *testing.T) {
	t.Setenv("TZ", "Asia/Tokyo")
	f := &fake{profile: api.Profile{Timezone: "Europe/Amsterdam", DailyGoalMinutes: 240}}
	in := strings.Join([]string{
		"",                     // name required: asked again
		"Sofie",                //
		"maths, Biology,maths", // subjects
		"abc",                  // bad goal: asked again
		"2,5",                  // goal
		"",                     // time zone: keep detected Asia/Tokyo
	}, "\n") + "\n"
	var out bytes.Buffer
	if err := Run(f, strings.NewReader(in), &out, false); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(f.added, ","); got != "maths,Biology" {
		t.Errorf("habits added: %s", got)
	}
	want := map[string]interface{}{"display_name": "Sofie", "daily_goal_minutes": 150, "timezone": "Asia/Tokyo", "setup_done": true}
	for k, v := range want {
		if f.saved[k] != v {
			t.Errorf("saved %s = %v, want %v", k, f.saved[k], v)
		}
	}
}

func TestExistingUserKeepsHabits(t *testing.T) {
	t.Setenv("TZ", "")
	name := "Max"
	f := &fake{
		profile: api.Profile{DisplayName: &name, Timezone: "Europe/Amsterdam", DailyGoalMinutes: 240},
		habits:  []common.Habit{{ID: 1, Name: "maths"}},
	}
	var out bytes.Buffer
	if err := Run(f, strings.NewReader("\n\nEurope/Amsterdam\n\n"), &out, false); err != nil {
		t.Fatal(err)
	}
	if len(f.added) != 0 || f.saved["display_name"] != "Max" || f.saved["daily_goal_minutes"] != 240 || f.joined != "" {
		t.Fatalf("added=%v saved=%v joined=%q", f.added, f.saved, f.joined)
	}
	if !strings.Contains(out.String(), "Your subjects: maths") {
		t.Errorf("output: %s", out.String())
	}
}

func TestB10SetupGivesTwelveSubjectsTwelveColours(t *testing.T) {
	f := &fake{profile: api.Profile{Timezone: "Europe/Amsterdam", DailyGoalMinutes: 240}}
	in := "Sofie\ns1,s2,s3,s4,s5,s6,s7,s8,s9,s10,s11,s12\n\n\n"
	if err := Run(f, strings.NewReader(in), &bytes.Buffer{}, false); err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, c := range f.colours {
		seen[c] = true
	}
	if len(f.colours) != 12 || len(seen) != 12 {
		t.Errorf("%d subjects in %d colours: %v", len(f.colours), len(seen), f.colours)
	}
	firstSix := "#ff9e64 #bb9af7 #9ece6a #e0af68 #7dcfff #f7768e"
	if got := strings.Join(f.colours[:min(6, len(f.colours))], " "); got != firstSix {
		t.Errorf("first six = %s", got)
	}
}

func TestB11SetupKeepsAskingAboutALongName(t *testing.T) {
	for name, long := range map[string]string{
		"letters": "abcdefghij" + "klmnopqrst" + strings.Repeat("u", 21),
		"emoji":   strings.Repeat("\U0001F393", 41),
	} {
		t.Run(name, func(t *testing.T) {
			r := []rune(long)
			want := "\"" + string(r[:20]) + "\u2026\" is too long: use at most 40 characters."
			profile := api.Profile{Timezone: "Europe/Amsterdam", DailyGoalMinutes: 240}

			// Leaving at the question saves nothing.
			f := &fake{profile: profile}
			var out bytes.Buffer
			if err := Run(f, strings.NewReader("Sofie\nmaths, "+long+"\n"), &out, false); err == nil {
				t.Errorf("setup went past the subjects:\n%s", out.String())
			}
			if len(f.added) != 0 || f.saved != nil {
				t.Errorf("saved added=%v profile=%v", f.added, f.saved)
			}
			if !strings.Contains(out.String(), want) {
				t.Errorf("want %q in:\n%s", want, out.String())
			}
			if n := strings.Count(out.String(), "What do you study?"); n != 2 {
				t.Errorf("asked %d times, want again", n)
			}

			// 40 characters are accepted.
			forty := string(r[:40])
			f = &fake{profile: profile}
			in := "Sofie\nmaths, " + long + "\nmaths, " + forty + "\n\n\n"
			if err := Run(f, strings.NewReader(in), &bytes.Buffer{}, false); err != nil {
				t.Fatal(err)
			}
			if got := strings.Join(f.added, "|"); got != "maths|"+forty {
				t.Errorf("added %q", got)
			}
		})
	}
}

func TestZoneFromPath(t *testing.T) {
	for in, want := range map[string]string{
		"/var/db/timezone/zoneinfo/Europe/Amsterdam": "Europe/Amsterdam",
		"../usr/share/zoneinfo/America/New_York":     "America/New_York",
		"/etc/somewhere":                             "",
		"/usr/share/zoneinfo/Not/AZone":              "",
	} {
		if got := zoneFromPath(in); got != want {
			t.Errorf("%s: got %q want %q", in, got, want)
		}
	}
}

// The last question: the public board. Enter means yes for a new account, the
// end of the input no.
func TestSetupAsksAboutThePublicBoardLast(t *testing.T) {
	const question = "Show me on the public board?"
	for _, c := range []struct {
		answers string
		want    bool
		asked   int
	}{
		{"\n", true, 1},
		{"y\n", true, 1},
		{"YES\n", true, 1},
		{"n\n", false, 1},
		{"no\n", false, 1},
		{"maybe\ny\n", true, 2},
		{"maybe", false, 2}, // the input ends
		{"", false, 1},      // four piped answers, as older instructions give
	} {
		f := &fake{profile: api.Profile{Timezone: "Europe/Amsterdam", DailyGoalMinutes: 240}}
		var out bytes.Buffer
		if err := Run(f, strings.NewReader("Sofie\nmaths\n3\nUTC\n"+c.answers), &out, false); err != nil {
			t.Fatalf("%q: %v", c.answers, err)
		}
		if f.saved["listed"] != c.want || f.saved["setup_done"] != true {
			t.Errorf("%q: saved %v, want listed %v", c.answers, f.saved, c.want)
		}
		text := out.String()
		if strings.Count(text, question) != c.asked || strings.Index(text, question) < strings.Index(text, "Time zone") ||
			!strings.Contains(text, "(y/n) [yes]: ") {
			t.Errorf("%q: asked wrongly:\n%s", c.answers, text)
		}
	}
}

// For an account that is set up, the default is what it has now, and enter or
// the end of the input leaves it as it is.
func TestSetupKeepsAnExistingAccountsBoardChoice(t *testing.T) {
	name := "Max"
	for _, listed := range []bool{true, false} {
		for _, c := range []struct {
			answer string
			want   interface{} // nil: not written
		}{{"", nil}, {"\n", nil}, {"y\n", true}, {"n\n", false}} {
			f := &fake{
				profile: api.Profile{DisplayName: &name, Timezone: "UTC", DailyGoalMinutes: 240, SetupDone: true, Listed: listed},
				habits:  []common.Habit{{ID: 1, Name: "maths"}},
			}
			var out bytes.Buffer
			if err := Run(f, strings.NewReader("\n\nUTC\n"+c.answer), &out, false); err != nil {
				t.Fatalf("listed %v, %q: %v", listed, c.answer, err)
			}
			if got := f.saved["listed"]; got != c.want {
				t.Errorf("listed %v, %q: wrote %v, want %v", listed, c.answer, got, c.want)
			}
			def := "[no]: "
			if listed {
				def = "[yes]: "
			}
			if !strings.Contains(out.String(), def) {
				t.Errorf("listed %v: default %q not shown:\n%s", listed, def, out.String())
			}
		}
	}
}

// A save that writes the choice about the board and gets no good answer says
// that it may have changed; one that leaves the choice alone does not.
func TestSetupSaysWhenTheBoardChoiceIsNotKnown(t *testing.T) {
	const unknown = "does not know whether this changed who sees you"
	name := "Max"
	for answer, written := range map[string]bool{"y\n": true, "n\n": true, "\n": false} {
		f := &fake{
			profile: api.Profile{DisplayName: &name, Timezone: "UTC", DailyGoalMinutes: 240, SetupDone: true},
			habits:  []common.Habit{{ID: 1, Name: "maths"}},
			saveErr: errors.New("EOF"),
		}
		var out bytes.Buffer
		err := Run(f, strings.NewReader("\n\nUTC\n"+answer), &out, false)
		if err == nil || strings.Contains(err.Error(), unknown) != written || strings.Contains(out.String(), "All set") {
			t.Errorf("%q: %v\n%s", answer, err, out.String())
		}
	}
}

// Input that ends before the new question is still an error that saves nothing.
func TestSetupInputEndingEarlierSavesNothing(t *testing.T) {
	for _, in := range []string{"", "Sofie\n", "Sofie\nmaths\n", "Sofie\nmaths\n3\n"} {
		f := &fake{profile: api.Profile{Timezone: "Europe/Amsterdam", DailyGoalMinutes: 240}}
		if err := Run(f, strings.NewReader(in), &bytes.Buffer{}, false); err == nil || f.saved != nil || f.added != nil {
			t.Errorf("%q: %v, saved %v added %v", in, err, f.saved, f.added)
		}
	}
}

// onComputer puts the test on a computer whose zone is tz.
func onComputer(t *testing.T, tz string, fromClock bool) {
	t.Helper()
	was := ComputerZone
	ComputerZone = func() (string, bool) { return tz, fromClock }
	t.Cleanup(func() { ComputerZone = was })
}

// At a terminal a new account gets the computer's zone without being asked,
// and is told so at the end.
func TestSetupAtATerminalTakesTheComputersZone(t *testing.T) {
	for _, c := range []struct {
		tz        string
		fromClock bool
		said      string
	}{
		{"Asia/Tokyo", false, "Time zone: Asia/Tokyo, from this computer. Change it in Settings."},
		{"Etc/GMT+3", true, "Time zone: UTC-3 (no summer time), from this computer's clock. Change it in Settings."},
	} {
		onComputer(t, c.tz, c.fromClock)
		f := &fake{profile: api.Profile{Timezone: "Europe/Amsterdam", DailyGoalMinutes: 240}}
		var out bytes.Buffer
		if err := Run(f, strings.NewReader("Sofie\nmaths\n3\nn\n"), &out, true); err != nil {
			t.Fatal(err)
		}
		if f.saved["timezone"] != c.tz || f.saved["listed"] != false || f.saved["setup_done"] != true {
			t.Errorf("saved %v", f.saved)
		}
		text := out.String()
		if strings.Contains(text, "Time zone (") || !strings.Contains(text, c.said) || !strings.Contains(text, "days start at 4:00") {
			t.Errorf("output:\n%s", text)
		}
	}
}

// Piped input answers line by line, as the published instructions do: every
// question is asked, in the same order, so that no answer moves to the public
// board question, where an empty line means yes.
func TestSetupWithPipedInputAsksEveryQuestion(t *testing.T) {
	onComputer(t, "Asia/Tokyo", false)
	for in, want := range map[string]struct {
		tz     string
		listed bool
	}{
		"Sofie\nmaths\n3\n\nno\n":              {"Asia/Tokyo", false},
		"Sofie\nmaths\n3\nEurope/London\nno\n": {"Europe/London", false},
		"Sofie\nmaths\n3\n\n":                  {"Asia/Tokyo", false}, // no fifth answer
		"Sofie\nmaths\n3\n\nyes\n":             {"Asia/Tokyo", true},
	} {
		f := &fake{profile: api.Profile{Timezone: "Europe/Amsterdam", DailyGoalMinutes: 240}}
		var out bytes.Buffer
		if err := Run(f, strings.NewReader(in), &out, false); err != nil {
			t.Fatalf("%q: %v", in, err)
		}
		if f.saved["timezone"] != want.tz || f.saved["listed"] != want.listed {
			t.Errorf("%q: saved %v", in, f.saved)
		}
		text, at := out.String(), -1
		for _, q := range []string{"Your name", "What do you study?", "Daily goal", "Time zone (", "Show me on the public board?"} {
			i := strings.Index(text, q)
			if i <= at {
				t.Fatalf("%q: %q missing or out of order:\n%s", in, q, text)
			}
			at = i
		}
	}
}

func TestSetupAtATerminalAsksWhenTheZoneIsNotKnown(t *testing.T) {
	onComputer(t, "", false)
	f := &fake{profile: api.Profile{Timezone: "Europe/Amsterdam", DailyGoalMinutes: 240}}
	var out bytes.Buffer
	if err := Run(f, strings.NewReader("Sofie\nmaths\n3\nauto\nAustralia\ngmt+1\nn\n"), &out, true); err != nil {
		t.Fatal(err)
	}
	text := out.String()
	for _, want := range []string{"[Europe/Amsterdam]: ", "cannot be read", "Australia has more than one time zone: type a city, such as sydney",
		"Time zone: UTC+1. A fixed offset has no summer time."} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q in:\n%s", want, text)
		}
	}
	if f.saved["timezone"] != "Etc/GMT-1" || strings.Contains(text, "from this computer") {
		t.Errorf("saved %v:\n%s", f.saved, text)
	}
}

// Running setup again on a set up account asks, with the saved zone as
// default, at a terminal and piped; auto is this computer's.
func TestSetupAgainKeepsTheSavedZone(t *testing.T) {
	onComputer(t, "Europe/Amsterdam", false)
	name := "Max"
	for _, terminal := range []bool{true, false} {
		for _, c := range []struct{ saved, typed, want, shown string }{
			{"Asia/Tokyo", "", "Asia/Tokyo", "[Asia/Tokyo]: "},
			{"Etc/GMT-1", "", "Etc/GMT-1", "[UTC+1]: "},
			{"Etc/GMT-1", "UTC+1", "Etc/GMT-1", "[UTC+1]: "},
			{"Asia/Tokyo", "auto", "Europe/Amsterdam", "[Asia/Tokyo]: "},
			{"Asia/Tokyo", "united kingdom", "Europe/London", "[Asia/Tokyo]: "},
		} {
			f := &fake{
				profile: api.Profile{DisplayName: &name, Timezone: c.saved, DailyGoalMinutes: 240, SetupDone: true},
				habits:  []common.Habit{{ID: 1, Name: "maths"}},
			}
			var out bytes.Buffer
			if err := Run(f, strings.NewReader("\n\n"+c.typed+"\n\n"), &out, terminal); err != nil {
				t.Fatal(err)
			}
			text := out.String()
			if f.saved["timezone"] != c.want || !strings.Contains(text, c.shown) ||
				!strings.Contains(text, "auto: this computer's, Europe/Amsterdam") || strings.Contains(text, "from this computer") {
				t.Errorf("terminal %v, saved %s, typed %q: saved %v:\n%s", terminal, c.saved, c.typed, f.saved, text)
			}
		}
	}
}
