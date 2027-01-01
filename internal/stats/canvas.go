package stats

import (
	"fmt"
	"strings"
	"unicode"

	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
)

// style is what the terminal can do. flat: too few colours for tints.
// mono: no colours at all. fullEdges: it draws half blocks from the font,
// which leaves seams.
type style struct {
	flat, mono, fullEdges bool
	// shades are the heat map's marks without colour, none to most.
	shades string
	// blocks: no slanted characters in the large numbers.
	blocks bool
}

// cell is one column of the screen. A wide character takes two, the second
// with w 0 and nothing in it.
type cell struct {
	s      string
	w      int
	fg, bg *rgb
	bold   bool
}

type canvas struct {
	w, h int
	style
	cells []cell
	// faults are writes outside the canvas or over other text, for the tests.
	faults []string
}

func newCanvas(w, h int, st style) *canvas {
	c := &canvas{w: w, h: h, style: st, cells: make([]cell, w*h)}
	for i := range c.cells {
		c.cells[i] = cell{s: " ", w: 1}
	}
	return c
}

// clean drops control characters, such as terminal escape sequences, from a
// text someone typed, and trims it.
func clean(s string) string {
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s))
}

// put writes one character w columns wide.
func (c *canvas) put(x, y int, s string, w int, fg rgb, bold bool) {
	if x < 0 || y < 0 || x+w > c.w || y >= c.h {
		c.faults = append(c.faults, fmt.Sprintf("%q outside at %d,%d", s, x, y))
		return
	}
	at := c.cells[y*c.w+x : y*c.w+x+w]
	for i := range at {
		if at[i].s != " " && s != " " {
			c.faults = append(c.faults, fmt.Sprintf("%q over %q at %d,%d", s, at[i].s, x+i, y))
		}
		at[i] = cell{fg: &fg, bg: at[i].bg, bold: bold}
	}
	at[0].s, at[0].w = s, w
}

func (c *canvas) set(x, y int, r rune, fg rgb, bold bool) { c.put(x, y, string(r), 1, fg, bold) }

// text writes s from x on and returns the column after it.
func (c *canvas) text(x, y int, s string, fg rgb, bold bool) int {
	var state byte
	for s != "" {
		seq, w, n, next := ansi.DecodeSequence(s, state, nil)
		s, state = s[n:], next
		if w > 0 {
			c.put(x, y, seq, w, fg, bold)
			x += w
		}
	}
	return x
}

func (c *canvas) right(x, y int, s string, fg rgb, bold bool) {
	c.text(x-ansi.StringWidth(s), y, s, fg, bold)
}

// fit is s, cut to w columns.
func fit(s string, w int) string {
	if ansi.StringWidth(s) <= w {
		return s
	}
	if w <= 0 {
		return ""
	}
	return strings.TrimRight(ansi.Truncate(s, w-1, ""), " ") + "…"
}

func (c *canvas) fill(x, y, w int, bg rgb) {
	if c.flat {
		return
	}
	if x < 0 || x+w > c.w || y < 0 || y >= c.h {
		c.faults = append(c.faults, fmt.Sprintf("fill outside at %d,%d", x, y))
		return
	}
	for i := x; i < x+w; i++ {
		c.cells[y*c.w+i].bg = &bg
	}
}

// panel tints b, half a row short at the top and bottom, and returns its
// inside.
func (c *canvas) panel(b box, bg rgb) box {
	for i := b.x; i < b.x+b.w && !c.flat && !c.fullEdges; i++ {
		if b.y >= 0 {
			c.set(i, b.y, '▄', bg, false)
		}
		if b.y+b.h <= c.h {
			c.set(i, b.y+b.h-1, '▀', bg, false)
		}
	}
	first := b.y + 1
	if c.fullEdges {
		first--
	}
	for y := max(0, first); y < b.y+b.h-1; y++ {
		c.fill(b.x, y, b.w, bg)
	}
	return box{b.x + 2, b.y + 1, b.w - 4, b.h - 2}
}

type box struct{ x, y, w, h int }

func (b box) cols(w int) (box, box) {
	return box{b.x, b.y, w, b.h}, box{b.x + w + 2, b.y, b.w - w - 2, b.h}
}

func (b box) rows(h int) (box, box) {
	return box{b.x, b.y, b.w, h}, box{b.x, b.y + h, b.w, b.h - h}
}

func (c *canvas) render(colors termenv.Profile) string {
	var b strings.Builder
	seq := func(c *rgb, bg bool) {
		if c == nil || c.code == "own" || colors == termenv.Ascii {
			return
		}
		code := c.code
		if code == "" {
			code = c.hex()
		}
		b.WriteString(";" + colors.Color(code).Sequence(bg))
	}
	same := func(a, b *rgb) bool { return a == b || a != nil && b != nil && *a == *b }
	for y := 0; y < c.h; y++ {
		if y > 0 {
			b.WriteByte('\n')
		}
		last := cell{}
		for _, l := range c.cells[y*c.w : (y+1)*c.w] {
			if l.s == " " {
				l.fg, l.bold = last.fg, last.bold
			}
			if l.w == 0 {
				continue
			}
			if !same(l.fg, last.fg) || !same(l.bg, last.bg) || l.bold != last.bold {
				b.WriteString("\x1b[0")
				if l.bold {
					b.WriteString(";1")
				}
				seq(l.fg, false)
				seq(l.bg, true)
				b.WriteByte('m')
				last = l
			}
			b.WriteString(l.s)
		}
		b.WriteString("\x1b[0m")
	}
	return b.String()
}
