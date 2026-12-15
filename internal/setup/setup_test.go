package setup

import (
	"bytes"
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
	joined  string
}

func (f *fake) GetProfile() (api.Profile, error)            { return f.profile, nil }
func (f *fake) ListHabits() ([]common.Habit, error)         { return f.habits, nil }
func (f *fake) SaveProfile(m map[string]interface{}) error { f.saved = m; return nil }
func (f *fake) AddHabit(name, _ string) (int, error) {
	f.added = append(f.added, name)
	return len(f.added), nil
}
func (f *fake) JoinGroup(code string) error { f.joined = code; return nil }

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
		"ab12-cd34-ef56",       // group code
	}, "\n") + "\n"
	var out bytes.Buffer
	if err := Run(f, strings.NewReader(in), &out); err != nil {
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
	if f.joined != "ab12-cd34-ef56" {
		t.Errorf("joined %q", f.joined)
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
	if err := Run(f, strings.NewReader("\n\nEurope/Amsterdam\n\n"), &out); err != nil {
		t.Fatal(err)
	}
	if len(f.added) != 0 || f.saved["display_name"] != "Max" || f.saved["daily_goal_minutes"] != 240 || f.joined != "" {
		t.Fatalf("added=%v saved=%v joined=%q", f.added, f.saved, f.joined)
	}
	if !strings.Contains(out.String(), "Your subjects: maths") {
		t.Errorf("output: %s", out.String())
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
