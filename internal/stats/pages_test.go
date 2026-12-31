package stats

import (
	"fmt"
	"math"
	"math/rand"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/api"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/common"
)

// The tab's size in terminals of 80x24, 120x35 and 200x50.
var tabSizes = [][2]int{{74, 18}, {114, 29}, {194, 44}}

var madeUpNames = []string{"Statistics", "Machine learning", "Microeconomics and game theory", "Programming",
	"German", "Linear algebra", "数学", "हिन्दी"}

var sampleToday = time.Date(2026, 12, 19, 18, 40, 0, 0, time.Local) // a Saturday

// history is made-up sessions from days ago to now, with uneven and empty
// days, a week off and a day of eleven hours, on the first n made-up names.
func history(days, n int) ([]api.SessionWithHabit, []common.Habit) {
	r := rand.New(rand.NewSource(7))
	var habits []common.Habit
	for i := range n {
		if i != 5 { // archived
			habits = append(habits, common.Habit{ID: i + 1, Name: madeUpNames[i], Color: common.SubjectColors[i], CountsForStreak: true})
		}
	}
	var ss []api.SessionWithHabit
	for ago := days - 1; ago >= 0; ago-- {
		day := time.Date(2026, 12, 19-ago, 5, 0, 0, 0, time.Local)
		target := max(0, 3+2*math.Sin(float64(ago)/30)) * (.4 + 1.2*r.Float64())
		switch {
		case r.Float64() < .15 || ago > 40 && ago < 50:
			target = 0
		case ago == 190:
			target = 11.2
		}
		for left, at := int(target*60), day; left > 0; {
			mins := min(left, 25+5*r.Intn(15))
			i := r.Intn(n)
			ss = append(ss, api.SessionWithHabit{HabitID: i + 1, HabitName: madeUpNames[i], HabitColor: common.SubjectColors[i],
				StartTime: at, ActualSecs: mins * 60})
			at = at.Add(time.Duration(mins+5) * time.Minute)
			left -= mins
		}
	}
	return ss, habits
}

func madeUp(days, n int) *data {
	ss, habits := history(days, n)
	return dataOf(ss, habits, 30, sampleToday)
}

// check draws a page and says if anything is outside it or over something.
func check(t *testing.T, d *data, colors termenv.Profile, st style, n, back, scroll, w, h int) {
	t.Helper()
	c := render(d, newPalette(hex("#0d1117"), hex("#e6edf3"), colors), st, n, back, scroll, w, h, "")
	bad := func(msg string) { t.Fatalf("page %d, back %d, %dx%d: %s", n+1, back, w, h, msg) }
	if len(c.faults) > 0 {
		bad(c.faults[0])
	}
	lines := strings.Split(c.render(colors), "\n")
	if len(lines) != max(1, h) {
		bad("wrong height")
	}
	for _, l := range lines {
		if h > 0 && lipgloss.Width(l) != w {
			bad(fmt.Sprintf("a line %d wide", lipgloss.Width(l)))
		}
	}
	if w < minW || h < minH || st.flat {
		return
	}
	for y := 1; y < h-1; y++ {
		for x := range w {
			if l := c.cells[y*w+x]; l.bg == nil && !strings.Contains(" ▄▀", l.s) {
				bad("text outside a panel: " + l.s)
			}
		}
	}
}

func TestPagesFit(t *testing.T) {
	long := func() *data {
		ss, habits := history(400, 8)
		for i := range 400 {
			ss = append(ss, api.SessionWithHabit{HabitID: 1, HabitName: "Statistics",
				StartTime: time.Date(2026, 12, 19-i, 16, 0, 0, 0, time.Local), ActualSecs: 30 * 3600})
		}
		return dataOf(ss, habits, 30, sampleToday)
	}
	for name, d := range map[string]*data{"year": madeUp(475, 6), "eight subjects": madeUp(475, 8), "long numbers": long(),
		"three days": madeUp(3, 4), "new": madeUp(0, 6), "one month": madeUp(30, 1)} {
		for n, v := range d.visible() {
			t.Run(name+" "+pages[v].name, func(t *testing.T) {
				t.Parallel()
				for _, s := range tabSizes {
					for back := 0; back <= d.maxBack(n); back++ {
						check(t, d, termenv.TrueColor, style{}, n, back, 0, s[0], s[1])
					}
					check(t, d, termenv.ANSI256, style{fullEdges: true}, n, 0, 0, s[0], s[1])
					check(t, d, termenv.ANSI, style{flat: true}, n, 0, 0, s[0], s[1])
					check(t, d, termenv.Ascii, style{flat: true, mono: true}, n, 0, 0, s[0], s[1])
				}
				for w := 0; w <= 200; w += 5 {
					for h := 0; h <= 60; h += 3 {
						check(t, d, termenv.TrueColor, style{}, n, 0, 99, w, h)
					}
				}
				for w := 70; w <= 82; w++ {
					for h := 6; h <= 20; h++ {
						check(t, d, termenv.TrueColor, style{}, n, 0, 0, w, h)
						check(t, d, termenv.TrueColor, style{}, n, 0, 99, w, h)
					}
				}
			})
		}
	}
}

// Every day of the made-up year as if it were today.
func TestEveryDayFits(t *testing.T) {
	ss, habits := history(400, 8)
	for part := range 4 {
		t.Run("", func(t *testing.T) {
			t.Parallel()
			for i := part; i < 400; i += 4 {
				d := dataOf(ss, habits, 30, sampleToday.AddDate(0, 0, -i))
				for n := range d.visible() {
					check(t, d, termenv.TrueColor, style{}, n, 0, 0, 74, 18)
					if i%40 == part {
						check(t, d, termenv.TrueColor, style{}, n, 0, 0, 114, 29)
						check(t, d, termenv.TrueColor, style{}, n, 0, 0, 194, 44)
					}
				}
			}
		})
	}
}

func shown(d *data, n, w, h int) string {
	c := render(d, newPalette(hex("#0d1117"), hex("#e6edf3"), termenv.Ascii), style{flat: true, mono: true}, n, 0, 0, w, h, "")
	return plain(c.render(termenv.Ascii))
}

func TestOverviewAndYearAppearInTheFourthWeek(t *testing.T) {
	// sampleToday is the sixth day of its week.
	for days, want := range map[int]int{1: 2, 20: 2, 21: 4} {
		h := common.Habit{ID: 1, Name: "maths"}
		var ss []api.SessionWithHabit
		ss = append(ss, api.SessionWithHabit{HabitID: 1, StartTime: sampleToday.AddDate(0, 0, 1-days), ActualSecs: 60})
		if got := len(dataOf(ss, []common.Habit{h}, 0, sampleToday).visible()); got != want {
			t.Errorf("first session %d days back: %d pages, want %d", days-1, got, want)
		}
	}
}

func TestOneSubjectAndOtherInTheCurve(t *testing.T) {
	for n, want := range map[int]int{3: 3, 6: 6, 8: 6} {
		d := madeUp(100, n)
		p := testPage(1, 1, termenv.TrueColor)
		p.d, p.colours = d, make([]rgb, len(d.subjects))
		series, legend := p.curveSeries(monday(d.first()), d.week())
		sum := 0.0
		for _, s := range series {
			for _, h := range s {
				sum += h
			}
		}
		if len(legend) != want || math.Abs(sum-d.total) > 1e-6 {
			t.Errorf("%d subjects: %d in the curve, %vh of %vh", n, len(legend), sum, d.total)
		}
		if other := legend[len(legend)-1].name == "Other"; other != (n > 6) {
			t.Errorf("%d subjects: legend %v", n, legend)
		}
	}
}

// Subjects that do not fit the week's list are counted in one line.
func TestTheWeekListCountsTheRest(t *testing.T) {
	d := madeUp(7, 8)
	list, _, _ := d.weekBars(monday(d.today))
	out := shown(d, 0, 74, 18)
	want := fmt.Sprintf("+ %d more", len(list)-5) // five rows for names
	if len(list) < 6 || !strings.Contains(out, want) {
		t.Errorf("%d subjects this week, want %q in:\n%s", len(list), want, out)
	}
}
