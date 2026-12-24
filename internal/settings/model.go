package settings

import (
	"fmt"
	"slices"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/api"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/common"
	"github.com/charmbracelet/lipgloss"
)

// LeewayLoadedMsg is sent after leeway is fetched from Supabase.
type LeewayLoadedMsg struct{ Leeway int }

// ProfileLoadedMsg carries the streak minimum and daily goal from Supabase.
type ProfileLoadedMsg struct{ Profile api.Profile }

// Model is the Bubble Tea sub-model for the settings view.
type Model struct {
	client   *api.Client
	settings Settings
	habits   []common.Habit
	// loaded is set once the subjects have been read, and problem while the
	// last read of them failed.
	loaded  bool
	problem string
	cursor  int
	lastErr string
	// streakMin is the minutes a day needs to count for the streak (0 = any
	// session); profileOK is false until it has been read from Supabase, so a
	// key press never overwrites the stored value with the zero default.
	streakMin int
	profileOK bool
	width     int
	height    int
	notice    string
	// confirmSignOut asks "Sign out?" after o.
	confirmSignOut bool
	profile        api.Profile
	// exporting is set while an export runs; exported is what the last one
	// came to, and exportErr why it failed.
	exporting bool
	exported  api.Exported
	exportErr error
}

// exportedMsg is what an export came to.
type exportedMsg struct {
	made api.Exported
	err  error
}

// IsConfirming reports whether Settings waits for an answer (sign out?).
func (m Model) IsConfirming() bool { return m.confirmSignOut }

// SetNotice shows a message under the account line.
func (m *Model) SetNotice(text string) { m.notice = text }

// New creates a new settings model, loading from local cache first.
func New(c *api.Client) Model {
	s, _ := Load()
	return Model{client: c, settings: s, habits: c.CachedHabits()}
}

// Init loads the leeway and profile from Supabase on startup. The subject
// list arrives from the Habits tab (common.HabitsLoadedMsg).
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
	return tea.Batch(loadLeeway, loadProfile)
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
		m.profile = msg.Profile
		m.streakMin = msg.Profile.StreakMinMinutes
		m.profileOK = true

	case common.HabitsLoadedMsg:
		m.problem = api.LoadProblem(msg.Err)
		if msg.Err != nil {
			break
		}
		m.loaded = true
		id := 0
		if m.cursor < len(m.habits) {
			id = m.habits[m.cursor].ID
		}
		// A copy: space changes it here before the server has it.
		m.habits = slices.Clone(msg.Habits)
		m.cursor = min(m.cursor, max(0, len(m.habits)-1))
		for i, h := range m.habits {
			if h.ID == id {
				m.cursor = i
			}
		}

	case exportedMsg:
		m.exporting, m.exported, m.exportErr = false, msg.made, msg.err

	case tea.KeyMsg:
		m.notice = ""
		if m.confirmSignOut {
			m.confirmSignOut = false
			if msg.String() == "y" {
				return m, func() tea.Msg { return common.SignOutRequestMsg{} }
			}
			return m, nil
		}
		switch msg.String() {
		case "s":
			if m.client.Offline() {
				return m, func() tea.Msg { return common.SignInRequestMsg{} }
			}
		case "o":
			if !m.client.Offline() {
				m.confirmSignOut = true
			}
		case "e":
			if !m.exporting {
				m.exporting = true
				return m, func() tea.Msg {
					made, err := m.client.Export("")
					return exportedMsg{made, err}
				}
			}
		case "p":
			return m, func() tea.Msg { return common.EditProfileRequestMsg{} }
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

// View renders the settings page. When the window is short, the
// explanations and blank lines go first, then the subject list scrolls
// around the selected one; the key hints always show.
func (m Model) View() string {
	muted, accent, key := common.MutedStyle, common.AccentStyle, common.HelpKeyStyle
	w := max(20, m.width)
	// item is one line; level says when it goes: 2 explanations, 1 blank lines.
	type item struct {
		text  string
		level int
	}
	var top []item
	add := func(level int, text string) { top = append(top, item{text, level}) }
	explain := func(text string) {
		add(2, lipgloss.NewStyle().Width(w).PaddingLeft(2).Render(muted.Render(text)))
	}

	add(0, common.TitleStyle.Render("Settings"))
	add(1, "")
	indent := lipgloss.NewStyle().Width(w).PaddingLeft(2)
	if m.client.Offline() {
		add(0, indent.Render(accent.Render("Account  ")+muted.Render("offline, hours on this computer only")+"  "+helpEntry("s", "sign in")))
	} else {
		add(0, indent.Render(accent.Render("Account  ")+m.client.Email()+"  "+helpEntry("o", "sign out")))
	}
	if m.confirmSignOut {
		add(0, indent.Render(common.WarningStyle.Render("Sign out of "+m.client.Email()+"? Your hours stay in the account.")))
		add(0, indent.Render(helpEntry("y", "sign out")+"  "+helpEntry("other key", "stay")))
	}
	if m.notice != "" {
		add(0, common.WarningStyle.Render("  "+m.notice))
	}
	goal := ""
	if m.profileOK {
		goal = strings.TrimSuffix(fmt.Sprintf("%.2f", float64(m.profile.DailyGoalMinutes)/60), "0")
		goal = strings.TrimSuffix(strings.TrimSuffix(goal, "0"), ".") + "h a day"
	}
	if m.client.Offline() {
		add(0, indent.Render(accent.Render("Daily goal  ")+goal+"  "+helpEntry("p", "change")))
	} else {
		var bits []string
		if m.profile.DisplayName != nil {
			bits = append(bits, *m.profile.DisplayName)
		}
		if goal != "" {
			bits = append(bits, goal, m.profile.Timezone)
		}
		add(0, indent.Render(accent.Render("You  ")+strings.Join(bits, muted.Render(" · "))+"  "+helpEntry("p", "change")))
	}
	add(0, indent.Render(accent.Render("Export my data  ")+muted.Render("everything, in files for Excel and others")+"  "+helpEntry("e", "export")))
	switch {
	case m.exporting:
		add(0, indent.Render(common.WarningStyle.Render("Exporting your data…")))
	case m.exportErr != nil:
		add(0, indent.Render(common.WarningStyle.Render("Not exported: "+m.exportErr.Error())))
	case m.exported.Path != "":
		add(0, indent.Render(common.SuccessStyle.Render("Your data is in "+m.exported.Path)))
		if warning := m.exported.Warning(); warning != "" {
			add(0, indent.Render(common.WarningStyle.Render(warning)))
		}
	}
	add(1, "")

	leeway := m.settings.LeewayDaysPerWeek
	add(0, accent.Render("  Streak leeway days per week")+"  "+key.Render("[-]")+" "+accent.Render(fmt.Sprintf("%d", leeway))+" "+key.Render("[+]"))
	explain("Days you can miss each week without breaking your streak. They keep it alive but do not add to it.")
	switch {
	case leeway == 0:
		add(2, muted.Render("  Study every day to keep your streak."))
	case leeway == 7:
		add(2, muted.Render("  Your streak never breaks; it counts the days you study."))
	default:
		add(2, muted.Render(fmt.Sprintf("  Target: study %d of 7 days per week.", 7-leeway)))
	}
	add(1, "")

	minLabel := "any session"
	if m.streakMin > 0 {
		minLabel = fmt.Sprintf("%d min", m.streakMin)
	}
	if !m.profileOK {
		minLabel = "…"
	}
	add(0, accent.Render("  A day counts from")+"  "+key.Render("[")+" "+accent.Render(minLabel)+" "+key.Render("]"))
	add(1, "")

	add(0, accent.Render("  Counts toward streak"))
	explain("Only time on checked subjects counts toward the day's minimum.")

	hints := helpEntry("-/+", "leeway") + "  " + key.Render("[")+"/"+key.Render("]") + " " + common.HelpDescStyle.Render("day minimum") + "  " +
		helpEntry("j/k", "select subject") + "  " + helpEntry("space", "toggle")
	bottom := []string{"", indent.Render(hints)}
	if m.problem != "" && len(m.habits) > 0 {
		bottom = append([]string{"", muted.Render("  " + m.problem)}, bottom...)
	}
	if m.lastErr != "" {
		bottom = append([]string{"", common.OvertimeStyle.Render("  ⚠ " + m.lastErr)}, bottom...)
	}

	// The habit list needs at least 3 lines (or all of it) when short.
	need := min(3, max(1, len(m.habits)))
	height := func(level int) int {
		n := 0
		for _, it := range top {
			if it.level <= level {
				n += lipgloss.Height(it.text)
			}
		}
		return n
	}
	budget := m.height
	if budget <= 0 {
		budget = 1000
	}
	level := 2
	for level > 0 && height(level)+need+lipgloss.Height(strings.Join(bottom, "\n")) > budget {
		level--
	}
	var lines []string
	for _, it := range top {
		if it.level <= level {
			lines = append(lines, it.text)
		}
	}

	room := max(need, budget-lipgloss.Height(strings.Join(lines, "\n"))-lipgloss.Height(strings.Join(bottom, "\n")))
	if len(m.habits) == 0 {
		text := "No subjects."
		switch {
		case m.problem != "":
			text = m.problem
		case !m.loaded:
			text = "Loading…"
		}
		lines = append(lines, muted.Render("  "+text))
	} else {
		first, last := 0, len(m.habits)
		if last > room {
			// Scroll so the selected subject shows, with a line saying
			// how many more there are.
			show := max(1, room-1)
			first = min(max(0, m.cursor-show/2), len(m.habits)-show)
			last = first + show
		}
		for i := first; i < last; i++ {
			h := m.habits[i]
			cursor := "  "
			if i == m.cursor {
				cursor = accent.Render("▸ ")
			}
			box := "[ ]"
			if h.CountsForStreak {
				box = "[✓]"
			}
			lines = append(lines, fmt.Sprintf("%s%s %s", cursor, box, h.Name))
		}
		if hidden := len(m.habits) - (last - first); hidden > 0 {
			lines = append(lines, muted.Render(fmt.Sprintf("  … %d more (j/k)", hidden)))
		}
	}
	return strings.Join(append(lines, bottom...), "\n")
}

func helpEntry(key, desc string) string {
	return common.HelpKeyStyle.Render("["+key+"]") + " " + common.HelpDescStyle.Render(desc)
}
