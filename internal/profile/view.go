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
	fireStyle   = lipgloss.NewStyle().Foreground(theme.ColorOrange).Bold(true)
	pausedStyle = lipgloss.NewStyle().Foreground(theme.ColorWarning)
	todayStyle  = lipgloss.NewStyle().Foreground(theme.ColorAccent).Bold(true)
	valueStyle  = lipgloss.NewStyle().Foreground(theme.ColorFg).Bold(true)
	cardBorder  = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(theme.ColorBorder).Align(lipgloss.Center)
	titleStyle  = common.TitleStyle
	muted       = common.MutedStyle
	futureStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("#2a2b3d"))
	tierStyles  = []lipgloss.Style{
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

	body := Body(p, today, w)
	// The header spans the body, not the whole window: the live label sits
	// above the right edge of what it belongs to.
	// Short windows: no "since" line (the heatmap says it too).
	head := header(p, s.Now, min(w, max(60, widest(body))), h >= 30)
	if s.Err != "" {
		head = append(head, flowWords("Could not refresh: "+s.Err, common.OvertimeStyle, w)...)
	}
	head = append(head, "")
	foot := []string{"", s.Hint}
	if h < 30 {
		foot = foot[1:]
	}

	room := h - len(head) - len(foot)
	if room < 3 {
		// A very short window: the key line goes before the body does.
		foot = nil
		room = h - len(head)
	}
	maxScroll := max(0, len(body)-room)
	scroll := min(max(0, s.Scroll), maxScroll)
	shown := body
	if len(body) > room {
		shown = append([]string(nil), body[scroll:scroll+room]...)
		if scroll > 0 {
			shown[0] = muted.Render("▲ more above: ↑ or k")
		}
		if scroll < maxScroll && room > 1 {
			shown[len(shown)-1] = muted.Render("▼ more below: ↓ or j")
		}
	}
	lines := append(append(append([]string{}, head...), shown...), foot...)
	// One width whatever is scrolled into view, so the centred block does
	// not move sideways.
	full := max(widest(head), widest(body), widest(foot))
	for i := range lines {
		lines[i] = pad(lines[i], full)
	}
	// Room to spare: the profile sits a third of it down, as the board does.
	if free := h - len(lines); free > 0 {
		lines = append(make([]string, free/3), lines...)
	}
	for len(lines) < h {
		lines = append(lines, "")
	}
	out := lipgloss.NewStyle().MaxWidth(w).Render(strings.Join(lines[:h], "\n"))
	return lipgloss.Place(w, h, lipgloss.Center, lipgloss.Top, out), maxScroll
}

// header: name, level and what they are doing now; the level bar; since
// when they use tpom.
func header(p api.UserProfile, now time.Time, w int, since bool) []string {
	lvl := LevelFor(p.TotalHours)
	room := max(6, w-24)
	name := truncate(CleanName(p.DisplayName), room)
	if p.IsMe {
		// "(you)" stays: the name shortens for it.
		name = truncate(CleanName(p.DisplayName), max(4, room-6)) + " (you)"
	}
	first := nameStyle.Render(name) + "  " +
		levelStyle.Render(fmt.Sprintf("Lv %d", lvl.N)) + " " + xpStyle.Render(lvl.Title)
	live, liveSt := "", liveStyle
	switch {
	case p.StudyingSince != nil:
		live = "● studying"
		if subj := clean(p.StudyingSubject); subj != "" {
			live += " " + subj
		}
		live += " · " + forLabel(now.Sub(*p.StudyingSince))
	case p.PausedSeconds != nil:
		live, liveSt = "❚❚ paused", pausedStyle
		if subj := clean(p.PausedSubject); subj != "" {
			live += " " + subj
		}
		live += " · " + forLabel(time.Duration(*p.PausedSeconds)*time.Second)
	}
	if live != "" {
		gap := w - lipgloss.Width(first) - lipgloss.Width(live)
		if gap >= 3 {
			first += strings.Repeat(" ", gap) + liveSt.Render(live)
		} else {
			first += "\n" + liveSt.Render(truncate(live, w))
		}
	}
	lines := strings.Split(first, "\n")

	// The level bar: how far to the next level.
	label := fmt.Sprintf("  %s of %s to Lv %d", FormatHours(p.TotalHours), FormatHours(lvl.Next), lvl.N+1)
	barW := min(40, w-lipgloss.Width(label))
	if barW >= 8 {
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

// Body is everything under the header, in the order of the large iPhone
// widget: the numbers (total and today first), this week day by day with
// the streak, hours per subject, the heatmap since the first day; then
// badges, when they study and their latest sessions. Wide windows put the
// heatmap and numbers left of the rest.
func Body(p api.UserProfile, today time.Time, w int) []string {
	const gap = 4
	switch {
	case w >= heatW(53)+gap+46:
		lw := heatW(53)
		left := join(cards(p, today, lw), sideBySide(week(p, today), badgesCol(p, today, lw-weekW-gap), weekW, gap),
			heatmap(p, today, 53))
		lw = widest(left)
		rw := min(64, w-lw-gap)
		right := join(subjects(p, rw, 8, 1), when(p, rw), recent(p, today, rw, 8))
		return sideBySide(left, right, lw, gap)
	case w >= 96:
		cw := (w - gap) / 2
		return join(cards(p, today, w),
			sideBySide(week(p, today), subjects(p, w-weekW-gap, 6, 1), weekW, gap),
			heatmap(p, today, weeksFor(w)), badges(p, today, w),
			sideBySide(when(p, cw), recent(p, today, cw, 10), cw, gap))
	}
	return join(cards(p, today, w), week(p, today), subjects(p, w, 8, 2),
		heatmap(p, today, weeksFor(w)), badges(p, today, w), when(p, w), recent(p, today, w, 10))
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

// cards: the numbers, as a row of game-style cards when they fit, else as
// two lines of text.
func cards(p api.UserProfile, today time.Time, w int) []string {
	_, best := BestDay(p, today)
	items := []struct {
		value, label string
		st           lipgloss.Style
	}{
		{FormatHours(p.TotalHours), "all time", levelStyle},
		{FormatHours(p.Days[today.Format(DayKey)]), "today", todayStyle},
		{FormatHours(WeekHours(p, today)), "this week", valueStyle},
		{fmt.Sprintf("%dd", p.CurrentStreak), "streak", fireStyle},
		{fmt.Sprintf("%dd", p.BestStreak), "longest", valueStyle},
		{FormatHours(best), "best day", valueStyle},
	}
	n := len(items)
	cw := min(14, (w-(n-1))/n)
	if cw >= 11 {
		var boxes []string
		for _, it := range items {
			boxes = append(boxes, cardBorder.Width(cw-2).Render(it.st.Render(it.value)+"\n"+muted.Render(it.label)))
			boxes = append(boxes, " ")
		}
		return strings.Split(lipgloss.JoinHorizontal(lipgloss.Top, boxes[:len(boxes)-1]...), "\n")
	}
	var pieces []string
	for _, it := range items {
		pieces = append(pieces, it.st.Render(it.value)+" "+muted.Render(it.label))
	}
	return flow(pieces, muted.Render(" · "), w)
}

func badges(p api.UserProfile, today time.Time, w int) []string {
	bs := Badges(p, today)
	if len(bs) == 0 {
		return nil
	}
	pieces := []string{muted.Render("Badges")}
	for _, b := range bs {
		pieces = append(pieces, tierStyles[b.Tier].Render("◆ "+b.Name))
	}
	return flow(pieces, "  ", w)
}

// heatW is how wide a heatmap of n weeks is.
func heatW(weeks int) int { return 2 + weeks*2 }

func weeksFor(w int) int { return max(4, min(53, (w-2)/2)) }

// heatLevel matches the Stats tab and the iPhone widget: none, under 30
// minutes, under an hour, under two, two and more.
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

// heatmap draws the last weeks up to this one, a column a week, Monday on
// top, like the Stats tab and the iPhone widget.
func heatmap(p api.UserProfile, today time.Time, most int) []string {
	first, ok := firstDay(p)
	if !ok {
		return []string{titleStyle.Render("Activity"), muted.Render("No study days yet.")}
	}
	history := int(mondayOf(today).Sub(mondayOf(first)).Hours()/24)/7 + 1
	weeks := max(1, min(most, history))
	start := mondayOf(today).AddDate(0, 0, -7*(weeks-1))
	levels := make([]lipgloss.Style, len(theme.HeatmapColors))
	for i, c := range theme.HeatmapColors {
		levels[i] = lipgloss.NewStyle().Foreground(c)
	}

	span := fmt.Sprintf("since %s · %d %s studied", first.Format("2 Jan 2006"), p.DaysStudied, plural(p.DaysStudied, "day", "days"))
	if weeks < history {
		span += fmt.Sprintf(" · last %d weeks shown", weeks)
	}
	title := titleStyle.Render("Activity") + muted.Render("  "+span)
	var sub []string
	if width := max(heatW(weeks), 46); lipgloss.Width(title) > width {
		// Narrow: the dates go under the title.
		title = titleStyle.Render("Activity")
		sub = flow(styled(strings.Split(span, " · "), muted), muted.Render(" · "), width)
	}
	legend := muted.Render("less ")
	for i := range levels {
		g := "■"
		if i == 0 {
			g = "□"
		}
		legend += levels[i].Render(g) + " "
	}
	legend += muted.Render("more")
	if gap := heatW(weeks) - lipgloss.Width(title) - lipgloss.Width(legend); gap >= 2 {
		title += strings.Repeat(" ", gap) + legend
	}

	// Month names over the week where the month starts.
	months := []rune(strings.Repeat(" ", heatW(weeks)))
	free := 0
	for c := 0; c < weeks; c++ {
		for d := 0; d < 7; d++ {
			day := start.AddDate(0, 0, c*7+d)
			if day.Day() == 1 || (c == 0 && d == 0) {
				at := 2 + c*2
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
	lines := append(append([]string{title}, sub...), muted.Render(strings.TrimRight(string(months), " ")))
	labels := []string{"M", " ", "W", " ", "F", " ", "S"}
	for d := 0; d < 7; d++ {
		var b strings.Builder
		b.WriteString(muted.Render(labels[d] + " "))
		for c := 0; c < weeks; c++ {
			day := start.AddDate(0, 0, c*7+d)
			switch h := p.Days[day.Format(DayKey)]; {
			case day.After(today):
				b.WriteString(futureStyle.Render("□") + " ")
			case h <= 0:
				b.WriteString(levels[0].Render("□") + " ")
			default:
				b.WriteString(levels[heatLevel(h)].Render("■") + " ")
			}
		}
		lines = append(lines, strings.TrimRight(b.String(), " "))
	}
	return lines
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

// weekW is how wide the week chart is: seven columns of six.
const weekW = 7 * 6

// week draws this week, Monday to Sunday, as bars of the day's hours, today
// highlighted, with the week's hours and the streak above.
func week(p api.UserProfile, today time.Time) []string {
	title := titleStyle.Render("This week") + "  " + common.AccentStyle.Render(FormatHours(WeekHours(p, today)))
	if p.CurrentStreak > 0 {
		title += muted.Render("  ·  ") + fireStyle.Render(fmt.Sprintf("%d-day streak", p.CurrentStreak))
	} else {
		title += muted.Render("  ·  no streak")
	}
	mon := mondayOf(today)
	var hours [7]float64
	top := 1.0
	for i := range hours {
		hours[i] = p.Days[mon.AddDate(0, 0, i).Format(DayKey)]
		top = max(top, hours[i])
	}
	const rows, barW = 4, 4
	const levels = "▁▂▃▄▅▆▇█"
	lines := []string{title}
	for r := rows - 1; r >= 0; r-- {
		var b strings.Builder
		for i, h := range hours {
			d := mon.AddDate(0, 0, i)
			st := xpStyle
			if d.Equal(today) {
				st = todayStyle
			}
			fill := int(math.Round(h/top*float64(rows*8))) - r*8
			if h > 0 && r == 0 && fill < 1 {
				fill = 1
			}
			switch {
			case d.After(today):
				b.WriteString(strings.Repeat(" ", barW))
			case fill >= 8:
				b.WriteString(st.Render(strings.Repeat("█", barW)))
			case fill > 0:
				b.WriteString(st.Render(strings.Repeat(string([]rune(levels)[fill-1]), barW)))
			case r == 0:
				b.WriteString(trackStyle.Render(strings.Repeat("─", barW)))
			default:
				b.WriteString(strings.Repeat(" ", barW))
			}
			b.WriteString("  ")
		}
		lines = append(lines, strings.TrimRight(b.String(), " "))
	}
	var names, vals strings.Builder
	for i, h := range hours {
		d := mon.AddDate(0, 0, i)
		name, val := d.Format("Mon"), FormatHours(h)
		switch {
		case d.Equal(today):
			names.WriteString(todayStyle.Render(pad(name, 6)))
			vals.WriteString(common.AccentStyle.Render(pad(val, 6)))
		case d.After(today):
			names.WriteString(muted.Render(pad(name, 6)))
			vals.WriteString(pad("", 6))
		default:
			names.WriteString(muted.Render(pad(name, 6)))
			vals.WriteString(lipgloss.NewStyle().Foreground(theme.ColorFg).Render(pad(val, 6)))
		}
	}
	return append(lines, strings.TrimRight(names.String(), " "), strings.TrimRight(vals.String(), " "))
}

// badgesCol lists badges one under the other, for a narrow column.
func badgesCol(p api.UserProfile, today time.Time, w int) []string {
	bs := Badges(p, today)
	if len(bs) == 0 || w < 12 {
		return nil
	}
	lines := []string{titleStyle.Render("Badges")}
	for _, b := range bs {
		lines = append(lines, tierStyles[b.Tier].Render(truncate("◆ "+b.Name, w)))
	}
	return lines
}

// subjects: hours per subject, all time: a bar for its share of all hours,
// the hours, the share, and this week's hours when there is room. perRow 2
// puts two subjects on a line when they fit, like the iPhone widget.
func subjects(p api.UserProfile, w, most, perRow int) []string {
	lines := []string{titleStyle.Render("Subjects") + muted.Render("  all time")}
	if len(p.Subjects) == 0 {
		return append(lines, muted.Render("No sessions yet."))
	}
	total := 0.0
	for _, s := range p.Subjects {
		total += s.Hours
	}
	shown := p.Subjects
	if len(shown) > most {
		shown = shown[:most-1]
	}
	const gap = 4
	if perRow == 2 && len(shown) > 1 && w >= 2*30+gap {
		cw := (w - gap) / 2
		cells := subjectRows(shown, total, cw, false)
		for i := 0; i < len(cells); i += 2 {
			if i+1 < len(cells) {
				lines = append(lines, pad(cells[i], cw)+strings.Repeat(" ", gap)+cells[i+1])
			} else {
				lines = append(lines, cells[i])
			}
		}
	} else {
		lines = append(lines, subjectRows(shown, total, w, true)...)
	}
	if rest := p.Subjects[len(shown):]; len(rest) > 0 {
		h := 0.0
		for _, s := range rest {
			h += s.Hours
		}
		lines = append(lines, muted.Render(fmt.Sprintf("  + %d more %s · %s", len(rest), plural(len(rest), "subject", "subjects"), FormatHours(h))))
	}
	return lines
}

// subjectRows draws one line per subject in w columns. With weekCol, this
// week's hours follow when they fit.
func subjectRows(subs []api.ProfileSubject, total float64, w int, weekCol bool) []string {
	nameW := 4
	for _, s := range subs {
		nameW = max(nameW, lipgloss.Width(clean(s.Name)))
	}
	const hoursW, shareW = 6, 5
	// Names take what a bar of 6 leaves, up to 16.
	nameW = min(nameW, 16, max(6, w-(2+1+hoursW+shareW+1+6)))
	weekW := 0
	if weekCol && w >= 2+nameW+1+12+hoursW+shareW+10 {
		weekW = 10
	}
	barW := min(24, w-(2+nameW+1+hoursW+shareW+weekW+1))
	if barW < 4 {
		barW = 0
	}
	var lines []string
	for _, s := range subs {
		col := lipgloss.NewStyle().Foreground(colorOf(s.Color))
		nameSt := lipgloss.NewStyle().Foreground(theme.ColorFg)
		if s.Archived {
			nameSt = muted // an archived subject: its hours still count
		}
		line := col.Render("■") + " " + pad(nameSt.Render(truncate(clean(s.Name), nameW)), nameW)
		share := 0.0
		if total > 0 {
			share = s.Hours / total
		}
		if barW > 0 {
			line += " " + hbar(share, 1, barW, col)
		}
		line += common.AccentStyle.Render(fmt.Sprintf("%*s", hoursW, FormatHours(s.Hours))) +
			muted.Render(fmt.Sprintf("%*s", shareW, fmt.Sprintf("%d%%", int(math.Round(share*100)))))
		if weekW > 0 {
			wk := "–"
			if s.WeekHours > 0 {
				wk = FormatHours(s.WeekHours) + " wk"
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

// when: hours by the hour of the day they start, on their own clock.
func when(p api.UserProfile, w int) []string {
	start, share, ok := Peak(p.ByHour)
	if !ok {
		return nil
	}
	title := titleStyle.Render("When") + muted.Render(fmt.Sprintf("  mostly %02d:00–%02d:00 (%d%%)", start, (start+3)%24, int(math.Round(share*100))))
	cell := 2
	if w < 2+48 {
		cell = 1
	}
	if w < 2+24 {
		return []string{title}
	}
	top := 0.0
	for _, h := range p.ByHour {
		top = max(top, h)
	}
	const levels = "▁▂▃▄▅▆▇█"
	var spark, axis strings.Builder
	spark.WriteString("  ")
	axis.WriteString("  ")
	for _, h := range p.ByHour {
		var g string
		st := xpStyle
		if h > 0 && top > 0 {
			g = string([]rune(levels)[min(7, int(h/top*7.99))])
		} else {
			g, st = "·", trackStyle
		}
		spark.WriteString(st.Render(g) + strings.Repeat(" ", cell-1))
	}
	ax := []rune(strings.Repeat(" ", 24*cell))
	for _, hr := range []int{0, 6, 12, 18} {
		copy(ax[hr*cell:], []rune(fmt.Sprintf("%d", hr)))
	}
	axis.WriteString(string(ax))
	return []string{title, spark.String(), muted.Render(strings.TrimRight(axis.String(), " "))}
}

// recent: the latest sessions, on the person's own clock.
func recent(p api.UserProfile, today time.Time, w, most int) []string {
	title := titleStyle.Render("Recent sessions")
	if !p.IsMe && w >= 34 {
		title += muted.Render("  their time")
	}
	lines := []string{title}
	if len(p.Recent) == 0 {
		return append(lines, muted.Render("No sessions yet."))
	}
	const dayW, lenW = 10, 7
	for i, s := range p.Recent {
		if i >= most {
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
		nameW := max(4, w-(dayW+1+5+2+2+lenW))
		line := muted.Render(pad(day, dayW)) + " " + muted.Render(clock) + "  " + col.Render("■") + " " +
			pad(truncate(clean(s.Subject), nameW), nameW) + common.AccentStyle.Render(fmt.Sprintf("%*s", lenW, FormatLength(s.Seconds)))
		lines = append(lines, line)
	}
	return lines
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
