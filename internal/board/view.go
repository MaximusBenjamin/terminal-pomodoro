package board

import (
	"fmt"
	"strings"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/api"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/common"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/theme"
	"github.com/charmbracelet/lipgloss"
)

var (
	meStyle     = lipgloss.NewStyle().Foreground(theme.ColorAccent).Bold(true)
	friendStyle = lipgloss.NewStyle().Foreground(theme.ColorFg)
	liveStyle   = lipgloss.NewStyle().Foreground(theme.ColorSuccess)
	meBarStyle  = lipgloss.NewStyle().Foreground(theme.ColorAccent)
	barStyle    = lipgloss.NewStyle().Foreground(theme.ColorMagenta)
	trackStyle  = lipgloss.NewStyle().Foreground(theme.ColorBorder)
	headStyle   = lipgloss.NewStyle().Foreground(theme.ColorMuted)
	selTabStyle = lipgloss.NewStyle().Foreground(theme.ColorBg).Background(theme.ColorAccent).Bold(true).Padding(0, 1)
	tabStyle    = lipgloss.NewStyle().Foreground(theme.ColorMuted).Padding(0, 1)
	codeStyle   = lipgloss.NewStyle().Foreground(theme.ColorWarning).Bold(true)
	errStyle    = common.OvertimeStyle
	noticeStyle = lipgloss.NewStyle().Foreground(theme.ColorCyan)
	groupStyle  = common.TitleStyle
	muted       = common.MutedStyle
)

// View renders the tab.
func (m Model) View() string {
	w := max(20, m.width)
	var body string
	switch {
	case !m.groupsLoaded:
		body = muted.Render("Loading board...")
	case m.loadErr != "" && len(m.groups) == 0:
		body = strings.Join(flow([]string{errStyle.Render("Could not load the board:"), errStyle.Render(m.loadErr)}, " ", w), "\n") +
			"\n\n" + help("r", "try again")
	case len(m.groups) == 0:
		body = m.viewEmpty(w)
	default:
		body = m.viewBoard(w)
	}
	// Never wider than the tab: a long line would wrap and push the layout.
	body = lipgloss.NewStyle().MaxWidth(w).Render(body)
	return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center, body)
}

func help(key, desc string) string {
	return common.HelpKeyStyle.Render(key) + " " + common.HelpDescStyle.Render(desc)
}

// flow lays styled pieces out on as few lines as fit in width.
func flow(pieces []string, sep string, width int) []string {
	var lines []string
	cur := ""
	for _, p := range pieces {
		switch {
		case cur == "":
			cur = p
		case lipgloss.Width(cur+sep+p) <= width:
			cur += sep + p
		default:
			lines = append(lines, cur)
			cur = p
		}
	}
	if cur != "" {
		lines = append(lines, cur)
	}
	return lines
}

// footer is what goes under the board or the empty state: the text field
// while typing, else the last notice.
func (m Model) footer(w int) []string {
	switch {
	case m.mode != noInput:
		label := "New group name: "
		if m.mode == joinInput {
			label = "Join code: "
		}
		return []string{
			common.AccentStyle.Render(label) + m.input.View(),
			strings.Join(flow([]string{help("enter", "save"), help("esc", "cancel")}, "   ", w), "\n"),
		}
	case m.busy:
		return []string{muted.Render("Working...")}
	case m.notice != "":
		return flow(wordsStyled(m.notice, noticeStyle), " ", w)
	}
	return nil
}

// wordsStyled splits text into styled words, for flow.
func wordsStyled(text string, st lipgloss.Style) []string {
	var out []string
	for _, f := range strings.Fields(text) {
		out = append(out, st.Render(f))
	}
	return out
}

func (m Model) viewEmpty(w int) string {
	lines := []string{groupStyle.Render("Study with friends"), ""}
	lines = append(lines, flow(wordsStyled("See each other's hours today and this week, and who is studying right now.", lipgloss.NewStyle()), " ", min(w, 46))...)
	lines = append(lines, "")
	lines = append(lines, flow([]string{help("c", "create a group"), help("j", "join with a code")}, "      ", w)...)
	lines = append(lines, "")
	lines = append(lines, flow(wordsStyled("A friend who made a group can give you its code.", muted), " ", w)...)
	if f := m.footer(w); f != nil {
		lines = append(append(lines, ""), f...)
	}
	return lipgloss.NewStyle().Align(lipgloss.Center).Render(strings.Join(lines, "\n"))
}

func (m Model) viewBoard(w int) string {
	g := m.groups[m.sel]
	code := api.FormatJoinCode(g.JoinCode)

	// Above the table: group name, members, which of several groups; the
	// period switch.
	titleBits := []string{groupStyle.Render(CleanName(g.Name)),
		muted.Render(fmt.Sprintf("%d %s", g.Members, plural(g.Members, "member", "members")))}
	if len(m.groups) > 1 {
		titleBits = append(titleBits, muted.Render(fmt.Sprintf("group %d of %d", m.sel+1, len(m.groups))))
	}
	top := flow(titleBits, muted.Render("  ·  "), w)
	var tabs []string
	for _, p := range []Period{Week, Today} {
		st := tabStyle
		if p == m.period {
			st = selTabStyle
		}
		tabs = append(tabs, st.Render(p.String()))
	}
	top = append(top, "", strings.Join(tabs, " "), "")

	// Below: how to invite, the keys, then any notice or text field.
	var bottom []string
	if g.Members <= 1 {
		bottom = append(bottom, common.AccentStyle.Render("Only you so far."))
	}
	bottom = append(bottom, flow([]string{muted.Render("Invite friends with code"), codeStyle.Render(code)}, " ", w)...)
	if g.Members <= 1 || w >= 90 {
		bottom = append(bottom, flow(wordsStyled("They press j on this tab, or run: tpom group join "+code, muted), " ", w)...)
	}
	keys := []string{help("←/→", "today/week")}
	if len(m.groups) > 1 {
		keys = append(keys, help("g", "next group"))
	}
	keys = append(keys, help("c", "new group"), help("j", "join"), help("r", "refresh"))
	bottom = append(bottom, "")
	bottom = append(bottom, flow(keys, "   ", w)...)
	if m.boardFor == g.ID && m.loadErr != "" {
		bottom = append(bottom, flow(wordsStyled("Could not refresh: "+m.loadErr, errStyle), " ", w)...)
	}
	if f := m.footer(w); f != nil {
		bottom = append(append(bottom, ""), f...)
	}

	var table string
	switch {
	case m.boardFor != g.ID && m.loadErr != "":
		table = strings.Join(flow(wordsStyled("Could not load the board: "+m.loadErr, errStyle), " ", w), "\n")
	case m.boardFor != g.ID:
		table = muted.Render("Loading board...")
	default:
		// Rows get what is left of the height. When they do not all fit,
		// blank spacer lines go first.
		rows := BuildRows(m.members, m.period, m.now())
		room := m.height - len(top) - len(bottom) - 1
		for need := len(rows) + 1; room < need; room++ {
			var ok bool
			if top, ok = dropBlank(top); !ok {
				if bottom, ok = dropBlank(bottom); !ok {
					break
				}
			}
		}
		table = renderTable(rows, m.period, w, room)
	}

	center := lipgloss.NewStyle().Align(lipgloss.Center)
	parts := append(top, table, "")
	parts = append(parts, bottom...)
	return center.Render(strings.Join(parts, "\n"))
}

// dropBlank removes the first blank line, reporting whether there was one.
func dropBlank(lines []string) ([]string, bool) {
	for i, l := range lines {
		if l == "" {
			return append(lines[:i:i], lines[i+1:]...), true
		}
	}
	return lines, false
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// layout is which columns of the table fit, and how wide.
type layout struct {
	nameW, barW    int
	streak, other  bool
	live, liveLong bool // someone is studying; "studying 1h 20m" rather than "1h 20m"
}

const (
	rankW   = 3 // "10."
	dotW    = 2 // "● "
	hoursW  = 10
	otherW  = 8
	streakW = 7
)

func (l layout) width() int {
	w := rankW + 1 + dotW + l.nameW + hoursW
	if l.barW > 0 {
		w += 2 + l.barW
	}
	if l.other {
		w += 2 + otherW
	}
	if l.streak {
		w += 1 + streakW
	}
	switch {
	case l.live && l.liveLong:
		w += 2 + len("studying 10h 59m")
	case l.live:
		w += 2 + len("10h 59m")
	}
	return w
}

// planLayout fits the table in w: the bar narrows first, then the streak,
// the long live label, the other period's column and the bar go, then
// names shorten.
func planLayout(rows []Row, w int) layout {
	nameW, live := 4, false
	for _, r := range rows {
		nameW = max(nameW, lipgloss.Width(displayName(r)))
		live = live || r.Studying
	}
	l := layout{nameW: min(nameW, 22), barW: 30, streak: true, other: true, live: live, liveLong: true}
	if over := l.width() - w; over > 0 {
		l.barW = max(0, l.barW-over)
	}
	if l.barW < 8 {
		l.barW = 0
	}
	shortenNames := func(floor int) func(*layout) {
		return func(l *layout) {
			if over := l.width() - w; over > 0 {
				l.nameW = max(min(floor, l.nameW), l.nameW-over)
			}
		}
	}
	for _, step := range []func(*layout){
		func(l *layout) { l.streak = false },
		func(l *layout) { l.liveLong = false },
		shortenNames(12),
		func(l *layout) { l.other = false },
		shortenNames(6),
	} {
		if l.width() <= w {
			break
		}
		step(&l)
	}
	return l
}

func pad(s string, n int, right bool) string {
	gap := max(0, n-lipgloss.Width(s))
	if right {
		return strings.Repeat(" ", gap) + s
	}
	return s + strings.Repeat(" ", gap)
}

// renderTable renders ranked rows in at most w columns and maxLines lines
// (header included; at least the header and one row).
func renderTable(rows []Row, p Period, w, maxLines int) string {
	if len(rows) == 0 {
		return muted.Render("Nobody here yet.")
	}
	l := planLayout(rows, w)
	other := Today
	if p == Today {
		other = Week
	}
	maxH := 0.0
	for _, r := range rows {
		maxH = max(maxH, r.Hours(p))
	}

	h := pad("", rankW+1+dotW+l.nameW, false)
	if l.barW > 0 {
		h += "  " + pad("", l.barW, false)
	}
	h += pad(p.String(), hoursW, true)
	if l.other {
		h += "  " + pad(shortLabel(other), otherW, true)
	}
	if l.streak {
		h += " " + pad("Streak", streakW, true)
	}
	lines := []string{headStyle.Render(strings.TrimRight(h, " "))}

	shown := len(rows)
	if maxLines > 0 && shown+1 > maxLines {
		shown = max(1, maxLines-2) // header, rows, "and N more"
	}
	for i, r := range rows[:shown] {
		hours := r.Hours(p)
		rank := fmt.Sprintf("%d.", r.Rank)
		if i > 0 && rows[i-1].Rank == r.Rank {
			rank = "" // a tie: the rank shows once
		}
		dot := "  "
		if r.Studying {
			dot = liveStyle.Render("●") + " "
		}
		nameS := friendStyle
		if r.IsMe {
			nameS = meStyle
		}
		line := headStyle.Render(pad(rank, rankW, true)) + " " + dot +
			nameS.Render(pad(truncate(displayName(r), l.nameW), l.nameW, false))
		if l.barW > 0 {
			line += "  " + bar(hours, maxH, l.barW, r.IsMe)
		}
		valS := common.AccentStyle
		if hours == 0 {
			valS = muted
		}
		line += valS.Render(pad(FormatHours(hours), hoursW, true))
		if l.other {
			line += "  " + muted.Render(pad(FormatHours(r.Hours(other)), otherW, true))
		}
		if l.streak {
			s := "–"
			if r.Streak > 0 {
				s = fmt.Sprintf("%dd", r.Streak)
			}
			line += " " + muted.Render(pad(s, streakW, true))
		}
		if r.Studying {
			label := FormatFor(r.For)
			if l.liveLong {
				label = "studying " + label
			}
			line += "  " + liveStyle.Render(label)
		}
		lines = append(lines, line)
	}
	if shown < len(rows) {
		lines = append(lines, muted.Render(fmt.Sprintf("… %d more: make the window taller", len(rows)-shown)))
	}
	// Pad every line to one width so the centred block keeps its columns.
	width := 0
	for _, ln := range lines {
		width = max(width, lipgloss.Width(ln))
	}
	for i := range lines {
		lines[i] = pad(lines[i], width, false)
	}
	return strings.Join(lines, "\n")
}

func shortLabel(p Period) string {
	if p == Today {
		return "Today"
	}
	return "Week"
}

func displayName(r Row) string {
	if r.IsMe {
		return r.Name + " (you)"
	}
	return r.Name
}

func truncate(s string, n int) string {
	if lipgloss.Width(s) <= n {
		return s
	}
	rs := []rune(s)
	for len(rs) > 0 && lipgloss.Width(string(rs))+1 > n {
		rs = rs[:len(rs)-1]
	}
	return string(rs) + "…"
}

// bar draws hours as a share of the leader's: a heavy line on a light
// track, in half cells.
func bar(h, maxH float64, w int, me bool) string {
	if w <= 0 {
		return ""
	}
	halves := 0
	if maxH > 0 {
		halves = int(h/maxH*float64(w*2) + 0.5)
	}
	if h > 0 && halves == 0 {
		halves = 1
	}
	filled := strings.Repeat("━", halves/2)
	if halves%2 == 1 {
		filled += "╸"
	}
	style := barStyle
	if me {
		style = meBarStyle
	}
	track := strings.Repeat("─", max(0, w-lipgloss.Width(filled)))
	return style.Render(filled) + trackStyle.Render(track)
}
