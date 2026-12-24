package habits

import (
	"fmt"
	"slices"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/api"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/common"
)

// savedMsg is the answer to an add or an archive. failed is the text to show
// ("" when it worked); notAdded is the name of a subject that was not stored.
type savedMsg struct{ failed, notAdded string }

// Model is the Bubble Tea sub-model for the habits view.
type Model struct {
	client     *api.Client
	habits     []common.Habit
	cursor     int
	adding     bool
	confirming bool         // true when confirming archive
	archiving  common.Habit // the subject the archive question is about
	input      textinput.Model
	width      int
	height     int
	lastErr    string

	saving int // adds and archives not yet answered
	// subjects added but not yet in the list, so that none is added twice
	// and their colours count as taken
	unlisted []common.Habit
	// reading and readAgain keep it to one read of the list at a time: two
	// side by side could answer out of order and leave the older list.
	reading   bool
	readAgain bool
}

// New creates a new habits Model with initial data loaded from the API.
func New(c *api.Client) Model {
	ti := textinput.New()
	ti.Placeholder = "habit name..."
	ti.CharLimit = 40
	ti.Width = 30

	m := Model{
		client: c,
		input:  ti,
	}

	// Eagerly load habits so we have data before Init runs.
	if habits, err := c.ListHabits(); err == nil {
		m.habits = habits
	} else {
		m.reading = true // Init tries again
	}

	return m
}

// Init hands the list to the other tabs, reading it again if New could not.
func (m Model) Init() tea.Cmd {
	if m.reading {
		return m.loadHabits
	}
	habits := m.habits
	return func() tea.Msg { return common.HabitsLoadedMsg{Habits: habits} }
}

func (m Model) loadHabits() tea.Msg {
	habits, err := m.client.ListHabits()
	return common.HabitsLoadedMsg{Habits: habits, Err: err}
}

// reload reads the list, after the read under way if there is one.
func (m *Model) reload() tea.Cmd {
	if m.reading {
		m.readAgain = true
		return nil
	}
	m.reading = true
	return m.loadHabits
}

// Habits is the list as last read.
func (m Model) Habits() []common.Habit { return m.habits }

// setHabits takes a fresh list. The cursor stays on the same subject.
func (m *Model) setHabits(habits []common.Habit) {
	id := 0
	if m.cursor < len(m.habits) {
		id = m.habits[m.cursor].ID
	}
	m.habits = habits
	m.cursor = min(m.cursor, max(0, len(habits)-1))
	for i, h := range habits {
		if h.ID == id {
			m.cursor = i
		}
		m.unlisted = slices.DeleteFunc(m.unlisted, func(u common.Habit) bool { return strings.EqualFold(u.Name, h.Name) })
	}
}

// Update handles messages for the habits view.
func (m Model) Update(msg tea.Msg) (Model, tea.Cmd) {
	switch msg := msg.(type) {

	case common.HabitsLoadedMsg:
		m.reading = false
		if msg.Err == nil {
			m.setHabits(msg.Habits)
		}
		if m.readAgain {
			m.readAgain = false
			return m, m.reload()
		}
		return m, nil

	case savedMsg:
		m.saving--
		if msg.failed != "" {
			m.lastErr = msg.failed
		}
		m.unlisted = slices.DeleteFunc(m.unlisted, func(u common.Habit) bool { return u.Name == msg.notAdded })
		return m, m.reload()

	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		m.input.Width = max(1, min(30, msg.Width-10))
		m.input.SetCursor(m.input.Position()) // scroll the text to the new width
		return m, nil

	case tea.KeyMsg:
		if m.confirming {
			return m.updateConfirming(msg)
		}
		if m.adding {
			return m.updateAdding(msg)
		}
		return m.updateNormal(msg)
	}

	return m, nil
}

func (m Model) updateAdding(msg tea.KeyMsg) (Model, tea.Cmd) {
	switch msg.String() {
	case "enter":
		name := strings.TrimSpace(m.input.Value())
		m.adding = false
		m.input.Reset()
		m.input.Blur()
		m.lastErr = ""
		if name == "" {
			return m, nil
		}
		var used []string
		for _, h := range slices.Concat(m.unlisted, m.habits) {
			if strings.EqualFold(h.Name, name) {
				// Hours split over "latin" and "Latin" would be lost to view.
				m.lastErr = "You already have " + h.Name + "."
				return m, nil
			}
			used = append(used, h.Color)
		}
		color := common.NextColor(used)
		m.unlisted = append(m.unlisted, common.Habit{Name: name, Color: color})
		m.saving++
		client := m.client
		return m, func() tea.Msg {
			if _, err := client.AddHabit(name, color); err != nil {
				return savedMsg{failed: "Failed to add habit", notAdded: name}
			}
			return savedMsg{}
		}

	case "esc":
		m.lastErr = ""
		m.adding = false
		m.input.Reset()
		m.input.Blur()
		return m, nil
	}

	var cmd tea.Cmd
	m.input, cmd = m.input.Update(msg)
	return m, cmd
}

func (m Model) updateConfirming(msg tea.KeyMsg) (Model, tea.Cmd) {
	switch msg.String() {
	case "y":
		m.confirming = false
		m.lastErr = ""
		m.saving++
		client, id := m.client, m.archiving.ID
		return m, func() tea.Msg {
			if err := client.ArchiveHabit(id); err != nil {
				return savedMsg{failed: "Failed to archive habit"}
			}
			return savedMsg{}
		}
	case "x", "esc", "n":
		if msg.String() == "esc" {
			m.lastErr = ""
		}
		m.confirming = false
		return m, nil
	}
	return m, nil
}

func (m Model) updateNormal(msg tea.KeyMsg) (Model, tea.Cmd) {
	switch msg.String() {
	case "j", "down":
		if len(m.habits) > 0 {
			m.cursor = (m.cursor + 1) % len(m.habits)
		}
		return m, nil

	case "k", "up":
		if len(m.habits) > 0 {
			m.cursor = (m.cursor - 1 + len(m.habits)) % len(m.habits)
		}
		return m, nil

	case "enter":
		if len(m.habits) > 0 {
			h := m.habits[m.cursor]
			return m, func() tea.Msg {
				return common.HabitSelectedMsg{
					ID:    h.ID,
					Name:  h.Name,
					Color: h.Color,
				}
			}
		}
		return m, nil

	case "esc":
		m.lastErr = ""
		return m, nil

	case "a":
		m.lastErr = ""
		m.adding = true
		m.input.Focus()
		return m, textinput.Blink

	case "d":
		if len(m.habits) > 0 {
			m.confirming = true
			m.archiving = m.habits[m.cursor]
		}
		return m, nil
	}

	return m, nil
}

// View renders the habits view.
func (m Model) View() string {
	var items []string
	if len(m.habits) == 0 {
		items = []string{common.MutedStyle.Render("  No habits yet. Press [a] to add one.")}
	}

	for i, h := range m.habits {
		cursor := "  "
		if i == m.cursor {
			cursor = common.AccentStyle.Render("▸ ")
		}

		nameStyle := lipgloss.NewStyle().Foreground(lipgloss.Color(h.Color))
		if i == m.cursor {
			nameStyle = nameStyle.Background(lipgloss.Color("#24283b"))
		}

		items = append(items, fmt.Sprintf("%s%s", cursor, nameStyle.Render(h.Name)))
	}

	// Everything under the list.
	var b strings.Builder
	if m.confirming {
		b.WriteString("\n")
		b.WriteString(common.WarningStyle.Render(fmt.Sprintf("  Archive \"%s\"? It leaves your lists; its hours stay.", m.archiving.Name)))
		b.WriteString("\n")
		b.WriteString("  " + helpEntry("y", "archive") + "  " + helpEntry("x", "cancel"))
		b.WriteString("\n")
	} else if m.adding {
		b.WriteString("\n")
		b.WriteString(common.MutedStyle.Render("  New: "))
		b.WriteString(m.input.View())
		b.WriteString("\n")
	}

	if m.saving > 0 {
		b.WriteString("\n")
		b.WriteString(common.MutedStyle.Render("  Saving…"))
		b.WriteString("\n")
	}

	if m.lastErr != "" {
		b.WriteString("\n")
		b.WriteString(common.OvertimeStyle.Render("  ⚠ " + m.lastErr))
	}

	b.WriteString("\n")
	help := helpEntry("enter", "select") + "  " +
		helpEntry("a", "add") + "  " +
		helpEntry("d", "archive") + "  " +
		helpEntry("esc", "back")
	b.WriteString(help)

	head := []string{common.TitleStyle.Render("Habits"), ""}
	foot := strings.Split(b.String(), "\n")
	return common.FitList(head, items, m.cursor, foot, m.width, m.height)
}

func helpEntry(key, desc string) string {
	return common.HelpKeyStyle.Render("["+key+"]") + " " + common.HelpDescStyle.Render(desc)
}

// IsBusy reports whether the view is waiting for a name or an archive
// confirmation. The app then passes h, l and q through as typed letters.
func (m Model) IsBusy() bool {
	return m.adding || m.confirming
}
