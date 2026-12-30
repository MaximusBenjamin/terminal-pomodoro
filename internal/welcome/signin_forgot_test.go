package welcome

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

// The sign-in screen offers the way back into an account, on a key that does
// not take a letter from the fields.
func TestSignInOffersForgotPassword(t *testing.T) {
	for _, size := range boardSizes {
		m := keys(run(New(newWorld().deps(), false), size), "s")
		if view := flat(m); !strings.Contains(view, "ctrl+f forgot password") {
			t.Fatalf("%v: not offered:\n%s", size, m.View())
		}
		m = typeText(m, "fay@tpom.test")
		m = keys(m, "enter", "f")
		if m.fields[0].Value() != "fay@tpom.test" || m.fields[1].Value() != "f" {
			t.Fatalf("fields %q %q", m.fields[0].Value(), m.fields[1].Value())
		}
		m = keys(m, "ctrl+f")
		view := flat(m)
		for _, want := range []string{"Forgot your password?", "fay@tpom.test", "enter send the code", "esc back"} {
			if !strings.Contains(view, want) {
				t.Errorf("%v: no %q:\n%s", size, want, m.View())
			}
		}
	}
	// Creating an account has no password to forget.
	m := keys(New(newWorld().deps(), false), "c")
	m = run(m, tea.KeyMsg{Type: tea.KeyCtrlF})
	if view := flat(m); strings.Contains(view, "forgot") || strings.Contains(view, "Forgot") {
		t.Errorf("on registering:\n%s", m.View())
	}
}
