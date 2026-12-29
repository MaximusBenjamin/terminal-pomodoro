package settings

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/api"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/common"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/testhome"
)

func asksToDelete(cmd tea.Cmd) bool {
	if cmd == nil {
		return false
	}
	_, ok := cmd().(common.DeleteAccountMsg)
	return ok
}

// Only the whole address deletes, once.
func TestDeletePageTakesOnlyTheWholeAddress(t *testing.T) {
	m, _, _ := account(t, "eve.Smith@example.com")
	view := func() string { return ansi.Strip(m.View()) }
	m, _ = put(m, "x")
	if !m.IsConfirming() {
		t.Fatal("x opens no page")
	}
	for _, want := range []string{"Delete your account", "cannot be undone", "[ctrl+e]", "[esc] keep my account"} {
		if !strings.Contains(view(), want) {
			t.Errorf("no %q:\n%s", want, view())
		}
	}
	for _, wrong := range []string{"", "eve", "eve.smith@example.co", "eve.smith@example.comm", "bob@example.com"} {
		m, _ = put(m, "esc", "x")
		m, _ = put(m, typed(wrong)...)
		var cmd tea.Cmd
		m, cmd = put(m, "enter")
		say := "not the email address"
		if wrong == "" {
			say = "Type your email address"
		}
		if asksToDelete(cmd) || !strings.Contains(view(), say) {
			t.Errorf("%q:\n%s", wrong, view())
		}
	}
	m, _ = put(m, "esc")
	if m.IsConfirming() {
		t.Fatal("esc keeps the page")
	}
	// Capitals and spaces around it do not matter; e, q, h and o are letters.
	m, _ = put(m, "x")
	m, _ = put(m, typed("  eve.SMITH@Example.com ")...)
	m, cmd := put(m, "enter")
	if !asksToDelete(cmd) {
		t.Fatalf("not sent:\n%s", view())
	}
	for _, key := range []string{"enter", "esc", "x"} {
		var again tea.Cmd
		m, again = put(m, key)
		if again != nil || !m.IsConfirming() {
			t.Errorf("%q while it is being deleted:\n%s", key, view())
		}
	}
	m.DeleteFailed("Could not delete your account: no.")
	if !strings.Contains(view(), "Could not delete your account: no.") {
		t.Errorf("does not say why:\n%s", view())
	}
	if m, cmd = put(m, "enter"); !asksToDelete(cmd) {
		t.Errorf("no second try:\n%s", view())
	}
}

// ctrl+e exports, with the field empty or not; e is a letter. An export that
// fails is shown, and nothing is deleted while one is under way.
func TestDeletePageExport(t *testing.T) {
	m, _, home := account(t, "a@example.com")
	view := func() string { return ansi.Strip(m.View()) }
	m, _ = put(m, "x")
	m, cmd := put(m, "e")
	if m.exporting || !strings.Contains(view(), "› e") {
		t.Fatalf("e did not type:\n%s", view())
	}
	ctrlE := tea.KeyMsg{Type: tea.KeyCtrlE}
	m, cmd = m.Update(ctrlE)
	if !m.exporting || cmd == nil || !strings.Contains(view(), "Exporting") {
		t.Fatalf("no export:\n%s", view())
	}
	m, _ = put(m, "esc", "x")
	m, _ = put(m, typed("a@example.com")...)
	m, sent := put(m, "enter")
	if asksToDelete(sent) || !strings.Contains(view(), "Wait for the export") {
		t.Errorf("deletes during an export:\n%s", view())
	}
	// The server of this test has no account to read: the export fails.
	m = drain(m, cmd)
	if !strings.Contains(view(), "Not exported: ") {
		t.Errorf("the failure is not shown:\n%s", view())
	}
	if left, _ := filepath.Glob(filepath.Join(home, "tpom-export-*")); len(left) != 0 {
		t.Errorf("%v", left)
	}
	made := filepath.Join(home, "tpom-export-2026-12-29")
	m, _ = m.Update(exportedMsg{made: api.Exported{Path: made}})
	if !strings.Contains(strings.Join(strings.Fields(view()), ""), made) {
		t.Errorf("does not say where the files are:\n%s", view())
	}
	m, _ = m.Update(exportedMsg{err: errors.New("disk full")})
	if !strings.Contains(view(), "Not exported: disk full") {
		t.Errorf("%s", view())
	}
}

// Offline there is no account to delete.
func TestNoDeleteOffline(t *testing.T) {
	testhome.New(t)
	c, err := api.NewOfflineClient()
	if err != nil {
		t.Fatal(err)
	}
	m, _ := New(c).Update(tea.WindowSizeMsg{Width: 72, Height: 18})
	m, _ = put(m, "x")
	if m.IsConfirming() || strings.Contains(ansi.Strip(m.View()), "[x]") {
		t.Errorf("offline offers to delete:\n%s", m.View())
	}
}
