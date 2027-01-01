package app

import (
	"errors"
	"slices"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/api"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/board"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/common"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/habits"
	logview "github.com/MaximusBenjamin/terminal-pomodoro/internal/log"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/settings"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/stats"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/timer"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/todo"
)

const numTabs = 7

// accountDeletedMsg is the server's answer to deleting the account.
type accountDeletedMsg struct{ err error }

// statsPollInterval is how often the terminal re-reads sessions/log/todos in the
// background, so data created on another device (phone/web) surfaces without a
// manual tab switch. The live timer is mirrored separately and far more often
// (see the timer model's remote poll); this is just the slow stats safety net.
const statsPollInterval = 30 * time.Second

// statsPollMsg fires on the background stats-refresh ticker.
type statsPollMsg struct{}

// statsPollCmd schedules the next background stats refresh.
func statsPollCmd() tea.Cmd {
	return tea.Tick(statsPollInterval, func(time.Time) tea.Msg {
		return statsPollMsg{}
	})
}

// sendPendingCmd sends the timer sessions kept on this computer (see
// api.SendPending) and reports what was sent and what waits. With nothing
// waiting it still reports: another window may have sent it.
func sendPendingCmd(c *api.Client) tea.Cmd {
	return func() tea.Msg { return c.SendPending().Msg() }
}

// startPendingCmd is sendPendingCmd at the start of the app: refused sessions
// are tried once more.
func startPendingCmd(c *api.Client) tea.Cmd {
	return func() tea.Msg {
		_ = c.RequeueRefused() // if not, they stay where they are until next time
		return c.SendPending().Msg()
	}
}

// Model is the top-level Bubble Tea model that orchestrates all views.
type Model struct {
	activeTab common.Tab
	timer     timer.Model
	stats     stats.Model
	board     board.Model
	habits    habits.Model
	log       logview.Model
	settings  settings.Model
	todo      todo.Model
	client    *api.Client
	width     int
	height    int
	ready     bool

	// quitConfirm is set when q was pressed while a timer run is in progress:
	// quitting then would lose the session, so the app asks first.
	quitConfirm bool

	// notice is a one-time message under the tab (such as "Signed in as
	// ..."); the next key press clears it.
	notice string
	// warnings are about sessions and files (a refused session, a damaged
	// file), shown under the tab until the next key press.
	warnings []string
	// overlaps are the messages about sessions that were cut, shown with the
	// warnings. The key press that clears them removes them for good.
	overlaps []common.Overlap
	// updateLine says a newer tpom is out (shown under the tab, always).
	updateLine string
	// signIn is set when the app quit to show the sign-in screen; signOut
	// when it quit to sign out; editProfile to change name, goal, time zone
	// and the public board.
	signIn      bool
	signOut     bool
	editProfile bool
	// dropSession is set when the person chose to quit and lose the session
	// in progress; any other way out (the window closed) saves it.
	dropSession bool
	// saveOnQuit is set when the person chose to save and quit.
	saveOnQuit bool
	// deleted is set when the app quit because the account is deleted.
	// unlockTimer frees the running timer's lock, held while it is deleted so
	// that no window starts one.
	deleted     bool
	unlockTimer func()
}

// EditProfileRequested reports that the app quit to change what setup asked.
func (m Model) EditProfileRequested() bool { return m.editProfile }

// SessionToSave returns the sessions of a run in progress or not yet saved
// that the person did not choose to lose: the app ended some other way (the
// terminal window was closed). The caller saves them.
func (m Model) SessionToSave() []api.NewSession {
	if m.dropSession {
		return nil
	}
	return m.timer.Unsaved()
}

// SavingOnQuit notes that the caller is about to save sessions, so that they
// are saved once even if it is cut off, and DiscardOnQuit removes the note of
// the run: after they are kept, or because nothing is to be saved.
func (m *Model) SavingOnQuit(sessions []api.NewSession) { m.timer.Saving(sessions) }
func (m *Model) DiscardOnQuit()                         { m.timer.Forget() }

// Close lets go of the timer's locks, once tpom is done with this window.
func (m *Model) Close() {
	m.timer.Close()
	m.freeTimer()
}

func (m *Model) freeTimer() {
	if m.unlockTimer != nil {
		m.unlockTimer()
		m.unlockTimer = nil
	}
}

// Deleted reports that the app quit because the account is deleted: what this
// computer holds of it is then to be removed.
func (m Model) Deleted() bool { return m.deleted }

// SaveRequested reports that the person chose "save and quit": the session
// is saved however short it is.
func (m Model) SaveRequested() bool { return m.saveOnQuit }

// UpdateMsg carries the line telling that a newer release exists.
type UpdateMsg string

// SetNotice shows a one-time message under the tab.
func (m *Model) SetNotice(text string) { m.notice = text }

// AddWarning shows a warning under the tab. The latest three are kept.
func (m *Model) AddWarning(text string) {
	m.warnings = append(m.warnings[max(0, len(m.warnings)-2):len(m.warnings):len(m.warnings)], text)
}

// Tab is the tab showing; StartOn opens the app on t, unless a recovered
// session is to be answered first: that keeps the Timer.
func (m Model) Tab() common.Tab { return m.activeTab }
func (m *Model) StartOn(t common.Tab) {
	if !m.timer.IsConfirming() {
		m.setTab(t)
	}
}

// SignOutRequested reports that the app quit so the person can sign out.
func (m Model) SignOutRequested() bool { return m.signOut }

// SignInRequested reports that the app quit so the person can sign in
// (tpom was used offline).
func (m Model) SignInRequested() bool { return m.signIn }

// New creates the top-level application model with all sub-models.
func New(c *api.Client) Model {
	h := habits.New(c)
	t := timer.New(c)
	se := settings.New(c)
	st := stats.New(c, se.Leeway())
	bd := board.New(c)
	l := logview.New(c)
	td := todo.New(c)

	// The timer starts on the first subject known from last time. Runs tpom was
	// closed during are taken before the first screen.
	if len(h.Habits()) > 0 {
		t.SetHabits(h.Habits())
	}
	t.Recover()

	return Model{
		overlaps:  latest(c.OverlapNotes()),
		activeTab: common.TimerTab,
		timer:     t,
		stats:     st,
		board:     bd,
		habits:    h,
		log:       l,
		settings:  se,
		todo:      td,
		client:    c,
	}
}

// latest is the messages shown at once; the rest follow when these are seen.
func latest(notes []common.Overlap) []common.Overlap { return notes[:min(3, len(notes))] }

// LeaveLive is what the caller still has to do with the published live_state
// as tpom quits (see timer.Model.LeaveLive), nil when nothing.
func (m Model) LeaveLive() func() error {
	return m.timer.LeaveLive()
}

// Init initializes all sub-models and starts the background stats poll.
func (m Model) Init() tea.Cmd {
	return tea.Batch(
		m.timer.Init(),
		m.stats.Init(),
		m.board.Init(),
		m.habits.Init(),
		m.log.Init(),
		m.settings.Init(),
		m.todo.Init(),
		statsPollCmd(),
		startPendingCmd(m.client),
	)
}

// Update handles messages and routes them to the appropriate sub-model.
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	next, cmd := m.update(msg)
	m = next.(Model)
	// Whatever the message did to the timer, Stats counts it as it is now, and
	// so does your profile on the Board.
	m.stats.SetRunning(m.timer.Counting())
	m.board.SetMine(m.stats.Pages)
	return m, cmd
}

func (m Model) update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {

	case UpdateMsg:
		m.updateLine = string(msg)
		return m, nil

	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		m.ready = true

		inner := tea.WindowSizeMsg{
			Width:  max(0, msg.Width-8),
			Height: max(0, msg.Height-8),
		}
		var cmds []tea.Cmd
		var cmd tea.Cmd

		m.timer, cmd = m.timer.Update(inner)
		cmds = append(cmds, cmd)
		// Stats and the board fill the panel exactly (border and padding
		// take 6 columns; with the tab bar and separator, 6 lines), so their
		// pages sit in its middle and the board shows as many people as fit.
		full := tea.WindowSizeMsg{Width: max(0, msg.Width-6), Height: max(0, msg.Height-6)}
		m.stats, cmd = m.stats.Update(full)
		cmds = append(cmds, cmd)
		m.board, cmd = m.board.Update(full)
		cmds = append(cmds, cmd)
		m.habits, cmd = m.habits.Update(inner)
		cmds = append(cmds, cmd)
		m.log, cmd = m.log.Update(inner)
		cmds = append(cmds, cmd)
		// Settings fits itself to the panel too.
		m.settings, cmd = m.settings.Update(tea.WindowSizeMsg{Width: inner.Width, Height: max(0, msg.Height-6)})
		cmds = append(cmds, cmd)
		m.todo, cmd = m.todo.Update(inner)
		cmds = append(cmds, cmd)

		return m, tea.Batch(cmds...)

	case common.EditProfileRequestMsg:
		if m.timer.IsActive() || m.timer.IsConfirming() {
			m.settings.SetNotice("Stop the timer first: this restarts tpom.")
			return m, nil
		}
		m.editProfile = true
		return m, tea.Quit

	case common.SignOutRequestMsg:
		if m.timer.IsActive() || m.timer.IsConfirming() {
			m.settings.SetNotice("Stop the timer first: signing out restarts tpom.")
			return m, nil
		}
		m.signOut = true
		return m, tea.Quit

	case common.SignInRequestMsg:
		if m.timer.IsActive() || m.timer.IsConfirming() {
			text := "Stop the timer first: signing in restarts tpom."
			m.board.SetNotice(text)
			m.settings.SetNotice(text)
			return m, nil
		}
		m.signIn = true
		return m, tea.Quit

	case common.DeleteAccountMsg:
		var unlock func()
		free := !m.timer.IsActive() && !m.timer.IsConfirming()
		if free {
			unlock, free = m.client.LockRunning()
		}
		if !free {
			m.settings.DeleteFailed("Stop the timer first.")
			return m, nil
		}
		m.unlockTimer = unlock
		c := m.client
		return m, func() tea.Msg { return accountDeletedMsg{c.DeleteAccount()} }

	case accountDeletedMsg:
		if msg.err == nil {
			m.deleted = true
			return m, tea.Quit
		}
		m.freeTimer()
		text := msg.err.Error()
		if !errors.Is(msg.err, api.ErrDeleteUnknown) && !errors.Is(msg.err, api.ErrDeleteSignedOut) {
			text = "Could not delete your account: " + text
		}
		m.settings.DeleteFailed(text)
		return m, nil

	case tea.KeyMsg:
		if len(m.overlaps) > 0 {
			ids := make([]string, len(m.overlaps))
			for i, o := range m.overlaps {
				ids[i] = o.ID
			}
			m.client.DropOverlapNotes(ids...)
		}
		m.notice, m.warnings, m.overlaps = "", nil, nil
		m.timer.Unsay()
		if m.quitConfirm {
			m.quitConfirm = false
			switch msg.String() {
			case "y":
				m.dropSession = true
				return m, tea.Quit
			case "ctrl+c":
				// Pressed again out of habit: as when the window is closed,
				// the session is saved.
				return m, tea.Quit
			case "s":
				m.saveOnQuit = true
				return m, tea.Quit
			}
			return m, nil // any other key keeps the timer going
		}
		// ctrl+c quits, but asks first while a session would be lost: a run
		// in progress, or a stopped one not yet saved.
		if msg.String() == "ctrl+c" {
			if m.timer.IsActive() || m.timer.IsConfirming() {
				m.quitConfirm = true
				return m, nil
			}
			return m, tea.Quit
		}
		if (m.activeTab == common.HabitsTab && m.habits.IsBusy()) ||
			(m.activeTab == common.BoardTab && m.board.IsTyping()) ||
			(m.activeTab == common.SettingsTab && m.settings.IsConfirming()) {
			// Typing a habit or group name: h, l and q are letters, not shortcuts.
			return m.updateActiveTab(msg)
		}
		switch msg.String() {
		case "q":
			if m.activeTab == common.HabitsTab {
				break
			}
			if m.activeTab == common.LogTab && (m.log.IsEditing() || m.log.IsConfirming()) {
				break
			}
			if m.activeTab == common.TodoTab && (m.todo.IsEditing() || m.todo.IsConfirming()) {
				break
			}
			if m.timer.IsConfirming() && m.timer.IsEntering() {
				break // typing the study time
			}
			if m.timer.IsActive() || m.timer.IsConfirming() {
				m.quitConfirm = true
				return m, nil
			}
			return m, tea.Quit

		case "h", "l":
			if m.activeTab == common.LogTab && (m.log.IsEditing() || m.log.IsConfirming()) {
				break
			}
			if m.activeTab == common.TodoTab && (m.todo.IsEditing() || m.todo.IsConfirming()) {
				break
			}
			next := (m.activeTab + 1) % numTabs
			if msg.String() == "h" {
				next = (m.activeTab + numTabs - 1) % numTabs
			}
			// The save question holds the Timer; from another tab both lead there.
			if m.timer.IsConfirming() {
				if m.activeTab == common.TimerTab {
					break
				}
				next = common.TimerTab
			}
			m.setTab(next)
			cmd := m.refreshTab()
			return m, cmd
		}

	case settings.LeewayLoadedMsg:
		// Leeway loaded from Supabase on startup — update settings model then reload stats
		var settingsCmd tea.Cmd
		m.settings, settingsCmd = m.settings.Update(msg)
		m.stats.SetLeeway(m.settings.Leeway())
		var statsCmd tea.Cmd
		m.stats, statsCmd = m.stats.Update(common.StatsRefreshMsg{})
		return m, tea.Batch(settingsCmd, statsCmd)

	case common.HabitSelectedMsg:
		m.timer, _ = m.timer.Update(msg)
		m.setTab(common.TimerTab)
		return m, nil

	case common.StatsRefreshMsg:
		// Refresh both stats and log when stats refresh is triggered (e.g. from log edits).
		// Sending then brings the message about a hand-logged session that was cut.
		cmds := []tea.Cmd{sendPendingCmd(m.client)}
		var cmd tea.Cmd
		m.stats, cmd = m.stats.Update(msg)
		cmds = append(cmds, cmd)
		m.log, cmd = m.log.Update(common.LogRefreshMsg{})
		cmds = append(cmds, cmd)
		return m, tea.Batch(cmds...)

	case common.BackOnlineMsg:
		send := func() tea.Msg { return m.client.SendPendingAfter().Msg() }
		cmds := []tea.Cmd{send, m.board.Refresh(), m.settings.Init()}
		var cmd tea.Cmd
		m.stats, cmd = m.stats.Update(common.StatsRefreshMsg{})
		cmds = append(cmds, cmd)
		m.log, cmd = m.log.Update(common.LogRefreshMsg{})
		cmds = append(cmds, cmd)
		m.todo, cmd = m.todo.Update(common.TodoRefreshMsg{})
		cmds = append(cmds, cmd)
		return m, tea.Batch(cmds...)

	case common.PendingMsg:
		var cmds []tea.Cmd
		var cmd tea.Cmd
		m.timer, cmd = m.timer.Update(msg)
		cmds = append(cmds, cmd)
		m.log, cmd = m.log.Update(msg)
		cmds = append(cmds, cmd)
		m.overlaps = latest(msg.Overlaps)
		for _, r := range msg.Refused {
			m.AddWarning(r.Text())
		}
		for _, path := range msg.SetAside {
			m.AddWarning("A damaged file with unsent sessions was set aside: " + path)
		}
		// Your hours and your profile changed.
		if msg.Sent > 0 {
			cmds = append(cmds, m.board.SessionChanged())
			m.stats, cmd = m.stats.Update(common.StatsRefreshMsg{})
			cmds = append(cmds, cmd)
			m.log, cmd = m.log.Update(common.LogRefreshMsg{})
			cmds = append(cmds, cmd)
		}
		return m, tea.Batch(cmds...)

	case statsPollMsg:
		// Background safety net: pull sessions/log/todos created on another device.
		// Always re-arm; skip refreshing a view whose editor is mid-edit so an
		// in-flight reload never clobbers what the user is typing.
		// Not reread: a "no" that still holds must not blink every time.
		cmds := []tea.Cmd{statsPollCmd(), sendPendingCmd(m.client), m.settings.ReadProfile}
		var cmd tea.Cmd
		m.stats, cmd = m.stats.Update(common.StatsRefreshMsg{})
		cmds = append(cmds, cmd)
		m.habits, cmd = m.habits.Update(habits.RefreshMsg{})
		cmds = append(cmds, cmd)
		if !(m.activeTab == common.LogTab && m.log.IsEditing()) {
			m.log, cmd = m.log.Update(common.LogRefreshMsg{})
			cmds = append(cmds, cmd)
		}
		if !(m.activeTab == common.TodoTab && (m.todo.IsEditing() || m.todo.IsConfirming())) {
			m.todo, cmd = m.todo.Update(common.TodoRefreshMsg{})
			cmds = append(cmds, cmd)
		}
		return m, tea.Batch(cmds...)
	}

	// For key messages, only forward to the active tab.
	if _, isKey := msg.(tea.KeyMsg); isKey {
		return m.updateActiveTab(msg)
	}

	// For async results, forward to all sub-models.
	return m.updateAll(msg)
}

// setTab switches tabs and tells the board whether it is showing (it polls
// only then).
func (m *Model) setTab(t common.Tab) {
	m.activeTab = t
	m.board.SetActive(t == common.BoardTab)
}

// reread reads again whether you are on the public board; until the answer is
// in, the Board does not say that only you see your row, nor how to join.
func (m *Model) reread() tea.Cmd {
	cmd := m.settings.Reread()
	m.board.SetChoice(m.settings.Choice())
	return cmd
}

// refreshTab sends a refresh message to the newly active tab so it picks up changes.
func (m *Model) refreshTab() tea.Cmd {
	switch m.activeTab {
	case common.LogTab:
		return func() tea.Msg { return common.LogRefreshMsg{} }
	case common.StatsTab:
		return func() tea.Msg { return common.StatsRefreshMsg{} }
	case common.TodoTab:
		return func() tea.Msg { return common.TodoRefreshMsg{} }
	case common.HabitsTab:
		return func() tea.Msg { return habits.RefreshMsg{} }
	case common.BoardTab:
		return tea.Batch(m.board.Refresh(), m.reread())
	case common.SettingsTab:
		return m.reread()
	}
	return nil
}

func (m Model) updateActiveTab(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmd tea.Cmd
	switch m.activeTab {
	case common.TimerTab:
		m.timer, cmd = m.timer.Update(msg)
	case common.TodoTab:
		m.todo, cmd = m.todo.Update(msg)
	case common.StatsTab:
		// At the size it is drawn, or its last lines are out of reach.
		full, drawn := m.panelSizes()
		m.stats, _ = m.stats.Update(drawn)
		m.stats, cmd = m.stats.Update(msg)
		m.stats, _ = m.stats.Update(full)
	case common.BoardTab:
		full, drawn := m.panelSizes()
		m.board, _ = m.board.Update(drawn)
		m.board, cmd = m.board.Update(msg)
		m.board, _ = m.board.Update(full)
		if k, ok := msg.(tea.KeyMsg); ok && k.String() == "r" {
			cmd = tea.Batch(cmd, m.reread())
		}
	case common.HabitsTab:
		m.habits, cmd = m.habits.Update(msg)
	case common.LogTab:
		m.log, cmd = m.log.Update(msg)
	case common.SettingsTab:
		cmd = m.updateSettings(msg)
	}
	return m, cmd
}

// updateSettings hands Settings a message, tells the board whether you are on
// it, and reloads the stats when the leeway changed: by a key, or put back
// because it was not saved.
func (m *Model) updateSettings(msg tea.Msg) tea.Cmd {
	prevLeeway := m.settings.Leeway()
	var cmd tea.Cmd
	m.settings, cmd = m.settings.Update(msg)
	m.board.SetChoice(m.settings.Choice())
	if m.settings.Leeway() != prevLeeway {
		m.stats.SetLeeway(m.settings.Leeway())
		var statsCmd tea.Cmd
		m.stats, statsCmd = m.stats.Update(common.StatsRefreshMsg{})
		cmd = tea.Batch(cmd, statsCmd)
	}
	return cmd
}

func (m Model) updateAll(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmds []tea.Cmd
	var cmd tea.Cmd
	wasAsking, wasConfirming := m.timer.NeedsAnswer(), m.timer.IsConfirming()

	m.timer, cmd = m.timer.Update(msg)
	cmds = append(cmds, cmd)
	m.stats, cmd = m.stats.Update(msg)
	cmds = append(cmds, cmd)
	m.board, cmd = m.board.Update(msg)
	cmds = append(cmds, cmd)
	m.habits, cmd = m.habits.Update(msg)
	cmds = append(cmds, cmd)
	m.log, cmd = m.log.Update(msg)
	cmds = append(cmds, cmd)
	cmds = append(cmds, m.updateSettings(msg))
	m.todo, cmd = m.todo.Update(msg)
	cmds = append(cmds, cmd)

	// Bring a new "Still studying?" question, or a run that stopped by itself,
	// into view, unless that would interrupt typing on another tab.
	asks := !wasAsking && m.timer.NeedsAnswer()
	stopped := !wasConfirming && m.timer.IsConfirming()
	if (asks || stopped) && !m.isTyping() {
		m.setTab(common.TimerTab)
	}

	return m, tea.Batch(cmds...)
}

// isTyping reports whether the active tab is waiting for input of its own.
func (m Model) isTyping() bool {
	switch m.activeTab {
	case common.LogTab:
		return m.log.IsEditing() || m.log.IsConfirming()
	case common.TodoTab:
		return m.todo.IsEditing() || m.todo.IsConfirming()
	case common.HabitsTab:
		return m.habits.IsBusy()
	case common.BoardTab:
		return m.board.IsTyping()
	case common.SettingsTab:
		return m.settings.IsConfirming()
	}
	return false
}

// View renders the full application.
func (m Model) View() string {
	if !m.ready {
		return "\n  Initializing..."
	}

	// Build tab bar.
	tabs := []struct {
		label string
		tab   common.Tab
	}{
		{"Timer", common.TimerTab},
		{"Todo", common.TodoTab},
		{"Stats", common.StatsTab},
		{"Board", common.BoardTab},
		{"Habits", common.HabitsTab},
		{"Log", common.LogTab},
		{"Settings", common.SettingsTab},
	}

	// Innermost width of the panel. When the tabs at their usual spacing do
	// not fit (an 80-column terminal), they move closer together.
	innerWidth := max(0, m.width-6)
	render := func(padding int, nav bool) []string {
		var parts []string
		for i, t := range tabs {
			st := common.InactiveTabStyle
			if t.tab == m.activeTab {
				st = common.ActiveTabStyle
			}
			if padding == 0 && i > 0 {
				parts = append(parts, " ")
			}
			parts = append(parts, st.Padding(0, padding).Render(t.label))
		}
		if nav {
			parts = append(parts, common.MutedStyle.Render("  ← h  l →"))
		}
		return parts
	}
	tabParts := render(2, true)
	for _, alt := range [][]string{render(1, true), render(1, false), render(0, false)} {
		if lipgloss.Width(strings.Join(tabParts, "")) <= innerWidth {
			break
		}
		tabParts = alt
	}
	// What the other tabs say about the timer, the longest first.
	var labels []string
	labelStyle := common.SuccessStyle
	if m.activeTab != common.TimerTab && m.timer.NeedsAnswer() {
		labelStyle = common.OvertimeStyle
		labels = []string{"   Still studying? See Timer", "  ● " + m.timer.Clock()}
	} else if m.activeTab != common.TimerTab && (m.timer.IsActive() || m.timer.IsConfirming()) {
		// The timer keeps going on other tabs: show it, so it is not
		// forgotten (or closed with the window).
		label := "  ● studying " + m.timer.Clock()
		if !m.timer.IsRunning() && !m.timer.IsConfirming() {
			label = "  ❚❚ paused " + m.timer.Clock()
		}
		if m.timer.IsConfirming() {
			label = "  ● " + m.timer.Clock() + " not saved"
		}
		labels = []string{label, "  ● " + m.timer.Clock()}
	}
	// When not even the tightest tabs fit, only the open one is named.
	if lipgloss.Width(strings.Join(tabParts, "")) > innerWidth {
		name := "‹ " + tabs[m.activeTab].label + " ›"
		tabParts = []string{common.ActiveTabStyle.Padding(0).MaxWidth(innerWidth).Render(name)}
		labels = nil
	}
	// A label takes the place of the "← h  l →" hint, and closer tabs, if
	// needed.
placed:
	for _, l := range labels {
		for _, parts := range [][]string{tabParts, render(2, false), render(1, false), render(0, false)} {
			if lipgloss.Width(strings.Join(parts, "")+l) <= innerWidth {
				tabParts = append(append([]string{}, parts...), labelStyle.Render(l))
				break placed
			}
		}
	}
	tabBar := lipgloss.JoinHorizontal(lipgloss.Top, tabParts...)

	// Separator line.
	separator := common.MutedStyle.Render(strings.Repeat("─", innerWidth))

	extra := m.messages(innerWidth)

	// Active tab content.
	draw := func(m Model) string {
		switch m.activeTab {
		case common.TimerTab:
			return m.timer.View()
		case common.TodoTab:
			return m.todo.View()
		case common.StatsTab:
			return m.stats.View()
		case common.BoardTab:
			b := m.board
			b.SetTiming(m.timer.IsActive() || m.timer.IsConfirming())
			return b.View()
		case common.HabitsTab:
			return m.habits.View()
		case common.LogTab:
			return m.log.View()
		case common.SettingsTab:
			return m.settings.View()
		}
		return ""
	}
	content := draw(m)

	// Never taller than the panel: the tab bar must stay in view. (Border,
	// padding, tab bar and separator take 6 lines.)
	room := m.height - 6
	wrap := lipgloss.NewStyle().Width(innerWidth)
	if extra != "" {
		below := m.below()
		room -= below
		// A tab that no longer fits is drawn again that much smaller, so that
		// its bottom stays in view. Blank lines at its end may be cut off.
		shown := strings.TrimRight(content, " \n")
		if lipgloss.Height(wrap.Render(shown)) > room {
			lower, _ := m.Update(tea.WindowSizeMsg{Width: m.width, Height: m.height - below})
			content = draw(lower.(Model))
		}
		// Wrapped as the panel will, so that no line is counted short.
		content = wrap.Render(content)
	}
	content = lipgloss.NewStyle().MaxHeight(max(1, room)).Render(content) + extra

	// Compose the inner layout.
	inner := lipgloss.JoinVertical(lipgloss.Left,
		tabBar,
		separator,
		content,
	)

	// Wrap in panel with border.
	panel := common.PanelStyle.
		Width(max(0, m.width-2)).
		Height(max(0, m.height-2)).
		Render(inner)

	// A window too small even for that loses the bottom and the right side.
	return holdColumns(lipgloss.NewStyle().MaxWidth(m.width).MaxHeight(m.height).Render(panel))
}

// messages is what stands under the tab: always in view, the tab is made lower
// instead.
func (m Model) messages(innerWidth int) string {
	extra := ""
	if m.notice != "" {
		extra += "\n\n" + common.SuccessStyle.Width(max(10, innerWidth)).PaddingLeft(2).Render(m.notice)
	}
	warnings := slices.Clip(m.warnings)
	for _, o := range m.overlaps {
		warnings = append(warnings, o.Text())
	}
	for _, w := range warnings {
		extra += "\n\n" + common.WarningStyle.Width(max(10, innerWidth)).PaddingLeft(2).Render(w)
	}
	if m.updateLine != "" {
		red := lipgloss.Color("196")
		box := lipgloss.NewStyle().Bold(true).Foreground(red).
			Border(lipgloss.RoundedBorder()).BorderForeground(red).Padding(0, 1).
			MaxWidth(max(10, innerWidth-2)).Render(m.updateLine)
		extra += "\n\n" + lipgloss.NewStyle().PaddingLeft(2).Render(box)
	}
	if m.quitConfirm {
		extra += "\n\n" + common.WarningStyle.Width(max(10, innerWidth)).PaddingLeft(2).Render(
			"Quit with a session not saved?  [s] save and quit  [y] quit without saving  [other key] stay")
	}
	return extra
}

// below is how many lines the messages take from the tab.
func (m Model) below() int {
	if extra := m.messages(max(0, m.width-6)); extra != "" {
		return lipgloss.Height(extra) - 1
	}
	return 0
}

// panelSizes are the sizes of the tabs that fill the panel (Stats and the
// board): with nothing under the tab, and as drawn above the messages.
func (m Model) panelSizes() (full, drawn tea.WindowSizeMsg) {
	full = tea.WindowSizeMsg{Width: max(0, m.width-6), Height: max(0, m.height-6)}
	drawn = full
	drawn.Height = max(0, full.Height-m.below())
	return full, drawn
}
