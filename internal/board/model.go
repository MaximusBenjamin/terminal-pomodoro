package board

import (
	"time"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/api"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/common"
	tea "github.com/charmbracelet/bubbletea"
)

// Client is what the board needs from the API (satisfied by *api.Client).
type Client interface {
	// Board is every user's row (everyone_board()).
	Board() ([]api.BoardMember, error)
	// Offline reports that tpom is used without an account: no board.
	Offline() bool
}

// pollInterval is how often the board re-reads while its tab is open, so
// hours and "studying now" stay current. The live clock itself is computed
// locally every second from studying_since.
const pollInterval = 20 * time.Second

// noticeFor is how long a message stays.
const noticeFor = 20 * time.Second

type boardLoadedMsg struct {
	members []api.BoardMember
	err     error
}

type pollMsg struct{}
type clockMsg struct{}

// Model is the Board tab: everyone using tpom, ranked.
type Model struct {
	client Client
	width  int
	height int
	active bool

	loaded   bool // a board has been read at least once
	members  []api.BoardMember
	loadErr  string
	notice   string
	noticeAt time.Time // notices fade after noticeFor
	period   Period
	offline  bool // no account: the tab offers to sign in

	now func() time.Time
}

// New creates the Board tab model.
func New(c Client) Model {
	return Model{client: c, width: 80, now: time.Now, offline: c.Offline()}
}

// Init reads the board, so the tab is ready, and starts the clocks.
func (m Model) Init() tea.Cmd {
	if m.offline {
		return nil
	}
	return tea.Batch(m.load(), pollCmd(), clockCmd())
}

// SetActive tells the board whether its tab is showing: it only polls then.
func (m *Model) SetActive(active bool) { m.active = active }

// IsTyping reports whether the board has the keyboard. It never does now
// that there is nothing to type; kept for the app's key routing.
func (m Model) IsTyping() bool { return false }

// SetNotice shows a message on the board.
func (m *Model) SetNotice(text string) { m.notice, m.noticeAt = text, m.now() }

// Refresh reloads the board.
func (m Model) Refresh() tea.Cmd {
	if m.offline {
		return nil
	}
	return m.load()
}

func pollCmd() tea.Cmd {
	return tea.Tick(pollInterval, func(time.Time) tea.Msg { return pollMsg{} })
}

func clockCmd() tea.Cmd {
	return tea.Tick(time.Second, func(time.Time) tea.Msg { return clockMsg{} })
}

func (m Model) load() tea.Cmd {
	c := m.client
	return func() tea.Msg {
		rows, err := c.Board()
		return boardLoadedMsg{members: rows, err: err}
	}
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
		m.loadErr = ""
		m.members, m.loaded = msg.members, true

	case pollMsg:
		if m.active {
			return m, tea.Batch(pollCmd(), m.load())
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
		switch msg.String() {
		case "left", "right":
			m.period = 1 - m.period
		case "r":
			m.notice = ""
			return m, m.load()
		}
	}
	return m, nil
}
