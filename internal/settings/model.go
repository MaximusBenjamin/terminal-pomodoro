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

// ProfileLoadedMsg carries the streak minimum and daily goal from Supabase.
type ProfileLoadedMsg struct{ Profile api.Profile }

// HabitsLoadedMsg is sent after the habit list is fetched for the streak picker.
type HabitsLoadedMsg struct{ Habits []common.Habit }

// Model is the Bubble Tea sub-model for the settings view.
type Model struct {
	client   *api.Client
	settings Settings
	habits   []common.Habit
	cursor   int
	lastErr  string
	// streakMin is the minutes a day needs to count for the streak (0 = any
	// session); profileOK is false until it has been read from Supabase, so a
	// key press never overwrites the stored value with the zero default.
	streakMin int
	profileOK bool
	width     int
	height    int
	notice    string
}

// SetNotice shows a message under the account line.
func (m *Model) SetNotice(text string) { m.notice = text }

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
	loadProfile := func() tea.Msg {
		p, err := m.client.GetProfile()
		if err != nil {
			return nil
		}
		return ProfileLoadedMsg{Profile: p}
	}
	return tea.Batch(loadLeeway, m.loadHabits, loadProfile)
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

	case ProfileLoadedMsg:
		m.streakMin = msg.Profile.StreakMinMinutes
		m.profileOK = true

	case HabitsLoadedMsg:
		m.habits = msg.Habits
		if m.cursor >= len(m.habits) {
			m.cursor = max(0, len(m.habits)-1)
		}

	case tea.KeyMsg:
		m.notice = ""
		switch msg.String() {
		case "s":
			if m.client.Offline() {
				return m, func() tea.Msg { return common.SignInRequestMsg{} }
			}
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
		case "[", "]":
			if !m.profileOK {
				break
			}
			step := 15
			if msg.String() == "[" {
				step = -15
			}
			next := min(240, max(0, m.streakMin+step))
			if next != m.streakMin {
				m.streakMin = next
				return m, m.persistStreakMin(next)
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

func (m *Model) persistStreakMin(minutes int) tea.Cmd {
	return func() tea.Msg {
		_ = m.client.SaveProfile(map[string]interface{}{"streak_min_minutes": minutes})
		return common.StatsRefreshMsg{}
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

	b.WriteString(common.AccentStyle.Render("  Account  "))
	if m.client.Offline() {
		b.WriteString(common.MutedStyle.Render("offline, hours on this computer only") + "  " + helpEntry("s", "sign in"))
	} else {
		b.WriteString(m.client.Email() + common.MutedStyle.Render("  (sign out: tpom logout)"))
	}
	b.WriteString("\n")
	if m.notice != "" {
		b.WriteString(common.WarningStyle.Render("  "+m.notice) + "\n")
	}
	b.WriteString("\n")

	b.WriteString(common.AccentStyle.Render("  Streak leeway days per week"))
	b.WriteString("\n")
	b.WriteString(common.MutedStyle.Render("  Days you can miss each week without breaking your streak. They keep it alive but do not add to it."))
	b.WriteString("\n\n")

	leeway := m.settings.LeewayDaysPerWeek
	b.WriteString(fmt.Sprintf("  %s  %s  %s",
		common.HelpKeyStyle.Render("[-]"),
		common.AccentStyle.Render(fmt.Sprintf("%d", leeway)),
		common.HelpKeyStyle.Render("[+]"),
	))
	b.WriteString("\n\n")

	if leeway == 0 {
		b.WriteString(common.MutedStyle.Render("  Study every day to keep your streak."))
	} else if leeway == 7 {
		b.WriteString(common.MutedStyle.Render("  Your streak never breaks; it counts the days you study."))
	} else {
		b.WriteString(common.MutedStyle.Render(fmt.Sprintf("  Target: study %d of 7 days per week.", 7-leeway)))
	}
	b.WriteString("\n\n")

	b.WriteString(common.AccentStyle.Render("  A day counts from"))
	b.WriteString("\n")
	minLabel := "any session"
	if m.streakMin > 0 {
		minLabel = fmt.Sprintf("%d min", m.streakMin)
	}
	if !m.profileOK {
		minLabel = "…"
	}
	b.WriteString(fmt.Sprintf("  %s  %s  %s",
		common.HelpKeyStyle.Render("[[]"),
		common.AccentStyle.Render(minLabel),
		common.HelpKeyStyle.Render("[]]"),
	))
	b.WriteString("\n\n")

	b.WriteString(common.AccentStyle.Render("  Counts toward streak"))
	b.WriteString("\n")
	b.WriteString(common.MutedStyle.Render("  Only time on checked habits counts toward the day's minimum."))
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
		helpEntry("[/]", "day minimum") + "  " +
		helpEntry("j/k", "select habit") + "  " +
		helpEntry("space", "toggle"))

	return b.String()
}

func helpEntry(key, desc string) string {
	return common.HelpKeyStyle.Render("["+key+"]") + " " + common.HelpDescStyle.Render(desc)
}
