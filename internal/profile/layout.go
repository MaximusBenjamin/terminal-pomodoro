package profile

import (
	"strings"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/theme"
	"github.com/charmbracelet/lipgloss"
)

// The page grid, shared by profiles and the Stats tab: a header, a row of
// cards, then modules in boxes. With room, two columns of equal width split
// the page in the middle; a module either fills one column or spans both,
// and the two modules of a row have the same height. Without room, one
// column of full-width modules.

// Gutter is the space between the columns, and between cards.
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
	// One column: as wide as three cards of equal width make it, and an
	// even number of columns narrower, so it stays centred.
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

// Card is one number in the row of cards.
type Card struct {
	Value, Label string
	Style        lipgloss.Style
}

// Cards draws the numbers as a row of boxes on the grid: three to a column
// when there are two columns, so the gap between the third and fourth is
// the gutter; else six across, or three and three, or plain text when even
// that does not fit.
func (g Grid) Cards(cs []Card) []string {
	const minW = 11 // "this week" and a border
	if g.Two && len(cs) == 6 {
		return sideBySide(cardRow(cs[:3], g.Col), cardRow(cs[3:], g.Col), g.Col, Gutter)
	}
	n := len(cs)
	switch {
	case (g.W-(n-1)*Gutter)/n >= minW:
		return cardRow(cs, g.W)
	case n > 3 && (g.W-2*Gutter)/3 >= minW:
		// Three and three, the second row right under the first.
		return append(cardRow(cs[:3], g.W), cardRow(cs[3:], g.W)...)
	}
	var pieces []string
	for _, c := range cs {
		pieces = append(pieces, c.Style.Render(c.Value)+" "+muted.Render(c.Label))
	}
	return flow(pieces, muted.Render(" · "), g.W)
}

// cardRow spreads cards over exactly w columns, Gutter apart.
func cardRow(cs []Card, w int) []string {
	n := len(cs)
	base, extra := (w-(n-1)*Gutter)/n, (w-(n-1)*Gutter)%n
	var boxes []string
	for i, c := range cs {
		cw := base
		if i < extra {
			cw++
		}
		box := lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(theme.ColorBorder).
			Align(lipgloss.Center).Width(cw - 2).
			Render(c.Style.Render(truncate(c.Value, cw-2)) + "\n" + muted.Render(truncate(c.Label, cw-2)))
		boxes = append(boxes, box)
		if i < n-1 {
			boxes = append(boxes, strings.Repeat(" ", Gutter))
		}
	}
	return strings.Split(lipgloss.JoinHorizontal(lipgloss.Top, boxes...), "\n")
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
