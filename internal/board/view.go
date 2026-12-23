package board

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/common"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/profile"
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
	levelStyle  = lipgloss.NewStyle().Foreground(theme.ColorMagenta)
	fireStyle   = lipgloss.NewStyle().Foreground(theme.ColorOrange)
	errStyle    = common.OvertimeStyle
	noticeStyle = lipgloss.NewStyle().Foreground(theme.ColorCyan)
	titleStyle  = common.TitleStyle
	muted       = common.MutedStyle
	selBg       = theme.ColorBgLight
)

// View renders the tab.
func (m Model) View() string {
	w := max(20, m.width)
	var body string
	switch {
	case m.offline:
		body = m.viewOffline(w)
	case !m.loaded && m.loadErr != "":
		body = strings.Join(flow(wordsStyled("Could not load the board: "+m.loadErr, errStyle), " ", w), "\n") +
			"\n\n" + help("r", "try again")
	case !m.loaded:
		body = muted.Render("Loading board...")
	case m.open:
		out, _ := m.renderProfile()
		return out
	default:
		// The board sits a third of the free height down: at the top of a
		// small window, never lost at the top of a tall one. A message
		// above the table does not move it.
		body = lipgloss.NewStyle().MaxWidth(w).MaxHeight(max(1, m.height)).Render(m.viewBoard(w))
		quiet := m
		quiet.notice = ""
		free := m.height - lipgloss.Height(quiet.viewBoard(w))
		top := max(0, min(free/3, m.height-lipgloss.Height(body)))
		body = strings.Repeat("\n", top) + body
		return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Top, body)
	}
	// Never wider than the tab: a long line would wrap and push the layout.
	body = lipgloss.NewStyle().MaxWidth(w).Render(body)
	return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center, body)
}

// renderProfile draws the selected person's profile, and how far it
// scrolls.
func (m Model) renderProfile() (string, int) {
	w, h := max(20, m.width), max(3, m.height)
	c := m.profiles[m.selected]
	if c == nil || !c.ok {
		var lines []string
		switch {
		case c != nil && c.err != "" && !c.loading:
			lines = append(flow(wordsStyled("Could not load this profile: "+c.err, errStyle), " ", w), "",
				help("r", "try again")+"   "+help("esc", "back"))
		default:
			lines = []string{muted.Render("Loading " + m.selectedName() + "'s profile..."), "", help("esc", "back")}
		}
		return lipgloss.Place(w, h, lipgloss.Center, lipgloss.Center, strings.Join(lines, "\n")), 0
	}
	keys := []string{help("esc", "back"), help("←/→", "previous/next person"), help("↑/↓", "scroll")}
	if !c.profile.IsMe {
		keys = append(keys, help("p", "your profile"))
	}
	hint := fitKeys(keys, w)
	errText := ""
	if c.err != "" {
		errText = c.err
	}
	return profile.Render(profile.Screen{
		Profile: c.profile, Now: m.now(), Width: w, Height: h,
		Scroll: m.scroll, Hint: hint, Loading: c.loading, Err: errText,
	})
}

func (m Model) selectedName() string {
	for _, mb := range m.members {
		if mb.UserID == m.selected {
			return CleanName(mb.DisplayName)
		}
	}
	return "this person"
}

func help(key, desc string) string {
	return common.HelpKeyStyle.Render(key) + " " + common.HelpDescStyle.Render(desc)
}

// fitKeys puts as many key hints on one line as fit, first ones first.
func fitKeys(keys []string, w int) string {
	line := ""
	for _, k := range keys {
		next := k
		if line != "" {
			next = line + "   " + k
		}
		if lipgloss.Width(next) > w {
			break
		}
		line = next
	}
	return line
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

// wordsStyled splits text into styled words, for flow.
func wordsStyled(text string, st lipgloss.Style) []string {
	var out []string
	for _, f := range strings.Fields(text) {
		out = append(out, st.Render(f))
	}
	return out
}

// viewOffline is the tab without an account: what the board is, and how
// to sign in.
func (m Model) viewOffline(w int) string {
	lines := []string{titleStyle.Render("Study with friends"), ""}
	lines = append(lines, flow(wordsStyled("Everyone using tpom, ranked by hours this week and all time, with a profile for each person.", lipgloss.NewStyle()), " ", min(w, 46))...)
	lines = append(lines, "")
	lines = append(lines, flow(wordsStyled("You are using tpom offline. The board needs an account. When you sign in, the hours you studied here come with you.", muted), " ", min(w, 46))...)
	lines = append(lines, "", help("s", "sign in or create an account"))
	if m.notice != "" {
		lines = append(append(lines, ""), flow(wordsStyled(m.notice, noticeStyle), " ", min(w, 46))...)
	}
	return lipgloss.NewStyle().Align(lipgloss.Center).Render(strings.Join(lines, "\n"))
}

func (m Model) viewBoard(w int) string {
	top := flow([]string{titleStyle.Render("Everyone"),
		muted.Render(fmt.Sprintf("%d %s", len(m.members), plural(len(m.members), "person", "people")))}, muted.Render("  ·  "), w)
	if m.notice != "" {
		top = append(append(top, ""), flow(wordsStyled(m.notice, noticeStyle), " ", w)...)
	}
	top = append(top, "")

	focus := BuildRows(m.members, m.period, m.now())
	other := BuildRows(m.members, m.period.Other(), m.now())
	both := planBoth(focus, w)

	var live []string
	if both {
		// A single table has its own "studying" column.
		live = m.liveLine(focus, w)
	}
	preview := m.previewLine(focus, w)
	keys := []string{help("↑/↓", "choose"), help("enter", "profile")}
	if both {
		keys = append(keys, help("←/→", "switch board"))
	} else {
		keys = append(keys, help("←/→", strings.ToLower(m.period.Other().String())))
	}
	keys = append(keys, help("p", "you"), help("r", "refresh"))
	tail := []string{"", fitKeys(keys, w)}
	if m.loadErr != "" {
		tail = append(tail, flow(wordsStyled("Could not refresh: "+m.loadErr, errStyle), " ", w)...)
	}

	// Short windows: the blank lines go first, then the live line, then the
	// preview; the table and the keys stay.
	gapUnder := true
	under := func() []string {
		var u []string
		if gapUnder && len(live)+len(preview) > 0 {
			u = append(u, "")
		}
		return append(append(u, live...), preview...)
	}
	used := func() int { return len(top) + len(under()) + len(tail) }
	for need := len(focus) + 1; m.height-used() < need; {
		var ok bool
		if top, ok = dropBlank(top); ok {
			continue
		}
		if tail, ok = dropBlank(tail); ok {
			continue
		}
		if gapUnder && len(live)+len(preview) > 0 {
			gapUnder = false
			continue
		}
		if len(live) > 0 {
			live = nil
			continue
		}
		if len(preview) > 0 {
			preview = nil
			continue
		}
		break
	}
	maxLines := m.height - used()

	var table string
	if both {
		gap := 4
		tw := (w - gap) / 2
		// This week stays left and all time right; the focus moves.
		week, all := focus, other
		if m.period == AllTime {
			week, all = other, focus
		}
		left := renderTable(week, Week, m.period == Week, m.selected, tw, maxLines, false)
		right := renderTable(all, AllTime, m.period == AllTime, m.selected, tw, maxLines, false)
		table = lipgloss.JoinHorizontal(lipgloss.Top, left, strings.Repeat(" ", gap), right)
	} else {
		table = renderTable(focus, m.period, true, m.selected, w, maxLines, true)
	}

	parts := append(top, table)
	parts = append(parts, under()...)
	parts = append(parts, tail...)
	return lipgloss.NewStyle().Align(lipgloss.Center).Render(strings.Join(parts, "\n"))
}

// liveLine lists who is studying now, longest first, on one line.
func (m Model) liveLine(rows []Row, w int) []string {
	var studying []Row
	for _, r := range rows {
		if r.Studying {
			studying = append(studying, r)
		}
	}
	if len(studying) == 0 {
		return nil
	}
	for i := 1; i < len(studying); i++ {
		for j := i; j > 0 && studying[j].For > studying[j-1].For; j-- {
			studying[j], studying[j-1] = studying[j-1], studying[j]
		}
	}
	line := liveStyle.Render("● studying now")
	for i, r := range studying {
		item := friendStyle.Render(truncate(r.Name, 16)) + " " + liveStyle.Render(FormatFor(r.For))
		sep := "  "
		if i > 0 {
			sep = muted.Render(" · ")
		}
		if lipgloss.Width(line+sep+item) > w {
			if rest := fmt.Sprintf(" +%d", len(studying)-i); lipgloss.Width(line+rest) <= w {
				line += muted.Render(rest)
			}
			break
		}
		line += sep + item
	}
	return []string{line}
}

// previewLine sums up the highlighted person: level, hours, and, once their
// profile has been read, streak and main subject.
func (m Model) previewLine(rows []Row, w int) []string {
	i := indexOf(rows, m.selected)
	if i < 0 {
		return nil
	}
	r := rows[i]
	lvl := profile.LevelFor(r.Total)
	name := r.Name
	if r.IsMe {
		name += " (you)"
	}
	pieces := []string{
		common.AccentStyle.Render("▸ ") + friendStyle.Bold(true).Render(truncate(name, 22)),
		levelStyle.Render(fmt.Sprintf("Lv %d %s", lvl.N, lvl.Title)),
		muted.Render(FormatHours(r.Total) + " total"),
	}
	if c := m.profiles[r.UserID]; c != nil && c.ok {
		if c.profile.CurrentStreak > 0 {
			pieces = append(pieces, fireStyle.Render(fmt.Sprintf("%dd streak", c.profile.CurrentStreak)))
		}
		if s, ok := profile.TopSubject(c.profile); ok {
			pieces = append(pieces, muted.Render("mostly ")+friendStyle.Render(truncate(profile.CleanName(s.Name), 20)))
		}
	}
	line := ""
	for _, p := range pieces {
		next := p
		if line != "" {
			next = line + muted.Render(" · ") + p
		}
		if lipgloss.Width(next) > w {
			break
		}
		line = next
	}
	return []string{line}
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

// layout is how wide each part of a table is.
type layout struct {
	rankW       int // as wide as the highest rank and its point
	nameW, barW int
	live        bool // a "studying 1h 20m" column, only in a single table
	liveLong    bool
}

const (
	minRankW = 3 // "10."
	markW    = 3 // "▸● ": the cursor, then the studying dot
	hoursW   = 7 // "1363h", "12.5h"
	maxBarW  = 40
)

// rankWidth is how wide the rank column has to be for rows.
func rankWidth(rows []Row) int {
	top := 0
	for _, r := range rows {
		top = max(top, r.Rank)
	}
	return max(minRankW, len(strconv.Itoa(top))+1)
}

func (l layout) width() int {
	w := l.rankW + 1 + markW + l.nameW + 1 + hoursW
	if l.barW > 0 {
		w += l.barW + 1
	}
	switch {
	case l.live && l.liveLong:
		w += 2 + len("studying 10h 59m")
	case l.live:
		w += 2 + len("10h 59m")
	}
	return w
}

// planLayout fits a table in w: names up to 22 wide, then a bar into the
// spare room. Short of room the bar goes, names shorten, and "studying"
// shortens to the time alone.
func planLayout(rows []Row, w int, single bool) layout {
	nameW, live := 4, false
	for _, r := range rows {
		nameW = max(nameW, lipgloss.Width(displayName(r)))
		live = live || r.Studying
	}
	l := layout{rankW: rankWidth(rows), nameW: min(nameW, 22), live: single && live, liveLong: true}
	if l.width() > w && l.live {
		l.liveLong = false
	}
	if over := l.width() - w; over > 0 {
		l.nameW = max(6, l.nameW-over)
	}
	// A bar of at least 8 is worth names down to 12 wide.
	if spare := w - l.width() - 1; spare < 8 && l.nameW > 12 {
		l.nameW = max(12, l.nameW-(8-spare))
	}
	if spare := w - l.width() - 1; spare >= 6 {
		l.barW = min(maxBarW, spare)
	}
	return l
}

// planBoth reports whether the two leaderboards fit side by side, each with
// names of 10 and a bar of 8.
func planBoth(rows []Row, w int) bool {
	// Measured with the narrowest rank column: a longer board shortens its
	// bars and names, and keeps both tables.
	need := layout{rankW: minRankW, nameW: 10, barW: 8}.width()
	return (w-4)/2 >= need && len(rows) > 0
}

func pad(s string, n int, right bool) string {
	gap := max(0, n-lipgloss.Width(s))
	if right {
		return strings.Repeat(" ", gap) + s
	}
	return s + strings.Repeat(" ", gap)
}

// window picks which rows show in maxLines lines (heading included),
// keeping the selected row in view. above and below are how many rows are
// left out on each side (each takes a line saying so).
func window(n, sel, maxLines int) (start, end, above, below int) {
	if maxLines <= 0 || n+1 <= maxLines {
		return 0, n, 0, 0
	}
	k := max(1, maxLines-1)
	// Room for the "more" lines it needs.
	for {
		start = min(max(0, sel-k/2), max(0, n-k))
		end = min(n, start+k)
		extra := 0
		if start > 0 {
			extra++
		}
		if end < n {
			extra++
		}
		if k+extra <= maxLines-1 || k == 1 {
			return start, end, start, n - end
		}
		k--
	}
}

// renderTable draws one leaderboard in at most w columns and maxLines
// lines: a heading, then rank, name, bar and hours. The selected person is
// highlighted, with a marker when this board has the focus.
func renderTable(rows []Row, p Period, focused bool, selected string, w, maxLines int, single bool) string {
	if len(rows) == 0 {
		return muted.Render("Nobody here yet.")
	}
	l := planLayout(rows, w, single)
	maxH := 0.0
	for _, r := range rows {
		maxH = max(maxH, r.Hours(p))
	}

	var head string
	if focused {
		head = common.AccentStyle.Bold(true).Render("▾ " + p.String())
	} else {
		head = headStyle.Render("  " + p.String())
	}
	head = pad(head, l.width()-hoursW-liveExtra(l), false) + headStyle.Render(pad("hours", hoursW, true))
	if l.live && !l.liveLong {
		head += headStyle.Render("  now") // the times alone need a heading
	}
	lines := []string{head}

	sel := indexOf(rows, selected)
	me := -1
	for i, r := range rows {
		if r.IsMe {
			me = i
		}
	}
	start, end, above, below := window(len(rows), max(0, sel), maxLines)
	// Your own row stays in view: it takes a line of its own, at its side.
	pinned := me >= 0 && (me < start || me >= end) && maxLines > 3
	if pinned {
		start, end, above, below = window(len(rows), max(0, sel), maxLines-1)
		if me >= start && me < end {
			pinned = false
		}
	}
	if pinned && me < start {
		lines = append(lines, renderRow(rows[me], p, l, maxH, me == sel, focused))
		above--
	}
	if above > 0 {
		lines = append(lines, muted.Render(fmt.Sprintf("%*s↑ %d more", l.rankW+1, "", above)))
	}
	for i := start; i < end; i++ {
		lines = append(lines, renderRow(rows[i], p, l, maxH, i == sel, focused))
	}
	if pinned && me >= end {
		below--
	}
	if below > 0 {
		lines = append(lines, muted.Render(fmt.Sprintf("%*s↓ %d more", l.rankW+1, "", below)))
	}
	if pinned && me >= end {
		lines = append(lines, renderRow(rows[me], p, l, maxH, me == sel, focused))
	}
	// One width for every line so the centred block keeps its columns.
	width := l.width()
	for _, ln := range lines {
		width = max(width, lipgloss.Width(ln))
	}
	for i := range lines {
		lines[i] = pad(lines[i], width, false)
	}
	return strings.Join(lines, "\n")
}

func liveExtra(l layout) int {
	return l.width() - layout{rankW: l.rankW, nameW: l.nameW, barW: l.barW}.width()
}

// renderRow draws one person. The selected row has a lighter background.
func renderRow(r Row, p Period, l layout, maxH float64, selected, focused bool) string {
	on := func(st lipgloss.Style) lipgloss.Style {
		if selected {
			return st.Background(selBg)
		}
		return st
	}
	sp := func(n int) string { return on(lipgloss.NewStyle()).Render(strings.Repeat(" ", max(0, n))) }

	mark := sp(1)
	if selected && focused {
		mark = on(common.AccentStyle).Render("▸")
	}
	if r.Studying {
		mark += on(liveStyle).Render("●") + sp(1)
	} else {
		mark += sp(2)
	}
	nameS := friendStyle
	if r.IsMe {
		nameS = meStyle
	}
	if selected && focused {
		nameS = nameS.Bold(true)
	}
	name := fitName(r, l.nameW)
	line := on(headStyle).Render(pad(fmt.Sprintf("%d.", r.Rank), l.rankW, true)) + sp(1) + mark +
		on(nameS).Render(name) + sp(l.nameW-lipgloss.Width(name)+1)
	if l.barW > 0 {
		line += bar(r.Hours(p), maxH, l.barW, r.IsMe, on) + sp(1)
	}
	h := r.Hours(p)
	st := muted
	if h > 0 {
		st = common.AccentStyle
	}
	line += on(st).Render(pad(FormatHours(h), hoursW, true))
	if l.live {
		if r.Studying {
			label := FormatFor(r.For)
			if l.liveLong {
				label = "studying " + label
			}
			line += sp(2) + on(liveStyle).Render(label)
			line += sp(liveExtra(l) - 2 - lipgloss.Width(label))
		} else {
			line += sp(liveExtra(l))
		}
	}
	return line
}

func displayName(r Row) string {
	if r.IsMe {
		return r.Name + " (you)"
	}
	return r.Name
}

// fitName fits a row's name in n columns, with " (you)" when it fits.
func fitName(r Row, n int) string {
	if !r.IsMe {
		return truncate(r.Name, n)
	}
	// Short of room, a shortened name keeps "(you)" while at least four
	// letters of it fit; then the name alone (your row is coloured anyway).
	const you = " (you)"
	switch {
	case lipgloss.Width(r.Name)+len(you) <= n:
		return r.Name + you
	case lipgloss.Width(r.Name) <= n:
		return r.Name // whole, coloured as yours, rather than "Dev T… (you)"
	case n-len(you) >= 5:
		return truncate(r.Name, n-len(you)) + you
	}
	return truncate(r.Name, n)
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
func bar(h, maxH float64, w int, me bool, on func(lipgloss.Style) lipgloss.Style) string {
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
	return on(style).Render(filled) + on(trackStyle).Render(track)
}
