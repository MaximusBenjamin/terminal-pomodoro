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
	return statsOf(w, h, ss, habits)
}

func TestStatsFitsEverySize(t *testing.T) {
	for w := 0; w <= 200; w += 9 {
		for _, h := range []int{0, 4, 10, 18, 24, 37, 60} {
			for _, key := range []string{"1", "2", "3", "4"} {
				lines := strings.Split(press(loaded(w, h), key).View(), "\n")
				if len(lines) != max(1, h) {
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
}

func TestStatsShowsItsPages(t *testing.T) {
	for _, size := range tabSizes {
		m := loaded(size[0], size[1])
		for key, want := range map[string][]string{
			"1": {"Today", "All time", "Streak", "This week", "maths", "physics", "Mon", "Sun"},
			"2": {"Hours a week", "maths", "latin"},
			"3": {"Since 26 Nov", "none", "Best day", "Best week", "Best month", "Longest streak"},
			"4": {"this week", "all time", "maths", "side project", "+ 1 archived"},
		} {
			out := plain(press(m, key).View())
			for _, s := range append(want, "tab next", "1-4 page") {
				if !strings.Contains(out, s) {
					t.Errorf("%v, page %s lacks %q:\n%s", size, key, s, out)
				}
			}
			for _, s := range []string{"Lv ", "Badges", "club", "Alex", "Recent"} {
				if strings.Contains(out, s) {
					t.Errorf("%v, page %s shows %q:\n%s", size, key, s, out)
				}
			}
		}
	}
}

func TestStatsKeys(t *testing.T) {
	m := loaded(114, 29)
	for _, c := range []struct{ key, page string }{{"tab", "Overview"}, {"tab", "Year"}, {"3", "Year"}, {"shift+tab", "Overview"},
		{"4", "Subjects"}, {"tab", "Today"}, {"9", "Today"}, {"h", "Today"}} {
		if m = press(m, c.key); m.page != c.page {
			t.Fatalf("after %q: %q, want %q", c.key, m.page, c.page)
		}
	}
}

func TestStatsPagesThroughWeeks(t *testing.T) {
	m := press(loaded(114, 29), "left")
	if out := plain(m.View()); !strings.Contains(out, "Week of 7 Dec") || !strings.Contains(out, "0 this week") {
		t.Errorf("one week back:\n%s", out)
	}
	m = press(m, "left")
	if out := plain(m.View()); !strings.Contains(out, "Week of 30 Nov") || !strings.Contains(out, "latin") {
		t.Errorf("two weeks back, with the archived subject studied then:\n%s", out)
	}
	for range 5 {
		m = press(m, "left")
	}
	if m.back != 3 {
		t.Errorf("the first week is three back: %d", m.back)
	}
	if m = press(press(m, "0"), "right"); m.back != 0 {
		t.Errorf("no weeks after this one: back %d", m.back)
	}
}

// A page that is gone after a load gives way to the first; one that stays is
// still open when others appear.
func TestPageStaysByName(t *testing.T) {
	ss, habits := sampleData()
	m := press(statsOf(114, 29, ss, habits), "2")
	m, _ = m.Update(dataLoadedMsg{sessions: ss[:1], habits: habits})
	if m.page != "Today" {
		t.Errorf("open: %q", m.page)
	}
	m = press(m, "2")
	m, _ = m.Update(dataLoadedMsg{sessions: ss, habits: habits})
	if m.page != "Subjects" {
		t.Errorf("open: %q", m.page)
	}
}

// The app lowers the tab for a key press while something stands under it: the
// last line stays reachable after it is full height again.
func TestScrollStaysThroughResizes(t *testing.T) {
	ss, habits := tenSubjects()
	m := press(statsOf(74, 18, ss, habits), "4")
	full, low := tea.WindowSizeMsg{Width: 74, Height: 18}, tea.WindowSizeMsg{Width: 74, Height: 12}
	for range 20 {
		m, _ = m.Update(low)
		m = press(m, "down")
		m, _ = m.Update(full)
	}
	m, _ = m.Update(low)
	if out := plain(m.View()); !strings.Contains(out, "zz-last") {
		t.Errorf("the last subject is out of reach:\n%s", out)
	}
	if m = press(press(m, "up"), "up"); strings.Contains(plain(m.View()), "zz-last") {
		t.Errorf("up does not move at once:\n%s", plain(m.View()))
	}
}

// The new figures give each subject the profile's numbers.
func TestSubjectNumbersMatchTheProfile(t *testing.T) {
	ss, habits := sampleData()
	m := buildMine(ss, habits, "Alex", 0, 1, statsNow)
	d := newData(m, ss, habits, statsNow)
	week := d.bySubject(monday(d.today), d.today.AddDate(0, 0, 1))
	today := d.bySubject(d.today, d.today.AddDate(0, 0, 1))
	want := map[string][3]float64{ // week, today, all time
		"maths":        {3.5, 1.5, 5.5},
		"physics":      {1.5, 1.5, 1.5},
		"side project": {0, 0, 2},
		"latin":        {0, 0, 11 * 25.0 / 60},
	}
	if len(d.subjects) != len(want) {
		t.Fatalf("subjects = %+v", d.subjects)
	}
	for i, s := range d.subjects {
		for j, got := range [3]float64{week[i], today[i], s.all} {
			if x := got - want[s.name][j]; x < -0.001 || x > 0.001 {
				t.Errorf("%s: column %d = %v, want %v", s.name, j, got, want[s.name][j])
			}
		}
	}
	for _, ps := range m.profile.Subjects {
		for i, s := range d.subjects {
			if s.name == ps.Name && math.Abs(week[i]-ps.WeekHours) > 0.001 {
				t.Errorf("%s: week %v differs from the profile's %v", s.name, week[i], ps.WeekHours)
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

func TestHM(t *testing.T) {
	for h, want := range map[float64]string{0: "0m", 0.4: "24m", 4: "4h 00m", 1.4333333: "1h 26m", 204.5667: "204h 34m"} {
		if got := hm(h); got != want {
			t.Errorf("hm(%v) = %q, want %q", h, got, want)
		}
	}
}

func plain(s string) string { return ansiRe.ReplaceAllString(s, "") }

var ansiRe = regexp.MustCompile("\x1b\\[[0-9;]*m")

// TestCaptureStatsTab writes the plain text of the tab when CAPTURE_DIR is
// set, for review.
func TestCaptureStatsTab(t *testing.T) {
	dir := os.Getenv("CAPTURE_DIR")
	if dir == "" {
		t.Skip("CAPTURE_DIR not set")
	}
	for _, c := range []struct{ w, h int }{{74, 18}, {114, 29}, {194, 44}} {
		out := plain(loaded(c.w, c.h).View())
		os.WriteFile(fmt.Sprintf("%s/stats-%dx%d.txt", dir, c.w, c.h), []byte(out), 0o644)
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
	m.sessions, m.habits = ss, habits
	m.data = dataOf(ss, habits, 0, statsNow)
	return m
}

func press(m Model, key string) Model {
	k := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(key)}
	switch key {
	case "left":
		k = tea.KeyMsg{Type: tea.KeyLeft}
	case "right":
		k = tea.KeyMsg{Type: tea.KeyRight}
	case "tab":
		k = tea.KeyMsg{Type: tea.KeyTab}
	case "shift+tab":
		k = tea.KeyMsg{Type: tea.KeyShiftTab}
	case "up":
		k = tea.KeyMsg{Type: tea.KeyUp}
	case "down":
		k = tea.KeyMsg{Type: tea.KeyDown}
	}
	m, _ = m.Update(k)
	return m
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
	d := dataOf(ss, habits, 0, statsNow)
	list, _, days := d.weekBars(monday(d.today))
	var got []string
	for _, i := range list {
		got = append(got, d.subjects[i].name)
	}
	if want := "busy zeta Alpha beta"; strings.Join(got, " ") != want {
		t.Errorf("order = %q, want %q", strings.Join(got, " "), want)
	}
	// Wednesday's bar is stacked in the list's order: busy (40m) at the bottom.
	if wed := days[2]; wed[0] < 0.66 || wed[0] > 0.67 || wed[2] != 0 {
		t.Errorf("Wednesday's bar = %v", wed)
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
		d := dataOf(ss, habits, 0, statsNow)
		from := monday(d.today).AddDate(0, 0, -7*r.Intn(3))
		list, sums, days := d.weekBars(from)

		week, all := map[string]int{}, map[string]int{}
		for _, s := range ss {
			k := strings.ToLower(s.HabitName)
			all[k] += s.ActualSecs
			if day := keyDate(dayOf(s.StartTime)); !day.Before(from) && day.Before(from.AddDate(0, 0, 7)) {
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
		if len(d.subjects) != len(lines) {
			t.Fatalf("seed %d: %d lines for %d names: %+v", seed, len(d.subjects), len(lines), d.subjects)
		}
		seen := map[string]bool{}
		for i, s := range d.subjects {
			k := strings.ToLower(s.name)
			if seen[k] {
				t.Fatalf("seed %d: %q twice", seed, s.name)
			}
			seen[k] = true
			if seconds(s.all) != all[k] {
				t.Fatalf("seed %d: %q has %d seconds, want %d", seed, s.name, seconds(s.all), all[k])
			}
			if h, ok := taken[k]; ok && (s.name != h.Name || s.color != h.Color || s.archived) {
				t.Fatalf("seed %d: %+v is not the active %+v", seed, s, h)
			} else if !ok && !s.archived {
				t.Fatalf("seed %d: %q should be archived", seed, s.name)
			}
			if i > 0 {
				if a := d.subjects[i-1]; seconds(a.all) < all[k] || seconds(a.all) == all[k] && !habitLess(a.name, s.name) {
					t.Fatalf("seed %d: %q comes before %q", seed, a.name, s.name)
				}
			}
		}
		studiedThen := 0
		for _, secs := range week {
			if secs > 0 {
				studiedThen++
			}
		}
		if len(list) != studiedThen {
			t.Fatalf("seed %d: %d in the week's list, want %d", seed, len(list), studiedThen)
		}
		for i, at := range list {
			s := d.subjects[at]
			k := strings.ToLower(s.name)
			if seconds(sums[at]) != week[k] {
				t.Fatalf("seed %d: %q has %d seconds that week, want %d", seed, s.name, seconds(sums[at]), week[k])
			}
			if i == 0 {
				continue
			}
			a := d.subjects[list[i-1]]
			x := [2]int{seconds(sums[list[i-1]]), seconds(a.all)}
			y := [2]int{seconds(sums[at]), seconds(s.all)}
			if c := slices.Compare(x[:], y[:]); c < 0 || c == 0 && !habitLess(a.name, s.name) {
				t.Fatalf("seed %d: %q %v comes before %q %v", seed, a.name, x, s.name, y)
			}
		}
		for n, day := range days {
			date := from.AddDate(0, 0, n)
			own := d.bySubject(date, date.AddDate(0, 0, 1))
			for i, at := range list {
				if day[i] != own[at] {
					t.Fatalf("seed %d, day %d: bar %v", seed, n, day)
				}
			}
		}
	}
}

func TestB19ThisWeeksSubjectsFirst(t *testing.T) {
	ss, habits := tenSubjects()
	out := plain(statsOf(114, 29, ss, habits).View())
	if !inOrder(out, "new-a", "new-b") || strings.Contains(out, "old-a") {
		t.Errorf("not this week's subjects:\n%s", out)
	}
}

func TestB19LastWeek(t *testing.T) {
	ss, habits := tenSubjects()
	out := plain(press(statsOf(114, 29, ss, habits), "left").View())
	if !inOrder(out, "old-e", "old-c") || strings.Contains(out, "new-a") {
		t.Errorf("not last week's subjects:\n%s", out)
	}
}

// The Subjects page lists every subject, and scrolls to the last.
func TestB19SeeAllSubjects(t *testing.T) {
	ss, habits := tenSubjects()
	all := []string{"old-a", "old-b", "old-c", "old-d", "old-e", "new-a", "new-b", "idle-a", "idle-b", "zz-last"}
	out := plain(press(statsOf(114, 29, ss, habits), "4").View())
	if !inOrder(out, all...) {
		t.Errorf("not every subject, one below the other:\n%s", out)
	}
	short := press(statsOf(74, 10, ss, habits), "4")
	seen := false
	for i := 0; i < 10 && !seen; i++ {
		seen = strings.Contains(plain(short.View()), "zz-last")
		short = press(short, "down")
	}
	if !seen {
		t.Errorf("scrolling never reaches the last subject")
	}
}

func TestB19EverySizeAndCount(t *testing.T) {
	for _, n := range []int{0, 1, 5, 6, 10, 30, 100} {
		var habits []common.Habit
		var ss []api.SessionWithHabit
		for i := 0; i < n; i++ {
			habits = append(habits, subject(i+1, fmt.Sprintf("subject %03d", i)))
			ss = append(ss, studied(habits[i], i%40, 10+i))
		}
		for _, size := range []struct{ w, h int }{{74, 18}, {152, 41}, {34, 6}} {
			m := statsOf(size.w, size.h, ss, habits)
			for _, key := range []string{"1", "2", "3", "4", "down", "down"} {
				m = press(m, key)
				if key == "down" {
					m.scroll = 1 << 20 // past the end: the key press brings it back
					m = press(m, key)
				}
				lines := strings.Split(plain(m.View()), "\n")
				if len(lines) != size.h {
					t.Fatalf("%d subjects, %dx%d, %s: %d lines", n, size.w, size.h, key, len(lines))
				}
				for _, l := range lines {
					if lipgloss.Width(l) > size.w {
						t.Fatalf("%d subjects, %dx%d, %s: %q is %d wide", n, size.w, size.h, key, l, lipgloss.Width(l))
					}
				}
			}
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
		d := dataOf(c.ss, habits, 0, statsNow)
		week := d.bySubject(monday(d.today), d.today.AddDate(0, 0, 1))
		if len(d.subjects) != 2 {
			t.Fatalf("%s: %d lines, want math and art: %+v", c.what, len(d.subjects), d.subjects)
		}
		total := 0.0
		for i, s := range d.subjects {
			total += s.all
			if !strings.EqualFold(s.name, "math") {
				continue
			}
			if s.name != "Math" || s.color != cur.Color || s.archived {
				t.Errorf("%s: %q, %s, archived %v: not the active subject's", c.what, s.name, s.color, s.archived)
			}
			if x := week[i] - c.week; x < -0.001 || x > 0.001 {
				t.Errorf("%s: %vh this week, want %v", c.what, week[i], c.week)
			}
			if x := s.all - c.all; x < -0.001 || x > 0.001 {
				t.Errorf("%s: %vh all time, want %v", c.what, s.all, c.all)
			}
		}
		if x := total - d.total; x < -0.001 || x > 0.001 {
			t.Errorf("%s: the lines add up to %v, the total is %v", c.what, total, d.total)
		}
	}
}

func TestB21FailedReloadKeepsThePage(t *testing.T) {
	ss, habits := sampleData()
	good := dataLoadedMsg{sessions: ss, habits: habits}
	bad := dataLoadedMsg{loadErr: common.NoConnection}
	const warning = common.NoConnection
	for _, size := range []struct{ w, h int }{{158, 47}, {152, 41}, {74, 18}, {40, 30}} {
		m := New(nil, 1)
		m, _ = m.Update(tea.WindowSizeMsg{Width: size.w, Height: size.h})
		m, _ = m.Update(good)
		if out := plain(m.View()); strings.Contains(out, warning) {
			t.Fatalf("a warning before anything failed:\n%s", out)
		}
		m, _ = m.Update(bad)
		m, _ = m.Update(bad)
		out := plain(m.View())
		if !strings.Contains(out, "All time") || strings.Contains(out, "tab next") == narrow(size.w, size.h) || strings.Count(out, warning) != 1 {
			t.Fatalf("%dx%d: the page and one warning, got:\n%s", size.w, size.h, out)
		}
		lines := strings.Split(out, "\n")
		if len(lines) != size.h {
			t.Errorf("%dx%d: %d lines", size.w, size.h, len(lines))
		}
		if !narrow(size.w, size.h) && (!strings.Contains(lines[0], "Today") || !strings.Contains(lines[0], warning)) {
			t.Errorf("%dx%d: the warning is not beside the page names:\n%s", size.w, size.h, out)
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
	m, _ = m.Update(dataLoadedMsg{loadErr: common.NoConnection})
	m.SetLeeway(2)
	out := plain(press(m, "down").View())
	if !strings.Contains(out, common.NoConnection) || strings.Contains(out, "This week") {
		t.Errorf("first load failed, want the full-page message:\n%s", out)
	}
	m, _ = m.Update(dataLoadedMsg{sessions: ss, habits: habits})
	if out := plain(m.View()); !strings.Contains(out, "This week") || strings.Contains(out, common.NoConnection) {
		t.Errorf("the page after a later load:\n%s", out)
	}
}
