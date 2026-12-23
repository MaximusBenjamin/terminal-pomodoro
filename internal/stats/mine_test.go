package stats

import (
	"fmt"
	"math"
	"math/rand"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/api"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/common"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/profile"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// Wednesday 16 December 2026, 17:00 local.
var statsNow = time.Date(2026, 12, 16, 17, 0, 0, 0, time.Local)

func at(daysAgo, hour int) time.Time {
	return time.Date(2026, 12, 16-daysAgo, hour, 0, 0, 0, time.Local)
}

func sampleData() ([]api.SessionWithHabit, []common.Habit) {
	habits := []common.Habit{
		{ID: 1, Name: "maths", Color: "#bb9af7", CountsForStreak: true},
		{ID: 2, Name: "physics", Color: "#7aa2f7", CountsForStreak: true},
		{ID: 3, Name: "side project", Color: "#7dcfff", CountsForStreak: false},
	}
	var ss []api.SessionWithHabit
	add := func(habit int, name, color string, daysAgo, hour, mins int) {
		ss = append(ss, api.SessionWithHabit{HabitID: habit, HabitName: name, HabitColor: color,
			StartTime: at(daysAgo, hour), ActualSecs: mins * 60})
	}
	// Every day for the last 5 days, today included: maths.
	for d := 0; d < 5; d++ {
		add(1, "maths", "#bb9af7", d, 10, 60)
	}
	add(2, "physics", "#7aa2f7", 0, 14, 90)
	// Only the side project six days ago: does not count for the streak.
	add(3, "side project", "#7dcfff", 5, 9, 120)
	// An archived subject (not in habits) ten to twenty days ago: counts.
	for d := 10; d <= 20; d++ {
		add(9, "latin", "#f7768e", d, 20, 25)
	}
	// 1:30 at night belongs to the day before.
	add(1, "maths", "#bb9af7", -1, 1, 30)
	return ss, habits
}

func TestBuildMine(t *testing.T) {
	ss, habits := sampleData()
	m := buildMine(ss, habits, "Alex", 0, 0, statsNow)
	p := m.profile
	if p.TotalHours < 13.58 || p.TotalHours > 13.59 {
		t.Errorf("total = %v, want 13h 35m", p.TotalHours)
	}
	if p.SessionCount != len(ss) || p.DaysStudied != 17 || p.FirstDay != "2026-11-26" {
		t.Errorf("sessions %d, days %d, first %s", p.SessionCount, p.DaysStudied, p.FirstDay)
	}
	if got := p.Days["2026-12-16"]; got < 2.99 || got > 3.01 {
		t.Errorf("today = %v, want 3h (1h + 1.5h + the 1:30 session)", got)
	}
	if p.CurrentStreak != 5 {
		t.Errorf("streak = %d, want 5 (the side project day does not count)", p.CurrentStreak)
	}
	if p.BestStreak != 11 {
		t.Errorf("longest = %d, want 11 (latin, archived, counts)", p.BestStreak)
	}
	if len(p.Subjects) != 4 || p.Subjects[0].Name != "maths" || !p.Subjects[1].Archived || p.Subjects[1].Name != "latin" {
		t.Errorf("subjects = %+v", p.Subjects)
	}
	if p.Subjects[0].WeekHours < 3.49 || p.Subjects[0].WeekHours > 3.51 {
		t.Errorf("maths this week = %v, want 3.5h (Monday to today)", p.Subjects[0].WeekHours)
	}
	if len(p.Recent) == 0 || p.Recent[0].Start != "2026-12-17T01:00" || p.Recent[0].Day != "2026-12-16" {
		t.Errorf("newest session = %+v", p.Recent[0])
	}
}

func TestLongestStreakUsesLeeway(t *testing.T) {
	first := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC) // a Tuesday
	daily := map[string]int{}
	for _, d := range []int{1, 2, 3, 5, 6, 7, 8} { // the 4th is missed
		daily[time.Date(2026, 12, d, 0, 0, 0, 0, time.UTC).Format(dayKey)] = 3600
	}
	today := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	if got := longestStreak(daily, 0, 0, first, today); got != 4 {
		t.Errorf("no leeway: %d, want 4", got)
	}
	if got := longestStreak(daily, 0, 1, first, today); got != 7 {
		t.Errorf("one leeway day: %d, want 7", got)
	}
}

func loaded(w, h int) Model {
	ss, habits := sampleData()
	m := New(nil, 1)
	m, _ = m.Update(tea.WindowSizeMsg{Width: w, Height: h})
	m.loaded, m.sessions, m.habits, m.name = true, ss, habits, "Alex"
	m.mine = buildMine(ss, habits, "Alex", 0, 1, statsNow)
	return m
}

func TestStatsFitsEverySize(t *testing.T) {
	for w := 30; w <= 200; w += 9 {
		for _, h := range []int{10, 24, 37, 60} {
			m := loaded(w, h)
			lines := strings.Split(m.View(), "\n")
			if len(lines) != h {
				t.Fatalf("%dx%d: %d lines", w, h, len(lines))
			}
			for _, l := range lines {
				if lipgloss.Width(l) > w {
					t.Fatalf("%dx%d: line %q is %d wide", w, h, l, lipgloss.Width(l))
				}
			}
		}
	}
}

func TestStatsLooksLikeAProfile(t *testing.T) {
	for _, w := range []int{74, 114, 164} {
		out := loaded(w, 200).View()
		for _, s := range []string{"Alex", "Lv ", "all time", "today", "this week", "streak", "longest", "best day",
			"This week", "streak leeway: 1 day left", "By subject", "avg", "thick bar: this week", "maths", "Activity", "Badges", "Recent sessions", "←/→ previous/next week"} {
			if !strings.Contains(out, s) {
				t.Errorf("width %d: stats lack %q:\n%s", w, s, out)
			}
		}
		for _, s := range []string{"(you)", "their time", "When", "mostly"} {
			if strings.Contains(out, s) {
				t.Errorf("width %d: stats show %q:\n%s", w, s, out)
			}
		}
	}
}

func TestStatsPagesThroughWeeks(t *testing.T) {
	m := loaded(114, 200)
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyLeft})
	if out := m.View(); !strings.Contains(out, "Last week") || !strings.Contains(out, "0 this week") {
		t.Errorf("one week back:\n%s", out)
	}
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyLeft})
	if out := m.View(); !strings.Contains(out, "Week of 30 Nov 2026") || !strings.Contains(out, "latin") {
		t.Errorf("two weeks back, with the archived subject studied then:\n%s", out)
	}
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("0")})
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyRight})
	if m.weekOffset != 0 {
		t.Errorf("no weeks after this one: offset %d", m.weekOffset)
	}
}

func TestSubjectNumbersMatchTheProfile(t *testing.T) {
	ss, habits := sampleData()
	m := buildMine(ss, habits, "Alex", 0, 1, statsNow)
	monday := m.today.AddDate(0, 0, -2) // Monday 14 December
	_, subs := weekOf(ss, habits, m, monday)
	want := map[string][3]float64{ // week, today, all time
		"maths":        {3.5, 1.5, 5.5},
		"physics":      {1.5, 1.5, 1.5},
		"side project": {0, 0, 2},
		"latin":        {0, 0, 11 * 25.0 / 60},
	}
	for _, s := range subs {
		w, ok := want[s.name]
		if !ok {
			t.Errorf("unexpected subject %q", s.name)
			continue
		}
		for i, got := range [3]float64{s.week, s.today, s.all} {
			if d := got - w[i]; d < -0.001 || d > 0.001 {
				t.Errorf("%s: column %d = %v, want %v", s.name, i, got, w[i])
			}
		}
	}
	// The week column is the profile's own this-week number per subject.
	for _, ps := range m.profile.Subjects {
		for _, s := range subs {
			if s.name == ps.Name && (s.week-ps.WeekHours > 0.001 || ps.WeekHours-s.week > 0.001) {
				t.Errorf("%s: week %v differs from the profile's %v", s.name, s.week, ps.WeekHours)
			}
		}
	}
}

func TestWeekAverageIsPerDayOfTheWeekSoFar(t *testing.T) {
	ss, habits := sampleData()
	m := buildMine(ss, habits, "Alex", 0, 1, statsNow)
	// Mon-Wed: 3.5h maths + 1.5h physics = 5h over 3 days.
	if got := profile.WeekAverage(m.profile, m.today); got < 1.666 || got > 1.667 {
		t.Errorf("average = %v, want 1.67h a day", got)
	}
}

func TestFmtHM(t *testing.T) {
	for h, want := range map[float64]string{0: "0m", 0.4: "24m", 4: "4h 00m", 1.4333333: "1h 26m", 204.5667: "204h 34m"} {
		if got := fmtHM(h); got != want {
			t.Errorf("fmtHM(%v) = %q, want %q", h, got, want)
		}
	}
}

func plain(s string) string { return ansiRe.ReplaceAllString(s, "") }

var ansiRe = regexp.MustCompile("\x1b\\[[0-9;]*m")

func TestSubjectBlockBars(t *testing.T) {
	ss, habits := sampleData()
	m := buildMine(ss, habits, "Alex", 0, 1, statsNow)
	_, subs := weekOf(ss, habits, m, m.today.AddDate(0, 0, -2))
	text := plain(strings.Join(weekSubjects(subs, 0, 44, 0).Body, "\n"))
	for _, s := range []string{"3h 30m", "today 1h 30m", "all time 5h 30m", "thick bar: this week · thin bar: all time"} {
		if !strings.Contains(text, s) {
			t.Errorf("block lacks %q:\n%s", s, text)
		}
	}
	lines := strings.Split(text, "\n")
	// The top subject's thick bar is full: no track left.
	if strings.Contains(lines[1], "░") || !strings.Contains(lines[1], "█") {
		t.Errorf("top subject's thick bar is not full: %q", lines[1])
	}
	// A subject with no hours this week has an empty thick bar.
	if !strings.Contains(text, strings.Repeat("░", 38)) {
		t.Errorf("no empty bar:\n%s", text)
	}
}

func TestSubjectBlockNarrow(t *testing.T) {
	ss, habits := sampleData()
	m := buildMine(ss, habits, "Alex", 0, 1, statsNow)
	_, subs := weekOf(ss, habits, m, m.today.AddDate(0, 0, -2))
	for level := 0; level <= lastLevel; level++ {
		for inner := 12; inner <= 44; inner++ {
			for _, l := range weekSubjects(subs, 0, inner, level).Body {
				if w := lipgloss.Width(l); w > inner {
					t.Fatalf("level %d, inner %d: line %q is %d wide", level, inner, l, w)
				}
			}
		}
	}
	// On a narrow terminal the whole tab keeps the block and its numbers.
	out := plain(loaded(40, 200).View())
	for _, s := range []string{"By subject", "maths", "3h 30m", "thick: week · thin: all time"} {
		if !strings.Contains(out, s) {
			t.Errorf("40 columns lack %q:\n%s", s, out)
		}
	}
}

func TestSubjectBlockOtherWeekHasNoToday(t *testing.T) {
	ss, habits := sampleData()
	m := buildMine(ss, habits, "Alex", 0, 1, statsNow)
	_, subs := weekOf(ss, habits, m, m.today.AddDate(0, 0, -9))
	for _, l := range weekSubjects(subs, -1, 40, 0).Body {
		if strings.Contains(l, "today") {
			t.Errorf("an earlier week shows today: %q", l)
		}
	}
}

// TestCaptureStatsTab writes the plain text of the tab when CAPTURE_DIR is
// set, for review.
func TestCaptureStatsTab(t *testing.T) {
	dir := os.Getenv("CAPTURE_DIR")
	if dir == "" {
		t.Skip("CAPTURE_DIR not set")
	}
	for _, c := range []struct{ w, h int }{{152, 41}, {158, 47}, {158, 36}, {114, 60}, {60, 90}, {36, 90}} {
		out := plain(loaded(c.w, c.h).View())
		os.WriteFile(fmt.Sprintf("%s/stats-%dx%d.txt", dir, c.w, c.h), []byte(out), 0o644)
	}
}

// heatmapShown reports whether the whole heatmap card is on screen at the
// first view.
func heatmapShown(out string) bool {
	return strings.Contains(out, "Activity") && strings.Contains(out, " Dec ") && !strings.Contains(out, "more above") &&
		lastBoxClosed(out, "Activity")
}

// lastBoxClosed is true when the box titled title has its bottom border.
func lastBoxClosed(out, title string) bool {
	in := false
	for _, l := range strings.Split(out, "\n") {
		if strings.Contains(l, "╭─ "+title) {
			in = true
		} else if in && strings.Contains(l, "╰") {
			return true
		}
	}
	return false
}

// The app hands the Stats tab its panel: the terminal less 6 rows and 6
// columns, so a 158x47 terminal is 152x41 here, and the tab must fit that.
func TestWholeTabOnScreenAtTheCaptainsTerminal(t *testing.T) {
	for _, size := range []struct{ w, h int }{{152, 41}, {158, 47}} {
		wholeTabOnScreen(t, size.w, size.h)
	}
}

func wholeTabOnScreen(t *testing.T, w, h int) {
	t.Helper()
	out := plain(loaded(w, h).View())
	if !strings.Contains(out, "By subject") {
		t.Fatalf("no by-subject card:\n%s", out)
	}
	// The heatmap's bottom border, and the page after it, are on screen,
	// with nothing to scroll to.
	for _, title := range []string{"Activity", "Badges", "Recent sessions"} {
		if !lastBoxClosed(out, title) {
			t.Errorf("%dx%d: %q is not whole on screen:\n%s", w, h, title, out)
		}
	}
	for _, hint := range []string{"more below", "more above"} {
		if strings.Contains(out, hint) {
			t.Errorf("%dx%d shows a scroll hint (%q):\n%s", w, h, hint, out)
		}
	}
	if lines := strings.Split(out, "\n"); len(lines) != h {
		t.Errorf("%d lines, want %d", len(lines), h)
	}
}

func TestOneLineASubject(t *testing.T) {
	ss, habits := sampleData()
	m := buildMine(ss, habits, "Alex", 0, 1, statsNow)
	_, subs := weekOf(ss, habits, m, m.today.AddDate(0, 0, -2))
	body := weekSubjects(subs, 0, 51, 2).Body
	if len(body) != 1+len(subs) {
		t.Fatalf("%d lines for %d subjects", len(body), len(subs))
	}
	text := plain(strings.Join(body, "\n"))
	for _, s := range []string{"this week", "all time", "maths", "3h 30m", "5h 30m", "physics", "1h 30m", "latin", "4h 35m"} {
		if !strings.Contains(text, s) {
			t.Errorf("lacks %q:\n%s", s, text)
		}
	}
	for _, l := range body {
		if w := lipgloss.Width(l); w > 51 {
			t.Errorf("%q is %d wide", l, w)
		}
	}
}

func TestHeatmapStaysWhenSubjectsPileUp(t *testing.T) {
	ss, habits := sampleData()
	for i := 0; i < 6; i++ {
		h := common.Habit{ID: 20 + i, Name: fmt.Sprintf("extra %d", i), Color: "#9ece6a", CountsForStreak: true}
		habits = append(habits, h)
		ss = append(ss, api.SessionWithHabit{HabitID: h.ID, HabitName: h.Name, HabitColor: h.Color, StartTime: at(0, 8), ActualSecs: 600})
	}
	for _, size := range []struct{ w, h int }{{158, 47}, {130, 44}, {114, 42}} {
		m := New(nil, 1)
		m, _ = m.Update(tea.WindowSizeMsg{Width: size.w, Height: size.h})
		m.loaded, m.sessions, m.habits, m.name = true, ss, habits, "Alex"
		m.mine = buildMine(ss, habits, "Alex", 0, 1, statsNow)
		if out := plain(m.View()); !lastBoxClosed(out, "Activity") {
			t.Errorf("%dx%d with many subjects loses the heatmap:\n%s", size.w, size.h, out)
		}
	}
}

func TestSmallHeightsKeepTheHeatmapInTheBody(t *testing.T) {
	// Too short to show everything: the heatmap is still on the page, a
	// scroll away, and the by-subject card is at its densest.
	m := loaded(158, 20)
	if _, most := m.render(); most == 0 {
		t.Fatal("nothing to scroll at 158x20")
	}
	m.scroll = 1000
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyDown})
	if !strings.Contains(plain(m.View()), "Badges") {
		t.Errorf("scrolled to the end, the page's last card is not there")
	}
}

// studied is a session of mins minutes, daysAgo days before statsNow's day.
func studied(h common.Habit, daysAgo, mins int) api.SessionWithHabit {
	return api.SessionWithHabit{HabitID: h.ID, HabitName: h.Name, HabitColor: h.Color,
		StartTime: at(daysAgo, 10), ActualSecs: mins * 60}
}

func subject(id int, name string) common.Habit {
	return common.Habit{ID: id, Name: name, Color: "#9ece6a", CountsForStreak: true}
}

// statsOf is a loaded tab w x h on the given data, with statsNow as today.
func statsOf(w, h int, ss []api.SessionWithHabit, habits []common.Habit) Model {
	m := New(nil, 1)
	m, _ = m.Update(tea.WindowSizeMsg{Width: w, Height: h})
	m.loaded, m.sessions, m.habits, m.name = true, ss, habits, "Alex"
	m.mine = buildMine(ss, habits, "Alex", 0, 1, statsNow)
	return m
}

func press(m Model, key string) Model {
	k := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(key)}
	switch key {
	case "left":
		k = tea.KeyMsg{Type: tea.KeyLeft}
	case "up":
		k = tea.KeyMsg{Type: tea.KeyUp}
	case "down":
		k = tea.KeyMsg{Type: tea.KeyDown}
	}
	m, _ = m.Update(k)
	return m
}

// subjectCardText is the lines of the by-subject card and whatever stands
// beside it, from its title to its bottom border.
func subjectCardText(out string) string {
	var card []string
	in := false
	for _, l := range strings.Split(out, "\n") {
		if strings.Contains(l, "─ By subject") {
			in = true
		}
		if in {
			card = append(card, l)
			if strings.Contains(l, "╰") {
				break
			}
		}
	}
	return strings.Join(card, "\n")
}

// tenSubjects is five old subjects with 30 to 42 hours, two new ones studied
// for 3h and 2h this week, and three never studied. old-c and old-e were
// also studied last week.
func tenSubjects() ([]api.SessionWithHabit, []common.Habit) {
	var habits []common.Habit
	for i, n := range []string{"old-a", "old-b", "old-c", "old-d", "old-e", "new-a", "new-b", "idle-a", "idle-b", "zz-last"} {
		habits = append(habits, subject(i+1, n))
	}
	var ss []api.SessionWithHabit
	for i, hours := range []int{42, 39, 36, 33, 30} {
		ss = append(ss, studied(habits[i], 30, hours*60))
	}
	ss = append(ss, studied(habits[5], 0, 180), studied(habits[6], 1, 120))
	ss = append(ss, studied(habits[4], 7, 90), studied(habits[2], 8, 30)) // last week
	return ss, habits
}

// inOrder reports whether the names appear in text, one below the other.
func inOrder(text string, names ...string) bool {
	last := -1
	for _, n := range names {
		i := strings.Index(text, n)
		if i <= last {
			return false
		}
		last = i
	}
	return true
}

func TestB19OrderIsWeekThenAllTimeThenName(t *testing.T) {
	habits := []common.Habit{subject(1, "zeta"), subject(2, "beta"), subject(3, "Alpha"), subject(4, "old"), subject(5, "busy")}
	ss := []api.SessionWithHabit{
		studied(habits[3], 30, 600),
		studied(habits[4], 0, 40),
		studied(habits[0], 0, 20), studied(habits[0], 30, 60), // same week as beta and Alpha, more all time
		studied(habits[1], 0, 20),
		studied(habits[2], 1, 10), studied(habits[2], 2, 10), // the same 20m in two sessions
	}
	m := buildMine(ss, habits, "Alex", 0, 1, statsNow)
	_, subs := weekOf(ss, habits, m, m.today.AddDate(0, 0, -2))
	var got []string
	for _, s := range subs {
		got = append(got, s.name)
	}
	if want := "busy zeta Alpha beta old"; strings.Join(got, " ") != want {
		t.Errorf("order = %q, want %q", strings.Join(got, " "), want)
	}
	days, _ := weekOf(ss, habits, m, m.today.AddDate(0, 0, -2))
	// Wednesday's bar is stacked in the list's order: busy (40m) at the bottom.
	if segs := days[2].Segs; len(segs) != 3 || segs[0].Hours < 0.66 || segs[0].Hours > 0.67 {
		t.Errorf("Wednesday's bar = %+v", segs)
	}
}

// Whatever was studied: one line a name, in the active subject's name,
// colour and state, with that name's hours; most that week first, then most
// all time, then by name; and every day's bar stacked in that order.
func TestB19B20GeneratedListsKeepTheRules(t *testing.T) {
	names := []string{"art", "Art", "bio", "Chem", "chem", "dance", "Econ", "french", "geo", "law"}
	for seed := range 5000 {
		r := rand.New(rand.NewSource(int64(seed)))
		var habits []common.Habit // the active ones
		var ss []api.SessionWithHabit
		taken := map[string]common.Habit{}
		for id := 1; id <= r.Intn(12); id++ {
			h := common.Habit{ID: id, Name: names[r.Intn(len(names))], Color: fmt.Sprintf("#%06x", id)}
			k := strings.ToLower(h.Name)
			if _, ok := taken[k]; !ok && r.Intn(3) > 0 {
				habits, taken[k] = append(habits, h), h
			}
			for range r.Intn(5) {
				// Few lengths, so that times often tie.
				ss = append(ss, studied(h, r.Intn(30), 10*(1+r.Intn(3))))
			}
		}
		m := buildMine(ss, habits, "Alex", 0, 1, statsNow)
		monday := m.today.AddDate(0, 0, -2-7*r.Intn(3))
		days, subs := weekOf(ss, habits, m, monday)

		week, all := map[string]int{}, map[string]int{}
		for _, s := range ss {
			k := strings.ToLower(s.HabitName)
			all[k] += s.ActualSecs
			if d := keyDate(dayOf(s.StartTime)); !d.Before(monday) && d.Before(monday.AddDate(0, 0, 7)) {
				week[k] += s.ActualSecs
			}
		}
		lines := map[string]bool{}
		for k := range all {
			lines[k] = true
		}
		for k := range taken {
			lines[k] = true
		}
		if len(subs) != len(lines) {
			t.Fatalf("seed %d: %d lines for %d names: %+v", seed, len(subs), len(lines), subs)
		}
		secs := func(h float64) int { return int(math.Round(h * 3600)) }
		seen := map[string]bool{}
		for i, s := range subs {
			k := strings.ToLower(s.name)
			if seen[k] {
				t.Fatalf("seed %d: %q twice", seed, s.name)
			}
			seen[k] = true
			if secs(s.week) != week[k] || secs(s.all) != all[k] {
				t.Fatalf("seed %d: %q has %d and %d seconds, want %d and %d", seed, s.name, secs(s.week), secs(s.all), week[k], all[k])
			}
			if h, ok := taken[k]; ok && (s.name != h.Name || s.color != h.Color || s.archived) {
				t.Fatalf("seed %d: %+v is not the active %+v", seed, s, h)
			} else if !ok && !s.archived {
				t.Fatalf("seed %d: %q should be archived", seed, s.name)
			}
			if i == 0 {
				continue
			}
			a := subs[i-1]
			x := [2]int{secs(a.week), secs(a.all)}
			y := [2]int{secs(s.week), secs(s.all)}
			if c := slices.Compare(x[:], y[:]); c < 0 || c == 0 && !habitLess(a.name, s.name) {
				t.Fatalf("seed %d: %q %v comes before %q %v", seed, a.name, x, s.name, y)
			}
		}
		for d, day := range days {
			var want []float64
			for _, s := range subs {
				if s.daily[d] > 0 {
					want = append(want, s.daily[d])
				}
			}
			var got []float64
			for _, seg := range day.Segs {
				if seg.Hours > 0 {
					got = append(got, seg.Hours)
				}
			}
			if !slices.Equal(got, want) {
				t.Fatalf("seed %d, day %d: bar %v, list %v", seed, d, got, want)
			}
		}
	}
}

func TestB19ThisWeeksSubjectsFirst(t *testing.T) {
	ss, habits := tenSubjects()
	card := subjectCardText(plain(statsOf(158, 47, ss, habits).View()))
	if !inOrder(card, "new-a", "new-b", "old-a", "old-b") || strings.Contains(card, "old-c") {
		t.Errorf("this week's subjects are not on top:\n%s", card)
	}
	if !strings.Contains(card, "+ 6 more") || !strings.Contains(card, "this week") {
		t.Errorf("no \"+ 6 more\":\n%s", card)
	}
}

func TestB19LastWeek(t *testing.T) {
	ss, habits := tenSubjects()
	for _, h := range []int{47, 200} { // one line a subject, and the roomy card
		card := subjectCardText(plain(press(statsOf(158, h, ss, habits), "left").View()))
		if !inOrder(card, "old-e", "old-c", "old-a", "old-b") {
			t.Errorf("height %d: last week's subjects are not on top:\n%s", h, card)
		}
		if !strings.Contains(card, "+ 6 more · 0m last week") {
			t.Errorf("height %d: \"+ n more\" does not say last week:\n%s", h, card)
		}
		card = subjectCardText(plain(press(press(statsOf(158, h, ss, habits), "left"), "left").View()))
		if !strings.Contains(card, "+ 6 more · 0m that week") {
			t.Errorf("height %d: \"+ n more\" does not say that week:\n%s", h, card)
		}
	}
}

func TestB19SeeAllSubjects(t *testing.T) {
	ss, habits := tenSubjects()
	all := []string{"new-a", "new-b", "old-a", "old-b", "old-c", "old-d", "old-e", "idle-a", "idle-b", "zz-last"}
	closed := statsOf(158, 47, ss, habits)
	if !strings.Contains(plain(closed.View()), "a all subjects") {
		t.Errorf("the key line lacks \"a all subjects\":\n%s", plain(closed.View()))
	}
	open := press(closed, "a")
	out := plain(open.View())
	card := subjectCardText(plain(press(statsOf(158, 200, ss, habits), "a").View()))
	if !inOrder(card, all...) || strings.Contains(card, "more ·") {
		t.Errorf("open: not every subject, one below the other:\n%s", card)
	}
	for _, n := range all { // one line each
		if strings.Count(card, n) != 1 {
			t.Errorf("open: %q is in the card %d times", n, strings.Count(card, n))
		}
	}
	if !strings.Contains(out, "a fewer") || strings.Contains(out, "a all subjects") {
		t.Errorf("open: the key line lacks \"a fewer\":\n%s", out)
	}

	// The page scrolls to the last subject.
	short := press(statsOf(158, 24, ss, habits), "a")
	seen := false
	for i := 0; i < 100 && !seen; i++ {
		seen = strings.Contains(plain(short.View()), "zz-last")
		short = press(short, "down")
	}
	if !seen {
		t.Errorf("scrolling never reaches the last subject")
	}

	// Closing goes back, at the top.
	for i := 0; i < 5; i++ {
		open = press(open, "down")
		short = press(short, "down")
	}
	if got := plain(press(open, "a").View()); got != plain(closed.View()) {
		t.Errorf("closed again differs from before:\n%s", got)
	}
	if got, want := plain(press(short, "a").View()), plain(statsOf(158, 24, ss, habits).View()); got != want {
		t.Errorf("closing does not set the scroll to the top:\n%s", got)
	}
}

func TestB19OpenOnANarrowCard(t *testing.T) {
	ss, habits := tenSubjects()
	out := plain(press(statsOf(40, 200, ss, habits), "a").View())
	card := subjectCardText(out)
	if !inOrder(card, "new-a", "new-b", "old-a", "idle-a", "zz-last") || strings.Contains(card, "more ·") {
		t.Errorf("narrow card, open:\n%s", card)
	}
	// The compact form: a name, a thick bar and a thin one.
	if n := len(strings.Split(card, "\n")); n != 3*len(habits)+2 {
		t.Errorf("%d lines for %d subjects:\n%s", n, len(habits), card)
	}
}

func TestB19EverySizeAndCount(t *testing.T) {
	for _, n := range []int{0, 1, 5, 6, 10, 30, 100} {
		var habits []common.Habit
		var ss []api.SessionWithHabit
		for i := 0; i < n; i++ {
			habits = append(habits, subject(i+1, fmt.Sprintf("subject %03d", i)))
			ss = append(ss, studied(habits[i], i%20, 10+i))
		}
		for _, size := range []struct{ w, h int }{{80, 24}, {158, 47}, {40, 12}} {
			m := statsOf(size.w, size.h, ss, habits)
			check := func(what string) string {
				out := plain(m.View())
				lines := strings.Split(out, "\n")
				if len(lines) != size.h {
					t.Fatalf("%d subjects, %dx%d, %s: %d lines", n, size.w, size.h, what, len(lines))
				}
				for _, l := range lines {
					if lipgloss.Width(l) > size.w {
						t.Fatalf("%d subjects, %dx%d, %s: %q is %d wide", n, size.w, size.h, what, l, lipgloss.Width(l))
					}
				}
				return out
			}
			before := check("closed")
			hint := strings.Contains(before, "a all subjects")
			if n <= maxSubjects && (hint || strings.Contains(before, "a fewer")) {
				t.Errorf("%d subjects, %dx%d: \"a\" is in the key line:\n%s", n, size.w, size.h, before)
			}
			if n > maxSubjects && size.w >= 80 && !hint {
				t.Errorf("%d subjects, %dx%d: no \"a all subjects\":\n%s", n, size.w, size.h, before)
			}
			m = press(m, "a")
			opened := check("open")
			if n <= maxSubjects && opened != before {
				t.Errorf("%d subjects, %dx%d: \"a\" changed the page", n, size.w, size.h)
			}
			m.scroll = 1 << 20 // past the end: the key press brings it back
			m = press(m, "down")
			check("open, at the end")
		}
	}
}

func TestB20SameNameAgain(t *testing.T) {
	old := common.Habit{ID: 9, Name: "math", Color: "#f7768e"}
	cur := common.Habit{ID: 1, Name: "Math", Color: "#7aa2f7", CountsForStreak: true}
	habits := []common.Habit{cur, subject(2, "art")}
	for _, c := range []struct {
		what      string
		ss        []api.SessionWithHabit
		week, all float64
	}{
		{"the archived one has more", []api.SessionWithHabit{studied(old, 30, 600), studied(cur, 0, 300), studied(habits[1], 0, 60)}, 5, 15},
		{"the active one has more", []api.SessionWithHabit{studied(old, 30, 120), studied(cur, 0, 300), studied(habits[1], 0, 60)}, 5, 7},
		{"the active one never studied", []api.SessionWithHabit{studied(old, 30, 600), studied(habits[1], 0, 60)}, 0, 10},
	} {
		m := buildMine(c.ss, habits, "Alex", 0, 1, statsNow)
		_, subs := weekOf(c.ss, habits, m, m.today.AddDate(0, 0, -2))
		if len(subs) != 2 {
			t.Fatalf("%s: %d lines, want math and art: %+v", c.what, len(subs), subs)
		}
		total := 0.0
		for _, s := range subs {
			total += s.all
			if !strings.EqualFold(s.name, "math") {
				continue
			}
			if s.name != "Math" || s.color != cur.Color || s.archived {
				t.Errorf("%s: %q, %s, archived %v: not the active subject's", c.what, s.name, s.color, s.archived)
			}
			if d := s.week - c.week; d < -0.001 || d > 0.001 {
				t.Errorf("%s: %vh this week, want %v", c.what, s.week, c.week)
			}
			if d := s.all - c.all; d < -0.001 || d > 0.001 {
				t.Errorf("%s: %vh all time, want %v", c.what, s.all, c.all)
			}
		}
		if d := total - m.profile.TotalHours; d < -0.001 || d > 0.001 {
			t.Errorf("%s: the lines add up to %v, the total is %v", c.what, total, m.profile.TotalHours)
		}
	}
}

func TestB21FailedReloadKeepsThePage(t *testing.T) {
	ss, habits := sampleData()
	good := dataLoadedMsg{sessions: ss, habits: habits, name: "Alex"}
	bad := dataLoadedMsg{loadErr: "Failed to load stats"}
	const warning = "⚠ Could not refresh stats"
	for _, size := range []struct{ w, h int }{{158, 47}, {152, 41}, {80, 24}, {40, 30}} {
		m := New(nil, 1)
		m, _ = m.Update(tea.WindowSizeMsg{Width: size.w, Height: size.h})
		m, _ = m.Update(good)
		if out := plain(m.View()); strings.Contains(out, warning) {
			t.Fatalf("a warning before anything failed:\n%s", out)
		}
		m, _ = m.Update(bad)
		m, _ = m.Update(bad)
		out := plain(m.View())
		if !strings.Contains(out, "Total hours") || !strings.Contains(out, "previous/next week") || strings.Count(out, warning) != 1 {
			t.Fatalf("%dx%d: the page and one warning, got:\n%s", size.w, size.h, out)
		}
		lines := strings.Split(out, "\n")
		if len(lines) != size.h {
			t.Errorf("%dx%d: %d lines", size.w, size.h, len(lines))
		}
		for i, l := range lines {
			if strings.Contains(l, "previous/next week") && !strings.Contains(lines[i-1], warning) {
				t.Errorf("%dx%d: the warning is not in the line above the keys:\n%s", size.w, size.h, out)
			}
		}
		// The page still scrolls.
		before := m.View()
		if m = press(m, "down"); m.View() == before && strings.Contains(out, "more below") {
			t.Errorf("%dx%d: the page no longer scrolls", size.w, size.h)
		}
		m, _ = m.Update(good)
		if out := plain(m.View()); strings.Contains(out, warning) {
			t.Errorf("%dx%d: the warning stays after a good load:\n%s", size.w, size.h, out)
		}
	}
}

func TestB21FirstLoadThatFails(t *testing.T) {
	ss, habits := sampleData()
	m := New(nil, 1)
	m, _ = m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	m, _ = m.Update(dataLoadedMsg{loadErr: "Failed to load stats"})
	m.SetLeeway(2)
	out := plain(press(m, "down").View())
	if !strings.Contains(out, "⚠ Failed to load stats") || strings.Contains(out, "By subject") {
		t.Errorf("first load failed, want the full-page message:\n%s", out)
	}
	m, _ = m.Update(dataLoadedMsg{sessions: ss, habits: habits, name: "Alex"})
	if out := plain(m.View()); !strings.Contains(out, "By subject") || strings.Contains(out, "⚠") {
		t.Errorf("the page after a later load:\n%s", out)
	}
}
