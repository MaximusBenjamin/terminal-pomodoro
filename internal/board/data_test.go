package board

import (
	"strings"
	"testing"
	"time"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/api"
	"github.com/charmbracelet/lipgloss"
)

func tp(t time.Time) *time.Time { return &t }

// 2026-12-16 is a Wednesday.
var now = time.Date(2026, 12, 16, 17, 0, 0, 0, time.UTC)

func member(name, today string, days map[string]float64) api.BoardMember {
	return api.BoardMember{DisplayName: name, TodayKey: today, Days: days, DailyGoalMinutes: 240}
}

func TestWeekCountsMondayToTheMembersToday(t *testing.T) {
	m := member("Sam", "2026-12-16", map[string]float64{
		"2026-12-13": 9,   // Sunday of last week: not this week
		"2026-12-14": 1,   // Monday
		"2026-12-15": 2.5, // Tuesday
		"2026-12-16": 0.5, // today
		"2026-12-17": 7,   // after today (cannot happen, but must not count)
	})
	rows := BuildRows([]api.BoardMember{m}, Week, now)
	if got := rows[0].Week; got != 4 {
		t.Errorf("week = %v, want 4", got)
	}
	if got := rows[0].Today; got != 0.5 {
		t.Errorf("today = %v, want 0.5", got)
	}
}

func TestWeekOnMondayAndSunday(t *testing.T) {
	days := map[string]float64{"2026-12-13": 3, "2026-12-14": 2, "2026-12-20": 1}
	mon := BuildRows([]api.BoardMember{member("A", "2026-12-14", days)}, Week, now)[0]
	if mon.Week != 2 {
		t.Errorf("Monday: week = %v, want 2 (Sunday before is last week)", mon.Week)
	}
	sun := BuildRows([]api.BoardMember{member("A", "2026-12-20", days)}, Week, now)[0]
	if sun.Week != 3 {
		t.Errorf("Sunday: week = %v, want 3", sun.Week)
	}
}

func TestEachMemberUsesTheirOwnDay(t *testing.T) {
	// Mei is in Singapore and already on Thursday; Sam is still on Wednesday.
	days := map[string]float64{"2026-12-16": 2, "2026-12-17": 1}
	rows := BuildRows([]api.BoardMember{
		member("Sam", "2026-12-16", days),
		member("Mei", "2026-12-17", days),
	}, Today, now)
	got := map[string]float64{}
	for _, r := range rows {
		got[r.Name] = r.Today
	}
	if got["Sam"] != 2 || got["Mei"] != 1 {
		t.Errorf("today = %v, want Sam 2 and Mei 1", got)
	}
}

func TestRankingTiesAndOrder(t *testing.T) {
	ms := []api.BoardMember{
		member("dana", "2026-12-16", map[string]float64{"2026-12-16": 1}),
		member("Ben", "2026-12-16", map[string]float64{"2026-12-16": 3}),
		member("Cleo", "2026-12-16", map[string]float64{"2026-12-16": 1}),
		member("Ava", "2026-12-16", nil),
	}
	ms[0].StudyingSince = tp(now.Add(-10 * time.Minute)) // dana studies now
	rows := BuildRows(ms, Today, now)
	var names []string
	var ranks []int
	for _, r := range rows {
		names = append(names, r.Name)
		ranks = append(ranks, r.Rank)
	}
	if strings.Join(names, ",") != "Ben,dana,Cleo,Ava" {
		t.Errorf("order = %v, want Ben, then the tie with the one studying first, then Ava", names)
	}
	if want := []int{1, 2, 2, 4}; !equalInts(ranks, want) {
		t.Errorf("ranks = %v, want %v", ranks, want)
	}
}

func TestTiesOnTodayGoByTheWeek(t *testing.T) {
	ms := []api.BoardMember{
		member("Lea", "2026-12-16", nil),
		member("Robin", "2026-12-16", map[string]float64{"2026-12-15": 2.7}),
	}
	rows := BuildRows(ms, Today, now)
	if rows[0].Name != "Robin" || rows[0].Rank != 1 || rows[1].Rank != 1 {
		t.Errorf("got %s %d, %s %d; want Robin first, both rank 1", rows[0].Name, rows[0].Rank, rows[1].Name, rows[1].Rank)
	}
}

func TestRanksCompareShownMinutes(t *testing.T) {
	// 1.001h and 1.0h both show as 1.0h: same rank.
	ms := []api.BoardMember{
		member("A", "2026-12-16", map[string]float64{"2026-12-16": 1.001}),
		member("B", "2026-12-16", map[string]float64{"2026-12-16": 1.0}),
	}
	rows := BuildRows(ms, Today, now)
	if rows[0].Rank != 1 || rows[1].Rank != 1 {
		t.Errorf("ranks = %d, %d; want 1, 1", rows[0].Rank, rows[1].Rank)
	}
}

func TestStudyingNow(t *testing.T) {
	m := member("Mei", "2026-12-16", nil)
	m.StudyingSince = tp(now.Add(-80 * time.Minute))
	r := BuildRows([]api.BoardMember{m, member("Sam", "2026-12-16", nil)}, Week, now)
	if !r[0].Studying || r[0].For != 80*time.Minute || FormatFor(r[0].For) != "1h 20m" {
		t.Errorf("Mei = %+v, want studying for 1h 20m", r[0])
	}
	if r[1].Studying {
		t.Errorf("Sam studying, want not")
	}
	// A clock running slightly ahead of the server never shows negative time.
	m.StudyingSince = tp(now.Add(time.Minute))
	if got := BuildRows([]api.BoardMember{m}, Week, now)[0].For; got != 0 {
		t.Errorf("for = %v, want 0", got)
	}
}

func TestStreakUsesTheMembersRule(t *testing.T) {
	m := member("A", "2026-12-16", nil)
	m.StreakDays = map[string]float64{"2026-12-16": 0.5, "2026-12-15": 0.5, "2026-12-14": 0.2, "2026-12-13": 1}
	m.StreakMinMinutes = 20 // 0.2h = 12 minutes does not count
	if got := BuildRows([]api.BoardMember{m}, Week, now)[0].Streak; got != 2 {
		t.Errorf("streak = %d, want 2", got)
	}
	m.LeewayDaysPerWeek = 1 // Monday becomes a leeway day; Sunday counts
	if got := BuildRows([]api.BoardMember{m}, Week, now)[0].Streak; got != 3 {
		t.Errorf("streak with leeway = %d, want 3", got)
	}
}

func TestFormat(t *testing.T) {
	for h, want := range map[float64]string{0: "0m", 0.004: "0m", 0.25: "15m", 0.99: "59m", 1: "1.0h", 2.54: "2.5h"} {
		if got := FormatHours(h); got != want {
			t.Errorf("FormatHours(%v) = %q, want %q", h, got, want)
		}
	}
	for d, want := range map[time.Duration]string{30 * time.Second: "<1m", 12 * time.Minute: "12m", 65 * time.Minute: "1h 5m", 10*time.Hour + 59*time.Minute: "10h 59m"} {
		if got := FormatFor(d); got != want {
			t.Errorf("FormatFor(%v) = %q, want %q", d, got, want)
		}
	}
}

func TestCleanName(t *testing.T) {
	if got := CleanName("  Ev\x1b[31mil\n "); got != "Ev[31mil" {
		t.Errorf("CleanName = %q", got)
	}
	if got := CleanName("\x07"); got != "Someone" {
		t.Errorf("CleanName(control only) = %q, want Someone", got)
	}
}

func TestTableFitsEveryWidth(t *testing.T) {
	ms := []api.BoardMember{
		member("Bartholomew Longname-Xy", "2026-12-16", map[string]float64{"2026-12-16": 3}),
		member("Mei", "2026-12-16", map[string]float64{"2026-12-16": 12}),
	}
	ms[1].StudyingSince = tp(now.Add(-11 * time.Hour))
	ms[0].IsMe = true
	rows := BuildRows(ms, Week, now)
	for w := 34; w <= 200; w++ {
		for _, line := range strings.Split(renderTable(rows, Week, w, 0), "\n") {
			if lipgloss.Width(line) > w {
				t.Fatalf("width %d: line %q is %d wide", w, line, lipgloss.Width(line))
			}
		}
	}
	if got := liveLabel(20*time.Second, true); got != "started studying" {
		t.Errorf("liveLabel = %q", got)
	}
	if got := fitName(Row{Name: "Alex", IsMe: true}, 10); got != "Alex (you)" {
		t.Errorf("fitName = %q, want Alex (you)", got)
	}
	if got := fitName(Row{Name: "Alex", IsMe: true}, 9); got != "Alex" {
		t.Errorf("fitName = %q, want the name alone", got)
	}
	// Wide: every column is there.
	wide := renderTable(rows, Week, 160, 0)
	for _, s := range []string{"Streak", "studying 11h 0m", "━", "Bartholomew Lon… (you)", "M T W T F S S"} {
		if !strings.Contains(wide, s) {
			t.Errorf("wide table lacks %q:\n%s", s, wide)
		}
	}
	if got := fitName(Row{Name: "Bartholomew", IsMe: true}, 11); got != "Bart… (you)" {
		t.Errorf("fitName = %q, want a shortened name with (you)", got)
	}
}

func TestNarrowTableKeepsYouAndBothPeriods(t *testing.T) {
	ms := []api.BoardMember{
		member("Alex", "2026-12-16", map[string]float64{"2026-12-16": 3}),
		member("Priya", "2026-12-16", map[string]float64{"2026-12-15": 7}),
		member("Mei", "2026-12-16", map[string]float64{"2026-12-14": 6}),
	}
	ms[0].IsMe = true
	ms[2].StudyingSince = tp(now.Add(-80 * time.Minute))
	// 50 columns: the panel leaves 42 for the board.
	out := renderTable(BuildRows(ms, Week, now), Week, 42, 0)
	for _, s := range []string{"Alex (you)", "Week", "Today", "1h 20m"} {
		if !strings.Contains(out, s) {
			t.Errorf("42 columns: table lacks %q:\n%s", s, out)
		}
	}
}

func TestWeekDays(t *testing.T) {
	// now is Wednesday 2026-12-16: Monday and Tuesday are past, Thursday on
	// still to come.
	m := member("A", "2026-12-16", map[string]float64{"2026-12-14": 2, "2026-12-16": 5})
	r := BuildRows([]api.BoardMember{m}, Week, now)[0]
	want := [7]float64{2, 0, 5, -1, -1, -1, -1}
	if r.WeekDays != want {
		t.Errorf("WeekDays = %v, want %v", r.WeekDays, want)
	}
}

func TestTableShowsHowManyAreHidden(t *testing.T) {
	var ms []api.BoardMember
	for _, n := range []string{"a", "b", "c", "d", "e"} {
		ms = append(ms, member(n, "2026-12-16", nil))
	}
	out := renderTable(BuildRows(ms, Week, now), Week, 100, 4)
	if lines := strings.Split(out, "\n"); len(lines) != 4 || !strings.Contains(out, "3 more") {
		t.Errorf("got %d lines, want header, 2 rows and \"3 more\":\n%s", len(lines), out)
	}
}

func equalInts(a, b []int) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
