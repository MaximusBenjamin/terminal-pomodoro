// Package welcome is tpom's first screen when nobody is signed in: sign in,
// create an account or use tpom offline, then the setup questions (name,
// subjects, daily goal, public board, and the time zone when the computer does
// not know it or it is being changed), all inside the full-screen app.
package welcome

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/api"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/common"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/setup"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// Client is what setup needs of the account (or of the offline file).
type Client interface {
	setup.Client
	Offline() bool
	Email() string
}

// Deps are the outside world: the sign-in calls and how to get a client.
type Deps struct {
	NeverHadAccount bool
	Login           func(email, password string) (api.AuthToken, error)
	Register        func(email, password string) (api.AuthToken, error)
	// SignedIn saves the sign-in and returns the account's client. When this
	// computer has offline data it is moved to the account; notice says so.
	SignedIn func(api.AuthToken) (c Client, notice string, err error)
	// Offline returns the client for using tpom without an account.
	Offline func() (Client, error)
	// SignOut forgets the sign-in, to use another account.
	SignOut func() error
	// The steps of a forgotten password: api.SendResetCode, VerifyResetCode
	// and SetResetPassword.
	SendCode    func(email string) error
	CheckCode   func(email, code string) (api.AuthToken, error)
	SetPassword func(t api.AuthToken, password, unsure string) error
}

// Outcome is how the welcome screen ended.
type Outcome int

const (
	Quit        Outcome = iota // the person left (q, ctrl+c)
	Ready                      // signed in or offline, set up: start the app
	KeepOffline                // came to sign in from offline use, went back
)

// screen is what the welcome screen shows.
type screen int

const (
	chooseScreen screen = iota
	credsScreen
	loadingScreen // signing in, reading the profile
	setupScreen
	resetEmailScreen // a forgotten password (reset.go)
	resetCodeScreen
	resetPasswordScreen
)

// choice is an option of the first screen.
type choice int

const (
	signIn choice = iota
	register
	offline
)

// question is one setup question.
type question int

const (
	askName question = iota
	askSubjects
	askGoal
	askTimezone
	askListed
)

// Model is the welcome screen.
type Model struct {
	deps        Deps
	fromOffline bool // opened from the app while using tpom offline
	width       int
	height      int

	screen screen
	cursor choice
	mode   choice // signIn or register on the credentials screen

	fields []textinput.Model // of the screen shown: email, password and so on
	focus  int
	reset  reset
	now    func() time.Time

	// Setup.
	client    Client
	offline   bool // setting up for offline use: the client comes at the end
	profile   api.Profile
	habits    []common.Habit
	questions []question
	q         int
	input     textinput.Model
	def       string // the current question's default: enter on an empty field takes it
	answers   setup.Answers
	here      string // the computer's time zone, "" when it cannot tell
	fromClock bool   // here is only the clock's offset
	zoneTyped bool   // the time zone question has been answered
	// adding is held while subjects are added to the account: when they are
	// answered, and again at the end for those that failed.
	adding *sync.Mutex

	err      string
	notice   string // shown on the setup screen, then handed to the app
	greeting string // shown on the first screen
	editing  bool   // changing name, goal and time zone (NewEdit)
	busy     bool
	outcome  Outcome
}

// New returns the welcome screen. fromOffline: tpom is used offline and the
// person asked to sign in; the third option then goes back to the app.
func New(d Deps, fromOffline bool) Model {
	m := Model{deps: d, fromOffline: fromOffline, width: 80, height: 24, adding: &sync.Mutex{}, now: time.Now}
	if d.NeverHadAccount {
		m.cursor = register
	}
	return m
}

// NewSetup returns only the setup questions, for an account that is signed
// in (with tpom login or register) but not set up yet.
func NewSetup(d Deps, c Client) Model {
	m := New(d, false)
	m.client, m.screen, m.busy = c, loadingScreen, true
	return m
}

// SetNotice shows a message on the first screen, such as "Signed out".
func (m *Model) SetNotice(text string) { m.greeting = text }

// NewEdit returns the questions again (name, daily goal, time zone, public
// board; the goal alone offline), with the current answers as defaults, to
// change them from Settings. Esc on the first one changes nothing.
func NewEdit(d Deps, c Client) Model {
	m := NewSetup(d, c)
	m.editing = true
	return m
}

// Outcome reports how the screen ended, once the program has quit.
func (m Model) Outcome() Outcome { return m.outcome }

// Client is the signed-in or offline client, when the outcome is Ready.
func (m Model) Client() Client { return m.client }

// Notice is a message for the app to show, such as offline hours moved to
// the account.
func (m Model) Notice() string { return m.notice }

// created says which account was just made.
func (m Model) created() string {
	return "Account created for " + strings.TrimSpace(m.fields[0].Value()) + "."
}

func (m Model) Init() tea.Cmd {
	if m.screen == loadingScreen && m.client != nil {
		return loadProfile(m.client)
	}
	return nil
}

// --- messages from the work done in the background ---

type authDoneMsg struct {
	client Client
	notice string
	err    error
}

type profileLoadedMsg struct {
	profile api.Profile
	habits  []common.Habit
	err     error
}

type savedMsg struct {
	client Client
	err    error
}

// subjectsFailedMsg says that the subjects were not saved when answered.
type subjectsFailedMsg struct{ err error }

// Update handles messages.
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		return m, nil

	case authDoneMsg:
		m.busy = false
		if msg.err != nil {
			m.screen, m.err = credsScreen, friendlyAuthError(msg.err, m.mode == register)
			// Type the password again; keep the email.
			for i := 1; i < len(m.fields); i++ {
				m.fields[i].SetValue("")
			}
			m.focus = 1
			return m, m.focusField()
		}
		m.client = msg.client
		who := "Signed in as " + strings.TrimSpace(m.fields[0].Value()) + "."
		if m.mode == register {
			who = m.created()
		}
		m.notice = strings.TrimSpace(who + " " + msg.notice)
		m.screen, m.busy = loadingScreen, true
		return m, loadProfile(m.client)

	case profileLoadedMsg:
		m.busy = false
		if m.editing && msg.err == nil {
			m.profile, m.habits = msg.profile, msg.habits
			m.offline = m.client.Offline()
			return m.startSetup(m.offline)
		}
		if msg.err != nil || msg.profile.SetupDone {
			// Set up before (or the settings cannot be read): straight in.
			m.outcome = Ready
			return m, tea.Quit
		}
		m.profile, m.habits = msg.profile, msg.habits
		return m.startSetup(false)

	case subjectsFailedMsg:
		if !m.busy {
			m.err = "Your subjects are not saved yet (" + api.Reason(msg.err) + "). tpom tries again at the last question."
		}
		return m, nil

	case savedMsg:
		m.busy = false
		if msg.err != nil {
			m.err = msg.err.Error()
			if errors.Is(msg.err, setup.ErrListedUnknown) {
				// "Enter keeps no." may no longer be so: y or n is typed again.
				m.def, m.input.Placeholder = "", ""
			}
			return m, nil
		}
		m.client = msg.client
		m.outcome = Ready
		// The first question has said this; the app need not say it again.
		if m.mode == register {
			m.notice = strings.TrimSpace(strings.TrimPrefix(m.notice, m.created()))
		}
		if m.zoneTaken() {
			m.notice = strings.TrimSpace(m.notice + "\n" + setup.ZoneTaken(m.answers.Timezone, m.fromClock))
		}
		return m, tea.Quit

	case codeSentMsg:
		return m.codeSent(msg)

	case codeCheckedMsg:
		return m.codeChecked(msg)

	case passwordSetMsg:
		return m.passwordSet(msg)

	case tea.KeyMsg:
		if msg.String() == "ctrl+c" {
			m.outcome = Quit
			return m, tea.Quit
		}
		if m.busy {
			return m, nil
		}
		switch m.screen {
		case chooseScreen:
			return m.updateChoose(msg)
		case credsScreen:
			return m.updateCreds(msg)
		case setupScreen:
			return m.updateSetup(msg)
		case resetEmailScreen, resetCodeScreen, resetPasswordScreen:
			return m.updateReset(msg)
		}
		return m, nil
	}

	// The cursor blink of whichever field has focus.
	var cmd tea.Cmd
	switch m.screen {
	case credsScreen, resetEmailScreen, resetCodeScreen, resetPasswordScreen:
		if m.focus < len(m.fields) {
			m.fields[m.focus], cmd = m.fields[m.focus].Update(msg)
		}
	case setupScreen:
		m.input, cmd = m.input.Update(msg)
	}
	return m, cmd
}

// --- first screen: sign in, create an account, offline ---

func (m Model) updateChoose(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "up", "k":
		m.cursor = (m.cursor + 2) % 3
	case "down", "j", "tab":
		m.cursor = (m.cursor + 1) % 3
	case "s":
		return m.choose(signIn)
	case "c":
		return m.choose(register)
	case "o":
		return m.choose(offline)
	case "enter":
		return m.choose(m.cursor)
	case "esc":
		// Back to the app when signing in from offline; on a first run
		// there is nothing to go back to, and esc must not quit by surprise.
		if m.fromOffline {
			m.outcome = KeepOffline
			return m, tea.Quit
		}
	case "q":
		m.outcome = Quit
		if m.fromOffline {
			m.outcome = KeepOffline
		}
		return m, tea.Quit
	}
	return m, nil
}

func (m Model) choose(c choice) (tea.Model, tea.Cmd) {
	m.cursor, m.err = c, ""
	if c == offline {
		if m.fromOffline {
			m.outcome = KeepOffline
			return m, tea.Quit
		}
		m.offline = true
		return m.startSetup(true)
	}
	m.mode, m.screen = c, credsScreen
	email := ""
	if len(m.fields) > 0 {
		email = m.fields[0].Value() // keep a typed email when switching
	}
	m.fields = []textinput.Model{newField("you@example.com", false), newField("", true)}
	if c == register {
		m.fields = append(m.fields, newField("", true))
	}
	m.fields[0].SetValue(email)
	m.fields[0].CursorEnd()
	m.focus = 0
	return m, m.focusField()
}

func newField(placeholder string, secret bool) textinput.Model {
	f := textinput.New()
	f.Prompt = ""
	f.Placeholder = placeholder
	f.CharLimit = 200
	if secret {
		f.EchoMode = textinput.EchoPassword
		f.EchoCharacter = '•'
		f.CharLimit = 72 // the most a password can usefully have
	}
	return f
}

func (m *Model) focusField() tea.Cmd {
	for i := range m.fields {
		if i == m.focus {
			m.fields[i].Focus()
			m.fields[i].Prompt = accent.Render("› ")
		} else {
			m.fields[i].Blur()
			m.fields[i].Prompt = "  "
		}
	}
	return textinput.Blink
}

// --- credentials ---

func (m Model) updateCreds(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		m.screen, m.err = chooseScreen, ""
		return m, nil
	case "ctrl+f": // a letter would be typed into the field
		if m.mode == signIn {
			return m.startReset()
		}
	case "tab", "down":
		m.focus = (m.focus + 1) % len(m.fields)
		return m, m.focusField()
	case "shift+tab", "up":
		m.focus = (m.focus + len(m.fields) - 1) % len(m.fields)
		return m, m.focusField()
	case "enter":
		if m.focus == 0 && !looksLikeEmail(strings.TrimSpace(m.fields[0].Value())) {
			m.err = "Enter your email address, like name@example.com."
			return m, nil
		}
		if m.focus == 1 && m.mode == register && len(m.fields[1].Value()) < 6 {
			m.err = "Use a password of at least 6 characters."
			return m, nil
		}
		if m.focus < len(m.fields)-1 && strings.TrimSpace(m.fields[m.focus].Value()) != "" {
			m.focus++
			return m, m.focusField()
		}
		return m.submitCreds()
	}
	var cmd tea.Cmd
	m.fields[m.focus], cmd = m.fields[m.focus].Update(msg)
	m.err = ""
	return m, cmd
}

func (m Model) submitCreds() (tea.Model, tea.Cmd) {
	email := strings.TrimSpace(m.fields[0].Value())
	pw := m.fields[1].Value()
	bad := func(field int, text string) (tea.Model, tea.Cmd) {
		m.err, m.focus = text, field
		return m, m.focusField()
	}
	if !looksLikeEmail(email) {
		return bad(0, "Enter your email address, like name@example.com.")
	}
	if pw == "" {
		return bad(1, "Enter your password.")
	}
	if m.mode == register {
		if len(pw) < 6 {
			return bad(1, "Use a password of at least 6 characters.")
		}
		if m.fields[2].Value() != pw {
			m.fields[2].SetValue("")
			return bad(2, "The passwords do not match. Type it again.")
		}
	}
	m.err, m.busy, m.screen = "", true, loadingScreen
	d, mode := m.deps, m.mode
	return m, func() tea.Msg {
		auth := d.Login
		if mode == register {
			auth = d.Register
		}
		tok, err := auth(email, pw)
		if err != nil {
			return authDoneMsg{err: err}
		}
		c, notice, err := d.SignedIn(tok)
		return authDoneMsg{client: c, notice: notice, err: err}
	}
}

func looksLikeEmail(s string) bool {
	at := strings.Index(s, "@")
	return at > 0 && strings.Contains(s[at+1:], ".") && !strings.ContainsAny(s, " \t")
}

// friendlyAuthError says what went wrong signing in or registering, and
// what to do about it.
func friendlyAuthError(err error, registering bool) string {
	text := err.Error()
	low := strings.ToLower(text)
	switch {
	case api.WrongPassword(err):
		wrong := "Wrong email or password. Try again, or press esc to create an account."
		if registering {
			return wrong
		}
		return wrong + "\n" + common.ForgotPasswordKey
	case strings.Contains(low, "already registered") || strings.Contains(low, "already been registered") || strings.Contains(low, "user_already_exists"):
		return "There is already an account with this email. Press esc and choose Sign in."
	case strings.Contains(low, "email not confirmed"):
		return "Confirm your email first: open the link that was sent to you, then sign in."
	case strings.Contains(low, "validate email") || strings.Contains(low, "invalid format"):
		return "That email address does not look right."
	case strings.Contains(low, "password should be") || strings.Contains(low, "weak password"):
		return "Choose a longer or stronger password (at least 6 characters)."
	case strings.Contains(low, "request failed") || strings.Contains(low, "dial tcp") || strings.Contains(low, "no such host") || strings.Contains(low, "timeout"):
		return "Could not reach the tpom server. Check your internet connection, or press esc and use tpom offline."
	case strings.Contains(low, "rate limit") || strings.Contains(low, "429"):
		return "Too many tries. Wait a minute, then try again."
	}
	verb := "Could not sign in: "
	if registering {
		verb = "Could not create the account: "
	}
	return verb + text
}

func loadProfile(c Client) tea.Cmd {
	return func() tea.Msg {
		p, err := c.GetProfile()
		if err != nil {
			return profileLoadedMsg{err: err}
		}
		hs, err := c.ListHabits()
		return profileLoadedMsg{profile: p, habits: hs, err: err}
	}
}

// --- setup questions ---

func (m Model) startSetup(offline bool) (tea.Model, tea.Cmd) {
	m.screen, m.err = setupScreen, ""
	m.questions = nil
	if !offline {
		m.questions = append(m.questions, askName)
	}
	if len(m.habits) == 0 {
		m.questions = append(m.questions, askSubjects)
	}
	m.questions = append(m.questions, askGoal)
	m.here, m.fromClock = setup.ComputerZone()
	m.zoneTyped = false
	if !offline {
		// A new account gets the computer's zone without being asked.
		if m.editing || m.here == "" {
			m.questions = append(m.questions, askTimezone)
		}
		m.questions = append(m.questions, askListed)
	}
	if m.editing {
		// Only what Settings cannot change itself; subjects are in Habits.
		var qs []question
		for _, q := range m.questions {
			if q != askSubjects {
				qs = append(qs, q)
			}
		}
		m.questions = qs
	}
	goal := m.profile.DailyGoalMinutes
	if goal == 0 {
		goal = 240
	}
	tz := m.here
	if tz == "" || (m.editing && m.profile.Timezone != "") {
		tz = m.profile.Timezone
	}
	name := ""
	if m.profile.DisplayName != nil {
		name = *m.profile.DisplayName
	}
	m.answers = setup.Answers{Name: name, GoalMinutes: goal, Timezone: tz}
	m.q = 0
	return m, m.ask()
}

// ask fills the text field for the current question with its answer so far.
func (m *Model) ask() tea.Cmd {
	in := textinput.New()
	in.Prompt = "› "
	in.CharLimit = 200
	// A known answer shows as the grey placeholder, so typing replaces it
	// and enter keeps it.
	m.def = ""
	switch m.questions[m.q] {
	case askName:
		m.def = m.answers.Name
		in.Placeholder = "your name"
		in.CharLimit = 24
	case askSubjects:
		in.SetValue(strings.Join(m.answers.Subjects, ", "))
		in.Placeholder = "for example: maths, biology"
	case askGoal:
		m.def = strings.TrimSuffix(fmt.Sprintf("%g", float64(m.answers.GoalMinutes)/60), ".0")
		in.CharLimit = 5
	case askTimezone:
		m.def = m.answers.Timezone
		in.Placeholder = "london, new york or GMT+1"
		in.CharLimit = 60
	case askListed:
		on := !m.profile.SetupDone || m.profile.Listed
		if m.answers.Listed != nil {
			on = *m.answers.Listed
		}
		m.def = "no"
		if on {
			m.def = "yes"
		}
		in.CharLimit = 5
	}
	if m.def != "" {
		in.Placeholder = m.shownDefault()
	}
	in.CursorEnd()
	in.Focus()
	m.input = in
	return textinput.Blink
}

// shownDefault is the current question's default as it is shown.
func (m Model) shownDefault() string {
	if m.questions[m.q] == askTimezone {
		return setup.ZoneLabel(m.def)
	}
	return m.def
}

// zoneTaken reports that the computer's zone was taken without asking.
func (m Model) zoneTaken() bool { return !m.offline && !slices.Contains(m.questions, askTimezone) }

func (m Model) updateSetup(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		m.err = ""
		if m.q > 0 {
			m.q--
			return m, m.ask()
		}
		if m.editing {
			m.outcome = Ready // back to the app, nothing changed
			return m, tea.Quit
		}
		if m.offline {
			// Offline: nothing is saved yet, so go back to the choice.
			m.screen, m.offline = chooseScreen, false
			return m, nil
		}
		// Signed in but not set up: another account (a typo in the email).
		if m.deps.SignOut != nil {
			if err := m.deps.SignOut(); err != nil {
				m.err = "Could not sign out: " + err.Error()
				return m, nil
			}
			m.client, m.notice, m.screen = nil, "", chooseScreen
		}
		return m, nil
	case "enter":
		return m.answer()
	}
	var cmd tea.Cmd
	m.input, cmd = m.input.Update(msg)
	m.err = ""
	return m, cmd
}

// answer checks the current answer and moves on.
func (m Model) answer() (tea.Model, tea.Cmd) {
	v := strings.TrimSpace(m.input.Value())
	if v == "" {
		v = m.def
	}
	switch m.questions[m.q] {
	case askName:
		if n := len([]rune(v)); n < 1 || n > 24 {
			m.err = "Use 1 to 24 characters."
			return m, nil
		}
		m.answers.Name = v
	case askSubjects:
		subs, long := setup.ParseSubjects(v)
		if long != "" {
			m.err = setup.TooLong(long)
			return m, nil
		}
		if len(subs) == 0 {
			m.err = "Name at least one subject. You can add more later in the Habits tab."
			return m, nil
		}
		m.answers.Subjects = subs
	case askGoal:
		goal, ok := setup.ParseGoalHours(v)
		if !ok {
			m.err = "Enter hours between 0.25 and 16, for example 3 or 2.5."
			return m, nil
		}
		m.answers.GoalMinutes = goal
	case askTimezone:
		// The default is a zone already; what was typed has to be read.
		if typed := strings.TrimSpace(m.input.Value()); typed != "" || v == "" {
			tz, err := setup.ParseZone(typed)
			if err != nil {
				m.err = err.Error()
				return m, nil
			}
			v = tz
		}
		m.answers.Timezone, m.zoneTyped = v, true
	case askListed:
		on, ok := setup.ParseYesNo(v)
		if !ok {
			m.err = "Type y or n."
			return m, nil
		}
		// Enter on a set up account writes nothing: it may have been changed
		// on another computer meanwhile.
		if strings.TrimSpace(m.input.Value()) != "" || !m.profile.SetupDone {
			m.answers.Listed = &on
		}
	}
	m.err = ""
	keep := m.keepAnswer()
	if m.questions[m.q] == askSubjects {
		keep = m.keepSubjects()
	}
	if m.q < len(m.questions)-1 {
		m.q++
		return m, tea.Batch(keep, m.ask())
	}
	m.busy = true
	return m, m.save()
}

// keepAnswer saves a name, goal or time zone in the account as soon as it
// is answered, so quitting halfway does not lose it (setup is not marked
// done until the end). Best effort: the final save writes it again.
func (m Model) keepAnswer() tea.Cmd {
	if m.offline || m.client == nil {
		return nil
	}
	field := map[string]interface{}{}
	switch m.questions[m.q] {
	case askName:
		field["display_name"] = m.answers.Name
	case askGoal:
		field["daily_goal_minutes"] = m.answers.GoalMinutes
		if m.zoneTaken() {
			// Not asked: saved here, so that it is there whoever quits at the
			// question after this one.
			field["timezone"] = m.answers.Timezone
		}
	case askTimezone:
		field["timezone"] = m.answers.Timezone
	default:
		return nil
	}
	c := m.client
	return func() tea.Msg {
		_ = c.SaveProfile(field)
		return nil
	}
}

// keepSubjects adds the subjects just answered to the account at once, so
// quitting halfway keeps them.
func (m Model) keepSubjects() tea.Cmd {
	if m.offline || m.client == nil {
		return nil
	}
	c, names, adding := m.client, m.answers.Subjects, m.adding
	return func() tea.Msg {
		adding.Lock()
		defer adding.Unlock()
		if err := setup.AddSubjects(c, names); err != nil {
			return subjectsFailedMsg{err}
		}
		return nil
	}
}

// save stores the answers: in the account, or in a new offline file.
func (m Model) save() tea.Cmd {
	c, offline, d, a, adding := m.client, m.offline, m.deps, m.answers, m.adding
	return func() tea.Msg {
		adding.Lock()
		defer adding.Unlock()
		if offline {
			var err error
			if c, err = d.Offline(); err != nil {
				return savedMsg{err: fmt.Errorf("could not start offline: %w", err)}
			}
			a.Name, a.Timezone = "", ""
		}
		if err := setup.Save(c, a); err != nil {
			return savedMsg{err: err}
		}
		return savedMsg{client: c}
	}
}

// --- view ---

var (
	titleStyle = common.TitleStyle
	muted      = common.MutedStyle
	accent     = common.AccentStyle
	errStyle   = common.OvertimeStyle
	okStyle    = lipgloss.NewStyle().Foreground(lipgloss.Color("#7dcfff"))
)

func help(key, desc string) string {
	return common.HelpKeyStyle.Render(key) + " " + common.HelpDescStyle.Render(desc)
}

// View renders the screen in the same panel as the app.
func (m Model) View() string {
	w := max(20, min(64, m.width-8))
	var body string
	switch m.screen {
	case chooseScreen:
		body = m.viewChoose(w, 0)
	case credsScreen:
		body = m.viewCreds(w)
	case loadingScreen:
		label := "Signing in..."
		if m.mode == register {
			label = "Creating your account..."
		}
		if m.client != nil {
			label = "Loading your settings..."
		}
		body = muted.Render(label)
	case setupScreen:
		body = m.viewSetup(w)
	case resetEmailScreen, resetCodeScreen, resetPasswordScreen:
		body = m.viewReset(w)
	}
	avail := max(1, m.height-4)
	// A short window: first the gaps between the options go, then the
	// introduction, then what each option means.
	for level := 1; m.screen == chooseScreen && level <= 3 && lipgloss.Height(body) > avail; level++ {
		body = m.viewChoose(w, level)
	}
	body = lipgloss.NewStyle().Width(w).MaxHeight(avail).Render(body)
	inner := lipgloss.Place(max(0, m.width-6), max(0, m.height-4), lipgloss.Center, lipgloss.Center, body)
	return common.PanelStyle.Width(max(0, m.width-2)).Height(max(0, m.height-2)).Render(inner)
}

// wrap fits text in w columns.
func wrap(text string, w int, st lipgloss.Style) string {
	return st.Width(w).Render(text)
}

// keyHelp lays out key hints on as few lines as fit in w, never splitting one.
func keyHelp(items []string, w int) string {
	var lines []string
	cur := ""
	for _, it := range items {
		switch {
		case cur == "":
			cur = it
		case lipgloss.Width(cur+"   "+it) <= w:
			cur += "   " + it
		default:
			lines = append(lines, cur)
			cur = it
		}
	}
	return strings.Join(append(lines, cur), "\n")
}

// viewChoose is the first screen; compact 1 drops the gaps between the
// options, 2 also the introduction, 3 also what they mean.
func (m Model) viewChoose(w, compact int) string {
	var b strings.Builder
	b.WriteString(titleStyle.Render("tpom") + "\n\n")
	if m.greeting != "" {
		b.WriteString(wrap(m.greeting, w, okStyle) + "\n\n")
	}
	if compact < 2 {
		if m.fromOffline {
			b.WriteString(wrap("Sign in to use tpom on your phone too, and to join the public board if you like. What you studied offline on this computer moves to your account.", w, lipgloss.NewStyle()) + "\n\n")
		} else {
			b.WriteString(wrap("A focus timer for studying: it tracks your hours per subject. There is a public board you can join.", w, lipgloss.NewStyle()) + "\n\n")
		}
	}
	options := []struct{ label, key, desc string }{
		{"Sign in", "s", "I already have an account."},
		{"Create an account", "c", "Free. Your hours on your phone too. You choose whether others can see them."},
		{"Use offline", "o", "No account. Hours stay on this computer; sign in any time."},
	}
	if m.fromOffline {
		options[2] = struct{ label, key, desc string }{"Keep using offline", "o", "Back to the timer."}
	}
	for i, o := range options {
		marker, label := "  ", lipgloss.NewStyle().Render(o.label)
		if choice(i) == m.cursor {
			marker, label = accent.Render("›")+" ", accent.Bold(true).Render(o.label)
		}
		b.WriteString(marker + label + "  " + common.HelpKeyStyle.Render(o.key) + "\n")
		if compact < 3 {
			b.WriteString(lipgloss.NewStyle().PaddingLeft(2).Render(wrap(o.desc, w-2, muted)) + "\n")
		}
		if i < len(options)-1 && compact == 0 {
			b.WriteString("\n")
		}
	}
	quit := "quit"
	if m.fromOffline {
		quit = "back"
	}
	b.WriteString("\n" + keyHelp([]string{help("↑/↓", "choose"), help("enter", "select"), help("q", quit)}, w))
	return b.String()
}

func (m Model) viewCreds(w int) string {
	var b strings.Builder
	title := "Sign in"
	if m.mode == register {
		title = "Create an account"
	}
	b.WriteString(titleStyle.Render(title) + "\n\n")
	labels := []string{"Email", "Password", "Password again"}
	labelW := 9
	if m.mode == register {
		labelW = 15
	}
	for i, f := range m.fields {
		f.Width = max(10, w-labelW-4)
		label := muted.Render(fmt.Sprintf("%-*s", labelW, labels[i]))
		if i == m.focus {
			label = accent.Render(fmt.Sprintf("%-*s", labelW, labels[i]))
		}
		b.WriteString(label + "  " + f.View() + "\n")
	}
	if m.mode == register && m.err == "" {
		b.WriteString("\n" + wrap("Choose a password of at least 6 characters.", w, muted) + "\n")
	}
	if m.mode == register {
		b.WriteString("\n" + wrap("Privacy: "+common.PrivacyURL, w, muted) + "\n")
	}
	if m.err != "" {
		b.WriteString("\n" + wrap(m.err, w, errStyle) + "\n")
	}
	action := "sign in"
	if m.mode == register {
		action = "create account"
	}
	keys := []string{help("enter", "next / "+action), help("tab", "next field"), help("esc", "back")}
	if m.mode == signIn {
		keys = append(keys, help("ctrl+f", "forgot password"))
	}
	b.WriteString("\n" + keyHelp(keys, w))
	return b.String()
}

func (m Model) viewSetup(w int) string {
	var b strings.Builder
	head := "Set up tpom"
	switch {
	case m.editing:
		head = "Your settings"
	case m.offline:
		head = "Set up tpom (offline)"
	case m.client != nil && m.client.Email() != "":
		head = "Set up " + m.client.Email()
	}
	step := muted.Render(fmt.Sprintf("%d of %d", m.q+1, len(m.questions)))
	gap := max(2, w-lipgloss.Width(head)-lipgloss.Width(step))
	b.WriteString(titleStyle.Render(head) + strings.Repeat(" ", gap) + step + "\n\n")
	if m.notice != "" && m.q == 0 {
		b.WriteString(wrap(m.notice, w, okStyle) + "\n\n")
	}
	if m.q == 0 && !m.editing && !m.offline {
		b.WriteString(wrap(setup.AccountMade, w, muted) + "\n\n")
	}
	if m.zoneTyped && m.err == "" && m.q > 0 && m.questions[m.q-1] == askTimezone {
		b.WriteString(wrap(setup.ZoneUnderstood(m.answers.Timezone), w, okStyle) + "\n\n")
	}
	var q, hint string
	switch m.questions[m.q] {
	case askName:
		q, hint = "Your name", "Shown on the public board if you join it. 1 to 24 characters."
	case askSubjects:
		q, hint = "What do you study?", "Your subjects, separated by commas. You choose one when you start the timer. If you join the public board, others see your hours per subject."
	case askGoal:
		q, hint = "Daily goal, in hours", "How long you want to study each day, for example 3 or 2.5. Only you see it. Days start at 4:00."
	case askTimezone:
		q, hint = "Time zone", "Days start at 4:00 there. Type a city, a country or GMT+1."
	case askListed:
		q, hint = setup.ListedQuestion+" (y/n)", strings.ReplaceAll(setup.ListedExplain, "\n", " ")
	}
	b.WriteString(lipgloss.NewStyle().Bold(true).Render(q) + "\n")
	if m.def != "" {
		hint += " Enter keeps " + m.shownDefault() + "."
	}
	if m.questions[m.q] == askTimezone && m.editing && m.here != "" {
		hint += " Type auto for this computer's, " + setup.ZoneLabel(m.here) + "."
	}
	b.WriteString(wrap(hint, w, muted) + "\n\n")
	in := m.input
	in.Width = max(10, w-4)
	b.WriteString(in.View() + "\n")
	if m.err != "" {
		b.WriteString("\n" + wrap(m.err, w, errStyle) + "\n")
	}
	if m.busy {
		b.WriteString("\n" + muted.Render("Saving...") + "\n")
	}
	next := "next"
	if m.q == len(m.questions)-1 && m.editing {
		next = "save"
	} else if m.q == len(m.questions)-1 {
		next = "start tpom"
	}
	keys := []string{help("enter", next)}
	switch {
	case m.editing && m.q == 0:
		keys = append(keys, help("esc", "cancel"))
	case m.q > 0 || m.offline:
		keys = append(keys, help("esc", "back"))
	case m.deps.SignOut != nil:
		keys = append(keys, help("esc", "use another account"))
	}
	keys = append(keys, help("ctrl+c", "quit"))
	b.WriteString("\n" + keyHelp(keys, w))
	return b.String()
}
