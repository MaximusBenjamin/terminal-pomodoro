package stats

import (
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
)

func testPage(w, h int, colors termenv.Profile) page {
	st := style{flat: colors >= termenv.ANSI, mono: colors == termenv.Ascii}
	return page{canvas: newCanvas(w, h, st), palette: newPalette(hex("#0d1117"), hex("#e6edf3"), colors)}
}

func TestDigitsDiffer(t *testing.T) {
	for _, set := range []numberSet{smooth, drawn} {
		for _, colors := range []termenv.Profile{termenv.TrueColor, termenv.ANSI} {
			seen := map[string]rune{}
			for _, r := range "0123456789hmd" {
				p := testPage(8, 4, colors)
				p.numbers = set
				p.number(0, 0, string(r))
				if len(p.faults) > 0 {
					t.Fatal(p.faults[0])
				}
				s := p.render(colors)
				if other, ok := seen[s]; ok {
					t.Errorf("set %d, colours %d: %c and %c look the same", set, colors, other, r)
				}
				seen[s] = r
			}
		}
	}
}

// Every smooth digit is four lines of one width, each character one column.
func TestSmoothDigits(t *testing.T) {
	for r, g := range smoothGlyphs {
		want := 7
		switch r {
		case '1', 'h', 'd':
			want = 5
		case 'm':
			want = 8
		}
		for _, row := range g {
			n := 0
			for _, c := range row {
				if w := ansi.StringWidth(string(c)); w != 1 {
					t.Errorf("%c: %U is %d columns", r, c, w)
				}
				n++
			}
			if n != want || ansi.StringWidth(row) != want {
				t.Errorf("%c: line %q is not %d wide", r, row, want)
			}
		}
	}
	// The units are half as high and stand on the digits' bottom line.
	for _, r := range "hmd" {
		if g := smoothGlyphs[r]; strings.TrimSpace(g[0]) != "" || strings.TrimSpace(g[3]) == "" {
			t.Errorf("%c: %q", r, g)
		}
	}
}

func TestNumberWidthIsWhatIsDrawn(t *testing.T) {
	for _, s := range []string{"0m", "45m", "10h 42m", "1,089h", "112d"} {
		for n := smooth; n <= boldText; n++ {
			p := testPage(60, 4, termenv.ANSI)
			p.numbers = n
			p.number(0, 0, s)
			wide := 0
			for i, c := range p.cells {
				if c.s != " " {
					wide = max(wide, i%p.w+1)
				}
				if c.s == "," {
					t.Errorf("%q: a comma", s)
				}
			}
			// The smooth m leaves its last column blank.
			if n == smooth && strings.HasSuffix(s, "m") {
				wide = max(wide, p.numberWidth(s))
			}
			if wide != p.numberWidth(s) {
				t.Errorf("%q, set %d: %d columns drawn, %d counted", s, n, wide, p.numberWidth(s))
			}
		}
	}
}

func TestTheDigitsSuitTheTerminal(t *testing.T) {
	for _, c := range []struct {
		goos   string
		env    map[string]string
		blocks bool
	}{
		{"darwin", map[string]string{"TERM_PROGRAM": "rex"}, false},
		{"darwin", map[string]string{"TERM_PROGRAM": "Apple_Terminal"}, true},
		{"linux", map[string]string{"TERM": "linux"}, true},
		{"linux", map[string]string{"TERM": "xterm-256color"}, false},
		{"windows", nil, true},
		{"windows", map[string]string{"WT_SESSION": "1"}, false},
		{"darwin", map[string]string{"TERM_PROGRAM": "Apple_Terminal", "TPOM_DIGITS": "smooth"}, false},
		{"linux", map[string]string{"TPOM_DIGITS": "blocks"}, true},
	} {
		if got := slantless(func(k string) string { return c.env[k] }, c.goos); got != c.blocks {
			t.Errorf("%s %v: blocks %v", c.goos, c.env, got)
		}
	}
}

func slanted(s string) bool {
	return strings.ContainsFunc(s, func(r rune) bool { return r >= 0x1FB3C && r <= 0x1FB67 })
}

// The windows are 80x24, 84x50, 120x35 and 165x46; a tab is six smaller each
// way. The smooth digits stand only where there is room for them.
func TestNumbersKeepInsideTheWindow(t *testing.T) {
	ss, habits := gapped()
	d := dataOf(ss, habits, 30, faultNow)
	for _, size := range []struct {
		w, h   int
		smooth bool
	}{{74, 18, false}, {78, 44, false}, {74, 26, false}, {114, 29, true}, {159, 40, true}} {
		for _, blocks := range []bool{false, true} {
			for n := range d.visible() {
				c := render(d, newPalette(hex("#0d1117"), hex("#e6edf3"), termenv.TrueColor), style{blocks: blocks}, n, 0, 0, size.w, size.h, "")
				if len(c.faults) > 0 {
					t.Errorf("%dx%d, page %d, blocks %v: %s", size.w, size.h, n+1, blocks, c.faults[0])
				}
				out := c.render(termenv.TrueColor)
				for _, line := range strings.Split(out, "\n") {
					if w := ansi.StringWidth(line); w > size.w {
						t.Errorf("%dx%d, page %d, blocks %v: a line %d wide", size.w, size.h, n+1, blocks, w)
					}
				}
				if got := slanted(out); n == 0 && got != (size.smooth && !blocks) {
					t.Errorf("%dx%d, blocks %v: smooth digits %v", size.w, size.h, blocks, got)
				}
			}
		}
	}
}

// With 35 rows the smooth digits still leave a row under the names.
func TestTheDigitsDoNotTouchTheNames(t *testing.T) {
	ss, habits := gapped()
	d := dataOf(ss, habits, 30, faultNow)
	for _, size := range [][2]int{{114, 29}, {159, 40}} {
		rows := strings.Split(text(pageOf(d, termenv.TrueColor, 0, size[0], size[1])), "\n")
		i := slices.IndexFunc(rows, func(l string) bool { return strings.Contains(l, "All time") })
		if i < 0 || strings.TrimSpace(rows[i+1]) != "" || !slanted(rows[i+2]) {
			t.Errorf("%v:\n%s", size, strings.Join(rows, "\n"))
		}
	}
}

// 1000 hours do not fit smooth beside the other numbers in 84 columns.
func TestTooNarrowForSmoothDigits(t *testing.T) {
	p := testPage(1, 1, termenv.TrueColor)
	figs := []fig{{"Today", "2h 36m", ""}, {"All time", "1,042h", ""}, {"Streak", "3d", ""}}
	if q, _ := p.setRow(smooth, 74, figs); q.numbers == smooth {
		t.Error("smooth in 74 columns")
	}
	if q, _ := p.setRow(smooth, 120, figs); q.numbers != smooth {
		t.Errorf("set %d in 120 columns", q.numbers)
	}
	short := []fig{{"Today", "25m", ""}, {"All time", "242h", "58h until 300h"}, {"Streak", "4d", ""}}
	if q, _ := p.setRow(smooth, 74, short); q.numbers != smooth {
		t.Errorf("set %d for short numbers in 74 columns", q.numbers)
	}
}

func TestEmptyCurve(t *testing.T) {
	p := testPage(20, 5, termenv.TrueColor)
	p.stack(box{0, 0, 20, 5}, [][]float64{{0, 0, 0, 0}, {0, 0, 0, 0}}, []rgb{p.accent, p.muted}, p.surface)
	p.stack(box{0, 0, 20, 5}, nil, nil, p.surface)
	if len(p.faults) > 0 {
		t.Error(p.faults[0])
	}
}
