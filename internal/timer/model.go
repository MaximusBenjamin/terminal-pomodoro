package timer

import (
	"fmt"
	"strings"
	"time"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/api"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/common"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/theme"
	"github.com/charmbracelet/bubbles/progress"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// TimerState represents the current state of the timer.
type TimerState int

const (
	Idle TimerState = iota
	Running
	Paused
	Overtime
	Confirming // waiting for save/discard after stop
)

// bigDigits are 3-line tall ASCII representations of digits 0-9.
var bigDigits = [10][]string{
	{"█▀█", "█ █", "▀▀▀"}, // 0
	{" ▀█", "  █", "  ▀"}, // 1
	{"▀▀█", "█▀▀", "▀▀▀"}, // 2
	{"▀▀█", " ▀█", "▀▀▀"}, // 3
	{"█ █", "▀▀█", "  ▀"}, // 4
	{"█▀▀", "▀▀█", "▀▀▀"}, // 5
	{"█▀▀", "█▀█", "▀▀▀"}, // 6
	{"▀▀█", "  █", "  ▀"}, // 7
	{"█▀█", "█▀█", "▀▀▀"}, // 8
	{"█▀█", "▀▀█", "▀▀▀"}, // 9
}

// bigColon is the 3-line tall colon separator.
var bigColon = []string{" ", ":", " "}

// Model is the timer sub-model for the pomodoro app.
type Model struct {
	state          TimerState
	plannedMinutes int
	elapsed        int // total seconds counted
	startedAt      time.Time

	// "Still studying?" check (see checkin.go)
	lastAnswer int  // elapsed when the user last showed they were there
	asking     bool // a question is open
	askedFor   int  // seconds the open question has waited
	missed     bool // a question went unanswered and paused the timer

	habit         common.Habit
	habits        []common.Habit // all available habits
	habitIdx      int            // current index in habits slice
	client        sessionClient
	width, height int
	progress      progress.Model

	// Confirming state
	confirmIsReset bool // true = reset confirmation, false = stop confirmation
	entering       bool // typing the real study time
	entry          string
	lastErr        string
}

// sessionClient is the part of api.Client the timer uses.
type sessionClient interface {
	ListHabits() ([]common.Habit, error)
	CreateSession(habitID, plannedMinutes, actualSeconds, overtimeSeconds int, completed bool, start time.Time) error
}

// remaining is the seconds left of the planned time.
func (m Model) remaining() int { return max(0, m.plannedMinutes*60-m.elapsed) }

// overtime is the seconds counted beyond the planned time.
func (m Model) overtime() int { return max(0, m.elapsed-m.plannedMinutes*60) }

// reset returns the timer to idle, forgetting the current session.
func (m *Model) reset() {
	m.state = Idle
	m.elapsed = 0
	m.lastAnswer = 0
	m.asking = false
	m.missed = false
	m.entering = false
	m.entry = ""
}

// New creates a new timer model with default settings.
func New(c *api.Client) Model {
	p := progress.New(
		progress.WithGradient(string(theme.ColorAccent), string(theme.ColorMagenta)),
		progress.WithoutPercentage(),
	)
	m := Model{
		state:          Idle,
		plannedMinutes: 25,
		client:         c,
		progress:       p,
	}
	// Load habits so j/k cycling works on the timer page
	if habits, err := c.ListHabits(); err == nil && len(habits) > 0 {
		m.habits = habits
		m.habit = habits[0]
		m.habitIdx = 0
	}
	return m
}

// Init implements tea.Model.
func (m Model) Init() tea.Cmd {
	return nil
}

// Update implements tea.Model.
func (m Model) Update(msg tea.Msg) (Model, tea.Cmd) {
	switch msg := msg.(type) {

	case tea.KeyMsg:
		// Confirming state handles its own keys
		if m.state == Confirming {
			return m.handleConfirm(msg)
		}

		// An open or missed "Still studying?" question
		if m.NeedsAnswer() {
			switch msg.String() {
			case "y", "enter":
				if m.missed {
					return m.resume()
				}
				m.answered()
				return m, nil
			case "n":
				if m.missed {
					return m.dropUnconfirmed(), nil
				}
			case " ":
				if m.missed {
					return m, nil // choose y, n or s first
				}
			}
		}

		switch msg.String() {
		case " ":
			return m.handleStartPause()
		case "s":
			return m.handleStop()
		case "+", "=":
			if m.state == Idle {
				m.plannedMinutes += 5
			}
		case "-":
			if m.state == Idle && m.plannedMinutes > 5 {
				m.plannedMinutes -= 5
			}
		case "r":
			return m.handleReset()
		case "j", "down":
			return m.cycleHabit(1), nil
		case "k", "up":
			return m.cycleHabit(-1), nil
		}

	case TickMsg:
		return m.handleTick()

	case idleMsg:
		return m.handleIdle(msg)

	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		m.progress.Width = min(msg.Width-10, 40)

	case common.HabitSelectedMsg:
		m.setHabitByID(msg.ID)
	}

	return m, nil
}

func (m Model) cycleHabit(dir int) Model {
	if len(m.habits) == 0 {
		return m
	}
	m.habitIdx = (m.habitIdx + dir + len(m.habits)) % len(m.habits)
	m.habit = m.habits[m.habitIdx]
	return m
}

func (m *Model) setHabitByID(id int) {
	for i, h := range m.habits {
		if h.ID == id {
			m.habitIdx = i
			m.habit = h
			return
		}
	}
}

func (m Model) handleStartPause() (Model, tea.Cmd) {
	if m.habit.ID == 0 {
		return m, nil
	}
	switch m.state {
	case Idle:
		m.reset()
		m.state = Running
		m.startedAt = time.Now().Local()
		return m, tickCmd()
	case Running, Overtime:
		m.answered()
		m.state = Paused
	case Paused:
		return m.resume()
	}
	return m, nil
}

func (m Model) handleStop() (Model, tea.Cmd) {
	if m.state == Idle || m.state == Confirming {
		return m, nil
	}

	m.asking = false
	m.confirmIsReset = false
	m.state = Confirming
	return m, nil
}

func (m Model) handleReset() (Model, tea.Cmd) {
	if m.state == Idle || m.state == Confirming {
		return m, nil
	}
	// If there's elapsed time, ask for confirmation
	if m.elapsed > 0 {
		m.asking = false
		m.confirmIsReset = true
		m.state = Confirming
		return m, nil
	}
	// Nothing elapsed, just reset
	m.reset()
	return m, nil
}

func (m Model) handleTick() (Model, tea.Cmd) {
	if !m.IsRunning() {
		return m, nil
	}

	m.elapsed++
	cmds := []tea.Cmd{}

	if m.state == Running && m.remaining() == 0 {
		m.state = Overtime
		cmds = append(cmds, playBells())
	}

	if m.asking {
		m.askedFor++
		if m.askedFor >= secs(answerWindow) {
			m.asking = false
			m.missed = true
			m.state = Paused
			return m, playBells()
		}
	} else if m.checkDue() {
		cmds = append(cmds, m.ask())
	} else if m.elapsed%secs(idlePoll) == 0 {
		cmds = append(cmds, idleCmd())
	}

	return m, tea.Batch(append(cmds, tickCmd())...)
}

func playBells() tea.Cmd {
	return func() tea.Msg {
		for i := 0; i < 3; i++ {
			fmt.Print("\a")
			if i < 2 {
				time.Sleep(200 * time.Millisecond)
			}
		}
		return nil
	}
}

// SetHabit sets the current habit for the timer.
func (m *Model) SetHabit(h common.Habit) {
	m.setHabitByID(h.ID)
}

// RefreshHabits reloads the habit list from the store.
func (m *Model) RefreshHabits() {
	if habits, err := m.client.ListHabits(); err == nil {
		m.habits = habits
		// Keep current selection if still valid
		found := false
		for i, h := range m.habits {
			if h.ID == m.habit.ID {
				m.habitIdx = i
				found = true
				break
			}
		}
		if !found && len(m.habits) > 0 {
			m.habitIdx = 0
			m.habit = m.habits[0]
		}
	}
}

// IsRunning returns true if the timer is actively running or in overtime.
func (m Model) IsRunning() bool {
	return m.state == Running || m.state == Overtime
}

// IsConfirming returns true if waiting for save/discard confirmation.
func (m Model) IsConfirming() bool {
	return m.state == Confirming
}

// View renders the timer display.
func (m Model) View() string {
	var sections []string

	// Time display
	timeDisplay := m.renderBigTime()
	sections = append(sections, timeDisplay)

	// Spacer
	sections = append(sections, "")

	// Progress bar
	progressBar := m.renderProgress()
	sections = append(sections, progressBar)

	// Spacer
	sections = append(sections, "")

	// Habit name
	habitLine := m.renderHabit()
	sections = append(sections, habitLine)

	// Status
	statusLine := m.renderStatus()
	sections = append(sections, statusLine)

	// "Still studying?" question
	if m.NeedsAnswer() {
		sections = append(sections, "", m.renderQuestion())
	}
	if m.state == Confirming && m.missed {
		sections = append(sections, common.MutedStyle.Render(
			clock(m.lastAnswer)+" confirmed · "+clock(m.elapsed-m.lastAnswer)+" unanswered"))
	}
	if m.entering {
		sections = append(sections, "", common.AccentStyle.Render("real study time: "+m.entry+"█"))
	}

	// Error
	if m.lastErr != "" {
		sections = append(sections, common.OvertimeStyle.Render("⚠ "+m.lastErr))
	}

	// Spacer
	sections = append(sections, "")

	// Help
	helpLine := m.renderHelp()
	sections = append(sections, helpLine)

	content := lipgloss.JoinVertical(lipgloss.Center, sections...)

	// Center in available space
	return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center, content)
}

func (m Model) renderBigTime() string {
	var minutes, seconds int
	isOvertime := m.state == Overtime

	isPausedOvertime := m.state == Paused && m.overtime() > 0

	if m.state == Confirming {
		// Show total elapsed time during confirmation
		minutes = m.elapsed / 60
		seconds = m.elapsed % 60
	} else if isOvertime || isPausedOvertime {
		// Show total elapsed time (planned + overtime)
		total := m.elapsed
		minutes = total / 60
		seconds = total % 60
	} else {
		minutes = m.remaining() / 60
		seconds = m.remaining() % 60
	}

	// Clamp minutes to 2 digits for display
	if minutes > 99 {
		minutes = 99
	}

	d1 := minutes / 10
	d2 := minutes % 10
	d3 := seconds / 10
	d4 := seconds % 60 % 10

	// Build 3 lines of the big time display
	var lines [3]string
	for row := 0; row < 3; row++ {
		parts := []string{}
		parts = append(parts,
			bigDigits[d1][row], " ",
			bigDigits[d2][row], " ",
			bigColon[row], " ",
			bigDigits[d3][row], " ",
			bigDigits[d4][row],
		)
		lines[row] = strings.Join(parts, "")
	}

	// Style the time based on state
	var timeStyle lipgloss.Style
	switch {
	case m.state == Overtime || isPausedOvertime:
		timeStyle = lipgloss.NewStyle().Foreground(theme.ColorSuccess).Bold(true)
	case m.state == Confirming:
		timeStyle = lipgloss.NewStyle().Foreground(theme.ColorWarning).Bold(true)
	default:
		timeStyle = lipgloss.NewStyle().Foreground(theme.ColorAccent).Bold(true)
	}

	styled := make([]string, 3)
	for i, line := range lines {
		styled[i] = timeStyle.Render(line)
	}

	return lipgloss.JoinVertical(lipgloss.Center, styled...)
}

func (m Model) renderProgress() string {
	var pct float64
	if m.state == Overtime {
		pct = 1.0
	} else {
		total := float64(m.plannedMinutes * 60)
		if total > 0 {
			pct = 1.0 - float64(m.remaining())/total
		}
	}

	// Clamp
	if pct < 0 {
		pct = 0
	}
	if pct > 1 {
		pct = 1
	}

	return m.progress.ViewAs(pct)
}

func (m Model) renderHabit() string {
	name := m.habit.Name
	if name == "" {
		name = "no habit selected"
		return common.MutedStyle.Render(name)
	}
	return lipgloss.NewStyle().Foreground(lipgloss.Color(m.habit.Color)).Render(name)
}

func (m Model) renderStatus() string {
	switch m.state {
	case Idle:
		return common.MutedStyle.Render("idle")
	case Running:
		return common.SuccessStyle.Render("running")
	case Paused:
		if m.missed {
			return common.WarningStyle.Render("paused: no answer")
		}
		return common.WarningStyle.Render("paused")
	case Overtime:
		return common.SuccessStyle.Render("overtime")
	case Confirming:
		if m.confirmIsReset {
			return common.WarningStyle.Render("save before resetting?")
		}
		return common.WarningStyle.Render("save this session?")
	}
	return ""
}

func (m Model) renderQuestion() string {
	if m.missed {
		return lipgloss.JoinVertical(lipgloss.Center,
			common.OvertimeStyle.Render("Were you still studying?"),
			common.MutedStyle.Render(clock(m.elapsed-m.lastAnswer)+" since your last answer is not counted unless you confirm it"),
		)
	}
	return lipgloss.JoinVertical(lipgloss.Center,
		common.OvertimeStyle.Render("Still studying?"),
		common.MutedStyle.Render("timer pauses in "+clock(secs(answerWindow)-m.askedFor)),
	)
}

type keyHelp struct{ key, desc string }

func (m Model) helpKeys() []keyHelp {
	switch {
	case m.entering:
		return []keyHelp{{"enter", "save"}, {"esc", "back"}}
	case m.state == Confirming:
		if !m.stoppedLate() {
			return []keyHelp{{"y", "save"}, {"x", "discard"}, {"esc", "discard"}}
		}
		keys := []keyHelp{{"y", "save all " + clock(m.elapsed)}}
		if m.missed && m.lastAnswer > 0 {
			keys = append(keys, keyHelp{"c", "confirmed " + clock(m.lastAnswer)})
		}
		if m.elapsed > m.plannedMinutes*60 {
			keys = append(keys, keyHelp{"p", "planned " + clock(m.plannedMinutes*60)})
		}
		return append(keys, keyHelp{"e", "enter time"}, keyHelp{"x", "discard"})
	case m.missed && m.state == Paused:
		return []keyHelp{{"y", "count it and continue"}, {"n", "don't count it"}, {"s", "stop and choose"}}
	case m.NeedsAnswer():
		return []keyHelp{{"y", "still studying"}, {"s", "stop"}, {"space", "pause"}}
	}
	return []keyHelp{{"space", "start/pause"}, {"s", "stop"}, {"j/k", "habit"}, {"+/-", "adjust time"}, {"r", "reset"}}
}

func (m Model) renderHelp() string {
	pairs := m.helpKeys()

	var parts []string
	for _, p := range pairs {
		k := common.HelpKeyStyle.Render(p.key)
		d := common.HelpDescStyle.Render(p.desc)
		parts = append(parts, k+" "+d)
	}

	// Wrap onto more lines rather than overflow a narrow window
	sep := common.MutedStyle.Render("  ·  ")
	var lines []string
	line := ""
	for _, part := range parts {
		switch {
		case line == "":
			line = part
		case m.width > 0 && lipgloss.Width(line+sep+part) > m.width:
			lines = append(lines, line)
			line = part
		default:
			line += sep + part
		}
	}
	return lipgloss.JoinVertical(lipgloss.Center, append(lines, line)...)
}
