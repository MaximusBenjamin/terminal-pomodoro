package todo

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/api"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/common"
)

type viewMode int

const (
	modeNormal viewMode = iota
	modeAdd
	modeEdit
	modeConfirmDelete
)

type todosLoadedMsg struct {
	day   time.Time // the day the list, or the failed change, belongs to
	todos []common.Todo
	err   string // set when a change failed; there is then no list
	// problem is set when the load failed, and at is when the load began.
	problem string
	at      time.Time
	gone    bool // read after a change of a todo that was not there
}

// savedMsg is how an add or an edit ended.
type savedMsg struct {
	op     int       // its number (see Model.busy)
	day    time.Time // the day on screen when it was asked for
	add    bool
	failed string   // "" when the server confirmed it
	gone   bool     // the todo to edit is not there any more
	tried  *attempt // for the next try of a failed add
}

// attempt is what a failed add leaves behind. A lost reply looks like a
// failure, so a todo with this text that was not on the day's list before the
// first try means that try worked.
type attempt struct {
	text string
	day  time.Time
	had  map[int]bool // the ids on the day's list before the first try
}

// add stores text, unless an earlier try (tried, nil when there was none)
// already did. When it fails it returns what the next try needs.
func add(c *api.Client, text string, tried *attempt) (*attempt, error) {
	if tried != nil {
		todos, err := c.ListTodos(tried.day)
		if err != nil {
			return tried, err
		}
		for _, t := range todos {
			if t.Text == text && !tried.had[t.ID] {
				return nil, nil
			}
		}
	}
	if today := api.EffectiveDate(time.Now().Local()); tried == nil || !tried.day.Equal(today) {
		todos, err := c.ListTodos(today)
		if err != nil {
			return tried, err
		}
		tried = &attempt{text: text, day: today, had: map[int]bool{}}
		for _, t := range todos {
			tried.had[t.ID] = true
		}
	}
	if _, err := c.AddTodo(text); err != nil {
		return tried, err
	}
	return nil, nil
}

// Model is the Bubble Tea sub-model for the todo view.
type Model struct {
	client      *api.Client
	todos       []common.Todo
	loaded      bool      // todos holds the list of viewingDate
	problem     string    // why the last load failed, "" when it worked
	readAt      time.Time // when the load now on screen began
	cursor      int
	mode        viewMode
	input       textinput.Model
	editID      int
	deleting    common.Todo // the todo the delete question is about
	viewingDate time.Time   // date-only; result of api.EffectiveDate
	width       int
	height      int
	lastErr     string
	// busy is the number of the add or edit the open field waits for, 0 when
	// none. ops counts them.
	busy, ops int
	adding    bool     // an add is under way, also after esc closed its field
	tried     *attempt // set after a failed add, until its field closes
}

// New creates a new todo Model. It asks the server nothing: the todos are
// loading until Init's read answers. Offline use reads its file right away.
func New(c *api.Client) Model {
	ti := textinput.New()
	ti.Placeholder = "e.g. review chapter 3"
	ti.CharLimit = 200
	ti.Width = 50

	m := Model{
		client:      c,
		input:       ti,
		viewingDate: api.EffectiveDate(time.Now().Local()),
	}

	if c.Offline() {
		m, _ = m.Update(m.loadTodos())
	}
	return m
}

// Init returns a command that loads today's todos.
func (m Model) Init() tea.Cmd {
	return m.loadTodos
}

func (m Model) loadTodos() tea.Msg {
	at := time.Now()
	todos, err := m.client.ListTodos(m.viewingDate)
	return todosLoadedMsg{day: m.viewingDate, todos: todos, problem: api.LoadProblem(err), at: at}
}

// loadGone reads the list again after a change of a todo that was not there.
func (m Model) loadGone() tea.Msg {
	msg := m.loadTodos().(todosLoadedMsg)
	msg.gone = true
	return msg
}

// showDay switches to another day. Its list is not there until loaded.
func (m Model) showDay(day time.Time) (Model, tea.Cmd) {
	m.viewingDate = day
	m.todos, m.loaded, m.cursor, m.lastErr, m.problem = nil, false, 0, "", ""
	return m, m.loadTodos
}

// IsEditing returns true when the input is focused (add or edit).
func (m Model) IsEditing() bool {
	return m.mode == modeAdd || m.mode == modeEdit
}

// IsConfirming returns true when the delete confirm prompt is open.
func (m Model) IsConfirming() bool {
	return m.mode == modeConfirmDelete
}

func (m Model) isToday() bool {
	return m.viewingDate.Equal(api.EffectiveDate(time.Now().Local()))
}

// Update handles messages.
func (m Model) Update(msg tea.Msg) (Model, tea.Cmd) {
	switch msg := msg.(type) {
	case todosLoadedMsg:
		if !msg.day.Equal(m.viewingDate) {
			return m, nil // a late answer for a day no longer on screen
		}
		if msg.err != "" {
			m.lastErr = msg.err
			return m, nil
		}
		if msg.gone {
			m.lastErr = "That to-do was deleted elsewhere. Nothing was changed."
		}
		if msg.problem != "" {
			// A load that began before the list on screen says nothing about now.
			if !msg.at.Before(m.readAt) {
				m.problem = msg.problem
			}
			return m, nil
		}
		m.problem = ""
		if !m.IsEditing() && !msg.gone {
			m.lastErr = "" // beside the open field it says why nothing was saved
		}
		if msg.at.After(m.readAt) {
			m.readAt = msg.at
		}
		// Stay on the same todo; when it is gone, on the same line.
		if m.cursor < len(m.todos) {
			id := m.todos[m.cursor].ID
			for i, t := range msg.todos {
				if t.ID == id {
					m.cursor = i
					break
				}
			}
		}
		m.todos, m.loaded = msg.todos, true
		m.cursor = min(m.cursor, max(0, len(m.todos)-1))
		return m, nil

	case savedMsg:
		waiting := msg.op == m.busy
		if msg.add {
			m.adding = false
			// Only the field that waits can try again.
			if waiting && msg.tried != nil {
				m.tried = msg.tried
			}
		}
		if waiting {
			m.busy = 0
		}
		if msg.failed != "" {
			// The field, if it still waits, stays open with its text.
			if msg.day.Equal(m.viewingDate) {
				m.lastErr = msg.failed
			}
			return m, nil
		}
		if waiting {
			m = m.closeInput()
		}
		if msg.gone && msg.day.Equal(m.viewingDate) {
			return m, m.loadGone
		}
		return m, m.loadTodos

	case common.TodoRefreshMsg:
		return m, m.loadTodos

	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		m.input.Width = max(1, min(50, msg.Width-10))
		m.input.SetCursor(m.input.Position()) // scroll the text to the new width
		return m, nil

	case tea.KeyMsg:
		switch m.mode {
		case modeNormal:
			return m.updateNormal(msg)
		case modeAdd:
			return m.updateInput(msg, false)
		case modeEdit:
			return m.updateInput(msg, true)
		case modeConfirmDelete:
			return m.updateConfirmDelete(msg)
		}
	}
	return m, nil
}

func (m Model) updateNormal(msg tea.KeyMsg) (Model, tea.Cmd) {
	switch msg.String() {
	case "j", "down":
		if len(m.todos) > 0 {
			m.cursor = (m.cursor + 1) % len(m.todos)
		}
		return m, nil

	case "k", "up":
		if len(m.todos) > 0 {
			m.cursor = (m.cursor - 1 + len(m.todos)) % len(m.todos)
		}
		return m, nil

	case "left":
		return m.showDay(m.viewingDate.AddDate(0, 0, -1))

	case "right":
		today := api.EffectiveDate(time.Now().Local())
		if m.viewingDate.Before(today) {
			return m.showDay(m.viewingDate.AddDate(0, 0, 1))
		}
		return m, nil

	case "0":
		today := api.EffectiveDate(time.Now().Local())
		if !m.viewingDate.Equal(today) {
			return m.showDay(today)
		}
		return m, nil

	case " ":
		if len(m.todos) > 0 {
			t := m.todos[m.cursor]
			newCompleted := !t.Completed
			id, day := t.ID, m.viewingDate
			return m, func() tea.Msg {
				err := m.client.ToggleTodo(id, newCompleted)
				if errors.Is(err, api.ErrGone) {
					return m.loadGone()
				}
				if err != nil {
					return todosLoadedMsg{day: day, err: "Failed to toggle"}
				}
				return m.loadTodos()
			}
		}
		return m, nil
	}

	// The keys below (add/edit/delete) only apply on today.
	if !m.isToday() {
		return m, nil
	}

	switch msg.String() {
	case "a":
		m.mode = modeAdd
		m.input.Reset()
		m.input.Focus()
		return m, textinput.Blink

	case "e":
		if len(m.todos) > 0 {
			t := m.todos[m.cursor]
			m.mode = modeEdit
			m.editID = t.ID
			m.input.Reset()
			m.input.SetValue(t.Text)
			m.input.Focus()
			return m, textinput.Blink
		}
		return m, nil

	case "d":
		if len(m.todos) > 0 {
			m.mode = modeConfirmDelete
			m.deleting = m.todos[m.cursor]
		}
		return m, nil
	}

	return m, nil
}

func (m Model) updateInput(msg tea.KeyMsg, isEdit bool) (Model, tea.Cmd) {
	if msg.String() == "esc" {
		return m.closeInput(), nil // a save under way goes on
	}
	if m.busy != 0 {
		return m, nil
	}
	if msg.String() != "enter" {
		var cmd tea.Cmd
		m.input, cmd = m.input.Update(msg)
		return m, cmd
	}

	text := strings.TrimSpace(m.input.Value())
	if text == "" {
		// No-op; stay in input mode.
		return m, nil
	}
	if !isEdit && m.adding {
		// Beside the add under way, the same text could be stored twice.
		m.lastErr = "Still saving the one before. Press enter again in a moment."
		return m, nil
	}
	m.ops++
	m.busy, m.lastErr = m.ops, ""
	saved := savedMsg{op: m.ops, day: m.viewingDate, add: !isEdit}
	client, id, tried := m.client, m.editID, m.tried
	if isEdit {
		return m, func() tea.Msg {
			err := client.EditTodo(id, text)
			if saved.gone = errors.Is(err, api.ErrGone); err != nil && !saved.gone {
				saved.failed = "Failed to edit: " + api.Reason(err)
			}
			return saved
		}
	}
	m.adding = true
	if tried != nil && tried.text != text {
		tried = nil // a changed text is a new todo
	}
	return m, func() tea.Msg {
		var err error
		if saved.tried, err = add(client, text, tried); err != nil {
			saved.failed = "Failed to add: " + api.Reason(err)
		}
		return saved
	}
}

// closeInput leaves add or edit mode.
func (m Model) closeInput() Model {
	m.mode = modeNormal
	m.busy, m.lastErr, m.tried = 0, "", nil
	m.input.Reset()
	m.input.Blur()
	return m
}

func (m Model) updateConfirmDelete(msg tea.KeyMsg) (Model, tea.Cmd) {
	switch msg.String() {
	case "y":
		id, day := m.deleting.ID, m.viewingDate
		m.mode = modeNormal
		return m, func() tea.Msg {
			if err := m.client.DeleteTodo(id); err != nil {
				return todosLoadedMsg{day: day, err: "Failed to delete"}
			}
			return m.loadTodos()
		}

	case "x", "esc", "n":
		m.mode = modeNormal
		return m, nil
	}
	return m, nil
}

// View renders the todo view.
func (m Model) View() string {
	// Header.
	title := common.TitleStyle.Render("Todo") + "  "
	if m.isToday() {
		title += common.MutedStyle.Render("Today")
	} else {
		label := m.viewingDate.Format("Mon Jan 2")
		title += common.MutedStyle.Render(label + "  (press 0 for today)")
	}

	// List.
	var items []string
	if len(m.todos) == 0 && m.problem != "" {
		items = []string{common.MutedStyle.Render("  " + m.problem)}
	} else if !m.loaded {
		items = []string{common.MutedStyle.Render("  Loading…")}
	} else if len(m.todos) == 0 {
		if m.isToday() {
			items = []string{common.MutedStyle.Render("  No todos yet. Press [a] to add one.")}
		} else {
			items = []string{common.MutedStyle.Render("  No todos this day.")}
		}
	} else {
		for i, t := range m.todos {
			cursor := "  "
			if i == m.cursor {
				cursor = common.AccentStyle.Render("▸ ")
			}
			box := "[ ]"
			if t.Completed {
				box = "[✓]"
			}
			textStyle := lipgloss.NewStyle()
			if t.Completed {
				textStyle = common.MutedStyle.Strikethrough(true)
			}
			items = append(items, fmt.Sprintf("%s%s %s", cursor, box, textStyle.Render(t.Text)))
		}
	}

	// Everything under the list: why it could not be read, input or confirm,
	// warning, keys.
	var b strings.Builder
	if m.problem != "" && len(m.todos) > 0 {
		b.WriteString("\n")
		b.WriteString(common.MutedStyle.Render("  " + m.problem))
		b.WriteString("\n")
	}

	if m.mode == modeAdd {
		b.WriteString("\n  ")
		b.WriteString(common.MutedStyle.Render("New: "))
		b.WriteString(m.input.View())
		b.WriteString("\n")
	} else if m.mode == modeEdit {
		b.WriteString("\n  ")
		b.WriteString(common.MutedStyle.Render("Edit: "))
		b.WriteString(m.input.View())
		b.WriteString("\n")
	} else if m.mode == modeConfirmDelete {
		b.WriteString("\n")
		b.WriteString(common.WarningStyle.Render(fmt.Sprintf("  Delete \"%s\"?", m.deleting.Text)))
		b.WriteString("\n")
		b.WriteString("  " + helpEntry("y", "delete") + "  " + helpEntry("x", "cancel"))
		b.WriteString("\n")
	}

	if m.lastErr != "" {
		b.WriteString("\n")
		b.WriteString(common.OvertimeStyle.Render("  ⚠ " + m.lastErr))
		b.WriteString("\n")
	}

	// Help line.
	b.WriteString("\n")
	if m.busy != 0 {
		b.WriteString("  " + common.MutedStyle.Render("saving…") + "  " + helpEntry("esc", "close"))
	} else if m.mode == modeAdd || m.mode == modeEdit {
		b.WriteString("  " + helpEntry("enter", "save") + "  " + helpEntry("esc", "cancel"))
	} else if m.mode == modeConfirmDelete {
		// help already rendered above
	} else if m.isToday() {
		b.WriteString("  " +
			helpEntry("j/k", "navigate") + "  " +
			helpEntry("a", "add") + "  " +
			helpEntry("space", "toggle") + "  " +
			helpEntry("e", "edit") + "  " +
			helpEntry("d", "delete") + "  " +
			helpEntry("←/→", "day") + "  " +
			helpEntry("0", "today"))
	} else {
		b.WriteString("  " +
			helpEntry("j/k", "navigate") + "  " +
			helpEntry("space", "toggle") + "  " +
			helpEntry("←/→", "day") + "  " +
			helpEntry("0", "today"))
	}

	head := []string{title, ""}
	foot := strings.Split(b.String(), "\n")
	return common.FitList(head, items, m.cursor, foot, m.width, m.height)
}

func helpEntry(key, desc string) string {
	return common.HelpKeyStyle.Render("["+key+"]") + " " + common.HelpDescStyle.Render(desc)
}
