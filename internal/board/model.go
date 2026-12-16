package board

import (
	"fmt"
	"strings"
	"time"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/api"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/common"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
)

// Client is what the board needs from the API (satisfied by *api.Client).
type Client interface {
	MyGroups() ([]api.Group, error)
	GroupBoard(groupID string) ([]api.BoardMember, error)
	CreateGroup(name string) (api.Group, error)
	JoinGroup(code string) error
	LeaveGroup(groupID string) error
	SetMySharing(groupID string, fields map[string]bool) error
	// Offline reports that tpom is used without an account: no groups.
	Offline() bool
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
	busy  bool // a create, join, leave or sharing request is running

	// confirmLeave asks "Leave <group>?" before leaving the selected group.
	confirmLeave bool
	offline      bool // no account: the tab offers to sign in

	now func() time.Time
}

// New creates the Board tab model.
func New(c Client) Model {
	ti := textinput.New()
	ti.CharLimit = 40
	ti.Width = 40
	return Model{client: c, input: ti, width: 80, now: time.Now, offline: c.Offline()}
}

// Init loads the groups (cheap) so the tab is ready, and starts the clocks.
func (m Model) Init() tea.Cmd {
	if m.offline {
		return nil
	}
	return tea.Batch(m.loadGroups("", ""), pollCmd(), clockCmd())
}

// SetActive tells the board whether its tab is showing: it only polls then.
func (m *Model) SetActive(active bool) { m.active = active }

// IsTyping reports whether the board has the keyboard: its text field, or
// the "Leave this group?" question.
func (m Model) IsTyping() bool { return m.mode != noInput || m.confirmLeave }

// SetNotice shows a message on the board.
func (m *Model) SetNotice(text string) { m.notice, m.noticeAt = text, m.now() }

// Refresh reloads the groups and the selected board.
func (m Model) Refresh() tea.Cmd {
	if m.offline {
		return nil
	}
	return m.loadGroups(m.selectedID(), "")
}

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
		if msg.retry != noInput {
			// Let them fix what they typed instead of typing it again.
			m = m.startInput(msg.retry)
			m.notice, m.noticeAt = msg.text, m.now()
			m.input.SetValue(msg.typed)
			m.input.CursorEnd()
			return m, textinput.Blink
		}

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
		if m.confirmLeave {
			return m.answerLeave(msg)
		}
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
	case "x":
		if m.selectedID() != "" && !m.busy {
			m.confirmLeave, m.notice = true, ""
		}
	case "s":
		if m.selectedID() != "" && !m.busy {
			m.busy = true
			return m, m.toggleLive(m.groups[m.sel])
		}
	}
	return m, nil
}

// answerLeave handles the key pressed at "Leave <group>?": y leaves, any
// other key keeps the group.
func (m Model) answerLeave(msg tea.KeyMsg) (Model, tea.Cmd) {
	m.confirmLeave = false
	if msg.String() != "y" || m.selectedID() == "" {
		return m, nil
	}
	g := m.groups[m.sel]
	m.busy = true
	c := m.client
	// Select the group after it (or before, if it was the last), so the tab
	// does not jump back to the first group.
	next := ""
	if len(m.groups) > 1 {
		next = m.groups[(m.sel+1)%len(m.groups)].ID
		if m.sel == len(m.groups)-1 {
			next = m.groups[m.sel-1].ID
		}
	}
	return m, func() tea.Msg {
		if err := c.LeaveGroup(g.ID); err != nil {
			return noticeMsg{text: "Could not leave " + CleanName(g.Name) + ": " + api.Reason(err)}
		}
		gs, err := c.MyGroups()
		return groupsLoadedMsg{groups: gs, err: err, selectID: next,
			notice: fmt.Sprintf("You left %s. To rejoin, use code %s", CleanName(g.Name), api.FormatJoinCode(g.JoinCode))}
	}
}

// toggleLive turns "studying now" on or off for one group.
func (m Model) toggleLive(g api.Group) tea.Cmd {
	c := m.client
	on := !g.ShareLive
	return func() tea.Msg {
		if err := c.SetMySharing(g.ID, map[string]bool{"share_live": on}); err != nil {
			return noticeMsg{text: "Could not change what you share: " + api.Reason(err)}
		}
		gs, err := c.MyGroups()
		notice := CleanName(g.Name) + " no longer sees when you are studying. It still sees your hours."
		if on {
			notice = CleanName(g.Name) + " now sees when you are studying."
		}
		return groupsLoadedMsg{groups: gs, err: err, selectID: g.ID, notice: notice}
	}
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
	m.notice = "" // an error about what was typed goes once it is edited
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
				return noticeMsg{text: "Could not create the group: " + api.Reason(err) + ".", retry: createInput, typed: text}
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
			return noticeMsg{text: fmt.Sprintf("Could not join with %q: %s.", text, reason), retry: joinInput, typed: text}
		}
		gs, err := c.MyGroups()
		sel, name := "", ""
		for _, g := range gs {
			if !before[g.ID] {
				sel, name = g.ID, CleanName(g.Name)
			}
		}
		notice := "You are already in that group."
		if sel == "" {
			for _, g := range gs {
				if g.JoinCode == api.NormalizeJoinCode(text) {
					sel, notice = g.ID, "You are already in "+CleanName(g.Name)+"."
				}
			}
		} else {
			// A new membership shares "studying now": say so, so someone who
			// hid it before leaving is not shown again unawares.
			notice = "Joined " + name + ". It sees your hours, your streak and when you are studying now; press s to hide that."
		}
		return groupsLoadedMsg{groups: gs, err: err, selectID: sel, notice: notice}
	}
}

// noticeMsg reports a failed request without touching the groups. retry
// reopens the text field with what was typed.
type noticeMsg struct {
	text  string
	retry inputMode
	typed string
}
