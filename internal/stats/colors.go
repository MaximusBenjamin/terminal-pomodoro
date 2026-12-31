package stats

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/stats/termbg"
	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"
)

// rgb is a colour. code, when set, is an exact palette number for terminals
// without true colour, or "own" for the terminal's own.
type rgb struct {
	r, g, b float64
	code    string
}

func hex(s string) rgb {
	v, _ := strconv.ParseUint(strings.TrimPrefix(s, "#"), 16, 32)
	return rgb{r: float64(v >> 16 & 255), g: float64(v >> 8 & 255), b: float64(v & 255)}
}

func (c rgb) hex() string {
	return fmt.Sprintf("#%02x%02x%02x", int(c.r+.5), int(c.g+.5), int(c.b+.5))
}

func mix(a, b rgb, t float64) rgb {
	return rgb{r: a.r + (b.r-a.r)*t, g: a.g + (b.g-a.g)*t, b: a.b + (b.b-a.b)*t}
}

// contrast is how far apart two colours are, from 1 to 21 (WCAG).
func contrast(a, b rgb) float64 {
	light := func(c rgb) float64 {
		part := func(v float64) float64 {
			if v /= 255; v <= .04045 {
				return v / 12.92
			}
			return math.Pow((v+.055)/1.055, 2.4)
		}
		return .2126*part(c.r) + .7152*part(c.g) + .0722*part(c.b)
	}
	x, y := light(a), light(b)
	return (max(x, y) + .05) / (min(x, y) + .05)
}

// What the terminal said its colours are.
var termBg, termFg *rgb

// ReadTerminal takes the background the terminal reported and asks for its
// text colour. To be called before Bubble Tea runs, or the answer arrives as
// key presses.
func ReadTerminal() {
	c, ok := termbg.Color.(termenv.RGBColor)
	if !ok {
		return // no answer, and none to the next question either
	}
	bg := hex(string(c))
	termBg = &bg
	if c, ok := termenv.ForegroundColor().(termenv.RGBColor); ok {
		if fg := hex(string(c)); contrast(bg, fg) >= 4.5 {
			termFg = &fg
		}
	}
}

// screenColours are the background and text colour to draw on.
func screenColours() (bg, fg rgb) {
	bg, fg = hex("#0d1117"), hex("#e6edf3")
	if termBg != nil {
		bg = *termBg
		if light(bg) {
			fg = hex("#1f2328")
		}
	} else if !lipgloss.HasDarkBackground() {
		bg, fg = hex("#ffffff"), hex("#1f2328")
	}
	if termFg != nil {
		fg = *termFg
	}
	return bg, fg
}

func light(bg rgb) bool { return bg.r+bg.g+bg.b > 382 }

type palette struct {
	surface, track, faint, muted, ink, accent, dim rgb
	tones                                          [5]rgb
	sixteen                                        bool
}

func newPalette(bg, fg rgb, colors termenv.Profile) palette {
	accent := hex("#58a6ff")
	if light(bg) {
		accent = hex("#0969da")
	}
	p := palette{surface: mix(bg, fg, .05), track: mix(bg, fg, .16), faint: mix(bg, fg, .5),
		muted: mix(bg, fg, .66), ink: fg, accent: accent, dim: mix(bg, fg, .34)}
	p.sixteen = colors == termenv.ANSI
	p.tones = [5]rgb{p.track, mix(p.surface, accent, .32), mix(p.surface, accent, .58), accent, mix(accent, fg, .55)}
	switch {
	case colors == termenv.ANSI256 && light(bg):
		p.number("255 251 243 240 235 26 248", "251 153 75 26 17")
	case colors == termenv.ANSI256:
		p.number("234 238 245 248 255 75 240", "238 24 67 75 153")
	case colors >= termenv.ANSI && light(bg):
		p.number("own 8 8 own own 4 8", "7 6 12 4 0")
	case colors >= termenv.ANSI:
		p.number("own 8 8 own own 12 8", "8 4 12 14 15")
	}
	return p
}

// number gives each colour its palette number, in the order of the fields.
func (p *palette) number(base, tones string) {
	for i, c := range []*rgb{&p.surface, &p.track, &p.faint, &p.muted, &p.ink, &p.accent, &p.dim} {
		c.code = strings.Fields(base)[i]
	}
	for i, code := range strings.Fields(tones) {
		p.tones[i].code = code
	}
}

// subjectColour is a subject's own colour, made lighter or darker only as far
// as needed to be seen on a panel; the accent when it is not a colour.
func (p palette) subjectColour(s string) rgb {
	if len(s) != 7 || s[0] != '#' {
		return p.accent
	}
	own := hex(s)
	c := own
	for i := 1; i <= 10 && contrast(c, p.surface) < 3; i++ {
		c = mix(own, p.ink, float64(i)/10)
		c.code = ""
	}
	return c
}

// subjectColours are the colours of the subjects of one page: two that would
// look the same are told apart.
func (p palette) subjectColours(own []string) []rgb {
	out := make([]rgb, len(own))
	seen := map[string]bool{}
	for i, s := range own {
		c := p.subjectColour(s)
		for n := 0; n < 3 && seen[c.hex()+c.code]; n++ {
			c = mix(c, p.ink, .35)
		}
		seen[c.hex()+c.code], out[i] = true, c
	}
	return out
}

// apart is the subjects' colours for a page that names them in this order: in
// 16 colours, where many look alike, each that looks like an earlier one gets
// another, as long as there are others.
func (p palette) apart(colours []rgb, order []int) []rgb {
	if !p.sixteen {
		return colours
	}
	// The hues, those that show best on this background first. The greys are
	// for text and "Other".
	hues := []string{"12", "10", "11", "13", "14", "9", "4", "2", "3", "5", "6", "1"}
	if light(p.surface) {
		hues = []string{"4", "1", "2", "5", "3", "6", "12", "9", "10", "13", "11", "14"}
	}
	out := slices.Clone(colours)
	taken := map[string]bool{"8": true}
	for _, i := range order {
		code := strconv.Itoa(int(termenv.ANSI.Color(colours[i].hex()).(termenv.ANSIColor)))
		if free := slices.IndexFunc(hues, func(h string) bool { return !taken[h] }); taken[code] && free >= 0 {
			code = hues[free]
		}
		taken[code], out[i].code = true, code
	}
	return out
}
