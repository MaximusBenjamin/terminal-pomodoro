package profile

import (
	"strings"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/theme"
	"github.com/charmbracelet/lipgloss"
)

// The page grid, shared by profiles and the Stats tab: a header, two
// headline boxes, then modules in boxes. With room, two columns of equal
// width split the page in the middle; a module either fills one column or
// spans both, and the two modules of a row have the same height. Without
// room, one column of full-width modules.

// Gutter is the space between the columns, and between boxes side by side.
const Gutter = 2

// panelPad is what a box adds to its contents: a border and a space on each
// side.
const panelPad = 4

// MaxPageW is the widest a page gets: a box holding a year of heatmap.
var MaxPageW = heatW(53) + panelPad

// minColInner is the narrowest a column's contents may be: the week chart.
const minColInner = 7 * 6

var borderStyle = lipgloss.NewStyle().Foreground(theme.ColorBorder)

// Grid is the page's geometry.
type Grid struct {
	W   int  // the page
	Col int  // one column; W when there is one
	Two bool // two columns side by side
}

// GridFor fits the page into w columns.
func GridFor(w int) Grid {
	pw := max(20, min(w, MaxPageW))
	if col := (pw - Gutter) / 2; col-panelPad >= minColInner {
		return Grid{W: 2*col + Gutter, Col: col, Two: true}
	}
	// One column: narrower by an even number of columns, so it stays
	// centred, until what is left after two gutters splits in three; this
	// leaves the margins a narrow page has always had.
	w0 := pw
	for pw > 20 && ((pw-2*Gutter)%3 != 0 || (w0-pw)%2 != 0) {
		pw--
	}
	return Grid{W: pw, Col: pw}
}

// Inner is how wide a one-column module's contents are.
func (g Grid) Inner() int { return g.Col - panelPad }

// FullInner is how wide a full-width module's contents are.
func (g Grid) FullInner() int { return g.W - panelPad }

// Module is one box: a title in its top border, a note after the title, a
// note at the right end of the border, and its lines.
type Module struct {
	Title string
	Note  string // styled
	Right string // styled
	Body  []string
}

// Full draws a module across the whole page.
func (g Grid) Full(m Module) []string {
	return panel(m, g.W, len(m.Body))
}

// Pair draws two modules: side by side with the same height when there are
// two columns, else one under the other.
func (g Grid) Pair(a, b Module) []string {
	if !g.Two {
		return join(g.Full(a), g.Full(b))
	}
	h := max(len(a.Body), len(b.Body))
	return sideBySide(panel(a, g.Col, h), panel(b, g.Col, h), g.Col, Gutter)
}

// panel draws m as a box w wide with h lines inside.
func panel(m Module, w, h int) []string {
	inner := w - panelPad
	head := titleStyle.Render(m.Title)
	if m.Note != "" {
		head += "  " + m.Note
	}
	right := m.Right
	// The border keeps at least "╭─ " and " ─╮" and a dash between.
	if right != "" && lipgloss.Width(head)+lipgloss.Width(right)+3 > w-6 {
		right = ""
	}
	if lipgloss.Width(head) > w-6 {
		head = titleStyle.Render(truncate(m.Title, w-6))
	}
	fill := w - 6 - lipgloss.Width(head)
	top := borderStyle.Render("╭─ ") + head + " "
	if right != "" {
		fill -= lipgloss.Width(right) + 2
		top += borderStyle.Render(strings.Repeat("─", fill)) + " " + right + " " + borderStyle.Render("─╮")
	} else {
		top += borderStyle.Render(strings.Repeat("─", fill+1)) + borderStyle.Render("╮")
	}
	lines := []string{top}
	clip := lipgloss.NewStyle().MaxWidth(inner)
	side := borderStyle.Render("│")
	for i := 0; i < h; i++ {
		l := ""
		if i < len(m.Body) {
			l = clip.Render(m.Body[i])
		}
		lines = append(lines, side+" "+pad(l, inner)+" "+side)
	}
	return append(lines, borderStyle.Render("╰"+strings.Repeat("─", w-2)+"╯"))
}

// Card is a smaller number and what it is; Short is the label when the
// line is narrow.
type Card struct {
	Value, Label, Short string
	Style               lipgloss.Style
}

// Headline is one of the two numbers that matter most, in a box of its own:
// in large digits when they fit, Scale times as wide, with the smaller
// numbers that go with it under it.
type Headline struct {
	Title string
	Value string
	Style lipgloss.Style
	Scale int
	More  []Card
}

// minHeadline is the narrowest a headline box may be to stand next to the
// other: room for "1350h" in large digits.
const minHeadline = 19 + panelPad

// Headlines draws the two headline boxes on the grid: one in each column
// when there are two, else side by side across the page, else one under
// the other. Both are the same height.
func (g Grid) Headlines(a, b Headline) []string {
	lw, rw := g.Col, g.Col
	switch {
	case g.Two:
	case (g.W-Gutter)/2 >= minHeadline:
		lw = (g.W - Gutter + 1) / 2
		rw = g.W - Gutter - lw
	default:
		lw, rw = g.W, g.W
	}
	ma, mb := headlineModule(a, lw-panelPad), headlineModule(b, rw-panelPad)
	if lw == g.W {
		return join(panel(ma, lw, len(ma.Body)), panel(mb, rw, len(mb.Body)))
	}
	h := max(len(ma.Body), len(mb.Body))
	return sideBySide(panel(ma, lw, h), panel(mb, rw, h), lw, Gutter)
}

// headlineModule is h's box contents, inner wide: a blank line under the
// title, the number as large as fits, then the smaller numbers.
func headlineModule(h Headline, inner int) Module {
	body := []string{""}
	scale := max(1, h.Scale)
	for scale > 1 && bigWidth(h.Value, scale) > inner {
		scale--
	}
	if rows, ok := bigText(h.Value, scale); ok && bigWidth(h.Value, scale) <= inner {
		for _, r := range rows {
			body = append(body, h.Style.Render(r))
		}
	} else {
		body = append(body, h.Style.Render(h.Value))
	}
	more := func(short bool) []string {
		var out []string
		for _, c := range h.More {
			l := c.Label
			if short && c.Short != "" {
				l = c.Short
			}
			out = append(out, c.Style.Render(c.Value)+" "+muted.Render(l))
		}
		return flow(out, muted.Render(" · "), inner)
	}
	line := more(false)
	if len(line) > 1 {
		line = more(true)
	}
	return Module{Title: h.Title, Body: append(body, line...)}
}

// Frame lays a page out in exactly w x h: the head stays, the body scrolls
// under it, the key line sits at the bottom. It returns the largest useful
// scroll, so the caller can clamp.
func Frame(head, body, foot []string, w, h, scroll int) (string, int) {
	w, h = max(20, w), max(3, h)
	room := h - len(head) - len(foot)
	if room < 3 {
		// A very short window: the key line goes before the body does.
		foot = nil
		room = h - len(head)
	}
	room = max(1, room)
	maxScroll := max(0, len(body)-room)
	scroll = min(max(0, scroll), maxScroll)
	shown := body
	if len(body) > room {
		shown = append([]string(nil), body[scroll:scroll+room]...)
		// The hints keep a blank line from the page, whatever line the
		// window cuts at.
		if scroll > 0 {
			shown[0] = muted.Render("▲ more above: ↑ or k")
			if room > 6 {
				shown[1] = ""
			}
		}
		if scroll < maxScroll && room > 1 {
			shown[len(shown)-1] = muted.Render("▼ more below: ↓ or j")
			if room > 6 {
				shown[len(shown)-2] = ""
			}
		}
	}
	lines := append(append(append([]string{}, head...), shown...), foot...)
	// One width whatever is scrolled into view, so the centred page does
	// not move sideways.
	full := max(widest(head), widest(body), widest(foot))
	for i := range lines {
		lines[i] = pad(lines[i], full)
	}
	// Room to spare: the page sits a third of it down.
	if free := h - len(lines); free > 0 {
		lines = append(make([]string, free/3), lines...)
	}
	for len(lines) < h {
		lines = append(lines, "")
	}
	out := lipgloss.NewStyle().MaxWidth(w).Render(strings.Join(lines[:h], "\n"))
	return lipgloss.Place(w, h, lipgloss.Center, lipgloss.Top, out), maxScroll
}

// spread puts left at the start and right at the end of w columns, or
// right on its own line when they do not fit side by side.
func spread(left, right string, w int) []string {
	if right == "" {
		return []string{left}
	}
	if gap := w - lipgloss.Width(left) - lipgloss.Width(right); gap >= 3 {
		return []string{left + strings.Repeat(" ", gap) + right}
	}
	return []string{left, right}
}
