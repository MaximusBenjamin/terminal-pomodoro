package stats

import (
	"fmt"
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

// render draws the page on the profile's grid: the header, the cards, the
// week shown next to its subjects day by day, the heatmap, then badges
// next to the latest sessions.
func (m Model) render() (string, int) {
	p, today := m.mine.profile, m.mine.today
	g := profile.GridFor(m.width)
	monday := today.AddDate(0, 0, -((int(today.Weekday())+6)%7)+7*m.weekOffset)
	days, subs := weekOf(m.sessions, m.habits, m.mine, monday)

	head := append(profile.Header(p, time.Now(), g.W, m.height >= 30, false), "")
	body := profile.Join(g.Cards(profile.ProfileCards(p, today)),
		g.Pair(m.weekModule(days, monday, g.Inner()), weekSubjects(subs, days, m.weekOffset, g.Inner(), profile.Rows)),
		g.Full(profile.HeatmapModule(p, today, g.FullInner())),
		g.Pair(profile.BadgesModule(p, today, g.Inner(), profile.Rows), profile.RecentModule(p, today, g.Inner(), profile.Rows)))
	keys := help("←/→", "previous/next week")
	if m.weekOffset != 0 {
		keys += "   " + help("0", "this week")
	}
	keys += "   " + help("↑/↓", "scroll")
	foot := []string{"", keys}
	if m.height < 30 {
		foot = foot[1:]
	}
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
	// This week's hours and the streak are on the cards above; another
	// week's hours are not.
	note := ""
	if m.weekOffset != 0 {
		note = common.AccentStyle.Render(profile.FormatHours(total))
	} else if s := m.mine.streak; s.LeewayPerWeek > 0 {
		// As Settings calls them: streak leeway days.
		switch left := s.LeewayRemaining; left {
		case 0:
			note = usedStyle.Render("no streak leeway left")
		case 1:
			note = common.MutedStyle.Render("1 streak leeway day left")
		default:
			note = common.MutedStyle.Render(fmt.Sprintf("%d streak leeway days left", left))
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

// weekSubjects: each subject's days in the week shown (a full block from
// five minutes, a light one under that), then as on a profile its hours
// all time and in that week, in at most rows lines.
func weekSubjects(subs []subjectWeek, days [7]profile.DayBar, offset, inner, rows int) profile.Module {
	note, wkLabel := "this week", " wk"
	if offset != 0 {
		note, wkLabel = "that week", ""
	}
	mod := profile.Module{Title: "Subjects", Note: common.MutedStyle.Render(note)}
	if len(subs) == 0 {
		mod.Body = []string{common.MutedStyle.Render("No subjects yet.")}
		return mod
	}
	const cellsW, hoursW, weekW = 7*3 - 1, 6, 10
	nameW := 4
	for _, s := range subs {
		nameW = max(nameW, lipgloss.Width(s.name))
	}
	nameW = max(4, min(nameW, 16, inner-(2+1+cellsW+1+hoursW+weekW)))
	numsAt := inner - hoursW - weekW

	var b strings.Builder
	b.WriteString(strings.Repeat(" ", 2+nameW+1))
	for i, d := range days {
		st := common.MutedStyle
		if d.Today {
			st = todayStyle
		}
		b.WriteString(st.Render(d.Name[:1]))
		if i < 6 {
			b.WriteString("  ")
		}
	}
	head := b.String()
	head += strings.Repeat(" ", max(1, numsAt-lipgloss.Width(head))) +
		common.MutedStyle.Render(fmt.Sprintf("%*s%*s", hoursW, "total", weekW, "week"))
	mod.Body = []string{head}

	shown := subs
	if len(shown) > rows-1 {
		shown = shown[:rows-2]
	}
	const threshold = 5.0 / 60.0
	for _, s := range shown {
		col := colorStyle(s.color)
		nameSt := fgStyle
		if s.archived {
			nameSt = common.MutedStyle // archived: its hours still count
		}
		var row strings.Builder
		row.WriteString(col.Render("■") + " " + nameSt.Render(pad(trunc(s.name, nameW), nameW)) + " ")
		for i, h := range s.daily {
			switch {
			case days[i].Future:
				row.WriteString(futureStyle.Render("░░"))
			case h >= threshold:
				row.WriteString(col.Render("██"))
			case h > 0:
				row.WriteString(col.Render("▒▒"))
			default:
				row.WriteString(common.MutedStyle.Render("░░"))
			}
			if i < 6 {
				row.WriteString(" ")
			}
		}
		line := row.String()
		wk := "–"
		if s.week > 0 {
			wk = profile.FormatHours(s.week) + wkLabel
		}
		line += strings.Repeat(" ", max(1, numsAt-lipgloss.Width(line))) +
			common.AccentStyle.Render(fmt.Sprintf("%*s", hoursW, profile.FormatHours(s.all))) +
			common.MutedStyle.Render(fmt.Sprintf("%*s", weekW, wk))
		mod.Body = append(mod.Body, line)
	}
	if rest := subs[len(shown):]; len(rest) > 0 {
		h := 0.0
		for _, s := range rest {
			h += s.all
		}
		mod.Body = append(mod.Body, common.MutedStyle.Render(fmt.Sprintf("  + %d more · %s", len(rest), profile.FormatHours(h))))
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
