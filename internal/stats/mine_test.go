package stats

import (
	"strings"
	"testing"
	"time"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/api"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/common"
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
			"This week", "streak leeway: 1 day left", "Subjects", "maths", "Activity", "Badges", "Recent sessions", "←/→ previous/next week"} {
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
