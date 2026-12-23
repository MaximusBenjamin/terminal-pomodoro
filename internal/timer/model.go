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

	// The second being counted: when it began, and how much of it had passed at
	// the last pause. secondStart keeps Go's monotonic reading, so setting the
	// computer's clock changes nothing.
	secondStart time.Time
	spent       time.Duration

	// "Still studying?" check (see checkin.go)
	lastAnswer int  // elapsed when the user last showed they were there
	asking     bool // a question is open
	askedFor   int  // seconds the open question has waited
	missed     bool // a question went unanswered and paused the timer

	habit         common.Habit
	habits        []common.Habit // all available habits
	habitIdx      int            // current index in habits slice
	habitGone     bool           // habit was archived during this run
	client        sessionClient
	width, height int
	progress      progress.Model

	// Confirming state
	confirmIsReset bool // true = reset confirmation, false = stop confirmation
	entering       bool // typing the real study time
	entry          string
	lastErr        string

	// live_state anchor for cross-device sync (see internal/api live_state methods).
	// segmentStart / segmentBaseElapsed describe the current running segment so a
	// consumer can derive the live clock without per-second writes.
	segmentStart       time.Time
	segmentBaseElapsed int
	tickCount          int
	// tickGen identifies the one live tick chain. Start and resume bump it, so a
	// tick still in flight from before a quick pause/resume is dropped instead
	// of starting a second chain that counts every second twice.
	tickGen int

	// remote is a run started on *another* device (phone/web), shown read-only
	// while this terminal is idle. nil when there's nothing to mirror. remoteTick
	// paces the periodic live_state read (see remotePollEvery).
	remote     *common.LiveState
	remoteTick int

	// recovered is set when the session on the save prompt is one tpom was
	// closed during (see recoverClosedRun).
	recovered bool
}

// sessionClient is the part of api.Client the timer uses.
type sessionClient interface {
	KeepSessions([]api.NewSession) error
	SendPending() api.PendingResult

	// live_state: the published state of the run, for other devices.
	GetLiveState() (*common.LiveState, error)
	StartLiveState(habitID, plannedMinutes int, startedAt time.Time) error
	PatchLiveState(state string, startedAt *time.Time, elapsedBase int) error
	HeartbeatLiveState() error
	ClearLiveState() error
}

// remaining is the seconds left of the planned time.
func (m Model) remaining() int { return max(0, m.plannedMinutes*60-m.elapsed) }

// overtime is the seconds counted beyond the planned time.
func (m Model) overtime() int { return max(0, m.elapsed-m.plannedMinutes*60) }

// reset returns the timer to idle, forgetting the current session.
func (m *Model) reset() {
	m.recovered = false
	m.state = Idle
	m.elapsed = 0
	m.lastAnswer = 0
	m.asking = false
	m.missed = false
	m.entering = false
	m.entry = ""
	m.lastErr = ""
	if m.habitGone {
		m.firstHabit()
	}
}

// pause stops the count, keeping the part of a second not yet counted.
func (m *Model) pause() {
	m.state = Paused
	m.spent = min(time.Since(m.secondStart), 999*time.Millisecond)
}

// firstHabit puts the first subject on the timer, or none.
func (m *Model) firstHabit() {
	m.habit, m.habitIdx, m.habitGone = common.Habit{}, 0, false
	if len(m.habits) > 0 {
		m.habit = m.habits[0]
	}
}

// New creates a new timer model with default settings.
func New(c *api.Client) Model {
	p := progress.New(
		progress.WithGradient(string(theme.ColorAccent), string(theme.ColorMagenta)),
		progress.WithoutPercentage(),
	)
	return Model{
		state:          Idle,
		plannedMinutes: 25,
		client:         c,
		progress:       p,
	}
}

// Init implements tea.Model. It starts the remote-run poll so a timer running
// on another device is mirrored read-only while this terminal is idle.
func (m Model) Init() tea.Cmd {
	return remoteTickCmd()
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
				m.plannedMinutes = clampPlan(m.plannedMinutes + 5)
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
		if msg.gen != m.tickGen {
			return m, nil // stale chain from before a pause/resume
		}
		return m.handleTick()

	case idleMsg:
		return m.handleIdle(msg)

	case remoteTickMsg:
		return m.handleRemoteTick()

	case remoteLiveMsg:
		return m.handleRemoteLive(msg)

	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		m.progress.Width = min(msg.Width-10, 40)

	case common.PendingMsg:
		shown := strings.HasPrefix(m.lastErr, "Offline: ")
		switch {
		case msg.Left == 0:
			if shown {
				m.lastErr = ""
			}
		case shown || (msg.Saved && m.state == Idle && m.lastErr == ""):
			m.lastErr = offline(msg.Left)
		}

	case common.HabitSelectedMsg:
		m.setHabitByID(msg.ID)

	case common.HabitsLoadedMsg:
		if msg.Err == nil {
			m.SetHabits(msg.Habits)
		}
	}

	return m, nil
}

func (m Model) cycleHabit(dir int) Model {
	if len(m.habits) == 0 {
		return m
	}
	if m.habitIdx < 0 && dir < 0 {
		m.habitIdx = 0 // the subject is no longer listed: k gives the last
	}
	m.habitIdx = (m.habitIdx + dir + len(m.habits)) % len(m.habits)
	m.habit, m.habitGone = m.habits[m.habitIdx], false
	return m
}

func (m *Model) setHabitByID(id int) {
	for i, h := range m.habits {
		if h.ID == id {
			m.habitIdx, m.habit, m.habitGone = i, h, false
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
		now := time.Now().Local()
		m.state = Running
		m.startedAt = now
		m.tickCount = 0
		m.secondStart, m.spent = time.Now(), 0 // not now: Local drops the monotonic reading
		m.segmentStart = now
		m.segmentBaseElapsed = 0
		m.remote = nil // a local run takes over the display from any mirrored one
		m.tickGen++
		client, habitID, planned := m.client, m.habit.ID, m.plannedMinutes
		return m, tea.Batch(tickCmd(time.Second, m.tickGen), writeLiveStateCmd(func() error {
			return client.StartLiveState(habitID, planned, now)
		}))
	case Running, Overtime:
		m.answered()
		m.pause()
		client, base := m.client, m.elapsed
		return m, writeLiveStateCmd(func() error {
			return client.PatchLiveState("paused", nil, base)
		})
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
	// The run is over (ticking stopped); clear the published live state now.
	// Saving the session is independent and happens in handleConfirm.
	return m, writeLiveStateCmd(m.client.ClearLiveState)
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
		return m, writeLiveStateCmd(m.client.ClearLiveState)
	}
	// Nothing elapsed, just reset
	m.reset()
	return m, writeLiveStateCmd(m.client.ClearLiveState)
}

func (m Model) handleTick() (Model, tea.Cmd) {
	if !m.IsRunning() {
		return m, nil
	}

	m.secondStart = time.Now()
	m.elapsed++
	m.tickCount++
	cmds := []tea.Cmd{}

	if m.state == Running && m.remaining() == 0 {
		m.state = Overtime
		// The clock runs continuously across the boundary: keep the same
		// anchor and only flip the published state to overtime.
		client, start, base := m.client, m.segmentStart, m.segmentBaseElapsed
		cmds = append(cmds, playBells(), writeLiveStateCmd(func() error {
			return client.PatchLiveState("overtime", &start, base)
		}))
	}

	if m.asking {
		m.askedFor++
		if m.askedFor >= secs(answerWindow) {
			m.asking = false
			m.missed = true
			m.pause()
			client, base := m.client, m.elapsed
			return m, tea.Batch(playBells(), writeLiveStateCmd(func() error {
				return client.PatchLiveState("paused", nil, base)
			}))
		}
	} else if m.checkDue() {
		cmds = append(cmds, m.ask())
	} else if m.elapsed%secs(idlePoll) == 0 {
		cmds = append(cmds, idleCmd())
	}

	// Periodic heartbeat so a crashed client is detected as stale elsewhere.
	if m.tickCount%heartbeatInterval == 0 {
		cmds = append(cmds, writeLiveStateCmd(m.client.HeartbeatLiveState))
	}

	return m, tea.Batch(append(cmds, tickCmd(time.Second, m.tickGen))...)
}

// handleRemoteTick re-arms the once-a-second remote ticker (which advances the
// mirrored clock) and periodically reads live_state to discover a run started on
// another device. It only reads while this terminal is idle — a local run owns
// the display and writes its own live_state.
func (m Model) handleRemoteTick() (Model, tea.Cmd) {
	cmds := []tea.Cmd{remoteTickCmd()}
	if m.state == Idle {
		m.remoteTick++
		if m.remoteTick%remotePollEvery == 0 {
			cmds = append(cmds, fetchRemoteLiveCmd(m.client))
		}
	} else if m.remote != nil {
		// A local run started; stop mirroring the remote one.
		m.remote = nil
	}
	return m, tea.Batch(cmds...)
}

// handleRemoteLive ingests a live_state read. It mirrors only an active,
// non-stale run from a *different* device (the terminal's own row is ignored).
func (m Model) handleRemoteLive(msg remoteLiveMsg) (Model, tea.Cmd) {
	if !msg.ok {
		return m, nil // transient fetch error: keep the current display
	}
	if m.state != Idle {
		m.remote = nil
		return m, nil
	}
	ls := msg.ls
	if r, ok := m.recoverClosedRun(ls); ok {
		return r, writeLiveStateCmd(m.client.ClearLiveState)
	}
	if ls != nil && ls.Source != "terminal" && ls.IsActiveRun() {
		m.remote = ls
	} else {
		m.remote = nil
	}
	return m, nil
}

// closedAfter is how long a terminal run may go without its heartbeat
// (every 10 s) before it counts as closed: the window was shut or the
// computer slept while the timer ran.
const closedAfter = 45 * time.Second

// recoverClosedRun offers to save a run a terminal was closed during: this
// one is idle, but live_state still says a terminal is running, with no
// heartbeat for closedAfter. The session counts up to the last heartbeat.
// A run with a fresh heartbeat belongs to another open terminal: left alone.
func (m Model) recoverClosedRun(ls *common.LiveState) (Model, bool) {
	if ls == nil || ls.Source != "terminal" || !ls.Active ||
		(ls.State != "running" && ls.State != "overtime") || ls.StartedAt.IsZero() ||
		time.Since(ls.UpdatedAt) < closedAfter {
		return m, false
	}
	seconds := ls.ElapsedBaseSeconds + int(ls.UpdatedAt.Sub(ls.StartedAt).Seconds())
	if seconds < 60 || seconds > secs(maxSession) {
		return m, false
	}
	if ls.HabitID != 0 {
		m.setHabitByID(ls.HabitID)
	}
	if ls.PlannedMinutes > 0 {
		m.plannedMinutes = clampPlan(ls.PlannedMinutes)
	}
	m.elapsed = seconds
	m.startedAt = ls.UpdatedAt.Add(-time.Duration(seconds) * time.Second)
	m.state, m.confirmIsReset, m.recovered, m.remote = Confirming, false, true, nil
	m.lastErr = fmt.Sprintf("tpom was closed during this session (until %s). Save it?", ls.UpdatedAt.Local().Format("15:04"))
	return m, true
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

// SetHabits takes a fresh subject list. The current subject stays while it is
// listed. One that is gone stays until the run and its save question are
// over, as the hours are its own.
func (m *Model) SetHabits(habits []common.Habit) {
	m.habits = habits
	for i, h := range habits {
		if h.ID == m.habit.ID {
			m.habitIdx, m.habit, m.habitGone = i, h, false
			return
		}
	}
	if m.habit.ID != 0 && (m.IsActive() || m.state == Confirming) {
		m.habitIdx, m.habitGone = -1, true
		return
	}
	m.firstHabit()
}

// IsRunning returns true if the timer is actively running or in overtime.
func (m Model) IsRunning() bool {
	return m.state == Running || m.state == Overtime
}

// IsActive returns true if a run is in progress (running, overtime, or paused),
// i.e. live_state on the server may still be marked active.
func (m Model) IsActive() bool {
	return m.state == Running || m.state == Overtime || m.state == Paused
}

// Unsaved returns the session in progress or waiting at "save this
// session?": what would be lost if tpom closed now.
func (m Model) Unsaved() (habitID, plannedMinutes, seconds int, start time.Time, ok bool) {
	if (m.IsActive() || m.state == Confirming) && m.elapsed > 0 && m.habit.ID != 0 {
		return m.habit.ID, m.plannedMinutes, m.elapsed, m.startedAt, true
	}
	return 0, 0, 0, time.Time{}, false
}

// Clock is the session's time so far, as on the timer ("12:05").
func (m Model) Clock() string { return clock(m.elapsed) }

// IsEntering reports whether the study time is being typed at "save this
// session?".
func (m Model) IsEntering() bool { return m.entering }

// IsConfirming returns true if waiting for save/discard confirmation.
func (m Model) IsConfirming() bool {
	return m.state == Confirming
}

// View renders the timer display.
func (m Model) View() string {
	// While idle, mirror a run started on another device (read-only).
	if m.state == Idle && m.remote != nil {
		return m.viewRemote()
	}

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

// viewRemote renders, read-only, a run started on another device. The clock is
// derived from the live_state anchor at render time, so it advances on every
// remote tick even though the row is only written on transitions.
func (m Model) viewRemote() string {
	r := m.remote
	elapsed := r.LiveElapsed(time.Now())
	planned := r.PlannedMinutes * 60
	if planned < 1 {
		planned = 1
	}
	isOver := r.State == "overtime" || elapsed >= planned
	isPaused := r.State == "paused"

	shown := elapsed
	if !isOver {
		shown = planned - elapsed
	}

	var timeStyle lipgloss.Style
	switch {
	case isOver:
		timeStyle = lipgloss.NewStyle().Foreground(theme.ColorSuccess).Bold(true)
	case isPaused:
		timeStyle = lipgloss.NewStyle().Foreground(theme.ColorWarning).Bold(true)
	default:
		timeStyle = lipgloss.NewStyle().Foreground(theme.ColorAccent).Bold(true)
	}

	// Progress bar (full while in overtime).
	pct := 1.0
	if !isOver {
		pct = float64(elapsed) / float64(planned)
	}
	if pct < 0 {
		pct = 0
	}
	if pct > 1 {
		pct = 1
	}

	// Resolve the habit name/color from the loaded list.
	habitName := "focus"
	habitColor := string(theme.ColorAccent)
	for _, h := range m.habits {
		if h.ID == r.HabitID {
			habitName = h.Name
			habitColor = h.Color
			break
		}
	}

	phase := "running"
	if isPaused {
		phase = "paused"
	} else if isOver {
		phase = "overtime"
	}
	device := r.Source
	if device == "" {
		device = "another device"
	}

	sections := []string{
		bigTime(shown, timeStyle),
		"",
		m.progress.ViewAs(pct),
		"",
		lipgloss.NewStyle().Foreground(lipgloss.Color(habitColor)).Render(habitName),
		common.MutedStyle.Render(fmt.Sprintf("⟲ %s on %s", phase, device)),
	}

	content := lipgloss.JoinVertical(lipgloss.Center, sections...)
	return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center, content)
}

func (m Model) renderBigTime() string {
	var shown int
	isOvertime := m.state == Overtime

	isPausedOvertime := m.state == Paused && m.overtime() > 0

	if m.state == Confirming {
		// Show total elapsed time during confirmation
		shown = m.elapsed
	} else if isOvertime || isPausedOvertime {
		// Show total elapsed time (planned + overtime)
		shown = m.elapsed
	} else {
		shown = m.remaining()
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

	return bigTime(shown, timeStyle)
}

// bigTime renders a time in the 3-line tall ASCII display in the given style:
// mm:ss below 100 minutes, h:mm:ss from there.
func bigTime(seconds int, style lipgloss.Style) string {
	seconds = max(0, seconds)
	text := fmt.Sprintf("%02d:%02d", seconds/60, seconds%60)
	if seconds >= 100*60 {
		text = fmt.Sprintf("%d:%02d:%02d", seconds/3600, seconds/60%60, seconds%60)
	}

	var lines [3]string
	for row := range lines {
		parts := make([]string, 0, len(text))
		for _, r := range text {
			if r == ':' {
				parts = append(parts, bigColon[row])
			} else {
				parts = append(parts, bigDigits[r-'0'][row])
			}
		}
		lines[row] = style.Render(strings.Join(parts, " "))
	}
	return lipgloss.JoinVertical(lipgloss.Center, lines[:]...)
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
		name = "no subjects yet: add one in Habits"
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
			return []keyHelp{{"y", "save"}, {"x", "discard"}}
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
