// Package setup is tpom's setup questions: name, subjects, daily goal, time
// zone and the public board. Run asks them as plain prompts (tpom setup); the
// app asks the same in its own screens (package welcome).
package setup

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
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
}

// The question about the public board, asked last.
const (
	ListedQuestion = "Show me on the public board?"
	ListedExplain  = "Anyone on the internet, also without an account,\n" +
		"can then see your name, hours, subjects and latest sessions.\n" +
		"You can change this in Settings."
)

// AccountMade tells somebody signing up that leaving the questions does not
// undo the account.
const AccountMade = "Your account is made. If you stop here, sign in later to finish."

// Needed reports whether first-run setup should run. A read error (offline,
// or the database not migrated yet) means no: never block the timer on it.
func Needed(c Client) bool {
	p, err := c.GetProfile()
	return err == nil && !p.SetupDone
}

// Run asks the setup questions on in/out and saves the answers. Enter keeps
// the shown default. terminal says that in is a person typing, who is not asked
// for the time zone of a new account when the computer knows it; piped input
// answers every question in order, so there all of them are asked.
func Run(c Client, in io.Reader, out io.Writer, terminal bool) error {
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
		v, err := ask("Your name (shown on the public board if you join it)", name)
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
			names, long := ParseSubjects(v)
			if long != "" {
				fmt.Fprintln(out, "  "+TooLong(long))
				continue
			}
			subjects = names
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
		v, err := ask("Daily goal in hours (days start at 4:00)", strconv.FormatFloat(float64(goal)/60, 'f', -1, 64))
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
	here, fromClock := ComputerZone()
	tz := here
	taken := terminal && !p.SetupDone && here != ""
	if !taken {
		// A set up account keeps its own, a new one gets the computer's.
		if p.SetupDone || tz == "" {
			tz = p.Timezone
		}
		question := "Time zone (city, country or GMT+1; days start at 4:00 there)"
		if p.SetupDone && here != "" {
			question = fmt.Sprintf("Time zone (city, country or GMT+1; auto: this computer's, %s; days start at 4:00 there)", ZoneLabel(here))
		}
		for {
			v, err := ask(question, ZoneLabel(tz))
			if err != nil {
				return err
			}
			if v == ZoneLabel(tz) && tz != "" {
				break
			}
			typed, err := ParseZone(v)
			if err != nil {
				fmt.Fprintln(out, "  "+err.Error())
				continue
			}
			tz = typed
			fmt.Fprintln(out, "  "+ZoneUnderstood(tz))
			break
		}
	}

	// The public board. Enter keeps what a set up account has, and means yes for
	// a new one. The end of the input means no for a new one: nobody was asked,
	// as with instructions that pipe only the answers above.
	def := "yes"
	if p.SetupDone && !p.Listed {
		def = "no"
	}
	var listed *bool
	for {
		v, err := ask(fmt.Sprintf("%s %s (y/n) [%s]", ListedQuestion, ListedExplain, def), "")
		if errors.Is(err, io.EOF) {
			fmt.Fprintln(out)
		} else if err != nil {
			return err
		}
		if v == "" {
			if !p.SetupDone {
				enter := err == nil // not the end of the input
				listed = &enter
			}
			break
		}
		if on, ok := ParseYesNo(v); ok {
			listed = &on
			break
		}
		fmt.Fprintln(out, "  Type y or n.")
	}

	if err := Save(c, Answers{Name: name, Subjects: subjects, GoalMinutes: goal, Timezone: tz, Listed: listed}); err != nil {
		return err
	}
	if taken {
		fmt.Fprintln(out, ZoneTaken(tz, fromClock))
	}
	fmt.Fprintln(out, "All set. Change these any time with: tpom setup")
	return nil
}

// Answers are what setup asks. Empty Name and Timezone and a nil Listed are
// not saved (an offline setup does not ask them).
type Answers struct {
	Name        string
	Subjects    []string
	GoalMinutes int
	Timezone    string
	Listed      *bool // on the public board
}

// ErrListedUnknown is in the error of a save that wrote the choice about the
// public board and got no good answer: the server may have it, the reply lost.
var ErrListedUnknown = errors.New("tpom does not know whether this changed who sees you: check in Settings")

// Save adds the subjects that are not there yet and saves the settings,
// marking setup done.
func Save(c Client, a Answers) error {
	if err := AddSubjects(c, a.Subjects); err != nil {
		return err
	}
	fields := map[string]interface{}{"daily_goal_minutes": a.GoalMinutes, "setup_done": true}
	if a.Name != "" {
		fields["display_name"] = a.Name
	}
	if a.Timezone != "" {
		fields["timezone"] = a.Timezone
	}
	if a.Listed != nil {
		fields["listed"] = *a.Listed
	}
	if err := c.SaveProfile(fields); err != nil {
		if a.Listed != nil {
			// The short reason: the whole one pushes the keys off a small screen.
			return fmt.Errorf("saving your settings: %s\n%w", api.Reason(err), ErrListedUnknown)
		}
		return fmt.Errorf("saving your settings: %w", err)
	}
	return nil
}

// AddSubjects adds the subjects that are not there yet, giving each the colour
// the habits tab would. After an error it can be called again.
func AddSubjects(c Client, names []string) error {
	if len(names) == 0 {
		return nil
	}
	habits, err := c.ListHabits()
	if err != nil {
		return fmt.Errorf("reading your subjects: %w", err)
	}
	var used []string
	for _, h := range habits {
		used = append(used, h.Color)
	}
	for _, s := range names {
		if slices.ContainsFunc(habits, func(h common.Habit) bool { return strings.EqualFold(h.Name, s) }) {
			continue
		}
		color := common.NextColor(used)
		if _, err := c.AddHabit(s, color); err != nil {
			return fmt.Errorf("adding %q: %w", s, err)
		}
		used = append(used, color)
	}
	return nil
}

// ParseSubjects splits "maths, biology,  ,Chemistry" into trimmed, unique
// names of 1 to 40 characters. tooLong is the first name over 40 characters
// ("" for none); the question is then to be asked again.
func ParseSubjects(s string) (names []string, tooLong string) {
	seen := map[string]bool{}
	for _, part := range strings.Split(s, ",") {
		name := strings.TrimSpace(part)
		key := strings.ToLower(name)
		if len([]rune(name)) > 40 {
			if tooLong == "" {
				tooLong = name
			}
			continue
		}
		if name == "" || seen[key] {
			continue
		}
		seen[key] = true
		names = append(names, name)
	}
	return names, tooLong
}

// TooLong says that a subject name (over 40 characters) cannot be used.
func TooLong(name string) string {
	return "\"" + string([]rune(name)[:20]) + "…\" is too long: use at most 40 characters."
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

// ParseYesNo reads y, yes, n or no.
func ParseYesNo(s string) (yes, ok bool) {
	switch strings.ToLower(s) {
	case "y", "yes":
		return true, true
	case "n", "no":
		return false, true
	}
	return false, false
}

// DetectTimezone returns this computer's IANA time zone name, or "" when it
// cannot tell: $TZ if it names a zone, otherwise the system's own setting
// (the /etc/localtime link on macOS and most Linux, the registry on Windows).
func DetectTimezone() string {
	// The server refuses these two, though they load here.
	if tz := strings.TrimPrefix(os.Getenv("TZ"), ":"); tz != "" && tz != "localtime" && tz != "posixrules" {
		if _, err := time.LoadLocation(tz); err == nil {
			return tz
		}
	}
	return systemTimezone()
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
