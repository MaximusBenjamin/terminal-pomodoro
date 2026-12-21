package stats

import (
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
	scroll     int // first body line shown
	weekOffset int // 0 = this week, -1 = last week, etc.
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
		m.loaded = true
		m.loadErr = msg.loadErr
		if msg.loadErr == "" {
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
		}
		if m.loaded && m.loadErr == "" {
			_, most := m.render()
			m.scroll = min(max(0, m.scroll), most)
		}
	}
	return m, nil
}

// View renders the stats view.
func (m Model) View() string {
	if !m.loaded {
		return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center,
			common.MutedStyle.Render("Loading stats..."))
	}
	if m.loadErr != "" {
		return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center,
			common.OvertimeStyle.Render("⚠ "+m.loadErr))
	}
	out, _ := m.render()
	return out
}

// render draws the page on the profile's grid: the header, the headlines, the
// week shown next to its subjects day by day, the heatmap, then badges
// next to the latest sessions.
func (m Model) render() (string, int) {
	p, today := m.mine.profile, m.mine.today
	g := profile.GridFor(m.width)
	monday := today.AddDate(0, 0, -((int(today.Weekday())+6)%7)+7*m.weekOffset)
	days, subs := weekOf(m.sessions, m.habits, m.mine, monday)

	head := append(profile.Header(p, time.Now(), g.W, m.height >= 30, false), "")
	keys := help("←/→", "previous/next week")
	if m.weekOffset != 0 {
		keys += "   " + help("0", "this week")
	}
	keys += "   " + help("↑/↓", "scroll")
	foot := []string{"", keys}
	if m.height < 30 {
		foot = foot[1:]
	}
	// The heatmap stays in view when it can: the by-subject card gets
	// denser, a level at a time, until the page down to the heatmap fits.
	var top, body []string
	for level := 0; level <= lastLevel; level++ {
		top = profile.Join(g.Headlines(profile.ProfileHeadlines(p, today)),
			g.Pair(m.weekModule(days, monday, g.Inner()), weekSubjects(subs, m.weekOffset, g.Inner(), level)),
			g.Full(profile.HeatmapModule(p, today, g.FullInner())))
		// Two lines more: the "more below" hint takes the blank line after
		// the heatmap and one of the next.
		if len(head)+len(top)+2+len(foot) <= m.height {
			break
		}
	}
	body = profile.Join(top, g.Pair(profile.BadgesModule(p, today, g.Inner(), profile.Rows), profile.RecentModule(p, today, g.Inner(), profile.Rows)))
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
	// This week's hours and the streak are in the headlines above; another
	// week's hours are not.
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
// with room between subjects; 1 closes the gaps; 2 drops the line of
// today and all time, all time moving up beside the name; 3 also drops the
// thin bar and the legend line.
const lastLevel = 3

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
	if len(shown) > maxSubjects {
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
			// All time beside the name, dim, when it fits.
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
		if level < 3 {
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
		mod.Body = append(mod.Body, common.MutedStyle.Render(fmt.Sprintf("+ %d more · %s this week · %s all time", len(rest), fmtHM(week), fmtHM(all))))
	}
	legend := "thick bar: this week · thin bar: all time"
	if inner < lipgloss.Width(legend) {
		legend = "thick: week · thin: all time"
	}
	if level < 3 {
		if level == 0 {
			mod.Body = append(mod.Body, "")
		}
		mod.Body = append(mod.Body, common.MutedStyle.Render(trunc(legend, inner)))
	}
	return mod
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
		var d dataLoadedMsg
		var err error
		if needJoined {
			d.joined, _ = m.client.JoinedAt()
		}
		d.sessions, err = m.client.AllSessionsWithHabits()
		if err != nil {
			d.loadErr = "Failed to load stats"
			return d
		}
		d.habits, _ = m.client.ListHabits()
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
