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
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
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
	// countedAt is when the last counted second ended, by the clock.
	countedAt time.Time

	// "Still studying?" check (see checkin.go)
	lastAnswer int  // elapsed when the user last showed they were there
	asking     bool // a question is open
	askedFor   int  // seconds the open question has waited
	missed     bool // a question went unanswered and paused the timer

	habit     common.Habit
	habits    []common.Habit // all available habits
	habitIdx  int            // current index in habits slice
	habitGone bool           // habit was archived during this run
	// unread is set until there is a subject list, and problem while the last
	// read of it failed: both stand in the place of a missing subject.
	unread        bool
	problem       string
	client        sessionClient
	width, height int
	progress      progress.Model

	// Confirming state
	entering bool // typing the real study time
	entry    string
	lastErr  string
	// waitText is the text last put there about sessions not sent yet.
	waitText string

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

	// The run's note on this computer, and the lock of the one running timer,
	// held while this one runs (see runs.go).
	run    *api.Run
	unlock func()
	// parts are the subjects the run has been on (see parts.go).
	parts []part
	// waiting are runs tpom was closed during, still to be offered; recovered
	// is set when any run was found at the start, and lastNoted is when the
	// last of those was noted.
	waiting   []*api.Run
	recovered bool
	lastNoted time.Time

	// live orders the writes of the live status (see commands.go).
	live *liveQueue

	// said is the line about the session just saved; saidGen tells its timer.
	said    string
	saidGen int
}

// sessionClient is the part of api.Client the timer uses.
type sessionClient interface {
	KeepSessions([]api.NewSession) error
	SendPending() api.PendingResult

	// The notes of runs on this computer.
	NewRun(start time.Time) *api.Run
	FreeRuns() []*api.Run
	FinishSaving(*api.Run)
	LockRunning() (unlock func(), ok bool)

	// live_state: the published state of the run, for other devices.
	GetLiveState() (*common.LiveState, error)
	StartLiveState(habitID, plannedMinutes int, startedAt time.Time) error
	PutLiveState(state string, habitID, plannedMinutes int, startedAt time.Time, elapsedBase int) error
	PatchLiveState(state string, startedAt *time.Time, elapsedBase int) error
	HeartbeatLiveState() error
	ClearLiveState() error
	SwitchLiveHabit(habitID int) error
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
	m.lastErr = ""
	if m.habitGone {
		m.firstHabit()
	}
}

// pause stops the count, keeping the part of a second not yet counted.
func (m *Model) pause() {
	m.state = Paused
	m.spent = min(timeNow().Sub(m.secondStart), 999*time.Millisecond)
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
	return Model{
		state:          Idle,
		plannedMinutes: 25,
		client:         c,
		progress:       newBar(),
		unread:         true,
		live:           &liveQueue{},
	}
}

// newBar is the timer's progress bar. Every font draws the shade characters its
// own way, so the empty part is a full block in a quiet colour, and stays a
// shade only without colour, where nothing else tells it from the filled part.
func newBar() progress.Model {
	colors := lipgloss.ColorProfile()
	p := progress.New(
		progress.WithGradient(string(theme.ColorAccent), string(theme.ColorMagenta)),
		progress.WithoutPercentage(),
		progress.WithColorProfile(colors),
	)
	track := theme.ColorTrack.Dark
	if !lipgloss.HasDarkBackground() {
		track = theme.ColorTrack.Light
	}
	switch colors {
	case termenv.TrueColor:
		p.Empty, p.EmptyColor = p.Full, track.TrueColor
	case termenv.ANSI256:
		p.Empty, p.EmptyColor = p.Full, track.ANSI256
	case termenv.ANSI:
		p.Empty, p.EmptyColor = p.Full, track.ANSI
	}
	return p
}

// Init implements tea.Model. It starts the remote-run poll so a timer running
// on another device is mirrored read-only while this terminal is idle, and
// after a recovery takes the live status of the closed run down.
func (m Model) Init() tea.Cmd {
	if !m.recovered {
		return remoteTickCmd()
	}
	return tea.Batch(remoteTickCmd(), m.live.add(func() error {
		// Never a phone's, nor one started after the closed run was last noted,
		// which is on another computer: those timers are still going. Whether
		// one runs on this computer is asked last, as one may have been started
		// meanwhile.
		ls, err := m.client.GetLiveState()
		if err != nil || ls == nil || ls.Source != "terminal" || ls.StartedAt.After(m.lastNoted) || !m.mayPublish() {
			return err
		}
		return m.client.ClearLiveState()
	}))
}

// Update implements tea.Model. Whatever changed the run is noted on this
// computer.
func (m Model) Update(msg tea.Msg) (Model, tea.Cmd) {
	if m.live == nil {
		m.live = &liveQueue{} // a model not made by New
	}
	next, cmd := m.update(msg)
	// Another subject during a run begins a new part of it.
	if m.IsActive() && next.IsActive() && next.habit.ID != m.habit.ID {
		next.switchPart()
		client, id := next.client, next.habit.ID
		cmd = tea.Batch(cmd, next.publish(func() error { return client.SwitchLiveHabit(id) }))
	}
	next.note(m)
	return next, cmd
}

func (m Model) update(msg tea.Msg) (Model, tea.Cmd) {
	switch msg := msg.(type) {

	case tea.KeyMsg:
		m.Unsay()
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
		shown := m.lastErr != "" && (m.lastErr == offlineText || m.lastErr == m.waitText)
		switch {
		case msg.Left == 0:
			if shown {
				m.lastErr = ""
			}
		case shown || (msg.Saved && m.state == Idle && m.lastErr == ""):
			m.waitText = common.WaitingText(msg.Left, msg.Reason)
			m.lastErr = m.waitText
		}
		// Only what is stored as it was: not waiting, refused or cut.
		if msg.Saved && m.state == Idle && msg.Left == 0 && len(msg.Refused) == 0 && len(msg.Overlaps) == 0 && msg.Session != "" {
			m.said = "Saved: " + msg.Session
			m.saidGen++
			gen := m.saidGen
			return m, tea.Tick(saidFor, func(time.Time) tea.Msg { return savedGoneMsg{gen} })
		}

	case savedGoneMsg:
		if msg.gen == m.saidGen {
			m.said = ""
		}

	case common.HabitSelectedMsg:
		// At the save question the subject shown stays the one that is saved.
		if m.state != Confirming {
			m.setHabitByID(msg.ID)
		}

	case common.HabitsLoadedMsg:
		m.problem = api.LoadProblem(msg.Err)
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
		if !m.takeRunning() {
			return m, nil
		}
		m.reset()
		now := timeNow().Local()
		m.state = Running
		m.startedAt = now
		m.parts = []part{{habit: m.habit}}
		m.tickCount = 0
		m.secondStart, m.spent = timeNow(), 0 // not now: Local drops the monotonic reading
		m.countedAt = now.Round(0)
		m.segmentStart = now
		m.segmentBaseElapsed = 0
		m.remote = nil // a local run takes over the display from any mirrored one
		m.tickGen++
		client, habitID, planned := m.client, m.habit.ID, m.plannedMinutes
		return m, tea.Batch(tickCmd(time.Second, m.tickGen), m.publish(func() error {
			return client.StartLiveState(habitID, planned, now)
		}))
	case Running, Overtime:
		m.answered()
		m.pause()
		client, base := m.client, m.elapsed
		return m, m.publish(func() error {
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
	m.state = Confirming
	m.lastErr = ""
	// The run is over (ticking stopped); clear the published live state now.
	// Saving the session is independent and happens in handleConfirm.
	return m, m.publish(m.client.ClearLiveState)
}

func (m Model) handleTick() (Model, tea.Cmd) {
	if !m.IsRunning() {
		return m, nil
	}

	now := timeNow()
	// A long pause, or a sleep of the computer, lies before this second. Clock
	// times: the monotonic reading can stand still during sleep.
	if now.Round(0).Sub(m.countedAt)-time.Second >= longBreak {
		m.secondStart = now.Add(-time.Second)
		if m.elapsed == 0 {
			m.startedAt = m.secondStart // nothing before the break to keep
		}
		m.switchPart()
	}
	m.secondStart, m.countedAt = now, now.Round(0)
	m.elapsed++
	m.tickCount++
	cmds := []tea.Cmd{}

	// The longest session: the run stops as with s, and a question still open
	// counts as missed.
	if m.elapsed >= secs(maxSession) {
		unanswered := m.asking
		m, stop := m.handleStop()
		m.missed = unanswered
		return m, tea.Batch(playBells(), stop)
	}

	if m.state == Running && m.remaining() == 0 {
		m.state = Overtime
		// The clock runs continuously across the boundary: keep the same
		// anchor and only flip the published state to overtime.
		client, start, base := m.client, m.segmentStart, m.segmentBaseElapsed
		cmds = append(cmds, playBells(), m.publish(func() error {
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
			return m, tea.Batch(playBells(), m.publish(func() error {
				return client.PatchLiveState("paused", nil, base)
			}))
		}
	} else if m.elapsed%secs(idlePoll) == 0 {
		cmds = append(cmds, idleCmd())
	}

	// Periodic heartbeat so a crashed client is detected as stale elsewhere.
	// Left out while a write waits: that one says as much.
	if m.tickCount%heartbeatInterval == 0 && m.live.empty() {
		cmds = append(cmds, m.publish(m.client.HeartbeatLiveState))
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
	if ls != nil && ls.Source != "terminal" && ls.IsActiveRun() {
		m.remote = ls
	} else {
		m.remote = nil
	}
	return m, nil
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

// SetHabits takes a fresh subject list. The current subject stays while it is
// listed. One that is gone stays until the run and its save question are
// over, as the hours are its own.
func (m *Model) SetHabits(habits []common.Habit) {
	m.habits, m.unread = habits, false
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

// KeepRecovered saves, without asking, the runs of a minute or more that tpom
// was closed during; shorter ones are removed. For offline hours that are about
// to move to an account: an offline run is not offered there. One that cannot
// be saved keeps its note.
func (m *Model) KeepRecovered() {
	for m.Recover(); m.state == Confirming; m.offer() {
		sessions := m.split(m.elapsed)
		m.Saving(sessions)
		if m.client.KeepSessions(sessions) == nil {
			m.Forget()
		}
		m.run.Free() // one that could not be saved
		m.run, m.state = nil, Idle
	}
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

// Unsaved returns the sessions of the run in progress or waiting at "save this
// session?": what would be lost if tpom closed now.
func (m Model) Unsaved() []api.NewSession {
	if (m.IsActive() || m.state == Confirming) && m.elapsed > 0 && m.habit.ID != 0 {
		return m.split(m.elapsed)
	}
	return nil
}

// Counting is the run that Stats counts in: this window's sessions not saved
// yet, or the run going on on another device.
func (m Model) Counting() []api.NewSession {
	if s := m.Unsaved(); s != nil {
		return s
	}
	r := m.remote
	if m.state != Idle || r == nil || !r.IsActiveRun() || r.HabitID == 0 {
		return nil
	}
	end := timeNow()
	n := r.LiveElapsed(end)
	if r.State == "paused" && !r.UpdatedAt.IsZero() {
		end = r.UpdatedAt
	}
	return []api.NewSession{{HabitID: r.HabitID, ActualSeconds: n, Start: end.Add(-time.Duration(n) * time.Second)}}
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

	// What stands between the status and the keys; "" is a blank line.
	var more []string
	if m.state == Confirming {
		if m.elapsed == secs(maxSession) {
			more = append(more, common.MutedStyle.Render("A session lasts at most 2 hours."))
		}
		if split := m.renderSplit(); split != "" {
			more = append(more, split)
		}
	}

	// "Still studying?" question
	if m.NeedsAnswer() {
		more = append(more, "", m.renderQuestion())
	}
	if m.state == Confirming && m.missed {
		more = append(more, common.MutedStyle.Render(
			clock(m.lastAnswer)+" confirmed · "+clock(m.elapsed-m.lastAnswer)+" unanswered"))
	}
	if m.entering {
		more = append(more, "", common.AccentStyle.Render("real study time: "+m.entry+"█"))
	}

	if m.said != "" && m.state == Idle {
		more = append(more, common.MutedStyle.Render(m.said))
	}

	// Error
	if m.lastErr != "" {
		more = append(more, common.OvertimeStyle.Render("⚠ "+m.lastErr))
	}

	shown, style := m.shownTime()
	return m.layout(face{
		big: bigTime(shown, style), time: style.Render(timeText(shown)),
		bar: m.renderProgress(), habit: m.renderHabit(), status: m.renderStatus(),
		more: more, keys: m.renderHelp(m.width), keyLine: m.renderHelp(0),
	})
}

// face is the timer's screen in parts.
type face struct {
	big, time, bar, habit, status string
	more                          []string
	// keys is wrapped to the window, keyLine the same keys on one line.
	keys, keyLine string
}

// layout centres the timer. When it does not fit the panel, things are dropped
// until it does: the blank lines, the progress bar, then the big digits, for
// one line with the time, subject and state.
func (m Model) layout(f face) string {
	// The panel is 2 columns wider and 2 lines higher than the size given.
	width, room := m.width+2, m.height+2
	wrapped := lipgloss.NewStyle().Width(width)

	sections := []string{f.big, "", f.bar, "", f.habit, f.status}
	for _, block := range f.more {
		// Wrapped before the join, which pads every line to the widest one.
		if m.width > 0 && lipgloss.Width(block) > width {
			block = wrapped.Align(lipgloss.Center).Render(block)
		}
		sections = append(sections, block)
	}
	if f.keys != "" {
		sections = append(sections, "", f.keys)
	}
	content := lipgloss.JoinVertical(lipgloss.Center, sections...)

	fits := func(s string) bool { return lipgloss.Height(wrapped.Render(s)) <= room }
	if m.width > 0 && (lipgloss.Width(f.big) > width || !fits(content)) {
		const noBlanks, noBar, oneLine, cut = 0, 1, 2, 3
		level := noBlanks
		if lipgloss.Width(f.big) > width {
			level = oneLine
		}
		for ; level <= cut; level++ {
			content = f.compact(width, level >= noBar, level >= oneLine, level == cut)
			if fits(content) {
				break
			}
		}
	}

	// Center in available space
	return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center, content)
}

// compact is the face without blank lines and with the keys on one line. A
// line wider than width is wrapped, or cut off when cut.
func (f face) compact(width int, noBar, oneLine, cut bool) string {
	lines := []string{f.big, f.bar, f.habit, f.status}
	if noBar {
		lines = []string{f.big, f.habit, f.status}
	}
	if oneLine {
		// The subject gives way first: the time and the state stay whole.
		sep := common.MutedStyle.Render(" · ")
		room := max(1, width-lipgloss.Width(f.time+sep+sep+f.status))
		lines = []string{ansi.Truncate(f.time+sep+ansi.Truncate(f.habit, room, "…")+sep+f.status, width, "…")}
	}
	for _, block := range f.more {
		for _, l := range strings.Split(block, "\n") {
			// A centred block pads its lines: the padding would wrap too.
			switch l = strings.TrimSpace(l); {
			case l == "":
			case cut:
				lines = append(lines, ansi.Truncate(l, width, "…"))
			case lipgloss.Width(l) > width:
				lines = append(lines, lipgloss.NewStyle().Width(width).Align(lipgloss.Center).Render(l))
			default:
				lines = append(lines, l)
			}
		}
	}
	if f.keyLine != "" {
		lines = append(lines, ansi.Truncate(f.keyLine, width, "…"))
	}
	return lipgloss.JoinVertical(lipgloss.Center, lines...)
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

	return m.layout(face{
		big: bigTime(shown, timeStyle), time: timeStyle.Render(timeText(shown)),
		bar:    m.progress.ViewAs(pct),
		habit:  lipgloss.NewStyle().Foreground(lipgloss.Color(habitColor)).Render(m.fitName(habitName)),
		status: common.MutedStyle.Render(fmt.Sprintf("⟲ %s on %s", phase, device)),
	})
}

func (m Model) renderBigTime() string { return bigTime(m.shownTime()) }

// shownTime is the time on the timer, and its style.
func (m Model) shownTime() (int, lipgloss.Style) {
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

	return shown, timeStyle
}

// timeText is mm:ss below 100 minutes, h:mm:ss from there.
func timeText(seconds int) string {
	if seconds >= 100*60 {
		return fmt.Sprintf("%d:%02d:%02d", seconds/3600, seconds/60%60, seconds%60)
	}
	return fmt.Sprintf("%02d:%02d", seconds/60, seconds%60)
}

// bigTime renders a time (see timeText) in the 3-line tall ASCII display in
// the given style.
func bigTime(seconds int, style lipgloss.Style) string {
	text := timeText(max(0, seconds))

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
	if m.habit.ID == 0 {
		text := "no subjects yet: add one in Habits"
		switch {
		case m.problem != "":
			text = m.problem
		case m.unread:
			text = "Loading…"
		}
		return common.MutedStyle.Render(text)
	}
	return lipgloss.NewStyle().Foreground(lipgloss.Color(m.habit.Color)).Render(m.fitName(m.habit.Name))
}

// fitName cuts a subject's name that is wider than the panel: the lines of the
// timer are padded to the widest one, and the padding would wrap.
func (m Model) fitName(name string) string {
	if m.width == 0 {
		return name
	}
	return ansi.Truncate(name, m.width+2, "…")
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
	return []keyHelp{{"space", "start/pause"}, {"s", "stop"}, {"j/k", "habit"}, {"+/-", "adjust time"}}
}

// renderHelp is the keys, wrapped to width; on one line when it is 0.
func (m Model) renderHelp(width int) string {
	pairs := m.helpKeys()

	var parts []string
	for _, p := range pairs {
		k := common.HelpKeyStyle.Render(p.key)
		d := common.HelpDescStyle.Render(p.desc)
		parts = append(parts, k+" "+d)
	}

	return wrap(parts, common.MutedStyle.Render("  ·  "), width)
}

// wrap joins parts with sep, onto more lines rather than overflow a narrow
// window.
func wrap(parts []string, sep string, width int) string {
	var lines []string
	line := ""
	for _, part := range parts {
		switch {
		case line == "":
			line = part
		case width > 0 && lipgloss.Width(line+sep+part) > width:
			lines = append(lines, line)
			line = part
		default:
			line += sep + part
		}
	}
	return lipgloss.JoinVertical(lipgloss.Center, append(lines, line)...)
}
