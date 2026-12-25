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

// offlineText says that a saved session is still waiting for the server.
const offlineText = "Offline: session kept on this computer, will save when back online"

// timeNow is when something is typed; tests set it.
var timeNow = time.Now

// doneMsg is how a save, a change or a delete ended.
type doneMsg struct {
	op     int // its number (see Model.busy)
	remove bool
	kept   bool // still waiting for the server
	err    error
}

type sessionsLoadedMsg struct {
	sessions []api.SessionWithHabit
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
	// report is how a save or delete ended when that is not shown in a field:
	// kept for later, or failed after the field was closed.
	report string

	loadErr  string    // set while the last reload failed
	loaded   bool      // the sessions have been read
	readAt   time.Time // when the load now on screen began
	width    int
	height   int
	scroll   int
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

func (m Model) loadData() tea.Msg {
	at := time.Now()
	sessions, err := m.client.ListSessionsWithHabits(100)
	if err != nil {
		return sessionsLoadedMsg{err: api.LoadProblem(err), at: at, sessionsFailed: true, habitsFailed: true}
	}
	habits, err := m.client.ListHabits()
	if err != nil {
		return sessionsLoadedMsg{sessions: sessions, err: api.LoadProblem(err), at: at, habitsFailed: true}
	}
	return sessionsLoadedMsg{sessions: sessions, habits: habits, at: at}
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
		if msg.err != "" && msg.at.Before(m.readAt) {
			return m, nil // a late failure of a load older than the one on screen
		}
		m.loadErr = msg.err
		if msg.err == "" && msg.at.After(m.readAt) {
			m.readAt = msg.at
		}
		if !msg.sessionsFailed {
			m.loaded = true
			m.setSessions(msg.sessions)
		}
		if !msg.habitsFailed {
			m.habits = msg.habits
		}
	case doneMsg:
		return m.done(msg)
	case common.LogRefreshMsg:
		return m, m.loadData
	case common.PendingMsg:
		if msg.Left == 0 && m.report == offlineText {
			m.report = ""
		}
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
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
	switch msg.String() {
	case "j", "down":
		if len(m.sessions) > 0 {
			m.cursor = (m.cursor + 1) % len(m.sessions)
		}
	case "k", "up":
		if len(m.sessions) > 0 {
			m.cursor = (m.cursor - 1 + len(m.sessions)) % len(m.sessions)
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
		return doneMsg{op: op, kept: kept, err: explain(err, parsed)}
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
	failed := ""
	var refusal api.Refusal
	switch {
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
	case waiting && failed != "":
		m.parseErr = failed
		return m, nil
	case waiting:
		m = m.closeInput()
		if msg.kept {
			m.report = offlineText
		}
	case failed != "":
		m.report = failed
	case msg.kept:
		m.report = offlineText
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

	// Build footer first so we know how much space it takes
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
	footerStr := footer.String()
	footerLines := strings.Count(footerStr, "\n") + 1

	// Build scrollable session list
	var b strings.Builder
	b.WriteString(common.TitleStyle.Render("Log"))
	b.WriteString("\n\n")

	cursorLine := 0 // track which line the cursor is on
	lineNum := 2    // already wrote title + blank line

	var lastDate string
	for i, s := range m.sessions {
		dateLabel := formatDateGroup(s.StartTime)
		if dateLabel != lastDate {
			if lastDate != "" {
				lineNum++
			}
			lineNum++ // date header
			lastDate = dateLabel
		}

		if i == m.cursor {
			cursorLine = lineNum
		}
		lineNum++ // session line
	}

	// Re-render (now that we know cursorLine, build the actual content)
	lastDate = ""
	for i, s := range m.sessions {
		dateLabel := formatDateGroup(s.StartTime)
		if dateLabel != lastDate {
			if lastDate != "" {
				b.WriteString("\n")
			}
			b.WriteString(common.MutedStyle.Render("  " + dateLabel))
			b.WriteString("\n")
			lastDate = dateLabel
		}

		cursor := "  "
		if i == m.cursor {
			cursor = common.AccentStyle.Render("▸ ")
		}

		timeStr := fmt.Sprintf("%s - %s", s.StartTime.Format("15:04"), s.EndTime.Format("15:04"))
		nameStyle := lipgloss.NewStyle().Foreground(lipgloss.Color(s.HabitColor))
		durStr := formatDuration(s.ActualSecs)

		// Pad before colouring: the colour codes would count as width.
		line := fmt.Sprintf("%s%s  %s  %s",
			cursor,
			common.MutedStyle.Render(pad(timeStr, 13)),
			nameStyle.Render(pad(s.HabitName, 14)),
			common.AccentStyle.Render(durStr),
		)
		b.WriteString("  " + line + "\n")
	}

	listContent := b.String()
	listLines := strings.Split(listContent, "\n")
	totalListLines := len(listLines)

	// Available height for the session list (reserve space for footer)
	listHeight := m.height - footerLines
	if listHeight < 1 {
		listHeight = 1
	}

	// If everything fits, no scrolling needed
	if totalListLines <= listHeight {
		return listContent + footerStr
	}

	// Auto-scroll to keep cursor visible
	if cursorLine < m.scroll+2 {
		m.scroll = cursorLine - 2
	}
	if cursorLine >= m.scroll+listHeight-2 {
		m.scroll = cursorLine - listHeight + 3
	}

	maxScroll := totalListLines - listHeight
	if m.scroll > maxScroll {
		m.scroll = maxScroll
	}
	if m.scroll < 0 {
		m.scroll = 0
	}
	end := m.scroll + listHeight
	if end > totalListLines {
		end = totalListLines
	}

	visible := strings.Join(listLines[m.scroll:end], "\n")
	return visible + footerStr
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
