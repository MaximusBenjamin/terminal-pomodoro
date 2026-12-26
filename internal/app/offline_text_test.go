package app

import (
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/api"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/common"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/testhome"
)

// testApp is the app signed in to a made-up server, driven as Bubble Tea would
// drive it.
type testApp struct {
	m     tea.Model
	msgs  chan tea.Msg
	down  atomic.Bool  // the server answers 502
	board atomic.Int32 // reads of the board
	reads atomic.Int32 // reads of sessions
}

func newTestApp(t *testing.T) *testApp {
	t.Helper()
	a := &testApp{msgs: make(chan tea.Msg, 100)}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case a.down.Load():
			w.WriteHeader(http.StatusBadGateway)
		case r.URL.Path == "/rest/v1/habits":
			w.Write([]byte(`[{"id":1,"name":"Maths","color":"#ff0000"}]`))
		case r.Method == "GET":
			if r.URL.Path == "/rest/v1/sessions" {
				a.reads.Add(1)
				w.Header().Set("Content-Range", "*/0")
			}
			w.Write([]byte(`[]`))
		case r.Method == "POST" && r.URL.Path == "/rest/v1/sessions":
			w.WriteHeader(http.StatusCreated)
		default:
			if strings.Contains(r.URL.Path, "board") {
				a.board.Add(1)
			}
			w.Write([]byte(`[]`))
		}
	}))
	t.Cleanup(srv.Close)
	testhome.New(t)
	t.Setenv(api.EnvSupabaseURL, srv.URL)
	t.Setenv(api.EnvSupabaseAnonKey, "test-key")
	token := "x." + base64.RawURLEncoding.EncodeToString([]byte(`{"sub":"user-a"}`)) + ".x"
	if err := api.SaveAuth(api.AuthToken{AccessToken: token, Email: "a@example.com"}); err != nil {
		t.Fatal(err)
	}
	c, err := api.NewClient()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.ListHabits(); err != nil { // used once: the subject is known
		t.Fatal(err)
	}
	a.m = New(c)
	t.Cleanup(func() { m := a.m.(Model); m.Close() })
	a.send(tea.WindowSizeMsg{Width: 120, Height: 40})
	return a
}

func (a *testApp) exec(cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	go func() {
		switch msg := cmd().(type) {
		case nil:
		case tea.BatchMsg:
			for _, c := range msg {
				a.exec(c)
			}
		default:
			a.msgs <- msg
		}
	}()
}

func (a *testApp) send(msg tea.Msg) {
	var cmd tea.Cmd
	a.m, cmd = a.m.Update(msg)
	a.exec(cmd)
}

func (a *testApp) key(k string) { a.send(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)}) }

func (a *testApp) wait(d time.Duration) {
	deadline := time.After(d)
	for {
		select {
		case msg := <-a.msgs:
			a.send(msg)
		case <-deadline:
			return
		}
	}
}

// saveOffline runs a second of a session and saves it with the server down.
func (a *testApp) saveOffline(t *testing.T) {
	t.Helper()
	a.key(" ")
	a.wait(1300 * time.Millisecond)
	a.down.Store(true)
	a.key("s")
	a.key("y")
	a.wait(200 * time.Millisecond)
	if !strings.Contains(a.m.View(), "Offline:") {
		t.Fatalf("no offline text after saving without a server:\n%s", a.m.View())
	}
}

// B14: the offline text goes once the kept session has been sent, by the
// 30-second poll of this window.
func TestB14OfflineTextGoesWhenSent(t *testing.T) {
	a := newTestApp(t)
	a.saveOffline(t)

	a.send(statsPollMsg{}) // still no server
	a.wait(500 * time.Millisecond)
	if !strings.Contains(a.m.View(), "Offline:") {
		t.Fatalf("the offline text went while the session still waits:\n%s", a.m.View())
	}

	a.down.Store(false)
	a.send(statsPollMsg{})
	a.wait(500 * time.Millisecond)
	if strings.Contains(a.m.View(), "Offline:") {
		t.Errorf("sent, but the offline text stays:\n%s", a.m.View())
	}
}

// B14: and when another window sent it.
func TestB14OfflineTextGoesWhenAnotherWindowSentIt(t *testing.T) {
	a := newTestApp(t)
	a.saveOffline(t)
	dir, err := api.DataDir()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dir, "pending_sessions_user-a.json")); err != nil {
		t.Fatal(err)
	}
	a.down.Store(false)
	a.send(statsPollMsg{})
	a.wait(500 * time.Millisecond)
	if strings.Contains(a.m.View(), "Offline:") {
		t.Errorf("nothing waits, but the offline text stays:\n%s", a.m.View())
	}
}

// B14: Stats, Log and Board are read again when something was sent, and only
// then.
func TestB14TabsAreReadAgainOnlyWhenSomethingWasSent(t *testing.T) {
	a := newTestApp(t)
	a.send(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("l")}) // Todo
	a.wait(500 * time.Millisecond)
	for _, c := range []struct {
		msg  common.PendingMsg
		want bool
	}{{common.PendingMsg{Left: 2}, false}, {common.PendingMsg{}, false}, {common.PendingMsg{Sent: 1, Left: 1}, true}} {
		reads, board := a.reads.Load(), a.board.Load()
		a.send(c.msg)
		a.wait(500 * time.Millisecond)
		// Stats and the Log each read the sessions.
		if more := a.reads.Load() - reads; (more >= 2) != c.want || (more > 0) != c.want {
			t.Errorf("%+v: %d reads of sessions", c.msg, more)
		}
		if more := a.board.Load() - board; (more > 0) != c.want {
			t.Errorf("%+v: %d reads of the board", c.msg, more)
		}
	}
}

// B14 in the Log: the offline line there goes once nothing waits any more.
func TestB14OfflineLineInTheLogGoesWhenSent(t *testing.T) {
	a := newTestApp(t)
	for range 5 { // to the Log
		a.key("l")
	}
	a.wait(500 * time.Millisecond)
	a.down.Store(true)
	a.key("a")
	a.key("1m maths")
	a.send(tea.KeyMsg{Type: tea.KeyEnter})
	a.wait(500 * time.Millisecond)
	if !strings.Contains(a.m.View(), "Offline:") {
		t.Fatalf("no offline line:\n%s", a.m.View())
	}
	a.down.Store(false)
	a.send(statsPollMsg{})
	a.wait(500 * time.Millisecond)
	if strings.Contains(a.m.View(), "Offline:") {
		t.Errorf("sent, but the line stays:\n%s", a.m.View())
	}
}
