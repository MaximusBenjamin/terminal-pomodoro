package stats

import (
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/common"
)

func TestEveryLineHasTheExactWidth(t *testing.T) {
	for _, name := range []string{"maths", "数学", "हिन्दी", "go 🚀 👨‍👩‍👧", "é̂ a​b", "a\x1b[31m\nb"} {
		for w := 1; w <= 20; w++ {
			c := newCanvas(w, 2, style{})
			c.text(0, 1, fit(clean(name), w), hex("#ffffff"), false)
			c.fill(0, 1, w, hex("#202020"))
			if len(c.faults) > 0 {
				t.Fatal(c.faults[0])
			}
			for _, l := range strings.Split(c.render(termenv.TrueColor), "\n") {
				if got := lipgloss.Width(l); got != w {
					t.Fatalf("%q in %d columns: line %q is %d wide", name, w, l, got)
				}
			}
		}
	}
}

func TestSubjectColoursCanBeSeen(t *testing.T) {
	for _, on := range [][2]string{{"#0d1117", "#e6edf3"}, {"#ffffff", "#1f2328"}} {
		p := newPalette(hex(on[0]), hex(on[1]), termenv.TrueColor)
		for _, own := range append([]string{"#000000", "#ffffff"}, common.SubjectColors...) {
			if got := contrast(p.subjectColour(own), p.surface); got < 3 {
				t.Errorf("%s on %s: contrast %.2f", own, on[0], got)
			}
		}
		for _, none := range []string{"", "#fff", "red"} {
			if p.subjectColour(none) != p.accent {
				t.Errorf("%q is not the accent", none)
			}
		}
		two := p.subjectColours([]string{"#ff9e64", "#ff9e64", "#ff9e64"})
		if two[0] == two[1] || two[1] == two[2] {
			t.Errorf("equal colours stay equal: %v", two)
		}
	}
}
