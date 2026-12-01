package settings

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/api"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/common"
)

// LeewayLoadedMsg is sent after leeway is fetched from Supabase.
type LeewayLoadedMsg struct{ Leeway int }

// HabitsLoadedMsg is sent after the habit list is fetched for the streak picker.
type HabitsLoadedMsg struct{ Habits []common.Habit }

// Model is the Bubble Tea sub-model for the settings view.
type Model struct {
	client   *api.Client
	settings Settings
	habits   []common.Habit
	cursor   int
	lastErr  string
	width    int
	height   int
}

// New creates a new settings model, loading from local cache first.
func New(c *api.Client) Model {
	s, _ := Load()
	return Model{client: c, settings: s}
}

// Init loads the leeway and habit list from Supabase on startup.
func (m Model) Init() tea.Cmd {
	loadLeeway := func() tea.Msg {
		leeway, err := m.client.GetLeeway()
		if err != nil {
			return LeewayLoadedMsg{Leeway: m.settings.LeewayDaysPerWeek}
		}
		return LeewayLoadedMsg{Leeway: leeway}
	}
	return tea.Batch(loadLeeway, m.loadHabits)
}

func (m Model) loadHabits() tea.Msg {
	hs, err := m.client.ListHabits()
	if err != nil {
		return HabitsLoadedMsg{}
	}
	return HabitsLoadedMsg{Habits: hs}
}

// Update handles key messages.
func (m Model) Update(msg tea.Msg) (Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height

	case LeewayLoadedMsg:
		m.settings.LeewayDaysPerWeek = msg.Leeway
		_ = Save(m.settings)

	case HabitsLoadedMsg:
		m.habits = msg.Habits
		if m.cursor >= len(m.habits) {
			m.cursor = max(0, len(m.habits)-1)
		}

	case tea.KeyMsg:
		switch msg.String() {
		case "+", "=":
			if m.settings.LeewayDaysPerWeek < 7 {
				m.settings.LeewayDaysPerWeek++
				return m, m.persist()
			}
		case "-":
			if m.settings.LeewayDaysPerWeek > 0 {
				m.settings.LeewayDaysPerWeek--
				return m, m.persist()
			}
		case "j", "down":
			if len(m.habits) > 0 {
				m.cursor = (m.cursor + 1) % len(m.habits)
			}
		case "k", "up":
			if len(m.habits) > 0 {
				m.cursor = (m.cursor - 1 + len(m.habits)) % len(m.habits)
			}
		case " ":
			if len(m.habits) > 0 {
				h := m.habits[m.cursor]
				newCounts := !h.CountsForStreak
				m.habits[m.cursor].CountsForStreak = newCounts
				return m, m.persistHabit(h.ID, newCounts)
			}
		}
	}
	return m, nil
}

func (m *Model) persist() tea.Cmd {
	leeway := m.settings.LeewayDaysPerWeek
	_ = Save(m.settings)
	return func() tea.Msg {
		if err := m.client.SetLeeway(leeway); err != nil {
			// non-fatal: local save already succeeded
		}
		return nil
	}
}

func (m *Model) persistHabit(id int, counts bool) tea.Cmd {
	return func() tea.Msg {
		_ = m.client.SetHabitCountsForStreak(id, counts)
		return common.StatsRefreshMsg{}
	}
}

// Leeway returns the current leeway setting.
func (m Model) Leeway() int {
	return m.settings.LeewayDaysPerWeek
}

// View renders the settings page.
func (m Model) View() string {
	var b strings.Builder

	b.WriteString(common.TitleStyle.Render("Settings"))
	b.WriteString("\n\n")

	b.WriteString(common.AccentStyle.Render("  Streak leeway days per week"))
	b.WriteString("\n")
	b.WriteString(common.MutedStyle.Render("  Days you can miss each week without breaking your streak."))
	b.WriteString("\n\n")

	leeway := m.settings.LeewayDaysPerWeek
	days := 7 - leeway
	b.WriteString(fmt.Sprintf("  %s  %s  %s",
		common.HelpKeyStyle.Render("[-]"),
		common.AccentStyle.Render(fmt.Sprintf("%d", leeway)),
		common.HelpKeyStyle.Render("[+]"),
	))
	b.WriteString("\n\n")

	if leeway == 0 {
		b.WriteString(common.MutedStyle.Render("  You must complete all habits every day."))
	} else if leeway == 7 {
		b.WriteString(common.MutedStyle.Render("  No streak tracking (always leeway)."))
	} else {
		b.WriteString(common.MutedStyle.Render(fmt.Sprintf("  Target: all habits %d/7 days per week.", days)))
	}
	b.WriteString("\n\n")

	b.WriteString(common.AccentStyle.Render("  Counts toward streak"))
	b.WriteString("\n")
	b.WriteString(common.MutedStyle.Render("  Only checked habits are required for a day to count."))
	b.WriteString("\n\n")

	if len(m.habits) == 0 {
		b.WriteString(common.MutedStyle.Render("  No habits."))
		b.WriteString("\n\n")
	} else {
		for i, h := range m.habits {
			cursor := "  "
			if i == m.cursor {
				cursor = common.AccentStyle.Render("▸ ")
			}
			box := "[ ]"
			if h.CountsForStreak {
				box = "[✓]"
			}
			b.WriteString(fmt.Sprintf("%s%s %s\n", cursor, box, h.Name))
		}
		b.WriteString("\n")
	}

	if m.lastErr != "" {
		b.WriteString(common.OvertimeStyle.Render("  ⚠ " + m.lastErr))
		b.WriteString("\n\n")
	}

	b.WriteString("  " +
		helpEntry("-/+", "leeway") + "  " +
		helpEntry("j/k", "select habit") + "  " +
		helpEntry("space", "toggle"))

	return b.String()
}

func helpEntry(key, desc string) string {
	return common.HelpKeyStyle.Render("["+key+"]") + " " + common.HelpDescStyle.Render(desc)
}
