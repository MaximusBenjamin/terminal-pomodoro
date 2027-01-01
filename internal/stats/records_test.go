package stats

import (
	"slices"
	"strings"
	"testing"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/api"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/common"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
)

// faultNow is Wednesday 16 December 2026; a week is let off one missed day.
func recordsOf(minutes map[int]int) []fig {
	h := subject(1, "maths")
	var ss []api.SessionWithHabit
	for ago, mins := range minutes {
		ss = append(ss, api.SessionWithHabit{HabitID: h.ID, HabitName: h.Name, StartTime: faultNow.AddDate(0, 0, -ago).Add(-8 * 3600e9), ActualSecs: mins * 60})
	}
	return dataOf(ss, []common.Habit{h}, 0, faultNow).records()
}

// Two best days, weeks and streaks alike: the newer of each.
func twice() map[int]int {
	m := map[int]int{44: 180, 43: 60, 30: 180, 29: 60, 2: 60}
	for _, from := range []int{23, 16} {
		for ago := from; ago > from-5; ago-- {
			m[ago] = 30
		}
	}
	return m
}

func TestTheRecords(t *testing.T) {
	running := map[int]int{}
	for ago := range 8 {
		running[ago] = 60
	}
	today := twice()
	today[0] = 300
	for name, c := range map[string]struct {
		minutes map[int]int
		want    []fig
	}{
		"the newest of equals": {twice(), []fig{
			{"Best day", "3.0h", "16 Nov 2026"},
			{"Best week", "4.0h", "week of 16 Nov\nthis week 1.0h, 3.0h to go"},
			{"Longest streak", "5d", "30 Nov to 4 Dec"},
		}},
		"records today": {today, []fig{
			{"Best day", "5.0h", "today"},
			{"Best week", "6.0h", "this week"},
			{"Longest streak", "5d", "30 Nov to 4 Dec"},
		}},
		"the running streak": {running, []fig{
			{"Best day", "1.0h", "today"},
			{"Best week", "5.0h", "week of 7 Dec\nthis week 3.0h, 2.0h to go"},
			{"Longest streak", "8d", "9 Dec to now"},
		}},
		"a new account": {map[int]int{0: 25}, []fig{
			{"Best day", "0.4h", "today"},
			{"Best week", "0.4h", "this week"},
			{"Longest streak", "1d", "now"},
		}},
		"last year": {map[int]int{400: 720}, []fig{
			{"Best day", "12.0h", "11 Nov 2025"},
			{"Best week", "12.0h", "week of 10 Nov 2025\nthis week 0h, 12.0h to go"},
			{"Longest streak", "1d", "11 Nov 2025"},
		}},
	} {
		if got := recordsOf(c.minutes); !slices.Equal(got, c.want) {
			t.Errorf("%s:\n%q\nwant\n%q", name, got, c.want)
		}
	}
}

func overview(d *data, w, h int) string { return text(pageOf(d, termenv.TrueColor, 1, w, h)) }

// largeRecords reports whether the numbers under the records' names are drawn,
// not written.
func largeRecords(out string) bool {
	rows := strings.Split(out, "\n")
	i := slices.IndexFunc(rows, func(l string) bool { return strings.Contains(l, "Longest streak") })
	if i < 0 || i+3 >= len(rows) {
		return false
	}
	near := strings.Join(rows[i+1:i+4], "")
	return strings.ContainsAny(near, "▀▄█") || slanted(near)
}

// The windows are 84x50, 120x35, 165x46 and 165x70, then 80x24, which has no
// room, and one with room for a line. A tab is six smaller each way.
func TestTheOverviewsRecords(t *testing.T) {
	ss, habits := gapped()
	d := dataOf(ss, habits, 30, faultNow)
	for _, size := range [][2]int{{78, 44}, {114, 29}, {159, 40}, {159, 64}} {
		out := overview(d, size[0], size[1])
		titles := slices.IndexFunc(strings.Split(out, "\n"), func(l string) bool {
			return strings.Contains(l, "Best day") && strings.Contains(l, "Best week") && strings.Contains(l, "Longest streak")
		})
		if titles < 0 || !largeRecords(out) || !strings.Contains(out, "week of ") || !strings.Contains(out, " to go") {
			t.Errorf("%v:\n%s", size, out)
		}
	}
	if out := overview(d, 74, 18); strings.Contains(out, "Best") || !strings.Contains(out, "Hours a week") {
		t.Errorf("80x24:\n%s", out)
	}
	line := overview(d, 114, 24)
	if i := strings.Index(line, "Best day "); i < 0 || !strings.Contains(strings.SplitN(line[i:], "\n", 2)[0], "Longest streak ") {
		t.Errorf("one line:\n%s", line)
	}
}

func TestLongRecordsFitIn84Columns(t *testing.T) {
	m := map[int]int{}
	for ago := range 150 {
		m[ago] = 900
	}
	h := subject(1, "maths")
	var ss []api.SessionWithHabit
	for ago, mins := range m {
		ss = append(ss, studied(h, ago, mins))
	}
	d := dataOf(ss, []common.Habit{h}, 0, statsNow)
	if got := d.records(); got[1].number != "105.0h" || got[2].number != "150d" {
		t.Fatalf("%q", got)
	}
	c := render(d, newPalette(hex("#0d1117"), hex("#e6edf3"), termenv.TrueColor), style{}, 1, 0, 0, 78, 44, "")
	if len(c.faults) > 0 {
		t.Fatal(c.faults[0])
	}
	out := c.render(termenv.TrueColor)
	for _, l := range strings.Split(out, "\n") {
		if ansi.StringWidth(l) > 78 {
			t.Errorf("too wide: %q", l)
		}
	}
	if s := ansi.Strip(out); !largeRecords(s) || !strings.Contains(s, " to") {
		t.Errorf("%s", s)
	}
}

// 84 columns wide with the dates of another year.
func TestOldRecordsStayLarge(t *testing.T) {
	ss, habits := gapped()
	d := dataOf(ss, habits, 30, faultNow.AddDate(0, 1, 0))
	if out := overview(d, 78, 44); !largeRecords(out) || !strings.Contains(out, "2026") {
		t.Errorf("%s", out)
	}
}

func TestTheMilestones(t *testing.T) {
	for hours, want := range map[float64]string{
		0: "100.0h until 100h", 99: "1.0h until 100h", 100: "900.0h until 1,000h", 242: "758.0h until 1,000h",
		999: "1.0h until 1,000h", 1000: "1,000.0h until 2,000h", 1999: "1.0h until 2,000h", 2000: "3,000.0h until 5,000h",
		4999: "1.0h until 5,000h", 5000: "5,000.0h until 10,000h", 9999: "1.0h until 10,000h", 10000: "",
		99.5: "0.5h until 100h", 12000: "",
	} {
		if got := (&data{total: hours}).totalLine(); got != want {
			t.Errorf("%g hours: %q, want %q", hours, got, want)
		}
	}
}

// Each number is rounded on its own, from the exact time.
func TestWhatIsLeftOfTheBestWeek(t *testing.T) {
	// Minutes of the best week, then of this one.
	for _, c := range []struct {
		best, now    int
		number, line string
	}{
		{37*60 + 40, 7*60 + 50, "37.7h", "this week 7.8h, 29.8h to go"},
		{37*60 + 40, 37*60 + 10, "37.7h", "this week 37.2h, 0.5h to go"},
		{9*60 + 40, 9*60 + 38, "9.7h", "this week 9.6h, <0.1h to go"},
		{9*60 + 40, 60 + 50, "9.7h", "this week 1.8h, 7.8h to go"},
	} {
		got := recordsOf(map[int]int{9: c.best, 0: c.now})[1]
		if _, line, _ := strings.Cut(got.line, "\n"); got.number != c.number || line != c.line {
			t.Errorf("%d and %d: %q, %q", c.best, c.now, got.number, line)
		}
	}
}
