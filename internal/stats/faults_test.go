package stats

import (
	"fmt"
	"math/rand"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/api"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/common"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
)

var faultNow = time.Date(2026, 12, 16, 20, 0, 0, 0, time.Local) // a Wednesday

// A terminal that reports no background may be light: the small list is then
// drawn in its own colour.
func TestNarrowListWithoutAReportedBackground(t *testing.T) {
	old := termBg
	defer func() { termBg = old }()
	ss, habits := sampleData()
	d := dataOf(ss, habits, 0, statsNow)
	draw := func() string {
		bg, fg := screenColours()
		return render(d, newPalette(bg, fg, termenv.TrueColor), style{}, 0, 0, 0, 60, 12, "no connection").render(termenv.TrueColor)
	}
	termBg = nil
	if out := draw(); strings.Contains(out, "38;") {
		t.Errorf("colours of our own: %q", out)
	}
	white := hex("#ffffff")
	termBg = &white
	if out := draw(); !strings.Contains(out, "38;2;31;35;40") {
		t.Errorf("a reported background: %q", out)
	}
}

// Whole-minute sessions that add up to a whole number of hours: the line under
// All time names exactly the hours left.
func TestUntilLineAtWholeHours(t *testing.T) {
	h := subject(1, "maths")
	r := rand.New(rand.NewSource(1))
	for n := range 3000 {
		hours := 10 + r.Intn(290)
		var ss []api.SessionWithHabit
		for i, left := 0, hours*60; left > 0; i++ {
			m := min(left, 5+r.Intn(86))
			left -= m
			ss = append(ss, api.SessionWithHabit{HabitID: h.ID, HabitName: h.Name, StartTime: faultNow.AddDate(0, 0, -(i/6)-1), ActualSecs: m * 60})
		}
		mark := (hours/100 + 1) * 100
		switch {
		case hours < 25:
			mark = 25
		case hours < 50:
			mark = 50
		}
		want := fmt.Sprintf("%dh until %s", mark-hours, whole(float64(mark)))
		if got := dataOf(ss, []common.Habit{h}, 0, faultNow).totalLine(); got != want {
			t.Fatalf("account %d, %dh in %d sessions: %q, want %q", n, hours, len(ss), got, want)
		}
	}
}

func pageOf(d *data, colors termenv.Profile, n, w, h int) *canvas {
	return render(d, newPalette(hex("#0d1117"), hex("#e6edf3"), colors), style{}, n, 0, 0, w, h, "")
}

func text(c *canvas) string { return ansi.Strip(c.render(termenv.TrueColor)) }

func TestDaysJustUnderAnHourStayApart(t *testing.T) {
	h := subject(1, "maths")
	var ss []api.SessionWithHabit
	for i, secs := range []int{59*60 + 30, 59*60 + 59, 3600} {
		ss = append(ss, api.SessionWithHabit{HabitID: h.ID, HabitName: h.Name, StartTime: faultNow.AddDate(0, 0, i-2).Add(-6 * time.Hour), ActualSecs: secs})
	}
	out := text(pageOf(dataOf(ss, []common.Habit{h}, 0, faultNow), termenv.TrueColor, 0, 74, 36))
	if got := regexp.MustCompile(`1h 00m {3,}1h 00m {3,}1h 00m`); !got.MatchString(out) {
		t.Errorf("week day labels:\n%s", out)
	}
}

func TestOneDayIsNotDays(t *testing.T) {
	h := subject(1, "maths")
	// One day, long enough ago for the Overview to show.
	ss := []api.SessionWithHabit{{HabitID: h.ID, HabitName: h.Name, StartTime: faultNow.AddDate(0, 0, -40), ActualSecs: 7200}}
	d := dataOf(ss, []common.Habit{h}, 30, faultNow)
	for _, size := range [][2]int{{74, 30}, {114, 29}, {194, 44}} {
		for n := range d.visible() {
			out := text(pageOf(d, termenv.TrueColor, n, size[0], size[1]))
			if strings.Contains(out, "1 days") {
				t.Errorf("%v:\n%s", size, out)
			}
		}
	}
}

// In 16 colours the six most used subjects of a page differ, also when their
// own colours are alike.
func TestSixteenColoursTellSixSubjectsApart(t *testing.T) {
	colourSets := map[string][]string{"the app's": common.SubjectColors, "one colour": {"#9ece6a"}, "greys": {"#777777", "#808080"}}
	for name, set := range colourSets {
		var habits []common.Habit
		var ss []api.SessionWithHabit
		for i := range 12 {
			h := subject(i+1, fmt.Sprintf("subject-%02d", i))
			h.Color = set[i%len(set)]
			habits = append(habits, h)
			// The later subjects lead all time, the earlier ones this week.
			for _, s := range []struct{ ago, mins int }{{100, 100 * (i + 1)}, {0, 60 - 4*i}} {
				ss = append(ss, api.SessionWithHabit{HabitID: h.ID, HabitName: h.Name, HabitColor: h.Color,
					StartTime: faultNow.AddDate(0, 0, -s.ago).Add(-time.Duration(i) * time.Minute), ActualSecs: s.mins * 60})
			}
		}
		d := dataOf(ss, habits, 0, faultNow)
		for _, bg := range []string{"#0d1117", "#ffffff"} {
			fg := "#e6edf3"
			if bg == "#ffffff" {
				fg = "#1f2328"
			}
			for n := range d.visible() {
				c := render(d, newPalette(hex(bg), hex(fg), termenv.ANSI), style{flat: true}, n, 0, 0, 114, 35, "")
				var dots []string
				for _, l := range c.cells {
					if l.s == "●" {
						code := l.fg.code
						if code == "" {
							code = termenv.ANSI.Color(l.fg.hex()).Sequence(false)
						}
						dots = append(dots, code)
					}
				}
				seen := map[string]bool{}
				for _, code := range dots[:min(6, len(dots))] {
					seen[code] = true
				}
				if len(dots) < 5 || len(seen) != min(6, len(dots)) {
					t.Errorf("%s on %s, page %d: %v", name, bg, n+1, dots)
				}
			}
		}
	}
}
