package stats

import (
	"fmt"
	"os"
	"regexp"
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
