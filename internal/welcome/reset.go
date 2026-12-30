package welcome

// A forgotten password, from the sign-in screen: a code is mailed to the
// address, the code is typed, and then a new password, which also signs in.

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/api"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/common"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// reset is what the screens of a forgotten password remember.
type reset struct {
	email   string // the address the code is for
	sentTo  string // the address a code was last asked for
	sentAt  time.Time
	used    bool          // that code has been taken
	token   api.AuthToken // from the code; saved once the new password is
	unsure  string        // the password of a try whose reply was lost
	info    string
	sending bool // the request under way asks for a code
}

type codeSentMsg struct {
	email string
	err   error
}

type codeCheckedMsg struct {
	token api.AuthToken
	err   error
}

type passwordSetMsg struct{ err error }

// resendIn is how long until another code may be asked for email, as a
// message; "" when it may be now.
func (m Model) resendIn(email string) string {
	left := time.Minute - m.now().Sub(m.reset.sentAt)
	if !strings.EqualFold(email, m.reset.sentTo) || left <= 0 {
		return ""
	}
	return fmt.Sprintf("A new code can be sent in %d seconds.", int(math.Ceil(left.Seconds())))
}

// resetStep shows one of the screens with its fields.
func (m *Model) resetStep(s screen, fields ...textinput.Model) tea.Cmd {
	m.screen, m.fields, m.focus, m.err = s, fields, 0, ""
	return m.focusField()
}

// startReset asks for the address, with the one already typed filled in.
func (m Model) startReset() (tea.Model, tea.Cmd) {
	m.reset.info = "tpom mails you a code. With it you choose a new password."
	return m, m.emailStep(strings.TrimSpace(m.fields[0].Value()))
}

func (m *Model) emailStep(email string) tea.Cmd {
	m.reset.token, m.reset.unsure = api.AuthToken{}, ""
	f := newField("you@example.com", false)
	f.SetValue(email)
	f.CursorEnd()
	return m.resetStep(resetEmailScreen, f)
}

func (m *Model) codeStep() tea.Cmd {
	f := newField("from the mail", false)
	f.CharLimit = 20
	return m.resetStep(resetCodeScreen, f)
}

// signInAgain returns to the sign-in screen with email filled in.
func (m Model) signInAgain(email string) Model {
	f := newField("", false)
	f.SetValue(email)
	m.fields, m.reset.token, m.reset.unsure = []textinput.Model{f}, api.AuthToken{}, ""
	next, _ := m.choose(signIn)
	m = next.(Model)
	if email != "" {
		m.focus = 1
		m.focusField()
	}
	return m
}

func (m Model) sendCode(email string) (tea.Model, tea.Cmd) {
	m.err, m.busy, m.reset.sending = "", true, true
	send := m.deps.SendCode
	return m, func() tea.Msg { return codeSentMsg{email, send(email)} }
}

func (m Model) codeSent(msg codeSentMsg) (tea.Model, tea.Cmd) {
	m.busy, m.reset.sending = false, false
	if msg.err != nil {
		m.err = api.SendFailure(msg.err)
		return m, nil
	}
	m.reset.email, m.reset.sentTo, m.reset.sentAt, m.reset.used = msg.email, msg.email, m.now(), false
	code := "a code"
	if m.screen == resetCodeScreen {
		code = "a new code"
	}
	m.reset.info = "If there is an account for " + msg.email + ", " + code +
		" is on its way. It works for 15 minutes. Only the newest code works."
	return m, m.codeStep()
}

func (m Model) codeChecked(msg codeCheckedMsg) (tea.Model, tea.Cmd) {
	m.busy = false
	if msg.err != nil {
		m.err = api.CodeFailure(msg.err)
		m.fields[0].SetValue("")
		return m, nil
	}
	m.reset.token, m.reset.used = msg.token, true
	return m, m.resetStep(resetPasswordScreen, newField("", true), newField("", true))
}

// passwordSet signs in with the code's sign-in, as after any sign-in.
func (m Model) passwordSet(msg passwordSetMsg) (tea.Model, tea.Cmd) {
	m.busy = false
	if msg.err != nil {
		text := api.ResetPasswordFailure(msg.err)
		if text == api.PasswordUnsure {
			m.reset.unsure = m.fields[0].Value()
		}
		m.fields[0].SetValue("")
		m.fields[1].SetValue("")
		m.focus = 0
		cmd := m.focusField()
		m.err = text
		return m, cmd
	}
	tok, signedIn := m.reset.token, m.deps.SignedIn
	m = m.signInAgain(m.reset.email)
	m.screen, m.busy = loadingScreen, true
	return m, func() tea.Msg {
		c, notice, err := signedIn(tok)
		if err != nil {
			err = fmt.Errorf("your new password is saved, but %w", err)
		}
		return authDoneMsg{client: c, notice: strings.TrimSpace(common.NewPasswordSet + " " + notice), err: err}
	}
}

func (m Model) updateReset(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		switch m.screen {
		case resetEmailScreen:
			return m.signInAgain(strings.TrimSpace(m.fields[0].Value())), textinput.Blink
		case resetCodeScreen:
			m.reset.info = "tpom mails you a code. With it you choose a new password."
		default:
			// The code is spent: the step before this one is a new code.
			m.reset.info = "That code is used up. Press enter to send a new one."
		}
		return m, m.emailStep(m.reset.email)
	case "ctrl+r":
		if m.screen == resetCodeScreen {
			if wait := m.resendIn(m.reset.email); wait != "" {
				m.err = wait
				return m, nil
			}
			return m.sendCode(m.reset.email)
		}
	case "tab", "down", "shift+tab", "up":
		m.focus = (m.focus + 1) % len(m.fields) // one field or two
		return m, m.focusField()
	case "enter":
		return m.submitReset()
	}
	var cmd tea.Cmd
	m.fields[m.focus], cmd = m.fields[m.focus].Update(msg)
	m.err = ""
	return m, cmd
}

func (m Model) submitReset() (tea.Model, tea.Cmd) {
	switch m.screen {
	case resetEmailScreen:
		email := strings.TrimSpace(m.fields[0].Value())
		if !looksLikeEmail(email) {
			m.err = "Enter your email address, like name@example.com."
			return m, nil
		}
		m.reset.email = email
		if wait := m.resendIn(email); wait != "" {
			if m.reset.used {
				m.err = wait
				return m, nil
			}
			cmd := m.codeStep() // the code sent a moment ago still works
			m.err = wait
			return m, cmd
		}
		return m.sendCode(email)

	case resetCodeScreen:
		// A pasted code may have spaces in it. The server's codes have 6 to
		// 10 digits, as it is set.
		code := strings.ReplaceAll(m.fields[0].Value(), " ", "")
		if len(code) < 6 || len(code) > 10 || strings.Trim(code, "0123456789") != "" {
			m.err = "Type the code from the mail: digits only."
			return m, nil
		}
		m.err, m.busy = "", true
		email, check := m.reset.email, m.deps.CheckCode
		return m, func() tea.Msg {
			tok, err := check(email, code)
			return codeCheckedMsg{tok, err}
		}
	}

	pw, again := m.fields[0].Value(), m.fields[1].Value()
	if m.focus == 0 && len(pw) >= 6 && again == "" {
		m.focus = 1
		return m, m.focusField()
	}
	if len(pw) < 6 || pw != again {
		text := "Use a password of at least 6 characters."
		if len(pw) >= 6 {
			text = "The passwords do not match. Type it again."
			m.fields[1].SetValue("")
			m.focus = 1
		} else {
			m.focus = 0
		}
		cmd := m.focusField()
		m.err = text
		return m, cmd
	}
	m.err, m.busy = "", true
	tok, unsure, set := m.reset.token, m.reset.unsure, m.deps.SetPassword
	return m, func() tea.Msg { return passwordSetMsg{set(tok, pw, unsure)} }
}

func (m Model) viewReset(w int) string {
	var b strings.Builder
	b.WriteString(titleStyle.Render("Forgot your password?") + "\n\n")
	labels, working := []string{"Email"}, "Sending..."
	keys := []string{help("enter", "send the code")}
	info := m.reset.info
	switch m.screen {
	case resetCodeScreen:
		labels, working = []string{"Code"}, "Checking..."
		if m.reset.sending {
			working = "Sending..."
		}
		keys = []string{help("enter", "next"), help("ctrl+r", "send again")}
	case resetPasswordScreen:
		labels, working = []string{"New password", "Again"}, "Saving..."
		keys = []string{help("enter", "next / save"), help("tab", "next field")}
		info = "Choose a new password of at least 6 characters."
	}
	b.WriteString(wrap(info, w, muted) + "\n\n")
	labelW := 0
	for _, l := range labels {
		labelW = max(labelW, lipgloss.Width(l))
	}
	for i, f := range m.fields {
		f.Width = max(10, w-labelW-5)
		style := muted
		if i == m.focus {
			style = accent
		}
		b.WriteString(style.Render(fmt.Sprintf("%-*s", labelW, labels[i])) + "  " + f.View() + "\n")
	}
	if m.err != "" {
		b.WriteString("\n" + wrap(m.err, w, errStyle) + "\n")
	}
	if m.busy {
		b.WriteString("\n" + muted.Render(working) + "\n")
	}
	b.WriteString("\n" + keyHelp(append(keys, help("esc", "back"), help("ctrl+c", "quit")), w))
	return b.String()
}
