package profile

import (
	"fmt"
	"math"
	"strings"
	"time"
	"unicode"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/api"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/common"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/theme"
	"github.com/charmbracelet/lipgloss"
)

var (
	nameStyle   = lipgloss.NewStyle().Foreground(theme.ColorAccent).Bold(true)
	levelStyle  = lipgloss.NewStyle().Foreground(theme.ColorMagenta).Bold(true)
	xpStyle     = lipgloss.NewStyle().Foreground(theme.ColorMagenta)
	trackStyle  = lipgloss.NewStyle().Foreground(theme.ColorBorder)
	liveStyle   = lipgloss.NewStyle().Foreground(theme.ColorSuccess)
	streakStyle = lipgloss.NewStyle().Foreground(theme.ColorOrange)
	pausedStyle = lipgloss.NewStyle().Foreground(theme.ColorWarning)
	todayStyle  = lipgloss.NewStyle().Foreground(theme.ColorAccent).Bold(true)
	fgStyle     = lipgloss.NewStyle().Foreground(theme.ColorFg)
	// The profile's week bars: grey, today brighter.
	pastBarStyle  = lipgloss.NewStyle().Foreground(theme.ColorMuted)
	todayBarStyle = lipgloss.NewStyle().Foreground(theme.ColorFg)
	titleStyle    = common.TitleStyle
	muted         = common.MutedStyle
	futureStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("#2a2b3d"))
	tierStyles    = []lipgloss.Style{
		lipgloss.NewStyle().Foreground(theme.ColorOrange),
		lipgloss.NewStyle().Foreground(theme.ColorCyan),
		lipgloss.NewStyle().Foreground(theme.ColorWarning).Bold(true),
	}
)

// CleanName drops control characters (such as terminal escape sequences)
// from a name another person chose, and trims it.
func CleanName(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s)
	if s = strings.TrimSpace(s); s == "" {
		return "Someone"
	}
	return s
}

// clean is CleanName for subject names, which may be empty.
func clean(s string) string {
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s))
}

// colorOf is a subject's colour, or the accent when it is not a colour.
func colorOf(hex string) lipgloss.Color {
	if len(hex) == 7 && hex[0] == '#' {
		return lipgloss.Color(hex)
	}
	return theme.ColorAccent
}

// Screen is what the Board needs to draw a profile.
type Screen struct {
	Profile api.UserProfile
	Now     time.Time
	Width   int
	Height  int
	Scroll  int    // first body line shown
	Hint    string // the key line at the bottom, already styled
	Loading bool   // a newer copy is on its way
	Err     string // the last refresh failed
}

// Render draws the profile in exactly Width x Height: a header that stays,
// the body (scrolled), and the key line. It returns the largest useful
// scroll, so the caller can clamp.
func Render(s Screen) (string, int) {
	w, h := max(20, s.Width), max(3, s.Height)
	p := WithLive(s.Profile, s.Now)
	today := Today(p, s.Now)
	g := GridFor(w)

	// Short windows: no "joined" line (the header has enough).
	head := Header(p, s.Now, g.W, h >= 30, p.IsMe)
	if s.Err != "" {
		head = append(head, flowWords("Could not refresh: "+s.Err, common.OvertimeStyle, g.W)...)
	}
	head = append(head, "")
	foot := []string{"", s.Hint}
	if h < 30 {
		foot = foot[1:]
	}
	return Frame(head, Body(p, today, g), foot, w, h, s.Scroll)
}

// Rows is how many lines the modules of a row hold.
const Rows = 6

// Body is everything under the header, in the order of the large iPhone
// widget: the numbers, this week next to hours per subject, the heatmap
// since the first day across the page, then badges next to the latest
// sessions.
func Body(p api.UserProfile, today time.Time, g Grid) []string {
	return join(g.Headlines(ProfileHeadlines(p, today)),
		g.Pair(WeekModule(p, today, g.Inner()), SubjectsModule(p, g.Inner(), Rows)),
		g.Full(HeatmapModule(p, today, g.FullInner())),
		g.Pair(BadgesModule(p, today, g.Inner(), Rows), RecentModule(p, today, g.Inner(), Rows)))
}

// Header: name, level and what they are doing now; the level bar across
// the page; since when they use tpom. you adds "(you)" to the name.
func Header(p api.UserProfile, now time.Time, w int, since, you bool) []string {
	lvl := LevelFor(p.TotalHours)
	room := max(6, w-24)
	name := truncate(CleanName(p.DisplayName), room)
	if you {
		// "(you)" stays: the name shortens for it.
		name = truncate(CleanName(p.DisplayName), max(4, room-6)) + " (you)"
	}
	first := nameStyle.Render(name) + "  " +
		levelStyle.Render(fmt.Sprintf("Lv %d", lvl.N)) + " " + xpStyle.Render(lvl.Title)
	live := ""
	switch {
	case p.StudyingSince != nil:
		l := "● studying"
		if subj := clean(p.StudyingSubject); subj != "" {
			l += " " + subj
		}
		live = liveStyle.Render(truncate(l+" · "+forLabel(now.Sub(*p.StudyingSince)), w))
	case p.PausedSeconds != nil:
		l := "❚❚ paused"
		if subj := clean(p.PausedSubject); subj != "" {
			l += " " + subj
		}
		live = pausedStyle.Render(truncate(l+" · "+forLabel(time.Duration(*p.PausedSeconds)*time.Second), w))
	}
	lines := spread(first, live, w)

	// The level bar: how far to the next level, as wide as the page.
	label := fmt.Sprintf("  %s of %s to Lv %d", FormatHours(p.TotalHours), FormatHours(lvl.Next), lvl.N+1)
	if barW := w - lipgloss.Width(label); barW >= 8 {
		lines = append(lines, xpBar(lvl.Progress(p.TotalHours), barW)+muted.Render(label))
	} else {
		lines = append(lines, muted.Render(truncate(strings.TrimSpace(label), w)))
	}

	if !since {
		return lines
	}
	about := []string{}
	if !p.JoinedAt.IsZero() {
		about = append(about, "joined "+p.JoinedAt.Local().Format("Jan 2006"))
	}
	about = append(about, fmt.Sprintf("%d %s studied", p.DaysStudied, plural(p.DaysStudied, "day", "days")),
		fmt.Sprintf("%d %s", p.SessionCount, plural(p.SessionCount, "session", "sessions")))
	return append(lines, flow(styled(about, muted), muted.Render(" · "), w)...)
}

func xpBar(frac float64, w int) string {
	halves := int(math.Round(frac * float64(w*2)))
	filled := strings.Repeat("━", halves/2)
	if halves%2 == 1 {
		filled += "╸"
	}
	return xpStyle.Render(filled) + trackStyle.Render(strings.Repeat("─", max(0, w-lipgloss.Width(filled))))
}

// ProfileHeadlines: the hours all time, with the longest streak and the
// best day under them; the hours today, with this week's, the average a day
// so far this week and the streak.
func ProfileHeadlines(p api.UserProfile, today time.Time) (Headline, Headline) {
	_, best := BestDay(p, today)
	return Headline{Title: "Total hours", Value: FormatHours(p.TotalHours), Style: levelStyle, More: []Card{
		{fmt.Sprintf("%dd", p.BestStreak), "longest streak", "longest", fgStyle},
		{FormatHours(best), "best day", "", fgStyle},
	}}, Headline{Title: "Hours today", Value: FormatHours(p.Days[today.Format(DayKey)]), Style: todayStyle, More: []Card{
		{FormatHours(WeekHours(p, today)), "this week", "week", fgStyle},
		{FormatHours(WeekAverage(p, today)), "avg/day", "avg", fgStyle},
		{fmt.Sprintf("%dd", p.CurrentStreak), "streak", "", streakStyle},
	}}
}

// WeekModule: this week, Monday to Sunday, today highlighted.
func WeekModule(p api.UserProfile, today time.Time, inner int) Module {
	mon := mondayOf(today)
	var days [7]DayBar
	for i := range days {
		d := mon.AddDate(0, 0, i)
		// Greys, so no bar looks like a subject's colour.
		st := pastBarStyle
		if d.Equal(today) {
			st = todayBarStyle
		}
		days[i] = DayBar{Name: d.Format("Mon"), Today: d.Equal(today), Future: d.After(today),
			Segs: []Seg{{p.Days[d.Format(DayKey)], st}}}
	}
	// The week's hours and the streak are under today's hours, above.
	return Module{Title: "This week", Body: WeekChart(days, inner)}
}

// DayBar is one day of the week chart: its hours, by subject or as one.
type DayBar struct {
	Name          string
	Segs          []Seg
	Today, Future bool
}

// Seg is part of a day's bar.
type Seg struct {
	Hours float64
	Style lipgloss.Style
}

func (d DayBar) total() float64 {
	t := 0.0
	for _, s := range d.Segs {
		t += s.Hours
	}
	return t
}

// minBar and minGap are the narrowest a bar of the week chart and the space
// after it get.
const minBar, minGap = 4, 2

// weekSlots splits inner columns over the seven bars: all equally wide,
// the first at the left edge and the last ending at the right one, with
// gaps that differ by a column at most. Under the narrowest chart it
// returns that chart, for the caller to clip.
func weekSlots(inner int) (starts [7]int, barW int) {
	w := max(inner, 7*minBar+6*minGap)
	barW = (w - 6*minGap) / 7
	for i := range starts {
		// Rounded down, so a wider gap comes before Sunday: its hours may
		// be wider than its bar, and then need the room.
		starts[i] = i * (w - barW) / 6
	}
	return starts, barW
}

// WeekChart draws seven bars four lines high, the day names and the hours
// under them, across the whole of inner. A bar of several subjects is
// stacked in their colours.
func WeekChart(days [7]DayBar, inner int) []string {
	starts, barW := weekSlots(inner)
	clip := lipgloss.NewStyle().MaxWidth(inner)
	// line puts a cell at each bar's left edge. One that would pass the
	// chart's right edge moves left, a space from its neighbour. A chart
	// wider than inner is cut off there.
	right := starts[6] + barW
	line := func(cells [7]string) string {
		out, end := "", 0
		for i, c := range cells {
			if c == "" {
				continue
			}
			at := min(starts[i], right-lipgloss.Width(c))
			if i > 0 {
				at = max(at, end+1)
			}
			out = pad(out, at) + c
			end = lipgloss.Width(out)
		}
		return clip.Render(out)
	}
	const rows = 4
	const levels = "▁▂▃▄▅▆▇█"
	top := 1.0
	for _, d := range days {
		top = max(top, d.total())
	}
	// fill: how many eighths of the chart's height each bar reaches.
	var fill [7]int
	for i, d := range days {
		t := d.total()
		fill[i] = int(math.Round(t / top * rows * 8))
		if t > 0 && fill[i] < 1 {
			fill[i] = 1
		}
	}
	// styleAt is the colour of the bar's eighth e (0 at the bottom).
	styleAt := func(d DayBar, f, e int) lipgloss.Style {
		t, cum := d.total(), 0.0
		for _, s := range d.Segs {
			cum += s.Hours
			if float64(e) < math.Round(cum/t*float64(f)) {
				return s.Style
			}
		}
		return d.Segs[len(d.Segs)-1].Style
	}
	var lines []string
	for r := rows - 1; r >= 0; r-- {
		var cells [7]string
		for i, d := range days {
			cell := fill[i] - r*8
			switch {
			case d.Future:
			case cell >= 8:
				cells[i] = styleAt(d, fill[i], r*8+7).Render(strings.Repeat("█", barW))
			case cell > 0:
				cells[i] = styleAt(d, fill[i], r*8+cell-1).Render(strings.Repeat(string([]rune(levels)[cell-1]), barW))
			case r == 0:
				cells[i] = trackStyle.Render(strings.Repeat("─", barW))
			}
		}
		lines = append(lines, line(cells))
	}
	var names, vals [7]string
	for i, d := range days {
		val := FormatHours(d.total())
		switch {
		case d.Today:
			names[i], vals[i] = todayStyle.Render(d.Name), common.AccentStyle.Render(val)
		case d.Future:
			names[i] = muted.Render(d.Name)
		default:
			names[i], vals[i] = muted.Render(d.Name), fgStyle.Render(val)
		}
	}
	return append(lines, line(names), line(vals))
}

// heatW is how wide a heatmap of n weeks is: a day label, two spaces, and
// a cell every two columns.
func heatW(weeks int) int { return 2 + weeks*2 }

// heatLevel matches the iPhone widget: none, under 30 minutes, under an
// hour, under two, two and more.
func heatLevel(h float64) int {
	switch {
	case h <= 0:
		return 0
	case h < 0.5:
		return 1
	case h < 1:
		return 2
	case h < 2:
		return 3
	}
	return 4
}

// HeatmapModule draws the weeks up to this one, as many as fit in inner
// (a year at most), a column a week, Monday on top. It fills its box: weeks
// before the first day are empty.
func HeatmapModule(p api.UserProfile, today time.Time, inner int) Module {
	m := Module{Title: "Activity"}
	first, ok := firstDay(p)
	if !ok {
		m.Body = []string{muted.Render("No study days yet.")}
		return m
	}
	history := int(mondayOf(today).Sub(mondayOf(first)).Hours()/24)/7 + 1
	weeks := max(1, min((inner-2)/2, 53))
	start := mondayOf(today).AddDate(0, 0, -7*(weeks-1))
	levels := make([]lipgloss.Style, len(theme.HeatmapColors))
	for i, c := range theme.HeatmapColors {
		levels[i] = lipgloss.NewStyle().Foreground(c)
	}

	note := fmt.Sprintf("last %d weeks", weeks)
	if weeks >= 52 {
		note = "past year"
	}
	if weeks > history {
		// Weeks before the first day are dim: the note says where it starts.
		note += " · first session " + first.Format("2 Jan")
	}
	m.Note = muted.Render(note)
	legend := muted.Render("less ")
	for i := range levels {
		g := "■"
		if i == 0 {
			g = "□"
		}
		legend += levels[i].Render(g) + " "
	}
	m.Right = legend + muted.Render("more")

	// Month names over the week where the month starts.
	months := []rune(strings.Repeat(" ", heatW(weeks)))
	free := 0
	for c := 0; c < weeks; c++ {
		for d := 0; d < 7; d++ {
			day := start.AddDate(0, 0, c*7+d)
			if day.Day() == 1 || (c == 0 && d == 0) {
				at := 3 + c*2
				name := day.Format("Jan")
				if c == 0 && day.Day() > 14 {
					break // too late in the month to name it
				}
				if at >= free && at+3 <= len(months) {
					copy(months[at:], []rune(name))
					free = at + 4
				}
				break
			}
		}
	}
	lines := []string{muted.Render(strings.TrimRight(string(months), " "))}
	labels := []string{"M", " ", "W", " ", "F", " ", "S"}
	for d := 0; d < 7; d++ {
		var b strings.Builder
		b.WriteString(muted.Render(labels[d] + "  "))
		for c := 0; c < weeks; c++ {
			day := start.AddDate(0, 0, c*7+d)
			switch h := p.Days[day.Format(DayKey)]; {
			case day.After(today) || day.Before(first):
				b.WriteString(futureStyle.Render("□") + " ")
			case h <= 0:
				b.WriteString(levels[0].Render("□") + " ")
			default:
				b.WriteString(levels[heatLevel(h)].Render("■") + " ")
			}
		}
		lines = append(lines, strings.TrimRight(b.String(), " "))
	}
	m.Body = lines
	return m
}

// firstDay is the first day studied.
func firstDay(p api.UserProfile) (time.Time, bool) {
	if t, err := time.Parse(DayKey, p.FirstDay); err == nil {
		return t, true
	}
	var first time.Time
	for k, h := range p.Days {
		if t, err := time.Parse(DayKey, k); err == nil && h > 0 && (first.IsZero() || t.Before(first)) {
			first = t
		}
	}
	return first, !first.IsZero()
}

// BadgesModule: what they unlocked, then the next ones within reach, dim,
// with what is left to do, in at most rows lines.
func BadgesModule(p api.UserProfile, today time.Time, inner, rows int) Module {
	m := Module{Title: "Badges"}
	got := Badges(p, today)
	if len(got) > 0 {
		m.Note = muted.Render(fmt.Sprintf("%d unlocked", len(got)))
	}
	for _, b := range got {
		if len(m.Body) == rows {
			break
		}
		m.Body = append(m.Body, tierStyles[b.Tier].Render(truncate("◆ "+b.Name, inner)))
	}
	for _, g := range NextBadges(p, today) {
		if len(m.Body) == rows {
			break
		}
		left := muted.Render(truncate("◇ "+g.Name, max(4, inner-lipgloss.Width(g.Left)-2)))
		m.Body = append(m.Body, spread(left, muted.Render(g.Left), inner)[0])
	}
	if len(m.Body) == 0 {
		m.Body = []string{muted.Render("None yet.")}
	}
	return m
}

// SubjectsModule: hours per subject under headed columns: a bar for its
// share of all hours, its hours all time, the share, and this week's hours
// when there is room; at most rows lines, the heading included.
func SubjectsModule(p api.UserProfile, inner, rows int) Module {
	m := Module{Title: "Subjects"}
	if len(p.Subjects) == 0 {
		m.Body = []string{muted.Render("No sessions yet.")}
		return m
	}
	total := 0.0
	for _, s := range p.Subjects {
		total += s.Hours
	}
	shown := p.Subjects
	if len(shown) > rows-1 {
		shown = shown[:rows-2]
	}
	m.Body = subjectRows(shown, total, inner)
	if rest := p.Subjects[len(shown):]; len(rest) > 0 {
		h := 0.0
		for _, s := range rest {
			h += s.Hours
		}
		m.Body = append(m.Body, muted.Render(fmt.Sprintf("  + %d more %s · %s", len(rest), plural(len(rest), "subject", "subjects"), FormatHours(h))))
	}
	return m
}

// subjectRows draws a heading and one line per subject in w columns; this
// week's hours follow when they fit.
func subjectRows(subs []api.ProfileSubject, total float64, w int) []string {
	nameW := 4
	for _, s := range subs {
		nameW = max(nameW, lipgloss.Width(clean(s.Name)))
	}
	const hoursW, shareW = 9, 6
	// Names take what a bar of 6 leaves, up to 16.
	nameW = min(nameW, 16, max(6, w-(2+1+6+1+hoursW+shareW)))
	weekW := 0
	if w >= 2+nameW+1+10+hoursW+shareW+7 {
		weekW = 7
	}
	// The bar takes the rest, so every row ends at the right edge.
	barW := w - (2 + nameW + 1 + hoursW + shareW + weekW)
	if barW < 5 {
		barW = 0
	}
	head := strings.Repeat(" ", w-hoursW-shareW-weekW) + fmt.Sprintf("%*s%*s", hoursW, "all time", shareW, "share")
	if weekW > 0 {
		head += fmt.Sprintf("%*s", weekW, "week")
	}
	lines := []string{muted.Render(head)}
	for _, s := range subs {
		col := lipgloss.NewStyle().Foreground(colorOf(s.Color))
		nameSt := fgStyle
		if s.Archived {
			nameSt = muted // an archived subject: its hours still count
		}
		line := col.Render("■") + " " + pad(nameSt.Render(truncate(clean(s.Name), nameW)), nameW)
		share := 0.0
		if total > 0 {
			share = s.Hours / total
		}
		if barW > 0 {
			line += " " + hbar(share, 1, barW-1, col)
		} else {
			line += " "
		}
		line = pad(line, w-hoursW-shareW-weekW)
		line += common.AccentStyle.Render(fmt.Sprintf("%*s", hoursW, FormatHours(s.Hours))) +
			muted.Render(fmt.Sprintf("%*s", shareW, fmt.Sprintf("%d%%", int(math.Round(share*100)))))
		if weekW > 0 {
			wk := "–"
			if s.WeekHours > 0 {
				wk = FormatHours(s.WeekHours)
			}
			line += muted.Render(fmt.Sprintf("%*s", weekW, wk))
		}
		lines = append(lines, line)
	}
	return lines
}

func hbar(h, top float64, w int, st lipgloss.Style) string {
	halves := 0
	if top > 0 {
		halves = int(math.Round(h / top * float64(w*2)))
	}
	if h > 0 && halves == 0 {
		halves = 1
	}
	filled := strings.Repeat("━", halves/2)
	if halves%2 == 1 {
		filled += "╸"
	}
	return st.Render(filled) + trackStyle.Render(strings.Repeat("─", max(0, w-lipgloss.Width(filled)))) + " "
}

// RecentModule: the latest sessions, on the person's own clock, at most
// rows of them.
func RecentModule(p api.UserProfile, today time.Time, inner, rows int) Module {
	m := Module{Title: "Recent sessions"}
	if !p.IsMe {
		m.Note = muted.Render("their time")
	}
	if len(p.Recent) == 0 {
		m.Body = []string{muted.Render("No sessions yet.")}
		return m
	}
	const dayW, lenW = 10, 7
	for i, s := range p.Recent {
		if i >= rows {
			break
		}
		day := s.Day
		if d, err := time.Parse(DayKey, s.Day); err == nil {
			switch diff := int(today.Sub(d).Hours() / 24); {
			case diff == 0:
				day = "today"
			case diff == 1:
				day = "yesterday"
			case diff < 7:
				day = d.Format("Monday")
			default:
				day = d.Format("Mon 2 Jan")
			}
		}
		clock := ""
		if t, err := time.Parse("2006-01-02T15:04", s.Start); err == nil {
			clock = t.Format("15:04")
		}
		col := lipgloss.NewStyle().Foreground(colorOf(s.Color))
		nameW := max(4, inner-(dayW+1+5+2+2+lenW))
		m.Body = append(m.Body, muted.Render(pad(day, dayW))+" "+muted.Render(pad(clock, 5))+"  "+col.Render("■")+" "+
			pad(fgStyle.Render(truncate(clean(s.Subject), nameW)), nameW)+common.AccentStyle.Render(fmt.Sprintf("%*s", lenW, FormatLength(s.Seconds))))
	}
	return m
}

func forLabel(d time.Duration) string {
	m := int(d / time.Minute)
	switch {
	case m < 1:
		return "<1m"
	case m < 60:
		return fmt.Sprintf("%dm", m)
	}
	return fmt.Sprintf("%dh %dm", m/60, m%60)
}

// widest is the width of the widest line.
func widest(lines []string) int {
	w := 0
	for _, l := range lines {
		w = max(w, lipgloss.Width(l))
	}
	return w
}

// join stacks sections with a blank line between them.
func join(sections ...[]string) []string {
	var out []string
	for _, s := range sections {
		if len(s) == 0 {
			continue
		}
		if len(out) > 0 {
			out = append(out, "")
		}
		out = append(out, s...)
	}
	return out
}

// Join stacks sections with a blank line between them.
func Join(sections ...[]string) []string { return join(sections...) }

// sideBySide puts two columns next to each other, the left one lw wide.
func sideBySide(left, right []string, lw, gap int) []string {
	n := max(len(left), len(right))
	out := make([]string, n)
	for i := 0; i < n; i++ {
		l, r := "", ""
		if i < len(left) {
			l = left[i]
		}
		if i < len(right) {
			r = right[i]
		}
		out[i] = pad(l, lw) + strings.Repeat(" ", gap) + r
	}
	return out
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

func pad(s string, n int) string {
	return s + strings.Repeat(" ", max(0, n-lipgloss.Width(s)))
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

func styled(words []string, st lipgloss.Style) []string {
	out := make([]string, len(words))
	for i, w := range words {
		out[i] = st.Render(w)
	}
	return out
}

func flowWords(text string, st lipgloss.Style, w int) []string {
	return flow(styled(strings.Fields(text), st), " ", w)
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
