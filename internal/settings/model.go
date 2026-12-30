package settings

import (
	"fmt"
	"slices"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/api"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/common"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/setup"
	"github.com/charmbracelet/bubbles/textinput"
	"github.com/charmbracelet/lipgloss"
)

// LeewayLoadedMsg is sent after leeway is fetched from Supabase.
type LeewayLoadedMsg struct {
	Leeway int
	Asked  time.Time // when the read began
}

// ProfileLoadedMsg carries the streak minimum and daily goal from Supabase.
type ProfileLoadedMsg struct {
	Profile api.Profile
	Asked   time.Time // when the read began
}

// profileFailedMsg says a read of the profile, begun at asked, got no answer.
type profileFailedMsg struct{ asked time.Time }

const couldNotCheck = "could not check."

// setting is one value that is saved on its own.
type setting struct {
	name    string // "leeway", "minimum", "listed" or "counts"
	subject int    // the subject's id, for "counts"
}

// savedMsg is the server's answer to the writing of a setting. A check mark
// and the public board are 1 or 0.
type savedMsg struct {
	setting
	value int
	err   error
}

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
	listed    bool // on the public board; read with the profile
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
	// password is the form for a new one; changing is set while it is sent,
	// and changed once the server has it.
	password          passwordForm
	changing, changed bool
	deletion          deletePage
	// saving holds the settings with a write under way, and for each the
	// value the server last confirmed.
	saving map[setting]int
	// stored is when the server last took a write of each setting: a read
	// begun before that is not used.
	stored map[setting]time.Time
	// unread is what stands for "no" while the server has not said it: a read
	// is under way or failed. "Hidden" is never claimed meanwhile.
	unread string
	// unsaved is a change of the public board that got no good answer and has
	// not been read back: the server may have it or not.
	unsaved *savedMsg
}

// exportedMsg is what an export came to.
type exportedMsg struct {
	made api.Exported
	err  error
}

// IsConfirming reports whether Settings waits for an answer: sign out?, or a
// page of its own being typed into.
func (m Model) IsConfirming() bool { return m.confirmSignOut || m.password.open || m.deletion.open }

// SetNotice shows a message under the account line.
func (m *Model) SetNotice(text string) { m.notice = text }

// New creates a new settings model, loading from local cache first.
func New(c *api.Client) Model {
	s, _ := Load()
	return Model{client: c, settings: s, habits: c.CachedHabits(),
		saving: map[setting]int{}, stored: map[setting]time.Time{}}
}

// Init loads the leeway and profile from Supabase on startup. The subject
// list arrives from the Habits tab (common.HabitsLoadedMsg).
func (m Model) Init() tea.Cmd {
	loadLeeway := func() tea.Msg {
		asked := time.Now()
		leeway, err := m.client.GetLeeway()
		if err != nil {
			return nil // the value shown stays
		}
		return LeewayLoadedMsg{Leeway: leeway, Asked: asked}
	}
	return tea.Batch(loadLeeway, m.ReadProfile)
}

// ReadProfile is the command that reads the profile.
func (m Model) ReadProfile() tea.Msg {
	asked := time.Now()
	p, err := m.client.GetProfile()
	if err != nil {
		return profileFailedMsg{asked}
	}
	return ProfileLoadedMsg{Profile: p, Asked: asked}
}

// Reread reads the profile again: the choice to be on the public board may have
// been changed elsewhere, so what was read before no longer counts.
func (m *Model) Reread() tea.Cmd {
	m.stored[setting{name: "listed"}] = time.Now()
	m.unread = "checking…"
	return m.ReadProfile
}

// Update handles key messages.
func (m Model) Update(msg tea.Msg) (Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height

	case LeewayLoadedMsg:
		if m.read(setting{name: "leeway"}, msg.Leeway, msg.Asked) {
			confirmed := m.settings
			confirmed.LeewayDaysPerWeek = msg.Leeway
			_ = Save(confirmed)
		}

	case ProfileLoadedMsg:
		m.profile = msg.Profile
		m.read(setting{name: "minimum"}, msg.Profile.StreakMinMinutes, msg.Asked)
		was := m.listed
		k := setting{name: "listed"}
		_, sending := m.saving[k]
		// Answered while a change is on its way, it may be from before or
		// after it, and says nothing. An older answer comes too late.
		if m.read(k, number(msg.Profile.Listed), msg.Asked) && !sending {
			m.unread, m.stored[k] = "", msg.Asked
			if m.listed != was {
				m.lastErr = "" // "Not saved" was wrong: the server has it now
			}
			if f := m.unsaved; f != nil && number(m.listed) != f.value {
				m.lastErr = "Not saved: " + api.Reason(f.err)
			}
			m.unsaved = nil
		}
		m.profileOK = true

	case profileFailedMsg:
		if k := (setting{name: "listed"}); !msg.asked.Before(m.stored[k]) {
			m.unread, m.stored[k] = couldNotCheck, msg.asked
		}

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
		shown := m.habits
		m.habits = slices.Clone(msg.Habits)
		// The check marks that were there are read like the other settings.
		for _, old := range shown {
			k := setting{"counts", old.ID}
			if v := m.value(k); v >= 0 {
				m.set(k, number(old.CountsForStreak))
				m.read(k, v, msg.Asked)
			}
		}
		m.cursor = min(m.cursor, max(0, len(m.habits)-1))
		for i, h := range m.habits {
			if h.ID == id {
				m.cursor = i
			}
		}

	case savedMsg:
		return m.saved(msg)

	case exportedMsg:
		m.exporting, m.exported, m.exportErr = false, msg.made, msg.err

	case passwordSetMsg:
		m.changing, m.changed = false, msg.err == nil
		if msg.err != nil {
			m.notice = api.PasswordFailure(msg.err)
		}

	case tea.KeyMsg:
		m.notice, m.lastErr, m.changed = "", "", false
		if m.password.open {
			return m.typePassword(msg)
		}
		if m.deletion.open {
			return m.typeDelete(msg)
		}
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
		case "n":
			if !m.client.Offline() && !m.changing {
				m.password = newPasswordForm()
				return m, textinput.Blink
			}
		case "x":
			if !m.client.Offline() {
				m.deletion = newDeletePage()
				return m, textinput.Blink
			}
		case "e":
			cmd := m.export()
			return m, cmd
		case "p":
			// The questions would show the choice from before the change.
			if !m.sending() {
				return m, func() tea.Msg { return common.EditProfileRequestMsg{} }
			}
		case "v":
			if m.profileOK && !m.client.Offline() && !m.sending() && (m.listed || m.unread == "") {
				return m, m.change(setting{name: "listed"}, number(!m.listed))
			}
		case "+", "=":
			if m.settings.LeewayDaysPerWeek < 7 {
				return m, m.change(setting{name: "leeway"}, m.settings.LeewayDaysPerWeek+1)
			}
		case "-":
			if m.settings.LeewayDaysPerWeek > 0 {
				return m, m.change(setting{name: "leeway"}, m.settings.LeewayDaysPerWeek-1)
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
				return m, m.change(setting{name: "minimum"}, next)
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
				return m, m.change(setting{"counts", h.ID}, number(!h.CountsForStreak))
			}
		}

	default: // the cursor of a field blinks
		var cmd tea.Cmd
		switch {
		case m.password.open:
			m.password.fields[m.password.focus], cmd = m.password.fields[m.password.focus].Update(msg)
		case m.deletion.open:
			m.deletion.email, cmd = m.deletion.email.Update(msg)
		}
		return m, cmd
	}
	return m, nil
}

// export writes this person's data to files, unless that is under way.
func (m *Model) export() tea.Cmd {
	if m.exporting {
		return nil
	}
	m.exporting = true
	c := m.client
	return func() tea.Msg {
		made, err := c.Export("")
		return exportedMsg{made, err}
	}
}

func number(b bool) int {
	if b {
		return 1
	}
	return 0
}

// value is what the screen shows of a setting, -1 for a check mark of a
// subject that is gone from the list.
func (m Model) value(k setting) int {
	switch k.name {
	case "leeway":
		return m.settings.LeewayDaysPerWeek
	case "minimum":
		return m.streakMin
	case "listed":
		return number(m.listed)
	}
	for _, h := range m.habits {
		if h.ID == k.subject {
			return number(h.CountsForStreak)
		}
	}
	return -1
}

func (m *Model) set(k setting, v int) {
	switch k.name {
	case "leeway":
		m.settings.LeewayDaysPerWeek = v
	case "minimum":
		m.streakMin = v
	case "listed":
		m.listed = v == 1
	default:
		for i := range m.habits {
			if m.habits[i].ID == k.subject {
				m.habits[i].CountsForStreak = v == 1
			}
		}
	}
}

// read takes a value of a setting read from the server, and reports whether it
// says anything: a read begun before the server took the last write does not.
// While a write is under way the screen keeps the new value, and the one read is
// what to put back.
func (m *Model) read(k setting, v int, asked time.Time) bool {
	if asked.Before(m.stored[k]) {
		return false
	}
	if _, busy := m.saving[k]; busy {
		m.saving[k] = v
	} else {
		m.set(k, v)
	}
	return true
}

// change shows the new value and writes it. While a write of the setting is
// under way nothing more is sent: two could arrive in either order.
func (m *Model) change(k setting, v int) tea.Cmd {
	old := m.value(k)
	m.set(k, v)
	if _, busy := m.saving[k]; busy {
		return nil
	}
	m.saving[k] = old
	return m.write(k, v)
}

func (m Model) write(k setting, v int) tea.Cmd {
	c := m.client
	return func() tea.Msg {
		var err error
		switch k.name {
		case "leeway":
			err = c.SetLeeway(v)
		case "minimum":
			err = c.SaveProfile(map[string]interface{}{"streak_min_minutes": v})
		case "listed":
			err = c.SaveProfile(map[string]interface{}{"listed": v == 1})
		default:
			err = c.SetHabitCountsForStreak(k.subject, v == 1)
		}
		return savedMsg{k, v, err}
	}
}

// saved takes the server's answer: what was not saved is put back, and a value
// changed again meanwhile is sent now.
func (m Model) saved(msg savedMsg) (Model, tea.Cmd) {
	k := msg.setting
	shown := m.value(k)
	if msg.err != nil {
		m.set(k, m.saving[k])
		delete(m.saving, k)
		if k.name == "listed" {
			// The server may have it after all, the reply lost: ask before
			// saying either.
			m.unsaved = &msg
			cmd := m.Reread()
			return m, cmd
		}
		m.lastErr = "Not saved: " + api.Reason(msg.err)
		return m, nil
	}
	m.stored[k] = time.Now()
	if k.name == "listed" {
		m.unsaved = nil
	}
	if k.name == "leeway" {
		confirmed := m.settings
		confirmed.LeewayDaysPerWeek = msg.value
		_ = Save(confirmed)
	}
	if shown >= 0 && shown != msg.value {
		m.saving[k] = msg.value
		return m, m.write(k, shown)
	}
	delete(m.saving, k)
	// The choice was to be checked when the server took this write: ask again.
	if k.name == "listed" && m.unread != "" {
		return m, m.ReadProfile
	}
	if k.name == "leeway" || k.name == "listed" {
		// The app has given Stats the leeway already; the board is read again
		// when it is opened, and Stats does not depend on who sees you.
		return m, nil
	}
	return m, func() tea.Msg { return common.StatsRefreshMsg{} }
}

// Leeway returns the current leeway setting.
func (m Model) Leeway() int {
	return m.settings.LeewayDaysPerWeek
}

// sending reports that a change of the public board is not yet answered.
func (m Model) sending() bool {
	_, busy := m.saving[setting{name: "listed"}]
	return busy
}

// Choice is whether you are on the public board, as far as the server has said:
// neither is claimed while it is read or changed, or when it could not be read.
func (m Model) Choice() common.Choice {
	switch {
	case m.sending():
		return common.Checking
	case m.unread == couldNotCheck:
		return common.Unchecked
	case m.unread != "" || !m.profileOK:
		return common.Checking
	case m.listed:
		return common.Listed
	}
	return common.Hidden
}

// View renders the settings page. When the window is short, the
// explanations and blank lines go first, then the subject list scrolls
// around the selected one; the key hints always show.
func (m Model) View() string {
	if m.password.open {
		return m.passwordView()
	}
	if m.deletion.open {
		return m.deleteView()
	}
	muted, accent, key := common.MutedStyle, common.AccentStyle, common.HelpKeyStyle
	w := max(20, m.width)
	// item is one line; level says when it goes: 2 explanations, 1 blank lines.
	// short is what it says when the page is still too long.
	type item struct {
		text  string
		level int
		short string
	}
	var top []item
	add := func(level int, text string) { top = append(top, item{text: text, level: level}) }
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
		add(0, indent.Render("         "+helpEntry("n", "new password")+"  "+helpEntry("x", "delete account")))
	}
	switch {
	case m.changing:
		add(0, indent.Render(common.WarningStyle.Render("Setting the new password…")))
	case m.changed:
		add(0, indent.Render(common.SuccessStyle.Render("New password set. Other computers have to sign in again.")))
	}
	if m.confirmSignOut {
		add(0, indent.Render(common.WarningStyle.Render("Sign out of "+m.client.Email()+"? Your hours stay in the account.")))
		add(0, indent.Render(helpEntry("y", "sign out")+"  "+helpEntry("other key", "stay")))
	}
	if m.notice != "" {
		add(0, indent.Render(common.WarningStyle.Render(m.notice)))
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
			bits = append(bits, goal, setup.ZoneLabel(m.profile.Timezone))
		}
		add(0, indent.Render(accent.Render("You  ")+strings.Join(bits, muted.Render(" · "))+"  "+helpEntry("p", "change")))
		if m.profileOK {
			yes, who, keys := "no.", " Only you see your hours.", "  "+helpEntry("v", "change")
			switch {
			case m.sending():
				yes, who, keys = "saving…", "", ""
			// After a change without a good answer "yes" is not known either.
			case m.unread != "" && (!m.listed || m.unsaved != nil):
				yes, who, keys = m.unread, "", ""
				if m.listed {
					keys = "  " + helpEntry("v", "hide")
				}
			case m.listed:
				yes, who = "yes.", " Anyone can see your name, hours, subjects and latest sessions."
			}
			line := func(text string) string {
				return indent.Render(accent.Render("On the public board: ") + text + keys)
			}
			add(0, line(yes+who))
			top[len(top)-1].short = line(yes)
		}
	}
	add(0, indent.Render(accent.Render("Export my data  ")+muted.Render("everything, in files for Excel and others")+"  "+helpEntry("e", "export")))
	top[len(top)-1].short = indent.Render(accent.Render("Export my data  ") + helpEntry("e", "export"))
	for _, text := range m.exportLines(indent) {
		add(0, text)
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
		bottom = append([]string{"", indent.Render(common.OvertimeStyle.Render("⚠ " + m.lastErr))}, bottom...)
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
	for i := range top {
		if top[i].short != "" && height(level)+need+lipgloss.Height(strings.Join(bottom, "\n")) > budget {
			top[i].text = top[i].short
		}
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

// exportLines is what the last export came to, or that one is under way.
func (m Model) exportLines(indent lipgloss.Style) []string {
	switch {
	case m.exporting:
		return []string{indent.Render(common.WarningStyle.Render("Exporting your data…"))}
	case m.exportErr != nil:
		return []string{indent.Render(common.WarningStyle.Render("Not exported: " + m.exportErr.Error()))}
	case m.exported.Path != "":
		lines := []string{indent.Render(common.SuccessStyle.Render("Your data is in " + m.exported.Path))}
		if warning := m.exported.Warning(); warning != "" {
			lines = append(lines, indent.Render(common.WarningStyle.Render(warning)))
		}
		return lines
	}
	return nil
}

func helpEntry(key, desc string) string {
	return common.HelpKeyStyle.Render("["+key+"]") + " " + common.HelpDescStyle.Render(desc)
}
