package stats

import (
	"testing"

	"github.com/muesli/termenv"
)

func testPage(w, h int, colors termenv.Profile) page {
	st := style{flat: colors >= termenv.ANSI, mono: colors == termenv.Ascii}
	return page{canvas: newCanvas(w, h, st), palette: newPalette(hex("#0d1117"), hex("#e6edf3"), colors)}
}

func TestDigitsDiffer(t *testing.T) {
	for _, colors := range []termenv.Profile{termenv.TrueColor, termenv.ANSI} {
		seen := map[string]rune{}
		for _, r := range "0123456789hmd" {
			p := testPage(8, 3, colors)
			p.number(0, 0, string(r))
			if len(p.faults) > 0 {
				t.Fatal(p.faults[0])
			}
			s := p.render(colors)
			if other, ok := seen[s]; ok {
				t.Errorf("colours %d: %c and %c look the same", colors, other, r)
			}
			seen[s] = r
		}
	}
}

func TestNumberWidthIsWhatIsDrawn(t *testing.T) {
	for _, s := range []string{"0m", "45m", "10h 42m", "1,089h", "112d"} {
		for n := drawn; n <= boldText; n++ {
			p := testPage(60, 3, termenv.ANSI)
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
			if wide != p.numberWidth(s) {
				t.Errorf("%q, set %d: %d columns drawn, %d counted", s, n, wide, p.numberWidth(s))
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
