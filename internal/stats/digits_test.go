package stats

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
)

func testPage(w, h int, colors termenv.Profile) page {
	st := style{flat: colors >= termenv.ANSI, mono: colors == termenv.Ascii}
	return page{canvas: newCanvas(w, h, st), palette: newPalette(hex("#0d1117"), hex("#e6edf3"), colors)}
}

func TestDigitsDifferAndHaveOneSize(t *testing.T) {
	for _, blocks := range []bool{false, true} {
		w, h := 2, 2
		if blocks {
			w, h = 4, 3
		}
		for _, colors := range []termenv.Profile{termenv.TrueColor, termenv.ANSI} {
			seen := map[string]rune{}
			for _, r := range "0123456789hmd" {
				p := testPage(8, 3, colors)
				p.blocks = blocks
				p.number(0, 0, string(r))
				if len(p.faults) > 0 {
					t.Fatal(p.faults[0])
				}
				s := p.render(colors)
				if other, ok := seen[s]; ok {
					t.Errorf("blocks %v, colours %d: %c and %c look the same", blocks, colors, other, r)
				}
				seen[s] = r
				if r > '9' {
					continue
				}
				if got := p.numberWidth(string(r)); got != w || p.numberRows() != h {
					t.Errorf("blocks %v: %c is %d by %d", blocks, r, got, p.numberRows())
				}
				for i, c := range p.cells {
					if (c != p.cells[len(p.cells)-1]) && (i%p.w >= w || i/p.w >= h) {
						t.Errorf("blocks %v: %c is drawn outside %d by %d", blocks, r, w, h)
					}
				}
			}
		}
	}
}

func TestNumberWidthIsWhatIsDrawn(t *testing.T) {
	for _, s := range []string{"0m", "45m", "10h 42m", "1,089h", "112d"} {
		for _, blocks := range []bool{false, true} {
			for n := drawn; n <= boldText; n++ {
				p := testPage(60, 3, termenv.ANSI)
				p.numbers, p.blocks = n, blocks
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
				if wide != p.numberWidth(s) {
					t.Errorf("%q, set %d, blocks %v: %d columns drawn, %d counted", s, n, blocks, wide, p.numberWidth(s))
				}
			}
		}
	}
}

func TestEveryDigitStartsAtAWholeColumn(t *testing.T) {
	p := testPage(40, 2, termenv.ANSI)
	p.number(0, 0, "111")
	rows := strings.Split(ansi.Strip(p.render(termenv.ANSI)), "\n")
	for _, row := range rows {
		r := []rune(row)
		if one := string(r[:3]); string(r[3:6]) != one || string(r[6:9]) != one || r[2] != ' ' {
			t.Errorf("the ones differ by place: %q", row)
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
		{"darwin", map[string]string{"TERM_PROGRAM": "Apple_Terminal", "TPOM_DIGITS": "small"}, false},
		{"linux", map[string]string{"TPOM_DIGITS": "blocks"}, true},
	} {
		if got := blockDigits(func(k string) string { return c.env[k] }, c.goos); got != c.blocks {
			t.Errorf("%s %v: blocks %v", c.goos, c.env, got)
		}
	}
}

// The windows are 80x24, 84x50 and 120x35; a tab is six smaller each way.
func TestNumbersKeepInsideTheWindow(t *testing.T) {
	ss, habits := gapped()
	d := dataOf(ss, habits, 30, faultNow)
	for _, size := range [][2]int{{74, 18}, {78, 44}, {114, 29}} {
		for _, blocks := range []bool{false, true} {
			for n := range d.visible() {
				st := style{blocks: blocks}
				c := render(d, newPalette(hex("#0d1117"), hex("#e6edf3"), termenv.TrueColor), st, n, 0, 0, size[0], size[1], "")
				if len(c.faults) > 0 {
					t.Errorf("%v, page %d, blocks %v: %s", size, n+1, blocks, c.faults[0])
				}
				for _, line := range strings.Split(c.render(termenv.TrueColor), "\n") {
					if w := ansi.StringWidth(line); w > size[0] {
						t.Errorf("%v, page %d, blocks %v: a line %d wide", size, n+1, blocks, w)
					}
				}
			}
		}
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
