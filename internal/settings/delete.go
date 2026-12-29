package settings

import (
	"slices"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/common"
)

// deletePage is the page that x opens: the account goes once its email address
// is typed.
type deletePage struct {
	open, deleting bool
	email          textinput.Model
	problem        string
}

func newDeletePage() deletePage {
	in := textinput.New()
	in.Prompt = "› "
	in.CharLimit = 254 // the longest an address can be
	in.Focus()
	return deletePage{open: true, email: in}
}

// DeleteFailed says on the delete page why the account is still there, or may
// be.
func (m *Model) DeleteFailed(text string) {
	m.deletion.deleting, m.deletion.problem = false, text
}

// typeDelete takes a key on the delete page. Every letter is typed: export has
// a key of its own, so that any address can be.
func (m Model) typeDelete(msg tea.KeyMsg) (Model, tea.Cmd) {
	d := &m.deletion
	if d.deleting {
		return m, nil
	}
	switch msg.String() {
	case "esc":
		m.deletion = deletePage{}
		return m, nil
	case "ctrl+e":
		cmd := m.export()
		return m, cmd
	case "enter":
		switch typed := strings.TrimSpace(d.email.Value()); {
		case typed == "":
			d.problem = "Type your email address to delete your account."
		case !strings.EqualFold(typed, m.client.Email()):
			d.problem = "That is not the email address of this account."
		case m.exporting:
			d.problem = "Wait for the export to finish."
		default:
			d.deleting, d.problem = true, ""
			return m, func() tea.Msg { return common.DeleteAccountMsg{} }
		}
		return m, nil
	}
	d.problem = ""
	var cmd tea.Cmd
	d.email, cmd = d.email.Update(msg)
	return m, cmd
}

func (m Model) deleteView() string {
	d := m.deletion
	w := max(20, m.width)
	indent := lipgloss.NewStyle().Width(w).PaddingLeft(2)
	d.email.Width = max(10, w-6)

	lines := []string{common.TitleStyle.Render("Delete your account"), "",
		indent.Render("This removes your account, sessions, subjects, to-dos and settings. It cannot be undone."), "",
		indent.Render(helpEntry("ctrl+e", "export your data first"))}
	lines = append(lines, m.exportLines(indent)...)
	lines = append(lines, "", indent.Render("To delete, type your email address:"), "  "+d.email.View())
	switch {
	case d.deleting:
		lines = append(lines, "", indent.Render(common.WarningStyle.Render("Deleting your account…")))
	case d.problem != "":
		lines = append(lines, "", indent.Render(common.OvertimeStyle.Render(d.problem)))
	}
	lines = append(lines, "", indent.Render(helpEntry("enter", "delete")+"  "+helpEntry("esc", "keep my account")))

	// In a short window the blank lines go, so that the keys stay in view.
	if m.height > 0 && lipgloss.Height(strings.Join(lines, "\n")) > m.height {
		lines = slices.DeleteFunc(lines, func(l string) bool { return l == "" })
	}
	return strings.Join(lines, "\n")
}
