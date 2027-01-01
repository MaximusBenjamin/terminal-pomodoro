package board

import (
	"errors"
	"time"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/api"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/common"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/stats"
	tea "github.com/charmbracelet/bubbletea"
)

// Client is what the board needs from the API (satisfied by *api.Client).
type Client interface {
	// BoardPage is one leaderboard, ranked by the server (board_page());
	// api.ErrNoBoardPage when it cannot yet.
	BoardPage(period string) (api.BoardPage, error)
	// Board is the rows of everyone_board(), read then instead.
	Board() ([]api.BoardMember, error)
	// UserProfile is one person's profile (user_profile()).
	UserProfile(userID string) (api.UserProfile, error)
	// Offline reports that tpom is used without an account: no board.
	Offline() bool
}

// pollInterval is how often the board re-reads while its tab is open, so
// hours and "studying now" stay current. The live clock itself is computed
// locally every second from studying_since.
const pollInterval = 20 * time.Second

// noticeFor is how long a message stays.
const noticeFor = 20 * time.Second

// profileFresh is how long a read profile is used before reading it again;
// opening one reads it again sooner.
const (
	profileFresh = 60 * time.Second
	openFresh    = 10 * time.Second
)

// hoverDelay is how long the selection rests on a row before its profile is
// read for the preview line (so scrolling past rows reads nothing).
const hoverDelay = 300 * time.Millisecond

// boardLoadedMsg carries the leaderboards a read gave, by period.
type boardLoadedMsg struct {
	pages [2]*api.BoardPage
	err   error
}

type profileLoadedMsg struct {
	userID  string
	profile api.UserProfile
	err     error
}

type hoverMsg struct{ seq int }

type pollMsg struct{}
type clockMsg struct{}

// cached is a profile as last read.
type cached struct {
	profile api.UserProfile
	at      time.Time
	ok      bool
	err     string
	loading bool
}

// Model is the Board tab: the public board, ranked; and, when one is opened,
// a person's profile.
type Model struct {
	client Client
	width  int
	height int
	active bool

	pages    [2]*api.BoardPage // by period; nil until read
	loadErr  string
	notice   string
	noticeAt time.Time // notices fade after noticeFor
	period   Period    // the leaderboard in focus
	offline  bool      // no account: the tab offers to sign in
	timing   bool      // a run is under way in this window
	choice   common.Choice
	hidden   bool // the last known choice was not to be on the public board

	selected string // user id of the highlighted row; you, at first
	hoverSeq int

	profiles map[string]*cached
	open     bool        // the selected person's profile is showing
	profile  stats.Pages // where in it
	mine     stats.Pages // what your Stats show

	now func() time.Time
}

// New creates the Board tab model.
func New(c Client) Model {
	return Model{client: c, width: 80, now: time.Now, offline: c.Offline(), profiles: map[string]*cached{}}
}

// Init reads the board, so the tab is ready, and starts the clocks.
func (m Model) Init() tea.Cmd {
	if m.offline {
		return nil
	}
	return tea.Batch(m.load(), pollCmd(), clockCmd())
}

// SetActive tells the board whether its tab is showing: it only polls then.
// Leaving the tab closes an open profile: the tab opens on the board.
func (m *Model) SetActive(active bool) {
	if !active {
		m.open = false
		m.ensureSelection()
	}
	m.active = active
}

// IsTyping reports whether the board has the keyboard. It never does now
// that there is nothing to type; kept for the app's key routing.
func (m Model) IsTyping() bool { return false }

// SetMine tells the board what your Stats show: your own profile is the same.
func (m *Model) SetMine(p stats.Pages) { m.mine = p }

// SetNotice shows a message on the board.
func (m *Model) SetNotice(text string) { m.notice, m.noticeAt = text, m.now() }

// SetTiming tells the board whether a run is under way in this window.
func (m *Model) SetTiming(timing bool) { m.timing = timing }

// SetChoice tells the board whether you are on the public board, as far as
// that is known.
func (m *Model) SetChoice(c common.Choice) {
	m.choice = c
	if c == common.Listed || c == common.Hidden {
		m.hidden = c == common.Hidden
	}
}

// SessionChanged forgets your own profile (a session was just saved or
// dropped) and reloads the board, and your profile when it is open.
func (m Model) SessionChanged() tea.Cmd {
	if m.offline {
		return nil
	}
	cmds := []tea.Cmd{m.load()}
	for _, r := range m.rows() {
		if r.IsMe {
			if c := m.profiles[r.UserID]; c != nil {
				c.at = time.Time{}
			}
			if m.open && m.selected == r.UserID {
				cmds = append(cmds, m.loadProfile(r.UserID))
			}
		}
	}
	return tea.Batch(cmds...)
}

// Refresh reloads the board, and the open profile.
func (m Model) Refresh() tea.Cmd {
	if m.offline {
		return nil
	}
	if m.open {
		return tea.Batch(m.load(), m.loadProfile(m.selected))
	}
	return m.load()
}

func pollCmd() tea.Cmd {
	return tea.Tick(pollInterval, func(time.Time) tea.Msg { return pollMsg{} })
}

func clockCmd() tea.Cmd {
	return tea.Tick(time.Second, func(time.Time) tea.Msg { return clockMsg{} })
}

// load reads the leaderboard in focus. From a server without board_page it
// reads everyone_board, which gives both.
func (m Model) load() tea.Cmd {
	c, p, now := m.client, m.period, m.now
	return func() tea.Msg {
		var msg boardLoadedMsg
		page, err := c.BoardPage(p.key())
		switch {
		case errors.Is(err, api.ErrNoBoardPage):
			var members []api.BoardMember
			if members, msg.err = c.Board(); msg.err == nil {
				for _, q := range []Period{Week, AllTime} {
					pg := pageOf(members, q, now())
					msg.pages[q] = &pg
				}
			}
		case err != nil:
			msg.err = err
		default:
			msg.pages[p] = &page
		}
		return msg
	}
}

// loadProfile reads a profile, marking it as on its way.
func (m Model) loadProfile(id string) tea.Cmd {
	if id == "" {
		return nil
	}
	c := m.profiles[id]
	if c == nil {
		c = &cached{}
		m.profiles[id] = c
	}
	c.loading = true
	cl := m.client
	return func() tea.Msg {
		p, err := cl.UserProfile(id)
		return profileLoadedMsg{userID: id, profile: p, err: err}
	}
}

// stale reports whether a profile should be read (again).
func (m Model) stale(id string) bool {
	c := m.profiles[id]
	return c == nil || (!c.loading && m.now().Sub(c.at) > profileFresh)
}

// page is the leaderboard in focus, nil until read.
func (m Model) page() *api.BoardPage { return m.pages[m.period] }

// rows is the people on it.
func (m Model) rows() []api.BoardRow {
	if pg := m.page(); pg != nil {
		return pg.Rows
	}
	return nil
}

// selectedMinutes is the hours the highlighted row shows, in minutes.
func (m Model) selectedMinutes() (int, bool) {
	rows := m.rows()
	if i := indexOf(rows, m.selected); i >= 0 {
		return rows[i].Minutes, true
	}
	return 0, false
}

// ensureSelection keeps the highlight on someone on the board: you at
// first, the top row when you are not there. An open profile stays, though
// its person may have left the rows that are shown.
func (m *Model) ensureSelection() {
	rows := m.rows()
	if m.open || len(rows) == 0 || indexOf(rows, m.selected) >= 0 {
		return
	}
	m.selected = rows[0].UserID
	for _, r := range rows {
		if r.IsMe {
			m.selected = r.UserID
		}
	}
}

// moveSelection moves the highlight by delta rows of the focused
// leaderboard, and reads the new row's profile once it rests there.
func (m *Model) moveSelection(delta int) tea.Cmd {
	rows := m.rows()
	if len(rows) == 0 {
		return nil
	}
	i := indexOf(rows, m.selected)
	next := min(len(rows)-1, max(0, i+delta))
	if i < 0 {
		next = 0
	}
	if rows[next].UserID == m.selected {
		return nil
	}
	m.selected = rows[next].UserID
	return m.hover()
}

func (m *Model) hover() tea.Cmd {
	m.hoverSeq++
	seq := m.hoverSeq
	return tea.Tick(hoverDelay, func(time.Time) tea.Msg { return hoverMsg{seq: seq} })
}

// Update handles messages.
func (m Model) Update(msg tea.Msg) (Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height

	case boardLoadedMsg:
		if msg.err != nil {
			// Keep the last board; say it could not be refreshed.
			m.loadErr = api.Reason(msg.err)
			return m, nil
		}
		first := m.pages == [2]*api.BoardPage{}
		m.loadErr = ""
		before, had := m.selectedMinutes()
		for p, pg := range msg.pages {
			if pg != nil {
				tidy(pg.Rows)
				m.pages[p] = pg
			}
		}
		m.ensureSelection()
		if first {
			return m, m.hover()
		}
		// The line about the selected row must agree with the row.
		if after, has := m.selectedMinutes(); had && has && after != before {
			return m, m.loadProfile(m.selected)
		}

	case profileLoadedMsg:
		c := m.profiles[msg.userID]
		if c == nil {
			c = &cached{}
			m.profiles[msg.userID] = c
		}
		c.loading = false
		c.at = m.now()
		if msg.err != nil {
			c.err = api.Reason(msg.err)
			if errors.Is(msg.err, api.ErrNoProfile) {
				c.profile, c.ok = api.UserProfile{}, false // they chose not to be seen
			}
			return m, nil
		}
		c.profile, c.ok, c.err = msg.profile, true, ""

	case hoverMsg:
		if msg.seq == m.hoverSeq && m.stale(m.selected) {
			return m, m.loadProfile(m.selected)
		}

	case pollMsg:
		if m.active {
			cmds := []tea.Cmd{pollCmd(), m.load()}
			if m.open && m.stale(m.selected) {
				cmds = append(cmds, m.loadProfile(m.selected))
			}
			return m, tea.Batch(cmds...)
		}
		return m, pollCmd()

	case clockMsg:
		if m.notice != "" && m.now().Sub(m.noticeAt) > noticeFor {
			m.notice = ""
		}
		return m, clockCmd() // re-render: the "studying now" clocks move

	case tea.KeyMsg:
		if m.offline {
			if msg.String() == "s" {
				return m, func() tea.Msg { return common.SignInRequestMsg{} }
			}
			return m, nil
		}
		if m.open {
			return m.updateProfile(msg)
		}
		switch msg.String() {
		case "left", "right", "tab":
			m.period, m.loadErr = m.period.Other(), ""
			m.ensureSelection()
			return m, m.load()
		case "up", "k":
			return m, m.moveSelection(-1)
		case "down", "j":
			return m, m.moveSelection(1)
		case "home", "g":
			return m, m.moveSelection(-len(m.rows()))
		case "end", "G":
			return m, m.moveSelection(len(m.rows()))
		case "enter", " ":
			return m.openProfile()
		case "p":
			for _, r := range m.rows() {
				if r.IsMe {
					m.selected = r.UserID
				}
			}
			return m.openProfile()
		case "r":
			m.notice = ""
			return m, m.load()
		}
	}
	return m, nil
}

func (m Model) openProfile() (Model, tea.Cmd) {
	if m.selected == "" {
		return m, nil
	}
	m.open, m.profile = true, stats.Pages{}
	// Opening reads it again when it is more than a few seconds old.
	if c := m.profiles[m.selected]; c == nil || (!c.loading && m.now().Sub(c.at) > openFresh) {
		return m, m.loadProfile(m.selected)
	}
	return m, nil
}

// updateProfile handles keys while a profile is showing.
func (m Model) updateProfile(msg tea.KeyMsg) (Model, tea.Cmd) {
	switch msg.String() {
	case "esc", "backspace", "enter":
		m.open = false
		m.ensureSelection()
	case "[", "]":
		// The previous or next person of the leaderboard in focus.
		delta := 1
		if msg.String() == "[" {
			delta = -1
		}
		rows := m.rows()
		if len(rows) == 0 {
			return m, nil
		}
		i := indexOf(rows, m.selected)
		m.selected = rows[(max(0, i)+delta+len(rows))%len(rows)].UserID
		m.profile = stats.Pages{}
		if m.stale(m.selected) {
			return m, m.loadProfile(m.selected)
		}
	case "p":
		for _, r := range m.rows() {
			if r.IsMe && r.UserID != m.selected {
				m.selected, m.profile = r.UserID, stats.Pages{}
				if m.stale(m.selected) {
					return m, m.loadProfile(m.selected)
				}
			}
		}
	case "r":
		return m, tea.Batch(m.load(), m.loadProfile(m.selected))
	default:
		if c := m.profiles[m.selected]; c != nil && c.ok {
			m.profile = m.shown()
			m.profile.Key(msg.String())
		}
	}
	return m, nil
}

// shown is the open profile as it is now.
func (m Model) shown() stats.Pages {
	c := m.profiles[m.selected]
	who := stats.Person{UserProfile: c.profile, Keys: [][2]string{{"esc", "back"}}}
	if c.err != "" {
		who.Note = "Could not refresh: " + c.err
	}
	if len(m.rows()) > 1 {
		who.Keys = append(who.Keys, [2]string{"[ ]", "person"})
	}
	if !c.profile.IsMe {
		who.Keys = append(who.Keys, [2]string{"p", "you"})
	}
	m.profile.Show(who, m.mine, m.now(), m.width, m.height)
	return m.profile
}

// ProfileOpen reports whether a profile is showing.
func (m Model) ProfileOpen() bool { return m.open }
