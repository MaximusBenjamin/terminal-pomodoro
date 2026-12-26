package board

import (
	"fmt"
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
	total := 0.0
	for _, h := range days {
		total += h
	}
	return api.BoardMember{UserID: "id-" + name, DisplayName: name, TodayKey: today, Days: days, TotalHours: total}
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
	if got := rows[0].Total; got != 20 {
		t.Errorf("total = %v, want 20 (total_hours)", got)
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
	// Mei is in Singapore and already on Monday of the next week; Sam is
	// still on Sunday.
	days := map[string]float64{"2026-12-20": 2, "2026-12-21": 1}
	rows := BuildRows([]api.BoardMember{
		member("Sam", "2026-12-20", days),
		member("Mei", "2026-12-21", days),
	}, Week, now)
	got := map[string]float64{}
	for _, r := range rows {
		got[r.Name] = r.Week
	}
	if got["Sam"] != 2 || got["Mei"] != 1 {
		t.Errorf("week = %v, want Sam 2 and Mei 1", got)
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
	rows := BuildRows(ms, Week, now)
	var names []string
	var ranks []int
	for _, r := range rows {
		names = append(names, r.Name)
		ranks = append(ranks, r.Rank)
	}
	if strings.Join(names, ",") != "Ben,dana,Cleo,Ava" {
		t.Errorf("order = %v, want Ben, then dana (her running 10 minutes count), Cleo, Ava", names)
	}
	if want := []int{1, 2, 3, 4}; !equalInts(ranks, want) {
		t.Errorf("ranks = %v, want %v", ranks, want)
	}
}

func TestAllTimeRanksByTotal(t *testing.T) {
	a := member("Old", "2026-12-16", nil)
	a.TotalHours = 500
	b := member("New", "2026-12-16", map[string]float64{"2026-12-16": 5})
	rows := BuildRows([]api.BoardMember{b, a}, AllTime, now)
	if rows[0].Name != "Old" || rows[1].Name != "New" {
		t.Errorf("all time: got %s, %s; want Old first", rows[0].Name, rows[1].Name)
	}
	if rows = BuildRows([]api.BoardMember{a, b}, Week, now); rows[0].Name != "New" {
		t.Errorf("week: got %s first, want New", rows[0].Name)
	}
}

// The order of the database (board_ranked()): on equal minutes who studies now,
// then by name, then by user id. Without minutes only by name.
func TestTiesGoAsInTheDatabase(t *testing.T) {
	hour := map[string]float64{"2026-12-16": 1}
	var ms []api.BoardMember
	for _, x := range []struct {
		id, name string
		days     map[string]float64
		since    time.Duration
	}{
		{"7", "Zoe", nil, 5 * time.Second}, {"6", "ben", nil, 0}, {"5", "Abe", nil, 0},
		{"4", "Sam", hour, 0}, {"3", "sam", hour, 0}, {"2", "Kim", hour, 0}, {"1", "Tom", nil, time.Hour},
	} {
		m := member(x.name, "2026-12-16", x.days)
		m.UserID, m.TotalHours = x.id, 50
		if x.since > 0 {
			m.StudyingSince = tp(now.Add(-x.since))
		}
		ms = append(ms, m)
	}
	got := ""
	for _, r := range pageOf(ms, Week, now).Rows {
		got += fmt.Sprintf("%d%s ", r.Rank, r.UserID)
	}
	if want := "11 12 13 14 05 06 07 "; got != want {
		t.Errorf("rank and user id in order: %s, want %s", got, want)
	}
}

func TestRanksCompareShownMinutes(t *testing.T) {
	// 1.001h and 1.0h both show as 1.0h: same rank.
	ms := []api.BoardMember{
		member("A", "2026-12-16", map[string]float64{"2026-12-16": 1.001}),
		member("B", "2026-12-16", map[string]float64{"2026-12-16": 1.0}),
	}
	rows := BuildRows(ms, Week, now)
	if rows[0].Rank != 1 || rows[1].Rank != 1 {
		t.Errorf("ranks = %d, %d; want 1, 1", rows[0].Rank, rows[1].Rank)
	}
}

func TestStudyingNowCountsInBothBoards(t *testing.T) {
	m := member("Mei", "2026-12-16", nil)
	m.TotalHours = 10
	m.StudyingSince = tp(now.Add(-90 * time.Minute))
	r := BuildRows([]api.BoardMember{m, member("Sam", "2026-12-16", nil)}, Week, now)
	if !r[0].Studying || r[0].For != 90*time.Minute || FormatFor(r[0].For) != "1h 30m" {
		t.Errorf("Mei = %+v, want studying for 1h 30m", r[0])
	}
	if r[0].Week != 1.5 || r[0].Total != 11.5 {
		t.Errorf("Mei week %v total %v, want 1.5 and 11.5", r[0].Week, r[0].Total)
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

func TestFormat(t *testing.T) {
	for h, want := range map[float64]string{0: "0m", 0.004: "0m", 0.25: "15m", 0.99: "59m", 1: "1.0h", 2.54: "2.5h", 99.9: "99.9h", 417.95: "418h"} {
		if got := FormatHours(h); got != want {
			t.Errorf("FormatHours(%v) = %q, want %q", h, got, want)
		}
	}
	// The same table is in web/src/lib/board.test.ts: app and website write
	// hours the same way.
	for min, want := range map[int]string{0: "0m", 45: "45m", 59: "59m", 60: "1.0h", 62: "1.0h", 63: "1.1h", 65: "1.1h", 75: "1.3h",
		747: "12.5h", 5996: "99.9h", 5997: "100h", 6029: "100h", 6030: "101h", 6040: "101h"} {
		if got := FormatHours(float64(min) / 60); got != want {
			t.Errorf("%d minutes = %q, want %q", min, got, want)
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
	page := pageOf(ms, Week, now)
	for w := 30; w <= 200; w++ {
		for _, line := range strings.Split(table(page, "id-Mei", w, 0), "\n") {
			if lipgloss.Width(line) > w {
				t.Fatalf("width %d: line %q is %d wide", w, line, lipgloss.Width(line))
			}
		}
	}
	me := func(name string) api.BoardRow { return api.BoardRow{DisplayName: name, IsMe: true} }
	if got := fitName(me("Alex"), 10); got != "Alex (you)" {
		t.Errorf("fitName = %q, want Alex (you)", got)
	}
	if got := fitName(me("Dev Tester"), 12); got != "Dev Tester" {
		t.Errorf("fitName = %q, want the whole name rather than a cut one", got)
	}
	if got := fitName(me("Alex"), 9); got != "Alex" {
		t.Errorf("fitName = %q, want the name alone", got)
	}
	if got := fitName(me("Bartholomew Longname"), 14); got != "Barthol… (you)" {
		t.Errorf("fitName = %q, want a shortened name with (you)", got)
	}
	wide := table(page, "", 100, 0)
	for _, s := range []string{"●", "━", "(you)", "23.0h", "20h 00m to #1"} {
		if !strings.Contains(wide, s) {
			t.Errorf("wide table lacks %q:\n%s", s, wide)
		}
	}
	// What was removed stays out.
	for _, s := range []string{"Streak", "M T W T F S S", "Today"} {
		if strings.Contains(wide, s) {
			t.Errorf("table still shows %q:\n%s", s, wide)
		}
	}
}

func TestWindowKeepsTheSelectionInView(t *testing.T) {
	for _, c := range []struct{ n, sel, lines, start, end int }{
		{5, 0, 10, 0, 5}, // all fit
		{20, 0, 6, 0, 4}, // top: rows 0-3 and "↓ more"
		{20, 19, 6, 16, 20},
		{20, 10, 6, 9, 12}, // middle: "↑", 3 rows, "↓"
	} {
		start, end, above, below := window(c.n, c.sel, c.lines)
		if start != c.start || end != c.end {
			t.Errorf("window(%d, %d, %d) = %d-%d, want %d-%d", c.n, c.sel, c.lines, start, end, c.start, c.end)
		}
		lines := 1 + (end - start)
		if above > 0 {
			lines++
		}
		if below > 0 {
			lines++
		}
		if c.n+1 > c.lines && lines > c.lines {
			t.Errorf("window(%d, %d, %d) uses %d lines", c.n, c.sel, c.lines, lines)
		}
		if c.sel < start || c.sel >= end {
			t.Errorf("window(%d, %d, %d): selection out of view", c.n, c.sel, c.lines)
		}
	}
}

// table is the board's table at width w, as viewBoard draws it.
func table(pg api.BoardPage, selected string, w, maxLines int) string {
	beside, under := notes(pg, Week)
	l := planLayout(pg.Rows, w, beside)
	if beside != "" && !l.beside {
		under = beside
	}
	return renderTable(pg, l, selected, maxLines, beside, under)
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
