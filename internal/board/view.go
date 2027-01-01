package board

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/api"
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
	case m.page() == nil && m.loadErr != "":
		body = strings.Join(flow(wordsStyled("Could not load the board: "+m.loadErr, errStyle), " ", w), "\n") +
			"\n\n" + help("r", "try again")
	case m.page() == nil:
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
	if i := indexOf(m.rows(), m.selected); i >= 0 {
		return m.rows()[i].DisplayName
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
	lines := []string{titleStyle.Render("The public board"), ""}
	lines = append(lines, flow(wordsStyled("People who chose to be on it, ranked by hours this week and all time, with a profile for each person.", lipgloss.NewStyle()), " ", min(w, 46))...)
	lines = append(lines, "")
	lines = append(lines, flow(wordsStyled("You are using tpom offline. The board needs an account. When you sign in, the hours you studied here come with you.", muted), " ", min(w, 46))...)
	lines = append(lines, "", help("s", "sign in or create an account"))
	if m.notice != "" {
		lines = append(append(lines, ""), flow(wordsStyled(m.notice, noticeStyle), " ", min(w, 46))...)
	}
	return lipgloss.NewStyle().Align(lipgloss.Center).Render(strings.Join(lines, "\n"))
}

// headline says who is on the leaderboard, and above fullList people where
// you are on it.
func headline(pg api.BoardPage, p Period) []string {
	when, mine := strings.ToLower(p.String()), 0
	for _, r := range pg.Rows {
		if r.IsMe {
			mine = r.Rank
		}
	}
	switch {
	case pg.Listed > fullList && pg.People > 1 && mine > 0:
		out := []string{fmt.Sprintf("you are %s of %s %s", ordinal(mine), count(pg.People), when)}
		if pg.AheadPercent > 0 {
			out = append(out, fmt.Sprintf("ahead of %d%%", pg.AheadPercent))
		}
		return out
	case pg.People > 1 || (pg.People == 1 && mine == 0):
		return []string{fmt.Sprintf("%s %s %s", count(pg.People), plural(pg.People, "person", "people"), when)}
	}
	return []string{when}
}

// What your own row can say beside the gap to the next rank. All are as wide,
// so that the table stays as it is when one takes the place of another.
const (
	toJoin    = "finish a timer & join"
	onlyYou   = "Only you see this row"
	checking  = "checking who sees you"
	unchecked = "who sees you: unknown"
)

// notes are what the board says to you: beside your row, or on a line
// under the table.
func notes(pg api.BoardPage, p Period) (beside, under string) {
	for _, r := range pg.Rows {
		switch {
		case !r.IsMe:
		case r.Rank == 0:
			return toJoin, ""
		case pg.People == 1 && p == Week:
			return "", "You are the first one this week."
		case pg.People == 1:
			return "", "You are the first one."
		case pg.ToNextMinutes > 0:
			// The rank above may be among the rows that are not shown.
			to := " to move up"
			for _, o := range pg.Rows {
				if o.Rank > 0 && o.Minutes == r.Minutes+pg.ToNextMinutes {
					to = fmt.Sprintf(" to #%d", o.Rank)
				}
			}
			return formatGap(pg.ToNextMinutes) + to, ""
		}
	}
	return "", ""
}

func (m Model) viewBoard(w int) string {
	pg := *m.page()
	title := []string{titleStyle.Render("Public board")}
	for _, s := range headline(pg, m.period) {
		title = append(title, muted.Render(s))
	}
	top := flow(title, muted.Render("  ·  "), w)
	if m.notice != "" {
		top = append(append(top, ""), flow(wordsStyled(m.notice, noticeStyle), " ", w)...)
	}
	top = append(top, "")

	beside, note := notes(pg, m.period)
	// Who sees your row. While that is not known, it says neither that only
	// you do nor how to join, in the place where one of the two was.
	who := ""
	switch {
	case m.choice == common.Hidden:
		who = onlyYou
	case m.choice == common.Listed || !m.hidden && beside != toJoin:
	case m.choice == common.Unchecked:
		who = unchecked
	default:
		who = checking
	}
	// A run under way, here or on another device, is not asked for.
	if beside == toJoin && (m.timing || slices.ContainsFunc(pg.Rows, func(r api.BoardRow) bool { return r.IsMe && r.StudyingSince != nil })) {
		beside = ""
	}
	if who != "" {
		// The gap to the next rank stays beside your row; this then stands
		// under the board. A finished timer does not make a hidden row join.
		if beside == "" || beside == toJoin {
			beside = who
		} else {
			note = who
		}
	}
	l := planLayout(pg.Rows, w, beside)
	if beside != "" && !l.beside {
		note = strings.TrimSuffix(beside+"\n"+note, "\n")
	}

	live := m.liveLine(pg.Rows, w)
	preview := m.previewLine(pg.Rows, w)
	keys := []string{help("↑/↓", "choose"), help("enter", "profile"),
		help("←/→", strings.ToLower(m.period.Other().String())), help("p", "you"), help("r", "refresh")}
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
	used := func() int {
		n := len(top) + len(under()) + len(tail)
		if note != "" {
			n += lipgloss.Height(note)
		}
		return n
	}
	for need := len(lay(pg.Rows, pg.Listed, nil)); m.height-used() < need; {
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

	parts := append(top, renderTable(pg, l, m.selected, m.height-used(), beside, note))
	parts = append(parts, under()...)
	parts = append(parts, tail...)
	return lipgloss.NewStyle().Align(lipgloss.Center).Render(strings.Join(parts, "\n"))
}

// liveLine lists who of the rows is studying now, longest first, on one line.
func (m Model) liveLine(rows []api.BoardRow, w int) []string {
	var studying []api.BoardRow
	for _, r := range rows {
		if r.StudyingSince != nil {
			studying = append(studying, r)
		}
	}
	if len(studying) == 0 {
		return nil
	}
	slices.SortStableFunc(studying, func(a, b api.BoardRow) int { return a.StudyingSince.Compare(*b.StudyingSince) })
	line := liveStyle.Render("● studying now")
	for i, r := range studying {
		r.IsMe = false
		running := max(0, m.now().Sub(*r.StudyingSince))
		item := friendStyle.Render(fitName(r, 16)) + " " + liveStyle.Render(FormatFor(running))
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

// previewLine sums up the highlighted person, once their profile has been
// read: level, hours, streak and main subject.
func (m Model) previewLine(rows []api.BoardRow, w int) []string {
	i := indexOf(rows, m.selected)
	if i < 0 {
		return nil
	}
	r := rows[i]
	pieces := []string{common.AccentStyle.Render("▸ ") + friendStyle.Bold(true).Render(fitName(r, 30))}
	if c := m.profiles[r.UserID]; c != nil && c.ok {
		lvl := profile.LevelFor(c.profile.TotalHours)
		pieces = append(pieces, levelStyle.Render(fmt.Sprintf("Lv %d %s", lvl.N, lvl.Title)),
			muted.Render(FormatHours(c.profile.TotalHours)+" total"))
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

// layout is how wide each part of the table is.
type layout struct {
	rankW       int // as wide as the highest rank and its point
	nameW, barW int
	beside      bool // the note about your row fits beside it
}

const (
	minRankW = 3 // "10."
	markW    = 3 // "▸● ": the cursor, then the studying dot
	hoursW   = 7 // "1363h", "12.5h"
	maxNameW = 40
	maxBarW  = 40
	noteGap  = 3 // between the hours and the note
)

// rankWidth is how wide the rank column has to be for rows.
func rankWidth(rows []api.BoardRow) int {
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
	return w
}

// planLayout fits the table in w: names whole, then a bar into the spare
// room. Short of room the bar goes and names shorten. The note goes beside
// your row when whole names leave room for it.
func planLayout(rows []api.BoardRow, w int, note string) layout {
	nameW := 4
	for _, r := range rows {
		nameW = max(nameW, lipgloss.Width(fitName(r, 1000)))
	}
	l := layout{rankW: rankWidth(rows), nameW: min(nameW, maxNameW)}
	if note != "" && l.width()+noteGap+lipgloss.Width(note) <= w {
		l.beside = true
		w -= noteGap + lipgloss.Width(note)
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

// Lines of the table that are not a person: gapLine stands where people are
// left out, othersLine at the end says how many they are.
const (
	gapLine    = -1
	othersLine = -2
)

// lay is the table's lines: indexes into rows, without the hidden ones, with
// a gapLine wherever positions jump, and an othersLine when not all of the
// listed people are there.
func lay(rows []api.BoardRow, listed int, hidden map[int]bool) []int {
	var out []int
	last := 0
	for i, r := range rows {
		if hidden[i] {
			continue
		}
		if len(out) > 0 && r.Position != last+1 {
			out = append(out, gapLine)
		}
		out = append(out, i)
		last = r.Position
	}
	if len(rows)-len(hidden) < listed {
		out = append(out, othersLine)
	}
	return out
}

// shorten leaves out the lowest of the top 10, as few as it takes to fit
// maxLines, keeping the first, you, your neighbours and the selected person;
// nil when that cannot be done.
func shorten(rows []api.BoardRow, listed, sel, maxLines int) []int {
	if listed <= fullList {
		return nil // the full list scrolls
	}
	mine := 0
	for _, r := range rows {
		if r.IsMe {
			mine = r.Position
		}
	}
	hidden := map[int]bool{}
	for i := min(topRows, len(rows)) - 1; i > 0; i-- {
		if r := rows[i]; r.Position > topRows || near(r.Position, mine) {
			continue
		}
		hidden[i] = true
		if lines := lay(rows, listed, hidden); len(lines) <= maxLines {
			if hidden[sel] {
				return nil
			}
			return lines
		}
	}
	return nil
}

func pad(s string, n int, right bool) string {
	gap := max(0, n-lipgloss.Width(s))
	if right {
		return strings.Repeat(" ", gap) + s
	}
	return s + strings.Repeat(" ", gap)
}

// window picks which of n lines show in maxLines lines (a heading
// included), keeping the selected one in view. above and below are how many
// are left out on each side (each side takes a line saying so).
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

// renderTable draws a leaderboard in at most maxLines lines (all of it when
// maxLines is 0): rank, name, bar and hours. The selected person is
// highlighted. beside goes after your row when it fits there; under goes
// below the table.
func renderTable(pg api.BoardPage, l layout, selected string, maxLines int, beside, under string) string {
	rows := pg.Rows
	if len(rows) == 0 {
		return muted.Render("Nobody here yet.")
	}
	maxMin := 0
	sel, me := max(0, indexOf(rows, selected)), -1
	for i, r := range rows {
		maxMin = max(maxMin, r.Minutes)
		if r.IsMe {
			me = i
		}
	}
	if !l.beside {
		beside = ""
	}
	width := l.width()
	if beside != "" {
		width += noteGap + lipgloss.Width(beside)
	}
	row := func(i int) string {
		note := ""
		if i == me {
			note = beside
		}
		return renderRow(rows[i], l, maxMin, i == sel, note)
	}
	gap := trackStyle.Render("  " + strings.Repeat("┄", max(0, l.width()-2)))

	all := lay(rows, pg.Listed, nil)
	start, end := 0, len(all)
	var pinned bool // your row, on a line of its own at its side
	if maxLines > 0 && len(all) > maxLines {
		if short := shorten(rows, pg.Listed, sel, maxLines); short != nil {
			all, end = short, len(short)
		} else {
			selAt, meAt := slices.Index(all, sel), slices.Index(all, me)
			start, end, _, _ = window(len(all), selAt, maxLines+1)
			// Your own row stays in view.
			if meAt >= 0 && (meAt < start || meAt >= end) && maxLines > 2 {
				start, end, _, _ = window(len(all), selAt, maxLines)
				pinned = meAt < start || meAt >= end
			}
		}
	}
	// The people without a row of their own.
	others := pg.Listed
	for _, i := range all {
		if i >= 0 {
			others--
		}
	}
	// more says how many people are left out above or below.
	more := func(arrow string, lines []int) []string {
		n := 0
		for _, i := range lines {
			switch {
			case i == othersLine:
				n += others
			case i != gapLine && !(pinned && i == me):
				n++
			}
		}
		if n == 0 {
			return nil
		}
		return []string{muted.Render(fmt.Sprintf("%*s%s %d more", l.rankW+1, "", arrow, n))}
	}
	var lines []string
	if pinned && me < all[start] {
		lines = append(lines, row(me))
	}
	lines = append(lines, more("↑", all[:start])...)
	for _, i := range all[start:end] {
		switch i {
		case gapLine:
			lines = append(lines, gap)
		case othersLine:
			lines = append(lines, muted.Render(fmt.Sprintf("%*sand %s %s", l.rankW+1+markW, "", count(others), plural(others, "other", "others"))))
		default:
			lines = append(lines, row(i))
		}
	}
	lines = append(lines, more("↓", all[end:])...)
	if pinned && me > sel {
		lines = append(lines, row(me))
	}
	if under != "" {
		// Under the names, further left when there is no room for that.
		for _, u := range strings.Split(under, "\n") {
			indent := max(0, min(l.rankW+1+markW, width-lipgloss.Width(u)))
			lines = append(lines, strings.Repeat(" ", indent)+muted.Render(u))
		}
	}
	// One width for every line so the centred block keeps its columns.
	for _, ln := range lines {
		width = max(width, lipgloss.Width(ln))
	}
	for i := range lines {
		lines[i] = pad(lines[i], width, false)
	}
	return strings.Join(lines, "\n")
}

// renderRow draws one person. The selected row has a lighter background.
func renderRow(r api.BoardRow, l layout, maxMin int, selected bool, note string) string {
	on := func(st lipgloss.Style) lipgloss.Style {
		if selected {
			return st.Background(selBg)
		}
		return st
	}
	sp := func(n int) string { return on(lipgloss.NewStyle()).Render(strings.Repeat(" ", max(0, n))) }

	mark := sp(1)
	if selected {
		mark = on(common.AccentStyle).Render("▸")
	}
	if r.StudyingSince != nil {
		mark += on(liveStyle).Render("●") + sp(1)
	} else {
		mark += sp(2)
	}
	nameS := friendStyle
	if r.IsMe {
		nameS = meStyle
	}
	if selected {
		nameS = nameS.Bold(true)
	}
	rank := "–"
	if r.Rank > 0 {
		rank = fmt.Sprintf("%d.", r.Rank)
	}
	name := fitName(r, l.nameW)
	line := on(headStyle).Render(pad(rank, l.rankW, true)) + sp(1) + mark +
		on(nameS).Render(name) + sp(l.nameW-lipgloss.Width(name)+1)
	h := time.Duration(r.Minutes) * time.Minute
	if l.barW > 0 {
		line += bar(h.Hours(), (time.Duration(maxMin)*time.Minute).Hours(), l.barW, r.IsMe, on) + sp(1)
	}
	st := muted
	if r.Minutes > 0 {
		st = common.AccentStyle
	}
	line += on(st).Render(pad(FormatHours(h.Hours()), hoursW, true))
	if note != "" {
		line += strings.Repeat(" ", noteGap) + muted.Render(note)
	}
	return line
}

// fitName fits a row's name in n columns, with its web address when it has
// one to show and " (you)" when that fits.
func fitName(r api.BoardRow, n int) string {
	tail := ""
	if r.Handle != "" {
		tail = " /" + r.Handle // what tells equal names apart stays whole
	}
	// Short of room, a shortened name keeps "(you)" while at least four
	// letters of it fit; then the name alone (your row is coloured anyway).
	const you = " (you)"
	name, room := r.DisplayName, n-lipgloss.Width(tail)
	switch {
	case r.IsMe && lipgloss.Width(name)+len(you) <= room:
		return name + tail + you
	case lipgloss.Width(name) <= room:
		return name + tail // whole, coloured as yours, rather than "Dev T… (you)"
	case r.IsMe && room-len(you) >= 5:
		return truncate(name, room-len(you)) + tail + you
	case room >= 2:
		return truncate(name, room) + tail
	}
	return truncate(name+tail, n)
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
