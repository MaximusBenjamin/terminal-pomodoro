package timer

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"
)

// The empty part of the bar is a flat block, not a shade that every font draws
// its own way, and no filled cell has its colour. Without colour it is a shade.
func TestTheEmptyPartOfTheBar(t *testing.T) {
	profile, dark := lipgloss.ColorProfile(), lipgloss.HasDarkBackground()
	t.Cleanup(func() {
		lipgloss.SetColorProfile(profile)
		lipgloss.SetHasDarkBackground(dark)
	})
	cell := regexp.MustCompile("\x1b\\[([0-9;]*)m█")
	for _, p := range []termenv.Profile{termenv.TrueColor, termenv.ANSI256, termenv.ANSI, termenv.Ascii} {
		for _, dark := range []bool{true, false} {
			lipgloss.SetColorProfile(p)
			lipgloss.SetHasDarkBackground(dark)
			m := New(nil)
			for width := 1; width <= 40; width++ {
				m.progress.Width = width
				for full := 0; full <= width; full++ {
					bar := m.progress.ViewAs(float64(full) / float64(width))
					name := fmt.Sprintf("profile %d, dark %v, %d of %d: %q", p, dark, full, width, bar)
					if p == termenv.Ascii {
						if want := strings.Repeat("█", full) + strings.Repeat("░", width-full); bar != want {
							t.Fatal(name)
						}
						continue
					}
					var colours []string
					for _, c := range cell.FindAllStringSubmatch(bar, -1) {
						colours = append(colours, c[1])
					}
					if len(colours) != width {
						t.Fatal(name)
					}
					for _, c := range colours[full:] {
						if c != colours[width-1] || slices.Contains(colours[:full], c) {
							t.Fatal(name)
						}
					}
				}
			}
		}
	}
}
