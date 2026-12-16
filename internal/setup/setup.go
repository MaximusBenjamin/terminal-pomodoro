// Package setup is tpom's first-run setup: name, subjects, daily goal, time
// zone and, optionally, a friends group code. It runs as plain prompts before
// the full-screen app starts.
package setup

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/api"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/common"
)

// Client is the part of api.Client setup uses.
type Client interface {
	GetProfile() (api.Profile, error)
	SaveProfile(fields map[string]interface{}) error
	ListHabits() ([]common.Habit, error)
	AddHabit(name, color string) (int, error)
	JoinGroup(code string) error
}

// habitColors matches the habits tab's palette.
var habitColors = []string{"#ff9e64", "#bb9af7", "#9ece6a", "#e0af68", "#7dcfff", "#f7768e"}

// Needed reports whether first-run setup should run. A read error (offline,
// or the database not migrated yet) means no: never block the timer on it.
func Needed(c Client) bool {
	p, err := c.GetProfile()
	return err == nil && !p.SetupDone
}

// Run asks the setup questions on in/out and saves the answers. Enter keeps
// the shown default.
func Run(c Client, in io.Reader, out io.Writer) error {
	p, err := c.GetProfile()
	if err != nil {
		return fmt.Errorf("reading your settings: %w", err)
	}
	habits, err := c.ListHabits()
	if err != nil {
		return fmt.Errorf("reading your habits: %w", err)
	}
	r := bufio.NewReader(in)
	ask := func(q, def string) (string, error) {
		if def != "" {
			fmt.Fprintf(out, "%s [%s]: ", q, def)
		} else {
			fmt.Fprintf(out, "%s: ", q)
		}
		line, err := r.ReadString('\n')
		if err != nil && line == "" {
			return "", err
		}
		line = strings.TrimSpace(line)
		if line == "" {
			return def, nil
		}
		return line, nil
	}

	fmt.Fprintln(out, "Welcome to tpom. A few questions first; press enter to keep [the default].")
	fmt.Fprintln(out)

	// Name
	name := ""
	if p.DisplayName != nil {
		name = *p.DisplayName
	}
	for {
		v, err := ask("Your name, as friends will see it", name)
		if err != nil {
			return err
		}
		if n := len([]rune(v)); n >= 1 && n <= 24 {
			name = v
			break
		}
		fmt.Fprintln(out, "  Use 1 to 24 characters.")
	}

	// Subjects
	var subjects []string
	if len(habits) == 0 {
		for len(subjects) == 0 {
			v, err := ask("What do you study? Subjects separated by commas (e.g. maths, biology)", "")
			if err != nil {
				return err
			}
			subjects = ParseSubjects(v)
		}
	} else {
		names := make([]string, len(habits))
		for i, h := range habits {
			names[i] = h.Name
		}
		fmt.Fprintf(out, "Your subjects: %s. Add or archive them in the Habits tab.\n", strings.Join(names, ", "))
	}

	// Daily goal
	goal := p.DailyGoalMinutes
	if goal == 0 {
		goal = 240
	}
	for {
		v, err := ask("Daily goal in hours", strconv.FormatFloat(float64(goal)/60, 'f', -1, 64))
		if err != nil {
			return err
		}
		if m, ok := ParseGoalHours(v); ok {
			goal = m
			break
		}
		fmt.Fprintln(out, "  Enter hours between 0.25 and 16, for example 3 or 2.5.")
	}

	// Time zone
	tz := DetectTimezone()
	if tz == "" {
		tz = p.Timezone
	}
	for {
		v, err := ask("Time zone (days start at 4:00 there)", tz)
		if err != nil {
			return err
		}
		if _, err := time.LoadLocation(v); err == nil && v != "" && v != "Local" {
			tz = v
			break
		}
		fmt.Fprintln(out, "  Use a name like Europe/Amsterdam or America/New_York.")
	}

	// Friends group (optional)
	code, err := ask("Friends group code, if you have one (enter to skip)", "")
	if err != nil {
		return err
	}

	if err := Save(c, len(habits), Answers{Name: name, Subjects: subjects, GoalMinutes: goal, Timezone: tz}); err != nil {
		return err
	}
	if code != "" {
		if err := c.JoinGroup(code); err != nil {
			fmt.Fprintf(out, "Could not join that group (%v). Try again later with: tpom group join <code>\n", err)
		} else {
			fmt.Fprintln(out, "Joined the group.")
		}
	}
	fmt.Fprintln(out, "All set. Change these any time with: tpom setup")
	return nil
}

// Answers are what setup asks. Empty Name and Timezone are not saved (an
// offline setup does not ask them).
type Answers struct {
	Name        string
	Subjects    []string
	GoalMinutes int
	Timezone    string
}

// Save adds the new subjects (after the existing ones, for their colours)
// and saves the settings, marking setup done.
func Save(c Client, existing int, a Answers) error {
	if err := AddSubjects(c, existing, a.Subjects); err != nil {
		return err
	}
	fields := map[string]interface{}{"daily_goal_minutes": a.GoalMinutes, "setup_done": true}
	if a.Name != "" {
		fields["display_name"] = a.Name
	}
	if a.Timezone != "" {
		fields["timezone"] = a.Timezone
	}
	if err := c.SaveProfile(fields); err != nil {
		return fmt.Errorf("saving your settings: %w", err)
	}
	return nil
}

// AddSubjects adds subjects after the existing ones, in the habits tab's
// colours.
func AddSubjects(c Client, existing int, names []string) error {
	for i, s := range names {
		if _, err := c.AddHabit(s, habitColors[(existing+i)%len(habitColors)]); err != nil {
			return fmt.Errorf("adding %q: %w", s, err)
		}
	}
	return nil
}

// ParseSubjects splits "maths, biology,  ,Chemistry" into trimmed, unique
// names of 1 to 40 characters.
func ParseSubjects(s string) []string {
	seen := map[string]bool{}
	var out []string
	for _, part := range strings.Split(s, ",") {
		name := strings.TrimSpace(part)
		key := strings.ToLower(name)
		if name == "" || len([]rune(name)) > 40 || seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, name)
	}
	return out
}

// ParseGoalHours reads "3", "2.5" or "2,5" hours and returns minutes, within
// the database's 15 minutes to 16 hours.
func ParseGoalHours(s string) (int, bool) {
	h, err := strconv.ParseFloat(strings.Replace(strings.TrimSpace(s), ",", ".", 1), 64)
	if err != nil {
		return 0, false
	}
	m := int(h*60 + 0.5)
	return m, m >= 15 && m <= 960
}

// DetectTimezone returns this computer's IANA time zone name, or "" when it
// cannot tell: $TZ if it names a zone, otherwise the /etc/localtime link
// (macOS and most Linux).
func DetectTimezone() string {
	if tz := strings.TrimPrefix(os.Getenv("TZ"), ":"); tz != "" {
		if _, err := time.LoadLocation(tz); err == nil {
			return tz
		}
	}
	target, err := os.Readlink("/etc/localtime")
	if err != nil {
		return ""
	}
	return zoneFromPath(target)
}

func zoneFromPath(p string) string {
	p = filepath.ToSlash(p)
	i := strings.Index(p, "zoneinfo/")
	if i < 0 {
		return ""
	}
	tz := p[i+len("zoneinfo/"):]
	if _, err := time.LoadLocation(tz); err != nil {
		return ""
	}
	return tz
}
