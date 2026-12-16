package board

import (
	"fmt"
	"strings"
	"time"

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
	case m.offline:
		body = m.viewOffline(w)
	case !m.groupsLoaded:
		body = muted.Render("Loading board...")
	case m.loadErr != "" && len(m.groups) == 0:
		body = strings.Join(flow([]string{errStyle.Render("Could not load the board:"), errStyle.Render(m.loadErr)}, " ", w), "\n") +
			"\n\n" + help("r", "try again")
	case len(m.groups) == 0:
		body = m.viewEmpty(w)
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
		label, action := "New group name: ", "create"
		limit := "up to 40 characters"
		if m.mode == joinInput {
			label, action, limit = "Join code: ", "join", ""
		}
		var lines []string
		if m.notice != "" {
			lines = flow(wordsStyled(m.notice, errStyle), " ", w)
		}
		return append(lines,
			common.AccentStyle.Render(label)+m.inputView(w-lipgloss.Width(label)),
			strings.Join(flow(nonEmpty(help("enter", action), help("esc", "cancel"), muted.Render(limit)), "   ", w), "\n"),
		)
	case m.busy:
		return []string{muted.Render("Working...")}
	case m.notice != "":
		return flow(wordsStyled(m.notice, noticeStyle), " ", w)
	}
	return nil
}

// nonEmpty drops the pieces that render as nothing.
func nonEmpty(pieces ...string) []string {
	var out []string
	for _, p := range pieces {
		if lipgloss.Width(p) > 0 {
			out = append(out, p)
		}
	}
	return out
}

// inputView draws the text field in at most w columns.
func (m Model) inputView(w int) string {
	in := m.input
	in.Width = max(8, min(40, w-3))
	return in.View()
}

// wordsStyled splits text into styled words, for flow.
func wordsStyled(text string, st lipgloss.Style) []string {
	var out []string
	for _, f := range strings.Fields(text) {
		out = append(out, st.Render(f))
	}
	return out
}

// viewOffline is the tab without an account: what groups are, and how to
// sign in.
func (m Model) viewOffline(w int) string {
	lines := []string{groupStyle.Render("Study with friends"), ""}
	lines = append(lines, flow(wordsStyled("See each other's hours today and this week, and who is studying right now.", lipgloss.NewStyle()), " ", min(w, 46))...)
	lines = append(lines, "")
	lines = append(lines, flow(wordsStyled("You are using tpom offline. Groups need an account. When you sign in, the hours you studied here come with you.", muted), " ", min(w, 46))...)
	lines = append(lines, "", help("s", "sign in or create an account"))
	if m.notice != "" {
		lines = append(append(lines, ""), flow(wordsStyled(m.notice, noticeStyle), " ", min(w, 46))...)
	}
	return lipgloss.NewStyle().Align(lipgloss.Center).Render(strings.Join(lines, "\n"))
}

func (m Model) viewEmpty(w int) string {
	lines := []string{groupStyle.Render("Study with friends"), ""}
	lines = append(lines, flow(wordsStyled("See each other's hours today and this week, and who is studying right now.", lipgloss.NewStyle()), " ", min(w, 46))...)
	lines = append(lines, "")
	lines = append(lines, flow([]string{help("c", "create a group"), help("j", "join with a code")}, "      ", w)...)
	lines = append(lines, "")
	lines = append(lines, flow(wordsStyled("A friend who made a group can give you its code.", muted), " ", min(w, 30))...)
	if f := m.footer(w); f != nil {
		lines = append(append(lines, ""), f...)
	}
	return lipgloss.NewStyle().Align(lipgloss.Center).Render(strings.Join(lines, "\n"))
}

func (m Model) viewBoard(w int) string {
	g := m.groups[m.sel]
	code := api.FormatJoinCode(g.JoinCode)

	// Above the table: group name, members, which of several groups; then
	// the last message ("Joined Study Crew.") where it is seen.
	titleBits := []string{groupStyle.Render(CleanName(g.Name)),
		muted.Render(fmt.Sprintf("%d %s", g.Members, plural(g.Members, "member", "members")))}
	if len(m.groups) > 1 {
		titleBits = append(titleBits, muted.Render(fmt.Sprintf("group %d of %d", m.sel+1, len(m.groups))))
	}
	top := flow(titleBits, muted.Render("  ·  "), w)
	if m.mode == noInput {
		if f := m.footer(w); f != nil {
			top = append(append(top, ""), f...)
		}
	}
	top = append(top, "")

	// Below: a legend for what the table shows, how to invite, the keys,
	// then the text field while typing. The legend and the invite hint are
	// the first to go when the window is short.
	var legend []string
	var invite, hint []string
	if g.Members <= 1 {
		invite = append(invite, common.AccentStyle.Render("Only you so far."))
	}
	invite = append(invite, flow([]string{muted.Render("Invite friends with code"), codeStyle.Render(code)}, " ", w)...)
	if g.Members <= 2 {
		hint = flow(wordsStyled("They press j on the Board tab, or run: tpom group join "+code, muted), " ", w)
	}
	share := m.sharing(g, w)
	keys := []string{help("←/→", "rank by today/week")}
	if len(m.groups) > 1 {
		keys = append(keys, help("g", "next group"))
	}
	shareKey := help("s", "hide studying now")
	if !g.ShareLive {
		shareKey = help("s", "show studying now")
	}
	keys = append(keys, shareKey, help("c", "new group"), help("j", "join"), help("x", "leave"), help("r", "refresh"))
	tail := append([]string{""}, flow(keys, "   ", w)...)
	if m.confirmLeave {
		tail = append([]string{""}, m.leaveQuestion(g, w)...)
	}
	if m.boardFor == g.ID && m.loadErr != "" {
		tail = append(tail, flow(wordsStyled("Could not refresh: "+m.loadErr, errStyle), " ", w)...)
	}
	if m.mode != noInput {
		tail = append(append(tail, ""), m.footer(w)...)
	}

	var table string
	switch {
	case m.boardFor != g.ID && m.loadErr != "":
		table = strings.Join(flow(wordsStyled("Could not load the board: "+m.loadErr, errStyle), " ", w), "\n")
	case m.boardFor != g.ID:
		table = muted.Render("Loading board...")
	default:
		// Rows get what is left of the height. When they do not all fit,
		// blank lines go first, then the invite hint.
		rows := BuildRows(m.members, m.period, m.now())
		compact := false
		legend = legendFor(planLayout(rows, w), w)
		used := func() int { return len(top) + len(legend) + 1 + len(invite) + len(share) + len(hint) + len(tail) }
		for need := len(rows) + 1; m.height-used() < need; {
			var ok bool
			if top, ok = dropBlank(top); ok {
				continue
			}
			if tail, ok = dropBlank(tail); ok {
				continue
			}
			if len(legend) > 0 {
				legend = nil
				continue
			}
			if len(hint) > 0 {
				hint = nil
				continue
			}
			// Rows matter more than the reminders below them: the code and
			// what the group sees shrink to one short line, then go.
			if !compact {
				compact = true
				invite, share = nil, flow(append([]string{muted.Render("Code"), codeStyle.Render(code) + muted.Render(" ·")}, m.sharingShort(g)...), " ", w)
				continue
			}
			if len(share) > 0 {
				share = nil
				continue
			}
			break
		}
		table = renderTable(rows, m.period, w, m.height-used())
	}

	parts := append(top, table)
	parts = append(parts, legend...)
	parts = append(parts, "")
	parts = append(parts, invite...)
	parts = append(parts, hint...)
	parts = append(parts, share...)
	parts = append(parts, tail...)
	return lipgloss.NewStyle().Align(lipgloss.Center).Render(strings.Join(parts, "\n"))
}

// sharing says what this group sees of you, with the key to change it.
func (m Model) sharing(g api.Group, w int) []string {
	var words []string
	if g.ShareLive {
		words = append(wordsStyled("This group sees your hours per day, your streak, and when you are", muted), liveStyle.Render("studying"), liveStyle.Render("now."))
	} else {
		words = wordsStyled("This group sees your hours per day and your streak, not when you are studying now.", muted)
	}
	lines := flow(words, " ", w)
	if g.PublicSlug != nil && g.SharePublic {
		lines = append(lines, flow(wordsStyled("You also appear on its public board.", muted), " ", w)...)
	}
	return lines
}

// sharingShort is what the group sees, in a few words for a small window.
func (m Model) sharingShort(g api.Group) []string {
	if g.ShareLive {
		return append(wordsStyled("sees your hours, streak,", muted), liveStyle.Render("studying"), liveStyle.Render("now"))
	}
	return wordsStyled("sees your hours, streak; not studying now", muted)
}

// leaveQuestion asks before leaving the group.
func (m Model) leaveQuestion(g api.Group, w int) []string {
	head := common.WarningStyle.Render("Leave " + CleanName(g.Name) + "?")
	var q []string
	if g.Members <= 1 {
		q = append(q, wordsStyled("You are its only member: after you leave, nobody sees it.", muted)...)
	} else {
		q = append(q, wordsStyled("Its members stop seeing your hours.", muted)...)
	}
	q = append(q, wordsStyled("To come back you need the code "+api.FormatJoinCode(g.JoinCode)+".", muted)...)
	if !g.ShareLive {
		q = append(q, wordsStyled("If you rejoin, it sees when you are studying again until you hide it.", muted)...)
	}
	lines := append([]string{head}, flow(q, " ", w)...)
	return append(lines, strings.Join(flow([]string{help("y", "leave"), help("any other key", "stay")}, "   ", w), "\n"))
}

// legendFor explains the marks of the table, only those it shows.
func legendFor(l layout, w int) []string {
	items := []string{common.AccentStyle.Render("▾") + muted.Render(" ranked column")}
	if l.live {
		items = append(items, liveStyle.Render("●")+muted.Render(" studying now (counted in the hours)"))
	}
	if l.barW > 0 {
		items = append(items, muted.Render("bars: hours next to the top"))
	}
	if l.streak {
		items = append(items, muted.Render("streak: days in a row"))
	}
	if l.days {
		items = append(items, muted.Render("M–S: their own days,")+" "+liveStyle.Render("█")+muted.Render(" = daily goal met"))
	}
	return append([]string{""}, flow(items, muted.Render("   "), w)...)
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
	hoursW         int  // 9, or 7 when narrow
	days           bool // this week day by day, when wide
	streak, other  bool // other: the column of the period not ranked by
	live, liveLong bool // someone is studying; "studying 1h 20m" rather than "1h 20m"
}

const (
	rankW   = 3 // "10."
	dotW    = 2 // "● "
	streakW = 7
	daysW   = 13 // "M T W T F S S"
	maxBarW = 50
)

func (l layout) width() int {
	w := rankW + 1 + dotW + l.nameW + l.hoursW
	if l.barW > 0 {
		w += 2 + l.barW
	}
	if l.other {
		w += 1 + l.hoursW
	}
	if l.streak {
		w += 1 + streakW
	}
	if l.days {
		w += 2 + daysW
	}
	switch {
	case l.live && l.liveLong:
		w += 2 + len("studying 10h 59m")
	case l.live:
		w += 2 + len("10h 59m")
	}
	return w
}

// planLayout fits the table in w. The day-by-day week shows only when wide,
// and the bar grows into spare room. When narrow, the bar narrows first,
// then the streak goes, names shorten, the hour columns tighten, the other
// period's column goes, and last "studying" shortens to the time alone.
func planLayout(rows []Row, w int) layout {
	nameW, live := 4, false
	for _, r := range rows {
		nameW = max(nameW, lipgloss.Width(displayName(r)))
		live = live || r.Studying
	}
	l := layout{nameW: min(nameW, 22), barW: 30, hoursW: 9, days: true, streak: true, other: true, live: live, liveLong: true}
	if l.width() > w {
		l.days = false
	}
	if over := l.width() - w; over > 0 {
		l.barW = max(0, l.barW-over)
	} else if l.days {
		l.barW = min(maxBarW, l.barW-over/2)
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
		shortenNames(16),
		func(l *layout) { l.streak = false },
		shortenNames(12),
		func(l *layout) { l.hoursW = 7 },
		func(l *layout) { l.liveLong = false },
		func(l *layout) { l.other = false },
		shortenNames(10),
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

// visibleRows picks the rows that fit in maxLines (header included). When
// some must go, the last line says how many, and your own row stays.
// meApart reports that your row was moved up from below the cut.
func visibleRows(rows []Row, maxLines int) (shown []Row, hidden int, meApart bool) {
	if maxLines <= 0 || len(rows)+1 <= maxLines {
		return rows, 0, false
	}
	n := max(1, maxLines-2) // header and "… more"
	me := -1
	for i, r := range rows {
		if r.IsMe {
			me = i
		}
	}
	if me < n {
		return rows[:n], len(rows) - n, false
	}
	if n == 1 {
		// No room for "… more": the leader and you; the ranks show the gap.
		return []Row{rows[0], rows[me]}, 0, false
	}
	shown = append(append([]Row{}, rows[:n-1]...), rows[me])
	return shown, len(rows) - len(shown), true
}

// renderTable renders ranked rows in at most w columns and maxLines lines.
// The week and today columns stay in place; the one ranked by is marked.
func renderTable(rows []Row, p Period, w, maxLines int) string {
	if len(rows) == 0 {
		return muted.Render("Nobody here yet.")
	}
	l := planLayout(rows, w)
	maxH := 0.0
	for _, r := range rows {
		maxH = max(maxH, r.Hours(p))
	}

	head := func(q Period) string {
		label := shortLabel(q)
		if q == p {
			return common.AccentStyle.Bold(true).Render(pad("▾ "+label, l.hoursW, true))
		}
		return headStyle.Render(pad(label, l.hoursW, true))
	}
	cols := []Period{Week, Today}
	if !l.other {
		cols = []Period{p}
	}
	h := headStyle.Render(pad("", rankW+1+dotW+l.nameW, false))
	if l.barW > 0 {
		h += "  " + pad("", l.barW, false)
	}
	for i, q := range cols {
		if i > 0 {
			h += " "
		}
		h += head(q)
	}
	if l.streak {
		h += " " + headStyle.Render(pad("Streak", streakW, true))
	}
	if l.days {
		h += "  " + headStyle.Render("M T W T F S S")
	}
	if l.live && !l.liveLong {
		// The times alone ("1h 20m") need a heading.
		h += "  " + headStyle.Render("Now")
	}
	lines := []string{h}

	more := func(n int) string {
		return muted.Render(fmt.Sprintf("    … %d more: make the window taller", n))
	}
	shown, hidden, meApart := visibleRows(rows, maxLines)
	for i, r := range shown {
		if meApart && i == len(shown)-1 {
			lines = append(lines, more(hidden))
		}
		dot := "  "
		if r.Studying {
			dot = liveStyle.Render("●") + " "
		}
		nameS := friendStyle
		if r.IsMe {
			nameS = meStyle
		}
		line := headStyle.Render(pad(fmt.Sprintf("%d.", r.Rank), rankW, true)) + " " + dot +
			nameS.Render(pad(fitName(r, l.nameW), l.nameW, false))
		if l.barW > 0 {
			line += "  " + bar(r.Hours(p), maxH, l.barW, r.IsMe)
		}
		for i, q := range cols {
			if i > 0 {
				line += " "
			}
			hours := r.Hours(q)
			st := muted
			if q == p && hours > 0 {
				st = common.AccentStyle
			}
			line += st.Render(pad(FormatHours(hours), l.hoursW, true))
		}
		if l.streak {
			s := fmt.Sprintf("%dd", r.Streak)
			line += " " + muted.Render(pad(s, streakW, true))
		}
		if l.days {
			line += "  " + weekCells(r)
		}
		if r.Studying {
			label := liveLabel(r.For, l.liveLong)
			line += "  " + liveStyle.Render(label)
		}
		lines = append(lines, line)
	}
	if hidden > 0 && !meApart {
		lines = append(lines, more(hidden))
	}
	// Pad every line to one width so the centred block keeps its columns,
	// with room for "studying …" so it does not shift when someone starts.
	reserve := l
	reserve.live = true
	width := min(w, reserve.width())
	for _, ln := range lines {
		width = max(width, lipgloss.Width(ln))
	}
	for i := range lines {
		lines[i] = pad(lines[i], width, false)
	}
	return strings.Join(lines, "\n")
}

// weekCells draws Monday to Sunday as one cell a day, its height the share
// of the member's daily goal: "·" for nothing, a full green block for the
// goal met, blank for days still to come.
func weekCells(r Row) string {
	const levels = "▁▂▃▄▅▆▇█"
	cells := make([]string, 7)
	for i, h := range r.WeekDays {
		switch {
		case h < 0:
			cells[i] = " "
		case h == 0:
			cells[i] = trackStyle.Render("·")
		case r.GoalH > 0 && h >= r.GoalH:
			cells[i] = liveStyle.Render("█")
		default:
			n := 7
			if r.GoalH > 0 {
				n = min(6, int(h/r.GoalH*8))
			}
			st := barStyle
			if r.IsMe {
				st = meBarStyle
			}
			cells[i] = st.Render(string([]rune(levels)[n]))
		}
	}
	return strings.Join(cells, " ")
}

// liveLabel says how long someone has been studying: "studying 1h 20m",
// or just "1h 20m" when narrow.
func liveLabel(d time.Duration, long bool) string {
	switch {
	case long:
		return "studying " + FormatFor(d)
	}
	return FormatFor(d)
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
