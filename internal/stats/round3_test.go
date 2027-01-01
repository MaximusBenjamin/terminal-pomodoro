package stats

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/api"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/common"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/muesli/termenv"
)

// gapped is an account with months of nothing and two subjects this week.
func gapped() ([]api.SessionWithHabit, []common.Habit) {
	habits := []common.Habit{subject(1, "mathematics"), subject(2, "japanese"), subject(3, "programming"), subject(4, "finance")}
	habits[1].Color = "#e0af68"
	var ss []api.SessionWithHabit
	for ago := 260; ago >= 0; ago-- {
		if ago > 200 && ago < 230 || ago > 30 && ago < 110 || ago > 7 && ago < 20 {
			continue
		}
		h := habits[ago%3%len(habits)]
		if ago < 7 {
			h = habits[ago%2]
		}
		ss = append(ss, api.SessionWithHabit{HabitID: h.ID, HabitName: h.Name, HabitColor: h.Color,
			StartTime: faultNow.AddDate(0, 0, -ago).Add(-8 * 3600e9), ActualSecs: 3600 + ago%4*1200})
	}
	return ss, habits
}

// heatRows counts the squares of the heatmap in the first rows of the page.
func heatRows(c *canvas, p palette, rows int) (found int) {
	for y := range min(rows, c.h) {
		squares := 0
		for _, l := range c.cells[y*c.w : (y+1)*c.w] {
			if (l.s == "▄" || l.s == "▀") && l.fg != nil && slices.ContainsFunc(p.tones[1:], func(t rgb) bool { return *l.fg == t }) {
				squares++
			}
		}
		if squares > 2 {
			found++
		}
	}
	return found
}

func TestTheHeatmapIsOnTheFirstPageAtEverySize(t *testing.T) {
	ss, habits := history(400, 6)
	d := dataOf(ss, habits, 30, sampleToday)
	pal := newPalette(hex("#0d1117"), hex("#e6edf3"), termenv.TrueColor)
	// 74x18 is what an 80x24 terminal leaves; 15 with the quit question under
	// the tab.
	for w := 74; w <= 200; w += 2 {
		for h := 15; h <= 80; h++ {
			c := render(d, pal, style{}, 0, 0, 0, w, h, "")
			out := text(c)
			if n := heatRows(c, pal, h-1); n != 7 {
				t.Fatalf("%dx%d: %d rows of the heatmap:\n%s", w, h, n, out)
			}
			if !strings.Contains(out, "Oct") || !strings.Contains(out, "Dec") || !strings.Contains(out, "This week") && h >= 18 {
				t.Fatalf("%dx%d: months and the week:\n%s", w, h, out)
			}
		}
	}
	if out := text(render(d, pal, style{}, 0, 0, 0, 74, 18, "")); strings.Contains(out, "Mon") ||
		!strings.Contains(out, "last week") {
		t.Errorf("at 80x24 the week is one line:\n%s", out)
	}
}

// chartRows counts the rows with a part of a chart in them.
func chartRows(c *canvas, colours []rgb) (n int) {
	for y := range c.h {
		if slices.ContainsFunc(c.cells[y*c.w:(y+1)*c.w], func(l cell) bool {
			has := func(x *rgb) bool { return x != nil && slices.Contains(colours, *x) }
			return l.s != "●" && (has(l.fg) || has(l.bg))
		}) {
			n++
		}
	}
	return n
}

// However high the window, the week's bars are at most 10 rows and the curve
// at most a third of its width, and nothing is stretched after them.
func TestChartsHaveAHighestHeight(t *testing.T) {
	ss, habits := gapped()
	d := dataOf(ss, habits, 30, faultNow)
	pal := newPalette(hex("#0d1117"), hex("#e6edf3"), termenv.TrueColor)
	colours := []rgb{pal.subjectColour("#9ece6a"), pal.subjectColour("#e0af68")}
	own := pal.subjectColours([]string{"#9ece6a", "#e0af68", "#9ece6a", "#9ece6a"})
	colours = append(colours, own...)
	for _, w := range []int{74, 78, 94, 114, 154, 200} {
		for _, h := range []int{30, 44, 60, 120} {
			week := render(d, pal, style{}, 0, 0, 0, w, h, "")
			if n := chartRows(week, colours); n == 0 || n > 10 {
				t.Errorf("%dx%d: the week's bars are %d rows:\n%s", w, h, n, text(week))
			}
			curve := render(d, pal, style{}, 1, 0, 0, w, h, "")
			if n := chartRows(curve, colours); n == 0 || n > min(w, maxW)/3 {
				t.Errorf("%dx%d: the curve is %d rows:\n%s", w, h, n, text(curve))
			}
		}
	}
}

// The windows are 80x24, 84x50, 120x35 and 165x46; a tab is six smaller each
// way.
func TestTheCurveStaysLow(t *testing.T) {
	ss, habits := gapped()
	d := dataOf(ss, habits, 30, faultNow)
	pal := newPalette(hex("#0d1117"), hex("#e6edf3"), termenv.TrueColor)
	colours := pal.subjectColours([]string{"#9ece6a", "#e0af68", "#9ece6a", "#9ece6a"})
	colours = append(colours, pal.subjectColour("#9ece6a"), pal.subjectColour("#e0af68"))
	for _, c := range []struct{ w, h, rows int }{{74, 18, 10}, {78, 44, 15}, {114, 29, 13}, {159, 40, 21}, {159, 64, 27}, {194, 74, 30}} {
		curve := render(d, pal, style{}, 1, 0, 0, c.w, c.h, "")
		if n := chartRows(curve, colours); n != c.rows {
			t.Errorf("%dx%d: the curve is %d rows, not %d:\n%s", c.w, c.h, n, c.rows, text(curve))
		}
	}
}

func TestTheWeeksBarsAndLegendUseTheWidth(t *testing.T) {
	ss, habits := gapped()
	d := dataOf(ss, habits, 30, faultNow)
	out := strings.Split(text(pageOf(d, termenv.TrueColor, 0, 78, 44)), "\n")
	week := slices.IndexFunc(out, func(l string) bool { return strings.Contains(l, "This week") })
	if week < 0 || !strings.Contains(out[week+1], "● mathematics") || !strings.Contains(out[week+1], "● japanese") {
		t.Fatalf("the legend is the row under the title:\n%s", strings.Join(out, "\n"))
	}
	days := out[slices.IndexFunc(out, func(l string) bool { return strings.Contains(l, "Mon") })]
	if strings.Index(days, "Sun") < 60 {
		t.Errorf("the days span the width: %q", days)
	}
}

func TestAUsualDayOfNothingIsNotCompared(t *testing.T) {
	h := subject(1, "maths")
	ss := []api.SessionWithHabit{studied(h, 70, 60), studied(h, 0, 25)}
	if got := statsOf(80, 24, ss, []common.Habit{h}).data.todayLine(); got != "" {
		t.Errorf("today: %q", got)
	}
}

func key(m Model, k string) Model {
	switch k {
	case "ctrl+d":
		m, _ = m.Update(tea.KeyMsg{Type: tea.KeyCtrlD})
		return m
	case "ctrl+u":
		m, _ = m.Update(tea.KeyMsg{Type: tea.KeyCtrlU})
		return m
	}
	return press(m, k)
}

func TestJAndKMoveThroughThePages(t *testing.T) {
	ss, habits := gapped()
	at := func(m Model, keys ...string) Model {
		for _, k := range keys {
			m = key(m, k)
		}
		return m
	}
	want := func(m Model, page string, scroll int, after string) {
		t.Helper()
		if m.page != page && !(page == "Today" && m.page == "") || m.scroll != scroll {
			t.Fatalf("after %s: %q at %d, want %q at %d", after, m.page, m.scroll, page, scroll)
		}
	}
	// Every page fits: j is the next one, k the one before, and both stop.
	fits := statsOf(114, 40, ss, habits)
	want(at(fits, "j"), "Overview", 0, "j")
	want(at(fits, "down"), "Overview", 0, "down")
	want(at(fits, "ctrl+d"), "Overview", 0, "ctrl+d")
	want(at(fits, "j", "j", "j", "j", "j"), "Subjects", 0, "j five times")
	want(at(fits, "j", "j", "k"), "Overview", 0, "j j k")
	want(at(fits, "j", "j", "up", "ctrl+u", "k"), "Today", 0, "back")
	want(at(fits, "G"), "Subjects", 0, "G")
	want(at(fits, "G", "g"), "Subjects", 0, "one g")
	want(at(fits, "G", "g", "g"), "Today", 0, "gg")
	want(at(fits, "G", "g", "j", "g"), "Subjects", 0, "g j g")

	// Pages higher than the window scroll first.
	low := statsOf(80, 12, ss, habits)
	end := low.most()
	if end < 4 {
		t.Fatalf("Today scrolls %d lines", end)
	}
	want(at(low, "j"), "Today", 3, "j")
	want(at(low, "j", "k"), "Today", 0, "j k")
	m := low
	for m.scroll < end {
		m = key(m, "j")
		want(m, "Today", m.scroll, "j down the page")
	}
	m = key(m, "j")
	want(m, "Overview", 0, "j at the end")
	want(key(m, "k"), "Today", end, "k at the start of the next")
	want(at(low, "ctrl+d"), "Today", min(end, 6), "ctrl+d")
	want(at(low, "ctrl+d", "ctrl+u"), "Today", 0, "ctrl+u")

	out := plain(statsOf(114, 29, ss, habits).View())
	if !strings.Contains(out, "j/k move") || strings.Contains(out, "tab") {
		t.Errorf("the key line:\n%s", out)
	}
	want(at(fits, "tab", "tab", "shift+tab", "3"), "Subjects", 0, "tab and numbers")
}

// A heatmap cut to the newest weeks does not claim to begin with the first
// session.
func TestTheHeatmapNamesWhatItShows(t *testing.T) {
	ss, habits := gapped()
	d := dataOf(ss, habits, 30, faultNow)
	since := "Since " + d.first().Format("2 Jan")
	if out := text(pageOf(d, termenv.TrueColor, 0, 78, 44)); strings.Contains(out, since) || !strings.Contains(out, "Past 35 weeks") {
		t.Errorf("cut to the width:\n%s", out)
	}
	if out := text(pageOf(d, termenv.TrueColor, 0, 114, 44)); !strings.Contains(out, since) {
		t.Errorf("all of it:\n%s", out)
	}
}

func TestTheSmallViewShowsTheHeatmapWhenItAllFits(t *testing.T) {
	ss, habits := gapped()
	d := dataOf(ss, habits, 30, faultNow)
	for _, h := range []int{8, 34} {
		out := text(pageOf(d, termenv.TrueColor, 0, 54, h))
		if got, want := strings.Contains(out, "Dec"), h == 34; got != want || !strings.Contains(out, "All time") {
			t.Errorf("%d high: heatmap %v:\n%s", h, got, out)
		}
	}
}

// However high the window, k and ctrl+u stop where j and ctrl+d did.
func TestUpStopsWhereDownDid(t *testing.T) {
	ss, habits := gapped()
	for _, keys := range [][2]string{{"j", "k"}, {"ctrl+d", "ctrl+u"}} {
		for h := 8; h <= 30; h++ {
			m := statsOf(80, h, ss, habits)
			at := func() string { return fmt.Sprintf("%d@%d", m.at(), m.scroll) }
			down := []string{at()}
			for range 100 {
				if m = key(m, keys[0]); at() != down[len(down)-1] {
					down = append(down, at())
				}
			}
			up := []string{at()}
			for range 100 {
				if m = key(m, keys[1]); at() != up[len(up)-1] {
					up = append(up, at())
				}
			}
			slices.Reverse(up)
			if !slices.Equal(down, up) {
				t.Fatalf("%d high: %s passes %v, %s %v", h, keys[0], down, keys[1], up)
			}
		}
	}
}

// Stats is Today, Overview and Subjects, and a new account has no Overview.
func TestTheStatsPages(t *testing.T) {
	h := subject(1, "maths")
	little := []api.SessionWithHabit{studied(h, 0, 25)}
	ss, habits := gapped()
	for _, c := range []struct {
		m     Model
		pages []string
	}{
		{statsOf(120, 35, ss, habits), []string{"Today", "Overview", "Subjects"}},
		{statsOf(120, 35, little, []common.Habit{h}), []string{"Today", "Subjects"}},
	} {
		n := len(c.pages)
		on := func(m Model, want int, what string) {
			t.Helper()
			if got := m.data.visible(); len(got) != n || pages[got[m.at()]].name != c.pages[want] {
				t.Errorf("%d pages, %s: on page %d of %d", n, what, m.at()+1, len(got))
			}
		}
		m := c.m
		for i := 1; i <= n; i++ {
			m = key(m, "tab")
			on(m, i%n, "tab")
		}
		for i := n - 1; i >= 0; i-- {
			m = key(m, "shift+tab")
			on(m, i, "shift+tab")
		}
		for i := range n {
			on(key(m, fmt.Sprint(i+1)), i, "its number")
		}
		on(key(m, "4"), 0, "4")
		for i := range n {
			for _, size := range [][2]int{{74, 18}, {78, 44}, {114, 29}, {159, 40}, {54, 30}} {
				out := text(pageOf(c.m.data, termenv.TrueColor, i, size[0], size[1]))
				if strings.Contains(out, "Year") || size[0] >= minW && !strings.Contains(out, fmt.Sprintf("1-%d page", n)) {
					t.Errorf("%v, page %d:\n%s", size, i+1, out)
				}
			}
		}
	}
}

// The heatmap is Today's alone. The windows are 84x50, 120x35, 165x46, 165x70
// and 200x80; a tab is six smaller each way.
func TestTheOverviewIsTheCurveAlone(t *testing.T) {
	ss, habits := gapped()
	d := dataOf(ss, habits, 30, faultNow)
	for _, size := range [][2]int{{78, 44}, {114, 29}, {159, 40}, {159, 64}, {194, 74}} {
		out := text(pageOf(d, termenv.TrueColor, 1, size[0], size[1]))
		if strings.Contains(out, "none") || strings.Contains(out, "Past ") || strings.Contains(out, "Since ") {
			t.Errorf("%v:\n%s", size, out)
		}
		if today := text(pageOf(d, termenv.TrueColor, 0, size[0], size[1])); !strings.Contains(today, "Dec") || !strings.Contains(today, "This week") {
			t.Errorf("%v, Today:\n%s", size, today)
		}
	}
}
