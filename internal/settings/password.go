package settings

import (
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/common"
)

// passwordForm is the page that n opens: the new password, and again, both
// hidden.
type passwordForm struct {
	open   bool
	fields [2]textinput.Model
	focus  int
	err    string // why what was typed is not sent
}

// passwordSetMsg is the server's answer to the new password.
type passwordSetMsg struct{ err error }

func newPasswordForm() passwordForm {
	f := passwordForm{open: true}
	for i := range f.fields {
		in := textinput.New()
		in.Prompt = "› "
		in.EchoMode = textinput.EchoPassword
		in.EchoCharacter = '•'
		in.CharLimit = 72 // the most a password can usefully have
		f.fields[i] = in
	}
	f.fields[0].Focus()
	return f
}

func (f *passwordForm) setFocus(i int) tea.Cmd {
	f.fields[f.focus].Blur()
	f.focus = i
	return f.fields[i].Focus()
}

// typePassword takes a key while the form is open: nothing is sent before both
// fields hold the same password of at least 6 characters.
func (m Model) typePassword(msg tea.KeyMsg) (Model, tea.Cmd) {
	f := &m.password
	switch msg.String() {
	case "esc":
		m.password = passwordForm{}
		return m, nil
	case "tab", "shift+tab", "up", "down":
		return m, f.setFocus(1 - f.focus)
	case "enter":
		password, again := f.fields[0].Value(), f.fields[1].Value()
		switch {
		case f.focus == 0 && password != "":
			return m, f.setFocus(1)
		case len(password) < 6:
			f.err = "Use a password of at least 6 characters."
			return m, f.setFocus(0)
		case again != password:
			f.err = "The passwords do not match. Type it again."
			f.fields[1].SetValue("")
			return m, f.setFocus(1)
		}
		m.password, m.changing = passwordForm{}, true
		c := m.client
		return m, func() tea.Msg { return passwordSetMsg{c.SetPassword(password)} }
	}
	f.err = ""
	var cmd tea.Cmd
	f.fields[f.focus], cmd = f.fields[f.focus].Update(msg)
	return m, cmd
}

func (m Model) passwordView() string {
	f := m.password
	w := max(20, m.width)
	indent := lipgloss.NewStyle().Width(w).PaddingLeft(2)
	lines := []string{common.TitleStyle.Render("New password"), ""}
	for i, label := range []string{"New password  ", "Again         "} {
		style := common.MutedStyle
		if i == f.focus {
			style = common.AccentStyle
		}
		in := f.fields[i]
		in.Width = max(10, w-20)
		lines = append(lines, "  "+style.Render(label)+in.View())
	}
	lines = append(lines, "", indent.Render(common.MutedStyle.Render("At least 6 characters. Your other computers have to sign in again.")))
	if f.err != "" {
		lines = append(lines, "", indent.Render(common.OvertimeStyle.Render(f.err)))
	}
	lines = append(lines, "", indent.Render(helpEntry("enter", "next / set")+"  "+helpEntry("tab", "next field")+"  "+helpEntry("esc", "back")))
	return strings.Join(lines, "\n")
}
