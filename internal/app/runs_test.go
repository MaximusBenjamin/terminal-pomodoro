package app

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/api"
)

// Like save_test.go these use only what the app and the api already offered,
// so they run on the old code too.

// liveServer is sessionServer with the account's live_state row. Its
// heartbeats and starts are reported age older than they are, which is what a
// window whose clock is that far ahead makes of them.
type liveServer struct {
	sessions *sessionServer
	mu       sync.Mutex
	row      map[string]interface{}
	age      time.Duration
}

func (s *liveServer) state() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	state, _ := s.row["state"].(string)
	return state
}

func (s *liveServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/rest/v1/live_state" {
		s.sessions.ServeHTTP(w, r)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if r.Method != "GET" {
		// The row filter is obeyed: a write meant for a terminal's row leaves a
		// phone's alone.
		if want := r.URL.Query().Get("source"); want != "" && want != "eq."+fmt.Sprint(s.row["source"]) {
			return
		}
		if s.row == nil {
			s.row = map[string]interface{}{}
		}
		_ = json.NewDecoder(r.Body).Decode(&s.row)
		return
	}
	if s.row == nil {
		w.WriteHeader(406)
		return
	}
	out := map[string]interface{}{}
	for k, v := range s.row {
		if at, ok := v.(string); ok && (k == "started_at" || k == "updated_at") {
			t, _ := time.Parse(time.RFC3339, at)
			v = t.Add(-s.age).Format(time.RFC3339)
		}
		out[k] = v
	}
	_ = json.NewEncoder(w).Encode(out)
}

func signedInLive(t *testing.T) *liveServer {
	t.Helper()
	s := &liveServer{sessions: signedIn(t)}
	auth, err := api.LoadAuth()
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(s)
	t.Cleanup(srv.Close)
	t.Setenv(api.EnvSupabaseURL, srv.URL)
	if err := api.SaveAuth(auth); err != nil {
		t.Fatal(err)
	}
	return s
}

const elsewhere = "A timer is already running in another tpom window."

// running reports whether the window's timer is counting.
func (a *testApp) running() bool { return strings.Contains(a.text(), "Maths running") }

// twoWindows are two windows on one home folder, signed in or in offline use.
func twoWindows(t *testing.T, offline bool) (a, b *testApp, s *liveServer) {
	t.Helper()
	s = signedInLive(t)
	if !offline {
		return open(t, nil), open(t, nil), s
	}
	var windows []*testApp
	for range 2 {
		c, err := api.NewOfflineClient()
		if err != nil {
			t.Fatal(err)
		}
		if len(windows) == 0 {
			if _, err := c.AddHabit("Maths", "#ff0000"); err != nil {
				t.Fatal(err)
			}
		}
		windows = append(windows, open(t, c))
	}
	return windows[0], windows[1], s
}

// B32: one timer runs on a computer at a time. A paused one does not block.
func TestB32OneRunningTimerPerComputer(t *testing.T) {
	for name, offline := range map[string]bool{"signed in": false, "offline use": true} {
		t.Run(name, func(t *testing.T) {
			a, b, s := twoWindows(t, offline)
			a.key(" ")
			a.wait(200 * time.Millisecond)
			b.key(" ")
			b.wait(200 * time.Millisecond)
			if b.running() || !strings.Contains(b.text(), elsewhere) {
				t.Errorf("B started while A runs:\n%s", b.text())
			}
			a.key(" ") // pause
			a.wait(200 * time.Millisecond)
			b.key(" ")
			b.wait(1300 * time.Millisecond)
			if !b.running() || strings.Contains(b.text(), elsewhere) {
				t.Fatalf("B cannot start while A is paused:\n%s", b.text())
			}
			a.key(" ") // resume
			a.wait(200 * time.Millisecond)
			if a.running() || !strings.Contains(a.text(), elsewhere) {
				t.Errorf("A resumed while B runs:\n%s", a.text())
			}
			a.key("s") // stop the paused run
			a.wait(300 * time.Millisecond)
			if !offline && s.state() != "running" {
				t.Errorf("stopping paused A left the live status %q, while B runs", s.state())
			}
			a.key("x")
			b.key("s")
			b.wait(300 * time.Millisecond)
			if !offline && s.state() != "idle" {
				t.Errorf("live status %q after B stopped", s.state())
			}
			a.key(" ")
			a.wait(200 * time.Millisecond)
			if !a.running() || strings.Contains(a.text(), elsewhere) {
				t.Errorf("A cannot start after B stopped:\n%s", a.text())
			}
		})
	}
}

// B32: two windows press space at the same moment, 50 times: never two running.
func TestB32SpaceAtTheSameMoment(t *testing.T) {
	a, b, _ := twoWindows(t, true)
	space := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(" ")}
	for i := range 50 {
		var wg sync.WaitGroup
		for _, w := range []*testApp{a, b} {
			wg.Add(1)
			go func() {
				defer wg.Done()
				w.m, _ = w.m.Update(space)
			}()
		}
		wg.Wait()
		if one, two := a.running(), b.running(); one == two {
			t.Fatalf("press %d: A running=%v, B running=%v, want exactly one", i, one, two)
		}
		for _, w := range []*testApp{a, b} {
			if w.running() {
				for _, k := range []string{"s", "x"} { // stop and discard
					w.m, _ = w.m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)})
				}
			}
		}
	}
}

// B30 and B31: a window is never offered a run another window has, however
// old its heartbeat looks: after sleep, or with a clock that is ahead.
func TestB30B31RunningElsewhereIsNeverOffered(t *testing.T) {
	for _, age := range []time.Duration{-2 * time.Minute, 2 * time.Minute, time.Hour} {
		s := signedInLive(t)
		a := open(t, nil)
		a.key(" ")
		for range 100 { // until A's start has arrived
			a.wait(100 * time.Millisecond)
			if s.state() == "running" {
				break
			}
		}
		if s.state() != "running" {
			t.Fatal("A's start never arrived")
		}
		// A has run for 3 minutes, and its last heartbeat was a moment ago.
		s.mu.Lock()
		s.row["started_at"] = time.Now().Add(-3 * time.Minute).UTC().Format(time.RFC3339)
		s.age = age
		s.mu.Unlock()
		b := open(t, nil)
		b.wait(4 * time.Second) // B reads the live status every 3 seconds
		if text := b.text(); strings.Contains(text, "was closed during this session") || strings.Contains(text, "save this session?") {
			t.Errorf("heartbeat %v old: B is offered A's running session:\n%s", age, text)
		}
		if s.state() != "running" {
			t.Errorf("heartbeat %v old: B made the live status %q", age, s.state())
		}
	}
}

// G3: after a recovery the closed run's live status is taken down, but not a
// phone's, and not once a timer runs on this computer again.
func TestG3LiveStatusAfterARecovery(t *testing.T) {
	for name, c := range map[string]struct{ source, want string }{
		"its own": {"terminal", "idle"}, "a phone's": {"ios", "running"},
	} {
		s := signedInLive(t)
		// The note of a window that is gone: nobody has its lock.
		dir, err := api.DataDir()
		if err != nil {
			t.Fatal(err)
		}
		dir = filepath.Join(dir, "runs", "user-a")
		note := `{"version":1,"elapsed":30,"state":"running","parts":[{"habit_id":1,"start":"2026-12-23T14:05:00Z"}]}`
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "1-0000.json"), []byte(note), 0600); err != nil {
			t.Fatal(err)
		}
		s.mu.Lock()
		s.row = map[string]interface{}{"state": "running", "source": c.source}
		s.mu.Unlock()
		open(t, nil).wait(time.Second)
		if got := s.state(); got != c.want {
			t.Errorf("%s: live status %q, want %q", name, got, c.want)
		}
	}
}
