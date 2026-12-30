package app

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/api"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/common"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/testhome"
)

// Nothing is deleted while a timer runs, here or in another window, and the
// lock of the running timer is held while the account is deleted.
func TestDeleteAccountFromSettings(t *testing.T) {
	var deletes atomic.Int32
	var status atomic.Int32
	status.Store(204)
	var free func() bool // whether another window could start its timer now
	var startable atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/rest/v1/rpc/delete_my_account" {
			deletes.Add(1)
			startable.Store(free())
			w.WriteHeader(int(status.Load()))
			return
		}
		if r.URL.Path == "/rest/v1/user_settings" {
			w.Write([]byte(`{"display_name":"Ann","timezone":"UTC","daily_goal_minutes":240,"setup_done":true}`))
			return
		}
		if r.URL.Path == "/auth/v1/token" { // the sign-in cannot be renewed
			w.WriteHeader(400)
			return
		}
		w.Write([]byte(`[]`))
	}))
	t.Cleanup(srv.Close)
	testhome.New(t)
	t.Setenv(api.EnvSupabaseURL, srv.URL)
	t.Setenv(api.EnvSupabaseAnonKey, "made-up-key")
	if err := api.SaveAuth(api.AuthToken{AccessToken: "x.eyJzdWIiOiJ1c2VyLWEifQ.x", RefreshToken: "spent", Email: "a@example.com"}); err != nil {
		t.Fatal(err)
	}
	c, err := api.NewClient()
	if err != nil {
		t.Fatal(err)
	}
	free = func() bool {
		unlock, ok := c.LockRunning()
		if ok {
			unlock()
		}
		return ok
	}

	// ask types the address and enter, and carries out what follows until the
	// app quits or has nothing more to do.
	var quits bool
	ask := func(m tea.Model) tea.Model {
		am := m.(Model)
		am.setTab(common.SettingsTab)
		m = keys(am, "x")
		for _, r := range "a@example.com" {
			m = keys(m, string(r))
		}
		m, cmd := send(m, "enter")
		for cmd != nil {
			msg := cmd()
			if _, ok := msg.(tea.QuitMsg); ok {
				quits = true
				break
			}
			m, cmd = m.Update(msg)
		}
		return m
	}
	refused := func(name string, m tea.Model) {
		t.Helper()
		am := m.(Model)
		if view := ansi.Strip(am.View()); deletes.Load() != 0 || am.Deleted() || !strings.Contains(view, "Stop the timer first.") {
			t.Errorf("%s: %d deletes:\n%s", name, deletes.Load(), view)
		}
	}
	fresh := func() tea.Model {
		m, _ := sized(New(c), 80, 24).Update(common.HabitsLoadedMsg{Habits: []common.Habit{{ID: 1, Name: "Maths"}}})
		return m
	}

	m := keys(fresh(), " ")
	am := m.(Model)
	if !am.timer.IsActive() {
		t.Fatal("the timer did not start")
	}
	m = ask(m)
	refused("running", m)
	m = keys(m, "esc")
	am = m.(Model)
	am.setTab(common.TimerTab)
	m = keys(am, " ") // pause
	refused("paused", ask(m))
	closed := m.(Model)
	closed.Close()

	other, err := api.NewClient()
	if err != nil {
		t.Fatal(err)
	}
	unlock, ok := other.LockRunning()
	if !ok {
		t.Fatal("no lock")
	}
	refused("another window", ask(fresh()))
	unlock()

	status.Store(403)
	m = ask(fresh())
	am = m.(Model)
	if view := ansi.Strip(am.View()); deletes.Load() != 1 || am.Deleted() || quits || !strings.Contains(view, "Could not delete your account") {
		t.Errorf("refused by the server:\n%s", view)
	}
	if startable.Load() || !free() {
		t.Errorf("another window could start a timer during the delete: %v; after it: %v", startable.Load(), free())
	}
	status.Store(503)
	m = ask(keys(m, "esc"))
	am = m.(Model)
	if view := ansi.Strip(am.View()); am.Deleted() || !strings.Contains(strings.Join(strings.Fields(view), " "), "does not know whether your account was deleted") {
		t.Errorf("no answer:\n%s", view)
	}

	// A sign-in that cannot be renewed: perhaps because the account is gone.
	status.Store(401)
	m = ask(keys(m, "esc"))
	am = m.(Model)
	if view := strings.Join(strings.Fields(ansi.Strip(am.View())), " "); am.Deleted() || strings.Contains(view, "Could not delete") || !strings.Contains(view, "cannot tell whether your account") {
		t.Errorf("sign-in over:\n%s", am.View())
	}

	status.Store(204)
	m = ask(keys(m, "esc"))
	am = m.(Model)
	if !am.Deleted() || !quits || startable.Load() {
		t.Errorf("deleted %v, quits %v, startable %v", am.Deleted(), quits, startable.Load())
	}
	am.Close()
	if !free() {
		t.Error("Close keeps the lock")
	}
}
