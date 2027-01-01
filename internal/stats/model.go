package stats

import (
	"cmp"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/api"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/common"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"
)

// dataLoadedMsg carries all stats data after loading.
type dataLoadedMsg struct {
	sessions   []api.SessionWithHabit
	habits     []common.Habit
	minMinutes int
	loadErr    string
	at         time.Time // when the load began
}

// Pages is somebody's hours on the screen, as a few pages: yours on the Stats
// tab, or those of a person on the Board.
type Pages struct {
	data    *data // what is drawn; nil before the first load
	width   int
	height  int
	loadErr string
	page    string  // the open page's name; "" is the first
	back    int     // weeks back
	scroll  int     // first line of the page shown
	g       bool    // g was the last key: another goes to the first page
	who     *Person // named with the pages, on the Board
	head    [][]piece
	beside  bool // head is on the line of the page names, not above it
}

// Model is the Stats tab: your pages, and what they are made from.
type Model struct {
	Pages
	client     *api.Client
	sessions   []api.SessionWithHabit
	habits     []common.Habit
	minMinutes int
	leeway     int
	readAt     time.Time // when the load now on screen began
	running    []api.NewSession
}

// New creates a new stats model.
func New(c *api.Client, leeway int) Model {
	return Model{
		Pages:  Pages{width: 80},
		client: c,
		leeway: leeway,
	}
}

// SetLeeway updates the leeway setting without reloading.
func (m *Model) SetLeeway(leeway int) {
	m.leeway = leeway
	if m.data != nil {
		m.rebuild()
	}
}

// SetRunning counts a running timer in, as the Board does. Only what is drawn
// changes: nothing is saved.
func (m *Model) SetRunning(running []api.NewSession) {
	same := slices.EqualFunc(m.running, running, func(a, b api.NewSession) bool {
		return a.HabitID == b.HabitID && a.ActualSeconds/60 == b.ActualSeconds/60
	})
	m.running = running
	if !same && m.data != nil {
		m.rebuild()
	}
}

// counted is the loaded sessions and the running ones.
func (m Model) counted() []api.SessionWithHabit {
	all := slices.Clip(m.sessions)
	for _, r := range m.running {
		s := api.SessionWithHabit{HabitID: r.HabitID, StartTime: r.Start.Local(), ActualSecs: r.ActualSeconds}
		if i := slices.IndexFunc(m.habits, func(h common.Habit) bool { return h.ID == r.HabitID }); i >= 0 {
			s.HabitName, s.HabitColor = m.habits[i].Name, m.habits[i].Color
		} else if i := slices.IndexFunc(m.sessions, func(o api.SessionWithHabit) bool { return o.HabitID == r.HabitID }); i >= 0 {
			// Archived while it ran.
			s.HabitName, s.HabitColor = m.sessions[i].HabitName, m.sessions[i].HabitColor
		}
		all = append(all, s)
	}
	return all
}

// Init returns a command that loads all stats data.
func (m Model) Init() tea.Cmd {
	return m.loadData()
}

func (m *Model) rebuild() {
	now, ss := time.Now(), m.counted()
	m.data = newData(buildMine(ss, m.habits, m.minMinutes, m.leeway, now), ss, m.habits, now)
	m.keep()
}

// at is the open page among the visible ones.
func (m Pages) at() int {
	i := slices.IndexFunc(m.data.visible(), func(v int) bool { return pages[v].name == m.page })
	return max(0, i)
}

// open shows page n of the visible ones, from its start.
func (m *Pages) open(n int) {
	m.page, m.back, m.scroll = pages[m.data.visible()[n]].name, 0, 0
}

// keep holds the open page and how far back it is within what there is.
func (m *Pages) keep() {
	if m.data == nil {
		return
	}
	n := m.at()
	m.page = pages[m.data.visible()[n]].name
	m.back = min(m.back, m.data.maxBack(n))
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
			if msg.at.After(m.readAt) {
				m.readAt = msg.at
			}
			m.sessions, m.habits, m.minMinutes = msg.sessions, msg.habits, msg.minMinutes
			m.rebuild()
		}
	case common.StatsRefreshMsg:
		m.g = false
		return m, m.loadData()
	case tea.WindowSizeMsg:
		// The scroll stays: the app makes the tab lower for a key press and
		// while something stands under it.
		m.width = msg.Width
		m.height = msg.Height
		m.keep()
	case tea.KeyMsg:
		if m.data != nil {
			m.Key(msg.String())
		}
	}
	return m, nil
}

// most is the furthest the open page scrolls.
func (m Pages) most() int {
	if narrow(m.width, m.height) {
		return max(0, len(m.data.rows(m.loadErr))-m.height)
	}
	return m.data.maxScroll(m.at(), m.height)
}

// Key moves through the pages.
func (m *Pages) Key(k string) {
	n, count := m.at(), len(m.data.visible())
	step, half, most := 3, max(1, m.height/2), m.most()
	if narrow(m.width, m.height) {
		step = 1 // the list may be a line or two high
	}
	m.scroll = min(m.scroll, most)
	gg := m.g && k == "g"
	m.g = k == "g" && !gg
	switch {
	case gg:
		m.open(0)
	case k == "G":
		m.open(count - 1)
	case k == "tab":
		m.open((n + 1) % count)
	case k == "shift+tab":
		m.open((n + count - 1) % count)
	case k >= "1" && k <= "3" && len(k) == 1:
		if to := int(k[0] - '1'); to < count {
			m.open(to)
		}
	case k == "left":
		m.back++
	case k == "right":
		m.back = max(0, m.back-1)
	case k == "0":
		m.back = 0
	case k == "down" || k == "j":
		m.down(step)
	case k == "up" || k == "k":
		m.up(step)
	case k == "ctrl+d":
		m.down(half)
	case k == "ctrl+u":
		m.up(half)
	}
	m.keep()
	m.scroll = max(0, min(m.scroll, m.most()))
}

// down scrolls the page, and from its end goes on to the next.
func (m *Pages) down(lines int) {
	switch {
	case m.scroll < m.most():
		m.scroll += lines
	case !narrow(m.width, m.height) && m.at() < len(m.data.visible())-1:
		m.open(m.at() + 1)
	}
}

// up scrolls the page, and from its start goes back to the end of the one
// before.
func (m *Pages) up(lines int) {
	switch {
	case m.scroll > 0:
		// The places down stopped at, counted from the top.
		m.scroll = (m.scroll - 1) / lines * lines
	case !narrow(m.width, m.height) && m.at() > 0:
		m.open(m.at() - 1)
		m.scroll = m.most()
	}
}

// View draws the open page.
func (m Pages) View() string {
	if m.data == nil {
		text := cmp.Or(m.loadErr, "Loading…")
		return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center, common.MutedStyle.Render(text))
	}
	colors := lipgloss.ColorProfile()
	bg, fg := screenColours()
	st := style{flat: colors >= termenv.ANSI, mono: colors == termenv.Ascii, fullEdges: os.Getenv("TERM_PROGRAM") == "Apple_Terminal", blocks: slantless(os.Getenv)}
	pal := newPalette(bg, fg, colors)
	return m.draw(pal, st).render(colors)
}

func (m Pages) draw(pal palette, st style) *canvas {
	c := render(m.data, pal, st, m.at(), m.back, m.scroll, m.width, m.height, m.loadErr)
	if m.who != nil {
		return m.framed(c, pal)
	}
	return c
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
		// The streak minimum comes from your settings; leeway from the settings
		// tab, which may be newer.
		if p, err := m.client.GetProfile(); err == nil {
			d.minMinutes = p.StreakMinMinutes
		}
		return d
	}
}
