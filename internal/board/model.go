package board

import (
	"fmt"
	"strings"
	"time"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/api"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
)

// Client is what the board needs from the API (satisfied by *api.Client).
type Client interface {
	MyGroups() ([]api.Group, error)
	GroupBoard(groupID string) ([]api.BoardMember, error)
	CreateGroup(name string) (api.Group, error)
	JoinGroup(code string) error
}

// pollInterval is how often the board re-reads while its tab is open, so
// hours and "studying now" stay current. The live clock itself is computed
// locally every second from studying_since.
const pollInterval = 20 * time.Second

// noticeFor is how long a message such as "Joined Study Crew." stays.
const noticeFor = 20 * time.Second

type groupsLoadedMsg struct {
	groups []api.Group
	err    error
	// selectID, when set, selects that group after loading (a group just
	// created or joined).
	selectID string
	notice   string
}

type boardLoadedMsg struct {
	groupID string
	members []api.BoardMember
	err     error
}

type pollMsg struct{}
type clockMsg struct{}

// inputMode is what the text field is for.
type inputMode int

const (
	noInput inputMode = iota
	createInput
	joinInput
)

// Model is the Board tab.
type Model struct {
	client Client
	width  int
	height int
	active bool

	groupsLoaded bool
	groups       []api.Group
	sel          int
	members      []api.BoardMember
	boardFor     string // group id the members belong to
	loadErr      string
	notice       string
	noticeAt     time.Time // notices fade after noticeFor
	period       Period

	mode  inputMode
	input textinput.Model
	busy  bool // a create or join request is running

	now func() time.Time
}

// New creates the Board tab model.
func New(c Client) Model {
	ti := textinput.New()
	ti.CharLimit = 40
	ti.Width = 40
	return Model{client: c, input: ti, width: 80, now: time.Now}
}

// Init loads the groups (cheap) so the tab is ready, and starts the clocks.
func (m Model) Init() tea.Cmd {
	return tea.Batch(m.loadGroups("", ""), pollCmd(), clockCmd())
}

// SetActive tells the board whether its tab is showing: it only polls then.
func (m *Model) SetActive(active bool) { m.active = active }

// IsTyping reports whether the board's text field has the keyboard.
func (m Model) IsTyping() bool { return m.mode != noInput }

// Refresh reloads the groups and the selected board.
func (m Model) Refresh() tea.Cmd { return m.loadGroups(m.selectedID(), "") }

func pollCmd() tea.Cmd {
	return tea.Tick(pollInterval, func(time.Time) tea.Msg { return pollMsg{} })
}

func clockCmd() tea.Cmd {
	return tea.Tick(time.Second, func(time.Time) tea.Msg { return clockMsg{} })
}

func (m Model) selectedID() string {
	if m.sel >= 0 && m.sel < len(m.groups) {
		return m.groups[m.sel].ID
	}
	return ""
}

func (m Model) loadGroups(selectID, notice string) tea.Cmd {
	c := m.client
	return func() tea.Msg {
		gs, err := c.MyGroups()
		return groupsLoadedMsg{groups: gs, err: err, selectID: selectID, notice: notice}
	}
}

func (m Model) loadBoard() tea.Cmd {
	id := m.selectedID()
	if id == "" {
		return nil
	}
	c := m.client
	return func() tea.Msg {
		rows, err := c.GroupBoard(id)
		return boardLoadedMsg{groupID: id, members: rows, err: err}
	}
}

// Update handles messages.
func (m Model) Update(msg tea.Msg) (Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height

	case groupsLoadedMsg:
		m.busy = false
		m.groupsLoaded = true
		if msg.err != nil {
			m.loadErr = api.Reason(msg.err)
			return m, nil
		}
		m.loadErr = ""
		if msg.notice != "" {
			m.notice, m.noticeAt = msg.notice, m.now()
		}
		prev := m.selectedID()
		m.groups = msg.groups
		m.sel = 0
		want := prev
		if msg.selectID != "" {
			want = msg.selectID
		}
		for i, g := range m.groups {
			if g.ID == want {
				m.sel = i
			}
		}
		if m.selectedID() != m.boardFor {
			m.members, m.boardFor = nil, ""
		}
		return m, m.loadBoard()

	case boardLoadedMsg:
		if msg.groupID != m.selectedID() {
			return m, nil // an answer for a group no longer shown
		}
		if msg.err != nil {
			m.loadErr = api.Reason(msg.err)
			return m, nil
		}
		m.loadErr = ""
		m.members, m.boardFor = msg.members, msg.groupID

	case pollMsg:
		if m.active && m.mode == noInput {
			return m, tea.Batch(pollCmd(), m.loadGroups(m.selectedID(), ""))
		}
		return m, pollCmd()

	case noticeMsg:
		m.busy = false
		m.notice, m.noticeAt = msg.text, m.now()

	case clockMsg:
		if m.notice != "" && m.now().Sub(m.noticeAt) > noticeFor {
			m.notice = ""
		}
		return m, clockCmd() // re-render: the "studying now" clocks move

	case tea.KeyMsg:
		if m.mode != noInput {
			return m.updateInput(msg)
		}
		return m.updateKeys(msg)

	default:
		// The text field's cursor blink.
		if m.mode != noInput {
			var cmd tea.Cmd
			m.input, cmd = m.input.Update(msg)
			return m, cmd
		}
	}
	return m, nil
}

func (m Model) updateKeys(msg tea.KeyMsg) (Model, tea.Cmd) {
	switch msg.String() {
	case "left", "right":
		m.period = 1 - m.period
	case "g", "]":
		if len(m.groups) > 1 {
			m.sel = (m.sel + 1) % len(m.groups)
			m.members, m.boardFor, m.notice, m.loadErr = nil, "", "", ""
			return m, m.loadBoard()
		}
	case "[", "G":
		if len(m.groups) > 1 {
			m.sel = (m.sel + len(m.groups) - 1) % len(m.groups)
			m.members, m.boardFor, m.notice, m.loadErr = nil, "", "", ""
			return m, m.loadBoard()
		}
	case "r":
		m.notice = ""
		return m, m.loadGroups(m.selectedID(), "")
	case "c":
		return m.startInput(createInput), textinput.Blink
	case "j":
		return m.startInput(joinInput), textinput.Blink
	}
	return m, nil
}

func (m Model) startInput(mode inputMode) Model {
	m.mode = mode
	m.notice = ""
	m.input.SetValue("")
	if mode == createInput {
		m.input.Placeholder = "group name"
		m.input.CharLimit = 40
	} else {
		m.input.Placeholder = "xxxx-xxxx-xxxx (dashes optional)"
		m.input.CharLimit = 20
	}
	m.input.Focus()
	return m
}

func (m Model) updateInput(msg tea.KeyMsg) (Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		m.mode = noInput
		m.input.Blur()
		return m, nil
	case "enter":
		if m.busy {
			return m, nil
		}
		text := strings.TrimSpace(m.input.Value())
		if text == "" {
			return m, nil
		}
		mode := m.mode
		m.mode = noInput
		m.input.Blur()
		m.busy = true
		return m, m.submit(mode, text)
	}
	var cmd tea.Cmd
	m.input, cmd = m.input.Update(msg)
	return m, cmd
}

// submit creates or joins a group, then reloads the groups and selects it.
func (m Model) submit(mode inputMode, text string) tea.Cmd {
	c := m.client
	before := map[string]bool{}
	for _, g := range m.groups {
		before[g.ID] = true
	}
	return func() tea.Msg {
		if mode == createInput {
			g, err := c.CreateGroup(text)
			if err != nil {
				return noticeMsg{"Could not create the group: " + api.Reason(err)}
			}
			gs, err := c.MyGroups()
			return groupsLoadedMsg{groups: gs, err: err, selectID: g.ID,
				notice: fmt.Sprintf("Created %s. Friends join with code %s", CleanName(g.Name), api.FormatJoinCode(g.JoinCode))}
		}
		if err := c.JoinGroup(text); err != nil {
			reason := api.Reason(err)
			if reason == "unknown code" {
				reason = "no group has this code. Codes look like ab12-cd34-ef56; ask the friend who made the group"
			}
			return noticeMsg{fmt.Sprintf("Could not join with %q: %s", text, reason)}
		}
		gs, err := c.MyGroups()
		sel, name := "", ""
		for _, g := range gs {
			if !before[g.ID] {
				sel, name = g.ID, CleanName(g.Name)
			}
		}
		notice := "You are already in that group."
		if sel != "" {
			notice = "Joined " + name + "."
		}
		return groupsLoadedMsg{groups: gs, err: err, selectID: sel, notice: notice}
	}
}

// noticeMsg reports a failed create or join without touching the groups.
type noticeMsg struct{ text string }
