package stats

import (
	"cmp"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/api"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/common"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/profile"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/theme"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// dataLoadedMsg carries all stats data after loading.
type dataLoadedMsg struct {
	sessions   []api.SessionWithHabit
	habits     []common.Habit
	name       string
	minMinutes int
	joined     time.Time
	loadErr    string
	at         time.Time // when the load began
}

// Model is the Stats tab: your own profile, laid out like everyone's
// profile on the Board, with weeks to page through.
type Model struct {
	client     *api.Client
	sessions   []api.SessionWithHabit
	habits     []common.Habit
	name       string
	minMinutes int
	joined     time.Time // when your account was made: read once
	leeway     int
	mine       mine
	width      int
	height     int
	loaded     bool
	loadErr    string
	readAt     time.Time // when the load now on screen began
	scroll     int       // first body line shown
	allShown   bool      // the by-subject card is open to every subject
	weekOffset int       // 0 = this week, -1 = last week, etc.
}

// New creates a new stats model.
func New(c *api.Client, leeway int) Model {
	return Model{
		client: c,
		width:  80,
		leeway: leeway,
	}
}

// SetLeeway updates the leeway setting without reloading.
func (m *Model) SetLeeway(leeway int) {
	m.leeway = leeway
	m.rebuild()
}

// Init returns a command that loads all stats data.
func (m Model) Init() tea.Cmd {
	return m.loadData()
}

func (m *Model) rebuild() {
	if m.loaded {
		m.mine = buildMine(m.sessions, m.habits, m.name, m.minMinutes, m.leeway, time.Now())
		m.mine.profile.JoinedAt = m.joined
	}
}

// Update handles messages.
func (m Model) Update(msg tea.Msg) (Model, tea.Cmd) {
	switch msg := msg.(type) {
	case dataLoadedMsg:
		// A failed reload keeps the page, with a line saying why. One that began
		// before the page on screen says nothing about now.
		if msg.loadErr != "" && msg.at.Before(m.readAt) {
			break
		}
		m.loadErr = msg.loadErr
		if msg.loadErr == "" {
			m.loaded = true
			if msg.at.After(m.readAt) {
				m.readAt = msg.at
			}
			m.sessions, m.habits, m.name, m.minMinutes = msg.sessions, msg.habits, msg.name, msg.minMinutes
			if !msg.joined.IsZero() {
				m.joined = msg.joined
			}
			m.rebuild()
		}
	case common.StatsRefreshMsg:
		return m, m.loadData()
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
	case tea.KeyMsg:
		switch msg.String() {
		case "j", "down":
			m.scroll += 3
		case "k", "up":
			m.scroll -= 3
		case "left":
			m.weekOffset--
		case "right":
			m.weekOffset = min(0, m.weekOffset+1)
		case "0":
			m.weekOffset = 0
		case "a":
			if _, _, subs := m.week(); m.loaded && len(subs) > maxSubjects {
				m.allShown = !m.allShown
				if !m.allShown {
					m.scroll = 0
				}
			}
		}
		if m.loaded {
			_, most := m.render()
			m.scroll = min(max(0, m.scroll), most)
		}
	}
	return m, nil
}

// View renders the stats view.
func (m Model) View() string {
	if !m.loaded {
		text := cmp.Or(m.loadErr, "Loading…")
		return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center, common.MutedStyle.Render(text))
	}
	out, _ := m.render()
	return out
}

// week is the week shown and its subjects.
func (m Model) week() (time.Time, [7]profile.DayBar, []subjectWeek) {
	today := m.mine.today
	monday := today.AddDate(0, 0, -((int(today.Weekday())+6)%7)+7*m.weekOffset)
	days, subs := weekOf(m.sessions, m.habits, m.mine, monday)
	return monday, days, subs
}

// render draws the page on the profile's grid: the header, the headlines, the
// week shown next to its subjects day by day, the heatmap, then badges
// next to the latest sessions.
func (m Model) render() (string, int) {
	p, today := m.mine.profile, m.mine.today
	g := profile.GridFor(m.width)
	monday, days, subs := m.week()
	open := m.allShown && len(subs) > maxSubjects

	keys := help("←/→", "previous/next week")
	if m.weekOffset != 0 {
		keys += "   " + help("0", "this week")
	}
	if open {
		keys += "   " + help("a", "fewer")
	} else if len(subs) > maxSubjects {
		keys += "   " + help("a", "all subjects")
	}
	keys += "   " + help("↑/↓", "scroll")
	// tight drops the "since" line of the header and the blank line over
	// the keys: two lines more for the page.
	frame := func(tight bool) (head, foot []string) {
		head = append(profile.Header(p, time.Now(), g.W, m.height >= 30 && !tight, false), "")
		foot = []string{"", keys}
		if m.height < 30 || tight {
			foot = foot[1:]
		}
		if m.loadErr != "" {
			foot = []string{common.MutedStyle.Render(m.loadErr), keys}
		}
		return head, foot
	}
	subjectCard := func(level int) []string {
		if open {
			level = openLevel
		}
		return g.Pair(m.weekModule(days, monday, g.Inner()), weekSubjects(subs, m.weekOffset, g.Inner(), level))
	}
	page := func(level int) (top, body []string) {
		top = profile.Join(g.Headlines(profile.ProfileHeadlines(p, today)), subjectCard(level),
			g.Full(profile.HeatmapModule(p, today, g.FullInner())))
		return top, profile.Join(top, g.Pair(profile.BadgesModule(p, today, g.Inner(), profile.Rows), profile.RecentModule(p, today, g.Inner(), profile.Rows)))
	}
	// The best page is the whole of it on screen, with no hint to scroll:
	// the roomiest by-subject card that does it, then the same with a
	// tight frame. Failing that, the heatmap in view, with two lines to
	// spare, as the "more below" hint takes the blank line under it and one
	// of the next; failing that, the densest everything.
	type option struct {
		tight bool
		level int
	}
	var options []option
	for _, tight := range []bool{false, true} {
		for level := 0; level <= lastLevel; level++ {
			options = append(options, option{tight, level})
		}
	}
	chosen := options[len(options)-1]
	found := false
	for _, o := range options {
		head, foot := frame(o.tight)
		if _, b := page(o.level); len(head)+len(b)+len(foot) <= m.height {
			chosen, found = o, true
			break
		}
	}
	for _, o := range options {
		if found {
			break
		}
		head, foot := frame(o.tight)
		if top, _ := page(o.level); len(head)+len(top)+2+len(foot) <= m.height {
			chosen, found = o, true
		}
	}
	head, foot := frame(chosen.tight)
	_, body := page(chosen.level)
	return profile.Frame(head, body, foot, m.width, m.height, m.scroll)
}

// weekModule is the week shown: bars stacked by subject; for this week
// the leeway left, for another its hours.
func (m Model) weekModule(days [7]profile.DayBar, monday time.Time, inner int) profile.Module {
	total := 0.0
	for _, d := range days {
		for _, s := range d.Segs {
			total += s.Hours
		}
	}
	title := "This week"
	switch m.weekOffset {
	case 0:
	case -1:
		title = "Last week"
	default:
		title = "Week of " + monday.Format("2 Jan 2006")
	}
	// This week's hours and the streak are above, under today's hours;
	// another week's hours are not.
	note := ""
	if m.weekOffset != 0 {
		note = common.AccentStyle.Render(profile.FormatHours(total))
	} else if s := m.mine.streak; s.LeewayPerWeek > 0 {
		// As Settings calls them: streak leeway days.
		switch left := s.LeewayRemaining; left {
		case 0:
			note = usedStyle.Render("streak leeway: none left")
		case 1:
			note = common.MutedStyle.Render("streak leeway: 1 day left")
		default:
			note = common.MutedStyle.Render(fmt.Sprintf("streak leeway: %d days left", left))
		}
	}
	return profile.Module{Title: title, Note: note, Body: profile.WeekChart(days, inner)}
}

var (
	usedStyle   = lipgloss.NewStyle().Foreground(theme.ColorWarning)
	todayStyle  = lipgloss.NewStyle().Foreground(theme.ColorAccent).Bold(true)
	futureStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("#2a2b3d"))
	fgStyle     = lipgloss.NewStyle().Foreground(theme.ColorFg)
)

// colorStyle is a subject's colour, or the accent when it is not one.
func colorStyle(hex string) lipgloss.Style {
	if len(hex) == 7 && hex[0] == '#' {
		return lipgloss.NewStyle().Foreground(lipgloss.Color(hex))
	}
	return lipgloss.NewStyle().Foreground(theme.ColorAccent)
}

// fmtHM is a duration as the website's subject card writes it: "0m",
// "22m", "4h 00m", "204h 34m".
func fmtHM(h float64) string {
	m := int(math.Round(h * 60))
	if m < 60 {
		return fmt.Sprintf("%dm", max(0, m))
	}
	return fmt.Sprintf("%dh %02dm", m/60, m%60)
}

var (
	trackStyle = lipgloss.NewStyle().Foreground(theme.ColorBorder)
	boldFg     = lipgloss.NewStyle().Foreground(theme.ColorFg).Bold(true)
)

// thickBar is a block bar w wide, frac of it filled in half blocks.
func thickBar(frac float64, w int, st lipgloss.Style) string {
	halves := barHalves(frac, w)
	filled := strings.Repeat("█", halves/2)
	if halves%2 == 1 {
		filled += "▌"
	}
	return st.Render(filled) + trackStyle.Render(strings.Repeat("░", max(0, w-lipgloss.Width(filled))))
}

// thinBar is a thin line bar w wide.
func thinBar(frac float64, w int, st lipgloss.Style) string {
	halves := barHalves(frac, w)
	filled := strings.Repeat("━", halves/2)
	if halves%2 == 1 {
		filled += "╸"
	}
	return st.Render(filled) + trackStyle.Render(strings.Repeat("─", max(0, w-lipgloss.Width(filled))))
}

// barHalves is how many half cells of w frac fills: at least one for any
// hours at all, so a little time still shows.
func barHalves(frac float64, w int) int {
	if frac <= 0 || w <= 0 {
		return 0
	}
	return min(w*2, max(1, int(math.Round(frac*float64(w*2)))))
}

// lastLevel is the densest the by-subject card gets. Level 0 is the card
// with room between subjects; 1 closes the gaps; 2 is one short line per
// subject with an inline bar for this week and one for all time (on a
// narrow card, three lines with all time beside the name).
const lastLevel = 2

// openLevel is lastLevel's card with every subject on it.
const openLevel = lastLevel + 1

// oneLineMin is the narrowest a card gets for subjects on one line each.
const oneLineMin = 44

// maxSubjects is how many subjects the block shows before "+ n more".
const maxSubjects = 5

// weekSubjects is the by-subject card: this week's hours, bold, with a
// thick bar, then today (this week only) and all time, dim, with a thin
// bar. Bars are scaled to the subject with the most hours in that period,
// and a subject's colour is the one it has everywhere else.
func weekSubjects(subs []subjectWeek, offset, inner, level int) profile.Module {
	mod := profile.Module{Title: "By subject"}
	if len(subs) == 0 {
		mod.Body = []string{common.MutedStyle.Render("No subjects yet.")}
		return mod
	}
	shown := subs
	if len(shown) > maxSubjects && level != openLevel {
		shown = shown[:maxSubjects-1]
	}
	weekTotal, topWeek, topAll := 0.0, 0.0, 0.0
	for _, s := range subs {
		weekTotal += s.week
	}
	for _, s := range shown {
		topWeek = max(topWeek, s.week)
		topAll = max(topAll, s.all)
	}
	label := "this week"
	switch offset {
	case 0:
	case -1:
		label = "last week"
	default:
		label = "that week"
	}
	mod.Right = common.AccentStyle.Render(label + " " + fmtHM(weekTotal))

	if level >= 2 && inner >= oneLineMin {
		mod.Body = oneLine(shown, subs[len(shown):], label, topWeek, topAll, inner)
		return mod
	}
	barW := max(4, inner-2)
	for i, s := range shown {
		col := colorStyle(s.color)
		nameSt := fgStyle
		if s.archived {
			nameSt = common.MutedStyle // archived: its hours still count
		}
		week := fmtHM(s.week)
		nameW := max(1, inner-2-1-lipgloss.Width(week))
		allTime := "all time " + fmtHM(s.all)
		name := nameSt.Render(trunc(s.name, nameW))
		if level >= 2 {
			// A narrow card: all time beside the name, dim, when it fits.
			if room := nameW - lipgloss.Width(trunc(s.name, nameW)) - 2; room >= lipgloss.Width(allTime) {
				name += "  " + common.MutedStyle.Render(allTime)
			}
		}
		head := col.Render("■") + " " + pad(name, nameW) + " " + boldFg.Render(week)
		frac := func(h, top float64) float64 {
			if top <= 0 {
				return 0
			}
			return h / top
		}
		mod.Body = append(mod.Body, head, "  "+thickBar(frac(s.week, topWeek), barW, col))
		if level < 2 {
			left := ""
			if offset == 0 {
				left = "today " + fmtHM(s.today)
			}
			right := allTime
			if gap := inner - 2 - lipgloss.Width(left) - lipgloss.Width(right); gap < 1 {
				right = fmtHM(s.all) // too narrow for the words
				if lipgloss.Width(left)+lipgloss.Width(right)+1 > inner-2 {
					left = "" // ...or for today
				}
			}
			gap := max(1, inner-2-lipgloss.Width(left)-lipgloss.Width(right))
			mod.Body = append(mod.Body, "  "+common.MutedStyle.Render(left+strings.Repeat(" ", gap)+right))
		}
		{
			mod.Body = append(mod.Body, "  "+thinBar(frac(s.all, topAll), barW, col))
		}
		if level == 0 && i < len(shown)-1 {
			mod.Body = append(mod.Body, "")
		}
	}
	if rest := subs[len(shown):]; len(rest) > 0 {
		week, all := 0.0, 0.0
		for _, s := range rest {
			week += s.week
			all += s.all
		}
		if level == 0 {
			mod.Body = append(mod.Body, "")
		}
		mod.Body = append(mod.Body, common.MutedStyle.Render(fmt.Sprintf("+ %d more · %s %s · %s all time", len(rest), fmtHM(week), label, fmtHM(all))))
	}
	legend := "thick bar: this week · thin bar: all time"
	if inner < lipgloss.Width(legend) {
		legend = "thick: week · thin: all time"
	}
	if level < 2 {
		if level == 0 {
			mod.Body = append(mod.Body, "")
		}
		mod.Body = append(mod.Body, common.MutedStyle.Render(trunc(legend, inner)))
	}
	return mod
}

// oneLine is the card with a line a subject, under a heading that names
// the columns: "■ name  <thick bar> week   <thin bar> all time". The week
// is bold, all time dim; the rest of the subjects are one more line.
func oneLine(shown, rest []subjectWeek, label string, topWeek, topAll float64, inner int) []string {
	const numW = 8
	nameW := 4
	for _, s := range shown {
		nameW = max(nameW, lipgloss.Width(s.name))
	}
	// 2 for the square, a space after the name, the two numbers, a space
	// before each bar but the first, and two spaces between the halves.
	fixed := 2 + 1 + 1 + numW + 2 + 1 + numW
	nameW = min(nameW, 12, inner-fixed-8)
	bars := inner - fixed - nameW
	thickW, thinW := (bars+1)/2, bars/2
	frac := func(h, top float64) float64 {
		if top <= 0 {
			return 0
		}
		return h / top
	}
	head := strings.Repeat(" ", 2+nameW+1) + pad("this week", thickW+1+numW+2) + "all time"
	out := []string{common.MutedStyle.Render(head)}
	for _, s := range shown {
		col := colorStyle(s.color)
		nameSt := fgStyle
		if s.archived {
			nameSt = common.MutedStyle
		}
		out = append(out, col.Render("■")+" "+pad(nameSt.Render(trunc(s.name, nameW)), nameW)+" "+
			thickBar(frac(s.week, topWeek), thickW, col)+" "+boldFg.Render(fmt.Sprintf("%*s", numW, fmtHM(s.week)))+"  "+
			thinBar(frac(s.all, topAll), thinW, col)+" "+common.MutedStyle.Render(fmt.Sprintf("%*s", numW, fmtHM(s.all))))
	}
	if len(rest) > 0 {
		week, all := 0.0, 0.0
		for _, s := range rest {
			week += s.week
			all += s.all
		}
		out = append(out, common.MutedStyle.Render(trunc(fmt.Sprintf("+ %d more · %s %s · %s all time", len(rest), fmtHM(week), label, fmtHM(all)), inner)))
	}
	return out
}

func help(key, desc string) string {
	return common.HelpKeyStyle.Render(key) + " " + common.HelpDescStyle.Render(desc)
}

func pad(s string, n int) string {
	return s + strings.Repeat(" ", max(0, n-lipgloss.Width(s)))
}

func trunc(s string, n int) string {
	if lipgloss.Width(s) <= n {
		return s
	}
	rs := []rune(s)
	for len(rs) > 0 && lipgloss.Width(string(rs))+1 > n {
		rs = rs[:len(rs)-1]
	}
	return string(rs) + "…"
}

// habitLess orders subjects by name ignoring case, as the database lists
// them.
func habitLess(a, b string) bool {
	if la, lb := strings.ToLower(a), strings.ToLower(b); la != lb {
		return la < lb
	}
	return a < b
}

func (m Model) loadData() tea.Cmd {
	needJoined := m.joined.IsZero()
	return func() tea.Msg {
		d := dataLoadedMsg{at: time.Now()}
		var err error
		if d.sessions, err = m.client.AllSessionsWithHabits(); err == nil {
			d.habits, err = m.client.ListHabits()
		}
		if err != nil {
			d.loadErr = api.LoadProblem(err)
			return d
		}
		if needJoined {
			d.joined, _ = m.client.JoinedAt()
		}
		// The streak minimum and your name come from your settings; leeway
		// from the settings tab, which may be newer.
		if p, err := m.client.GetProfile(); err == nil {
			d.minMinutes = p.StreakMinMinutes
			if p.DisplayName != nil {
				d.name = *p.DisplayName
			}
		}
		if strings.TrimSpace(d.name) == "" {
			d.name = "You"
		}
		return d
	}
}
