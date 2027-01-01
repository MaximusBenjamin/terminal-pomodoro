package stats

import "strings"

// page is one of the Stats pages being drawn.
type page struct {
	*canvas
	palette
	// numbers is how the large numbers are set.
	numbers numberSet
	d       *data
	// back is how many weeks or years back the page is.
	back int
	// colours are the subjects', in the order of d.subjects.
	colours []rgb
}

// numberSet is a way to draw large numbers, from the largest to the smallest:
// drawn; the same with the minutes' letter as text; bold text.
type numberSet int

const (
	drawn numberSet = iota
	textLetters
	boldText
)

type point struct{ x, y float64 }

// strokes are the centre lines of the digits, from 0,0 at the top left to 1,2
// at the bottom right.
var strokes = map[rune][][]point{
	'0': {{{.5, 0}, {1, 0}, {1, 2}, {0, 2}, {0, 0}, {.5, 0}}},
	'1': {{{0, 0}, {.5, 0}, {.5, 2}}, {{0, 2}, {1, 2}}},
	'2': {{{0, 0}, {1, 0}, {1, 1}, {0, 1}, {0, 2}, {1, 2}}},
	'3': {{{0, 0}, {1, 0}, {1, 2}, {0, 2}}, {{.3, 1}, {1, 1}}},
	'4': {{{0, 0}, {0, 1}, {1, 1}}, {{1, 0}, {1, 2}}},
	'5': {{{1, 0}, {0, 0}, {0, 1}, {1, 1}, {1, 2}, {0, 2}}},
	'6': {{{1, 0}, {0, 0}, {0, 2}, {1, 2}, {1, 1}, {0, 1}}},
	'7': {{{0, 0}, {1, 0}, {1, 2}}},
	'8': {{{.5, 0}, {1, 0}, {1, 2}, {0, 2}, {0, 0}, {.5, 0}}, {{0, 1}, {1, 1}}},
	'9': {{{1, 1}, {0, 1}, {0, 0}, {1, 0}, {1, 2}, {0, 2}}},
}

// A glyph is five half rows, under an empty half row at the top of the three.
type glyph [5][]byte

var letters = map[rune]glyph{
	'h': shape("#  ", "#  ", "###", "# #", "# #"),
	'm': shape("     ", "     ", "#####", "# # #", "# # #"),
	'd': shape("  #", "  #", "###", "# #", "###"),
}

func shape(rows ...string) (g glyph) {
	for i, r := range rows {
		g[i] = []byte(r)
	}
	return g
}

// digit draws the strokes of r on a grid four columns wide.
func digit(r rune) glyph {
	g := shape("    ", "    ", "    ", "    ", "    ")
	at := func(p point) (int, int) { return int(p.x * 3), 2 * int(p.y) }
	for _, line := range strokes[r] {
		for i := range line[1:] {
			x1, y1 := at(line[i])
			x2, y2 := at(line[i+1])
			for y := min(y1, y2); y <= max(y1, y2); y++ {
				for x := min(x1, x2); x <= max(x1, x2); x++ {
					g[y][x] = '#'
				}
			}
		}
	}
	return g
}

func (c *canvas) glyph(x, y int, g glyph, fg rgb) {
	on := func(col, half int) bool { return half >= 0 && g[half][col] == '#' }
	for col := range g[0] {
		for row := range 3 {
			upper, lower := on(col, 2*row-1), on(col, 2*row)
			switch {
			case upper && lower && !c.flat:
				c.fill(x+col, y+row, 1, fg)
			case upper && lower:
				c.set(x+col, y+row, '█', fg, false)
			case upper:
				c.set(x+col, y+row, '▀', fg, false)
			case lower:
				c.set(x+col, y+row, '▄', fg, false)
			}
		}
	}
}

// blockDigits reports whether large numbers keep to half blocks, three rows
// high, for a terminal that may not show sextants. TPOM_DIGITS overrides.
func blockDigits(env func(string) string, goos string) bool {
	switch env("TPOM_DIGITS") {
	case "small":
		return false
	case "blocks":
		return true
	}
	return env("TERM_PROGRAM") == "Apple_Terminal" || env("TERM") == "linux" ||
		goos == "windows" && env("WT_SESSION") == ""
}

// sextant is the character whose sixths are the bits of v, row by row from
// the top left. Unicode leaves out the four that older blocks already have.
func sextant(v int) rune {
	switch {
	case v == 0:
		return ' '
	case v == 21:
		return '▌'
	case v == 42:
		return '▐'
	case v == 63:
		return '█'
	case v > 42:
		return rune(0x1FB00 + v - 3)
	case v > 21:
		return rune(0x1FB00 + v - 2)
	}
	return rune(0x1FB00 + v - 1)
}

// small draws g with a sixth of a character for each of its points, in two
// rows.
func (c *canvas) small(x, y int, g glyph, fg rgb) {
	for col := range c.glyphWidth(g) {
		for row := range 2 {
			v := 0
			for bit := range 6 {
				// As in glyph, the row above the shape is empty.
				line, point := 3*row+bit/2-1, 2*col+bit%2
				if line >= 0 && point < len(g[0]) && g[line][point] == '#' {
					v |= 1 << bit
				}
			}
			switch {
			case v == 63 && !c.flat:
				c.fill(x+col, y+row, 1, fg)
			case v != 0:
				c.set(x+col, y+row, sextant(v), fg, false)
			}
		}
	}
}

// glyphWidth is how many columns g takes.
func (c *canvas) glyphWidth(g glyph) int {
	if c.blocks {
		return len(g[0])
	}
	return (len(g[0]) + 1) / 2
}

// numberRows is how high a large number is.
func (p page) numberRows() int {
	switch {
	case p.numbers == boldText:
		return 1
	case p.blocks:
		return 3
	}
	return 2
}

// numberWidth is how many columns number takes.
func (p page) numberWidth(s string) int { return p.walk(0, 0, s, false) }

// number draws a large number such as "5h 42m". Large numbers have no comma.
func (p page) number(x, y int, s string) { p.walk(x, y, s, true) }

func (p page) walk(x, y int, s string, draw bool) int {
	s = strings.ReplaceAll(s, ",", "")
	if p.numbers == boldText {
		if draw {
			p.text(x, y, s, p.ink, true)
		}
		return len(s)
	}
	// Between digits is one column; after a unit, space before the next.
	draw1, space := p.canvas.small, 2
	if p.blocks {
		draw1, space = p.canvas.glyph, 3
	}
	from, gap := x, 0
	for i, group := range strings.Fields(s) {
		col := p.ink
		if i > 0 && p.numbers == textLetters {
			col = p.muted
			if p.flat {
				col = p.faint
			}
		}
		for _, r := range group {
			g, isLetter := letters[r]
			switch {
			case !isLetter:
				g = digit(r)
				if draw {
					draw1(x, y, g, col)
				}
				x, gap = x+p.glyphWidth(g)+1, 1
			case p.numbers == textLetters:
				if draw {
					p.set(x, y+p.numberRows()-1, r, p.ink, true)
				}
				x, gap = x+3, 2
			default:
				if draw {
					draw1(x, y, g, p.faint)
				}
				x, gap = x+p.glyphWidth(g)+space, space
			}
		}
	}
	return x - from - gap
}

// fitting is the page with the largest numbers that fit.
func (p page) fitting(fits func(page) bool) page {
	for p.numbers = drawn; p.numbers < boldText && !fits(p); p.numbers++ {
	}
	return p
}

// words writes a number as text, the digits brighter than the letters.
func (p page) words(x, y int, s string) int {
	for i, group := range strings.Fields(s) {
		if i > 0 {
			x++
		}
		for _, r := range group {
			col, bold := p.ink, true
			if _, ok := letters[r]; ok {
				col, bold = p.faint, false
			}
			p.set(x, y, r, col, bold)
			x++
		}
	}
	return x
}
