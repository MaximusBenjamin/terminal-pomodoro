package log

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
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

// recent is how many of the newest sessions are read, until the cursor goes
// further.
const recent = 100

// timeNow is when something is typed; tests set it.
var timeNow = time.Now

// doneMsg is how a save, a change or a delete ended.
type doneMsg struct {
	op     int // its number (see Model.busy)
	remove bool
	kept   bool   // still waiting for the server
	why    string // and why (see api.Client.WhyWaiting)
	err    error
}

type sessionsLoadedMsg struct {
	sessions []api.SessionWithHabit
	all      bool // every session was asked for, not only the recent ones
	habits   []common.Habit
	err      string    // why something could not be loaded
	at       time.Time // when the load began
	// The list that did not load stays as it was.
	sessionsFailed, habitsFailed bool
}

// Model is the Bubble Tea sub-model for the log view.
type Model struct {
	client   *api.Client
	sessions []api.SessionWithHabit
	habits   []common.Habit
	cursor   int
	mode     viewMode
	input    textinput.Model
	editing  api.SessionWithHabit // the session being edited, in modeEdit
	prefill  string               // the text the edit opened with
	// deleting is the session asked about in modeConfirmDelete. The list may
	// reload under the question, so its place in the list says nothing.
	deleting api.SessionWithHabit
	parseErr string // what went wrong with the last key press
	// busy is the number of the save or delete that the open field or question
	// is waiting for, 0 when none. ops counts them.
	busy, ops int
	// waitText is the line last shown about a session not sent yet.
	waitText string
	// report is how a save or delete ended when that is not shown in a field:
	// kept for later, or failed after the field was closed.
	report string

	loadErr  string    // set while the last reload failed
	loaded   bool      // the sessions have been read
	readAt   time.Time // when the load now on screen began
	width    int
	height   int

	complete     bool // sessions holds every session, so the ends wrap
	loadingOlder bool // the cursor asked for the rest, which has not come
	toOldest     bool // k on the first row: go to the last one when they are here
}

// New creates a new log model.
func New(c *api.Client) Model {
	ti := textinput.New()
	ti.Placeholder = "e.g. 30m math, 1pm-2pm programming yesterday"
	ti.CharLimit = 80
	ti.Width = 50

	return Model{
		client: c,
		input:  ti,
		habits: c.CachedHabits(), // for logging by hand before the server answers
	}
}

// Init returns a command to load sessions.
func (m Model) Init() tea.Cmd {
	return m.loadData
}

// loadData reads the recent sessions, or all of them while the cursor is past
// those or waits for the rest.
func (m Model) loadData() tea.Msg {
	at := time.Now()
	all := m.loadingOlder || m.cursor >= recent
	var sessions []api.SessionWithHabit
	var err error
	if all {
		sessions, err = m.client.AllSessionsWithHabits()
	} else {
		sessions, err = m.client.ListSessionsWithHabits(recent)
	}
	if err != nil {
		return sessionsLoadedMsg{all: all, err: api.LoadProblem(err), at: at, sessionsFailed: true, habitsFailed: true}
	}
	habits, err := m.client.ListHabits()
	if err != nil {
		return sessionsLoadedMsg{sessions: sessions, all: all, err: api.LoadProblem(err), at: at, habitsFailed: true}
	}
	return sessionsLoadedMsg{sessions: sessions, all: all, habits: habits, at: at}
}

// loadOlder reads the sessions beyond the recent ones, if that is not already
// under way.
func (m *Model) loadOlder() tea.Cmd {
	if m.loadingOlder {
		return nil
	}
	m.loadingOlder = true
	return m.loadData
}

// IsEditing returns true if the log is in add or edit mode.
func (m Model) IsEditing() bool {
	return m.mode == modeAdd || m.mode == modeEdit
}

// IsConfirming returns true when the delete confirm prompt is open.
func (m Model) IsConfirming() bool { return m.mode == modeConfirmDelete }

// Update handles messages.
func (m Model) Update(msg tea.Msg) (Model, tea.Cmd) {
	switch msg := msg.(type) {
	case sessionsLoadedMsg:
		if msg.at.Before(m.readAt) {
			return m, nil // a late reply to a load older than the one on screen
		}
		m.loadErr = msg.err
		if msg.err == "" && msg.at.After(m.readAt) {
			m.readAt = msg.at
		}
		// A list of the recent ones, asked for before the cursor went past
		// them, would take the older ones away from under it.
		short := !msg.all && len(msg.sessions) == recent && m.cursor >= recent
		if !msg.sessionsFailed && !short {
			m.loaded = true
			m.setSessions(msg.sessions)
			m.complete = msg.all || len(msg.sessions) < recent
			if m.toOldest && m.complete {
				m.cursor = max(0, len(m.sessions)-1)
			}
		}
		if msg.all {
			m.loadingOlder, m.toOldest = false, false
		}
		if !msg.habitsFailed {
			m.habits = msg.habits
		}
	case doneMsg:
		return m.done(msg)
	case common.LogRefreshMsg:
		return m, m.loadData
	case common.PendingMsg:
		if m.report != "" && m.report == m.waitText {
			m.waitText = ""
			if msg.Left > 0 {
				m.waitText = common.WaitingText(msg.Left, msg.Reason)
			}
			m.report = m.waitText
		}
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		m.input.Width = max(1, min(50, msg.Width-10))
		// Scroll the text to the new width. The field does that only when the
		// cursor leaves what it shows, so it goes to the end and back.
		at := m.input.Position()
		m.input.CursorEnd()
		m.input.SetCursor(at)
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

// setSessions replaces the list. The cursor stays on its session, or on its
// line when that session is gone.
func (m *Model) setSessions(sessions []api.SessionWithHabit) {
	selected := -1
	if m.cursor < len(m.sessions) {
		id := m.sessions[m.cursor].ID
		selected = slices.IndexFunc(sessions, func(s api.SessionWithHabit) bool { return s.ID == id })
	}
	m.sessions = sessions
	if selected >= 0 {
		m.cursor = selected
	} else if m.cursor >= len(sessions) {
		m.cursor = max(0, len(sessions)-1)
	}
}

func (m Model) updateNormal(msg tea.KeyMsg) (Model, tea.Cmd) {
	m.parseErr, m.report = "", "" // a failed delete is shown until the next key
	m.toOldest = false
	switch msg.String() {
	case "j", "down":
		// At the end of the recent ones the cursor stays and asks for more.
		if n := len(m.sessions); n > 0 {
			if m.complete || m.cursor < n-1 {
				m.cursor = (m.cursor + 1) % n
			}
			if !m.complete && m.cursor == n-1 {
				return m, m.loadOlder()
			}
		}
	case "k", "up":
		if n := len(m.sessions); n > 0 {
			if !m.complete && m.cursor == 0 {
				m.toOldest = true
				return m, m.loadOlder()
			}
			m.cursor = (m.cursor - 1 + n) % n
		}
	case "a":
		m.mode = modeAdd
		m.input.Reset()
		m.input.Focus()
		return m, textinput.Blink
	case "e":
		if len(m.sessions) > 0 {
			s := m.sessions[m.cursor]
			m.mode = modeEdit
			m.editing = s
			m.input.SetValue(editPrefill(s))
			m.prefill = m.input.Value()
			m.input.Focus()
			return m, textinput.Blink
		}
	case "d":
		if len(m.sessions) > 0 {
			m.mode = modeConfirmDelete
			m.deleting = m.sessions[m.cursor]
		}
	}
	return m, nil
}

func (m Model) updateInput(msg tea.KeyMsg, isEdit bool) (Model, tea.Cmd) {
	if m.busy != 0 {
		if msg.String() == "esc" {
			return m.closeInput(), nil // the save goes on
		}
		return m, nil
	}
	switch msg.String() {
	case "enter":
		if isEdit && m.input.Value() == m.prefill {
			return m.closeInput(), nil // nothing to save
		}
		habits, had := m.habits, 0
		if isEdit {
			habits, had = editHabits(m.editing, habits), m.editing.ActualSecs
		}
		parsed, err := parse(m.input.Value(), habits, timeNow(), had)
		if err != nil {
			m.parseErr = err.Error()
			return m, nil
		}
		if isEdit {
			return m.change(parsed)
		}
		return m.add(parsed)

	case "esc":
		return m.closeInput(), nil
	}

	var cmd tea.Cmd
	m.input, cmd = m.input.Update(msg)
	return m, cmd
}

// begin numbers a save or delete that the field or question now waits for.
func (m *Model) begin() int {
	m.ops++
	m.busy = m.ops
	m.parseErr, m.report = "", ""
	return m.ops
}

// add saves a new session, as typed or not at all.
func (m Model) add(parsed ParsedSession) (Model, tea.Cmd) {
	session := api.NewSession{
		HabitID:        parsed.HabitID,
		PlannedMinutes: parsed.DurationSecs / 60,
		ActualSeconds:  parsed.DurationSecs,
		Completed:      true,
		Start:          parsed.StartTime,
	}
	op, client, known := m.begin(), m.client, spans(m.sessions)
	return m, func() tea.Msg {
		kept, err := client.LogSession(session, parsed.Placed, known, timeNow())
		return doneMsg{op: op, kept: kept, why: client.WhyWaiting(), err: explain(err, parsed)}
	}
}

// change saves an edit. Doing it twice is harmless, so it is not queued.
func (m Model) change(parsed ParsedSession) (Model, tea.Cmd) {
	start, actual, overtime := applyEdit(m.editing, parsed)
	session := api.NewSession{HabitID: parsed.HabitID, ActualSeconds: actual, OvertimeSeconds: overtime, Start: start}
	old, op, client, known := m.editing, m.begin(), m.client, spans(m.sessions)
	return m, func() tea.Msg {
		err := client.EditSession(old, session, parsed.Placed, known, timeNow())
		return doneMsg{op: op, err: explain(err, parsed)}
	}
}

// spans is the time the listed sessions take.
func spans(sessions []api.SessionWithHabit) []api.Span {
	out := make([]api.Span, len(sessions))
	for i, s := range sessions {
		out[i] = api.Span{ID: s.ID, HabitID: s.HabitID, Name: s.HabitName, Start: s.StartTime, Seconds: s.ActualSecs}
	}
	return out
}

// explain words the one refusal that names what was typed.
func explain(err error, parsed ParsedSession) error {
	if !errors.Is(err, api.ErrNoRoom) {
		return err
	}
	return api.Refusal(fmt.Sprintf("There is no free %s on %s. Type a start time, or a shorter length.",
		formatDuration(parsed.DurationSecs), api.EffectiveDate(parsed.EndTime).Format("2 January")))
}

// done shows how a save or delete ended. The field or question that waited for
// it closes, except that a refused text stays in its field. After esc the
// result is a line in the Log.
func (m Model) done(msg doneMsg) (Model, tea.Cmd) {
	failed, gone := "", errors.Is(msg.err, api.ErrGone)
	var refusal api.Refusal
	switch {
	case gone:
		failed = "That session was deleted elsewhere. Nothing was changed."
	case msg.err != nil && msg.remove:
		failed = "Failed to delete session"
	case errors.As(msg.err, &refusal):
		failed = refusal.Error()
	case msg.err != nil:
		failed = "Could not save session: " + api.Reason(msg.err)
	}

	waiting := msg.op == m.busy
	if waiting {
		m.busy = 0
	}
	switch {
	case waiting && msg.remove:
		m.mode, m.parseErr = modeNormal, failed
	case waiting && gone: // saving it again cannot work
		m = m.closeInput()
		m.report = failed
	case waiting && failed != "":
		m.parseErr = failed
		return m, nil
	case waiting:
		m = m.closeInput()
		if msg.kept {
			m.waitText = common.WaitingText(1, msg.why)
			m.report = m.waitText
		}
	case failed != "":
		m.report = failed
	case msg.kept:
		m.waitText = common.WaitingText(1, msg.why)
		m.report = m.waitText
	}
	return m, func() tea.Msg { return common.StatsRefreshMsg{} }
}

// closeInput leaves add or edit mode.
func (m Model) closeInput() Model {
	m.mode = modeNormal
	m.busy = 0
	m.input.Reset()
	m.input.Blur()
	m.parseErr = ""
	return m
}

func (m Model) updateConfirmDelete(msg tea.KeyMsg) (Model, tea.Cmd) {
	switch msg.String() {
	case "y":
		if m.busy != 0 {
			return m, nil
		}
		id, op, client := m.deleting.ID, m.begin(), m.client
		return m, func() tea.Msg {
			return doneMsg{op: op, remove: true, err: client.DeleteSession(id)}
		}
	case "x", "esc", "n":
		m.mode = modeNormal
		m.busy = 0 // a delete already asked for goes on
	}
	return m, nil
}

// View renders the log view.
func (m Model) View() string {
	// The error line, above the keys in every mode. A failed load is quieter:
	// with nothing to show it stands in the place of the list instead.
	warning := ""
	if text := cmp.Or(m.parseErr, m.report); text != "" {
		line := common.OvertimeStyle.Render("  ⚠ " + text)
		if m.width > 0 && lipgloss.Width(line) > m.width {
			// Wrapped here, so that its lines are counted and the keys stay.
			line = common.OvertimeStyle.Width(m.width).Render("  ⚠ " + text)
		}
		warning = line + "\n"
	} else if m.loadErr != "" && (len(m.sessions) > 0 || m.mode != modeNormal) {
		warning = common.MutedStyle.Render("  "+m.loadErr) + "\n"
	}

	if len(m.sessions) == 0 && m.mode == modeNormal {
		empty := "No sessions yet. Press [a] to add one."
		switch {
		case m.loadErr != "":
			empty = m.loadErr
		case !m.loaded:
			empty = "Loading…"
		}
		content := common.TitleStyle.Render("Log") + "\n\n" +
			common.MutedStyle.Render("  "+empty) + "\n\n" +
			warning +
			m.renderHelp()

		return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center, content)
	}

	// Everything under the list: the field or question, warning, keys.
	var footer strings.Builder
	footer.WriteString("\n")
	field := m.input.View()
	if m.busy != 0 {
		field = "Saving…"
	}
	switch m.mode {
	case modeAdd:
		footer.WriteString(common.MutedStyle.Render("  Add: "))
		footer.WriteString(field)
		footer.WriteString("\n")
		footer.WriteString(warning)
		footer.WriteString("  " + helpEntry("enter", "save") + "  " + helpEntry("esc", "cancel"))
	case modeEdit:
		footer.WriteString(common.MutedStyle.Render("  Edit: "))
		footer.WriteString(field)
		footer.WriteString("\n")
		footer.WriteString(warning)
		footer.WriteString("  " + helpEntry("enter", "save") + "  " + helpEntry("esc", "cancel"))
	case modeConfirmDelete:
		s := m.deleting
		desc := fmt.Sprintf("%s %s (%s)", s.StartTime.Format("15:04"), s.HabitName, formatDuration(s.ActualSecs))
		asked := fmt.Sprintf("  Delete \"%s\"?", desc)
		if m.busy != 0 {
			asked = "  Deleting…"
		}
		footer.WriteString(common.WarningStyle.Render(asked))
		footer.WriteString("\n")
		footer.WriteString(warning)
		footer.WriteString("  " + helpEntry("y", "delete") + "  " + helpEntry("x", "cancel"))
	default:
		footer.WriteString(warning)
		footer.WriteString(m.renderHelp())
	}
	if m.loadingOlder {
		footer.WriteString("\n" + common.MutedStyle.Render("  loading older sessions…"))
	}

	// One item is a session's row, under its date when it is the first of
	// that day.
	items := make([]string, len(m.sessions))
	var lastDate string
	for i, s := range m.sessions {
		heading := ""
		if date := formatDateGroup(s.StartTime); date != lastDate {
			heading = common.MutedStyle.Render("  "+date) + "\n"
			if lastDate != "" {
				heading = "\n" + heading
			}
			lastDate = date
		}

		cursor := "  "
		if i == m.cursor {
			cursor = common.AccentStyle.Render("▸ ")
		}

		timeStr := fmt.Sprintf("%s - %s", s.StartTime.Format("15:04"), s.EndTime.Format("15:04"))
		nameStyle := lipgloss.NewStyle().Foreground(lipgloss.Color(s.HabitColor))
		durStr := formatDuration(s.ActualSecs)

		// A name too long for the panel, 2 columns wider than the tab, is cut
		// short. The rest of the row takes 21 columns and the length.
		name, column := s.HabitName, 14
		if room := m.width + 2 - 21 - len(durStr); m.width > 0 {
			name, column = ansi.Truncate(name, max(1, room), "…"), min(column, room)
		}

		// Pad before colouring: the colour codes would count as width.
		items[i] = heading + fmt.Sprintf("  %s%s  %s  %s",
			cursor,
			common.MutedStyle.Render(pad(timeStr, 13)),
			nameStyle.Render(pad(name, column)),
			common.AccentStyle.Render(durStr),
		)
	}

	head := []string{common.TitleStyle.Render("Log"), ""}
	return common.FitList(head, items, m.cursor, strings.Split(footer.String(), "\n"), m.width, m.height)
}

// pad fills s with spaces to width columns on screen.
func pad(s string, width int) string {
	return s + strings.Repeat(" ", max(0, width-lipgloss.Width(s)))
}

func (m Model) renderHelp() string {
	return "  " + helpEntry("a", "add") + "  " +
		helpEntry("e", "edit") + "  " +
		helpEntry("d", "delete") + "  " +
		helpEntry("j/k", "navigate")
}

func helpEntry(key, desc string) string {
	return common.HelpKeyStyle.Render("["+key+"]") + " " + common.HelpDescStyle.Render(desc)
}

// formatDateGroup names the day a session counts for: days start at 4:00,
// as in Stats and on the Board, so 01:30 belongs to the evening before.
func formatDateGroup(t time.Time) string {
	today := api.EffectiveDate(timeNow().Local())
	d := api.EffectiveDate(t.Local())

	if d.Equal(today) {
		return "Today"
	}
	if d.Equal(today.AddDate(0, 0, -1)) {
		return "Yesterday"
	}
	if d.Year() != today.Year() {
		return d.Format("Mon, Jan 2, 2006")
	}
	return d.Format("Mon, Jan 2")
}

func formatDuration(secs int) string {
	if secs < 60 {
		return fmt.Sprintf("%ds", secs)
	}
	h := secs / 3600
	m := (secs % 3600) / 60
	if h > 0 {
		return fmt.Sprintf("%dh %dm", h, m)
	}
	return fmt.Sprintf("%dm", m)
}
