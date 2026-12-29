package settings

import (
	"encoding/json"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/api"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/testhome"
)

// put sends the keys one by one, carrying nothing out, and returns the last
// command.
func put(m Model, keys ...string) (Model, tea.Cmd) {
	var cmd tea.Cmd
	for _, k := range keys {
		msg := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)}
		switch k {
		case "enter":
			msg = tea.KeyMsg{Type: tea.KeyEnter}
		case "esc":
			msg = tea.KeyMsg{Type: tea.KeyEsc}
		case "tab":
			msg = tea.KeyMsg{Type: tea.KeyTab}
		}
		m, cmd = m.Update(msg)
	}
	return m, cmd
}

func typed(text string) []string { return strings.Split(text, "") }

// account is a signed-in Settings against a server that counts the writes of a
// password, and the home folder its files are in.
func account(t *testing.T, email string) (Model, *[]string, string) {
	t.Helper()
	var sent []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "PUT" {
			var body struct{ Password string }
			_ = json.NewDecoder(r.Body).Decode(&body)
			sent = append(sent, body.Password)
		}
		w.Write([]byte(`{}`))
	}))
	t.Cleanup(srv.Close)
	home := testhome.New(t)
	t.Setenv(api.EnvSupabaseURL, srv.URL)
	t.Setenv(api.EnvSupabaseAnonKey, "test-key")
	if err := api.SaveAuth(api.AuthToken{AccessToken: "x.eyJzdWIiOiJ1c2VyLWEifQ.x", Email: email}); err != nil {
		t.Fatal(err)
	}
	c, err := api.NewClient()
	if err != nil {
		t.Fatal(err)
	}
	m, _ := New(c).Update(tea.WindowSizeMsg{Width: 72, Height: 18})
	return m, &sent, home
}

// nowhere fails when secret is on the screen or in a file under home.
func nowhere(t *testing.T, m Model, home, secret string) {
	t.Helper()
	if strings.Contains(ansi.Strip(m.View()), secret) {
		t.Errorf("the screen shows the password:\n%s", m.View())
	}
	_ = filepath.WalkDir(home, func(path string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			if data, _ := os.ReadFile(path); strings.Contains(string(data), secret) {
				t.Errorf("%s holds the password", path)
			}
		}
		return nil
	})
}

func TestNewPasswordForm(t *testing.T) {
	m, sent, home := account(t, "a@example.com")
	m, _ = put(m, "n")
	if !m.IsConfirming() {
		t.Fatal("n opens no form")
	}
	view := func() string { return ansi.Strip(m.View()) }

	// Letters and digits that are keys elsewhere are typed here.
	m, _ = put(m, "q", "h", "l", "1", "n", "s", "o", "v", "e", " ", "j")
	if m.confirmSignOut || m.exporting || !m.IsConfirming() {
		t.Fatalf("a key did something else:\n%s", view())
	}
	nowhere(t, m, home, "qhl1nsove")

	// Too short.
	m, _ = put(m, "esc", "n")
	m, _ = put(m, append(typed("abc12"), "enter")...)
	m, _ = put(m, append(typed("abc12"), "enter")...)
	if len(*sent) != 0 || !strings.Contains(view(), "at least 6 characters") {
		t.Errorf("sent %q:\n%s", *sent, view())
	}

	// Not the same twice.
	m, _ = put(m, "esc", "n")
	m, _ = put(m, append(typed("abcdef1"), "enter")...)
	m, _ = put(m, append(typed("abcdef2"), "enter")...)
	if len(*sent) != 0 || !strings.Contains(view(), "do not match") {
		t.Errorf("sent %q:\n%s", *sent, view())
	}
	nowhere(t, m, home, "abcdef")

	// esc empties the fields.
	m, _ = put(m, "esc")
	if m.IsConfirming() {
		t.Fatal("esc leaves the form open")
	}
	m, _ = put(m, "n")
	m, _ = put(m, "enter", "enter")
	if len(*sent) != 0 || strings.Contains(view(), "•") {
		t.Errorf("the fields kept something: sent %q\n%s", *sent, view())
	}

	// Twice the same is sent, once.
	m, _ = put(m, "esc", "n")
	m, _ = put(m, append(typed("secret-77"), "tab")...)
	m, _ = put(m, typed("secret-77")...)
	m, cmd := put(m, "enter")
	if m.IsConfirming() || cmd == nil {
		t.Fatalf("not sent:\n%s", view())
	}
	m, _ = put(m, "n") // while it is on its way
	if m.IsConfirming() {
		t.Error("a second form while the first is being sent")
	}
	m = drain(m, cmd)
	if len(*sent) != 1 || (*sent)[0] != "secret-77" || !strings.Contains(view(), "New password set. Other computers have to sign in again.") {
		t.Errorf("sent %q:\n%s", *sent, view())
	}
	nowhere(t, m, home, "secret-77")
}

// Offline there is no password.
func TestNoNewPasswordOffline(t *testing.T) {
	testhome.New(t)
	c, err := api.NewOfflineClient()
	if err != nil {
		t.Fatal(err)
	}
	m, _ := New(c).Update(tea.WindowSizeMsg{Width: 72, Height: 18})
	m, _ = put(m, "n")
	if m.IsConfirming() || strings.Contains(ansi.Strip(m.View()), "[n]") {
		t.Errorf("offline offers a new password:\n%s", m.View())
	}
}
