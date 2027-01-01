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
	const x = "xterm-256color"
	wez := func(v string) map[string]string {
		return map[string]string{"TERM_PROGRAM": "WezTerm", "TERM_PROGRAM_VERSION": v, "TERM": x}
	}
	program := func(name, v string) map[string]string {
		return map[string]string{"TERM_PROGRAM": name, "TERM_PROGRAM_VERSION": v, "TERM": x}
	}
	for _, c := range []struct {
		env    map[string]string
		blocks bool
	}{
		// WezTerm's last stable release, under WSL: it draws five of them.
		{wez("20240203-110809-5046fc22"), true},
		{wez("20240505-132657-a3879311"), true},
		{wez("20261121-000000-ee6f3044"), false},
		{wez(""), true},
		{wez("0-unstable-2026-11-21"), true},
		{program("ghostty", "1.0.0"), false},
		{program("ghostty", ""), true},
		{program("rex", "1.0.1"), false},
		{program("rex", ""), true},
		{program("iTerm.app", "3.6.11"), true},
		{program("iTerm.app", "3.7.0beta1"), false},
		{program("Apple_Terminal", "455"), true},
		{program("vscode", "1.107.0"), true},
		{program("tmux", "3.5a"), true},
		// Windows, and WSL inside Windows Terminal.
		{map[string]string{"WT_SESSION": "1"}, false},
		{map[string]string{"WT_SESSION": "1", "TERM": x}, false},
		{nil, true},
		// A WT_SESSION left over in another terminal does not count.
		{map[string]string{"TERM_PROGRAM": "WezTerm", "TERM_PROGRAM_VERSION": "20240203-110809-5046fc22", "WT_SESSION": "1"}, true},
		{map[string]string{"WT_SESSION": "1", "TERM": "alacritty"}, true},
		{map[string]string{"TERM": "xterm-kitty", "KITTY_PUBLIC_KEY": "1:key"}, false},
		{map[string]string{"TERM": "xterm-kitty"}, true},
		{map[string]string{"TERM": x, "KONSOLE_VERSION": "220400"}, false},
		{map[string]string{"TERM": x, "KONSOLE_VERSION": "211203"}, true},
		{map[string]string{"TERM": x, "KONSOLE_VERSION": "211203", "VTE_VERSION": "7600"}, true},
		{map[string]string{"TERM": x, "VTE_VERSION": "6000"}, false},
		{map[string]string{"TERM": x, "VTE_VERSION": "5802"}, true},
		{map[string]string{"TERM": "alacritty", "VTE_VERSION": "7600"}, true},
		{map[string]string{"TERM": "foot"}, true},
		{map[string]string{"TERM": "linux"}, true},
		// ssh does not pass the terminal's name on.
		{map[string]string{"TERM": x}, true},
		{map[string]string{"TERM_PROGRAM": "rex", "TERM_PROGRAM_VERSION": "1.0.1", "TMUX": "/tmp/tmux,1,0"}, true},
		{map[string]string{"TERM_PROGRAM": "ghostty", "TERM_PROGRAM_VERSION": "1.4.0", "STY": "1.pts-0"}, true},
		{map[string]string{"WT_SESSION": "1", "ZELLIJ": "0"}, true},
		{map[string]string{"TERM": x, "TPOM_DIGITS": "smooth"}, false},
		{map[string]string{"WT_SESSION": "1", "TPOM_DIGITS": "blocks"}, true},
	} {
		if got := slantless(func(k string) string { return c.env[k] }); got != c.blocks {
			t.Errorf("%v: blocks %v", c.env, got)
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
