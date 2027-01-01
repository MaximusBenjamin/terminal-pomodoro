package app

import (
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/api"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/testhome"
)

// These tests drive the whole app against a made-up server, using only what
// the app and the api already offered before sessions were kept first: they
// run on the old code too.

type sessionServer struct {
	mu      sync.Mutex
	mode    string // ok, down, hang, refuse, nosessions (only they fail)
	behind  time.Duration
	stored  []map[string]interface{}
	release chan struct{}
}

func (s *sessionServer) set(mode string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.mode = mode
}

func (s *sessionServer) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.stored)
}

func (s *sessionServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	mode := s.mode
	s.mu.Unlock()
	now := time.Now().Add(-s.behind)
	w.Header().Set("Date", now.UTC().Format(http.TimeFormat))
	sessions := r.URL.Path == "/rest/v1/sessions"
	switch {
	case mode == "hang" && (sessions || strings.HasSuffix(r.URL.Path, "live_state")):
		select {
		case <-s.release:
		case <-r.Context().Done():
		}
	case mode == "down", mode == "nosessions" && sessions:
		w.WriteHeader(502)
	case r.URL.Path == "/rest/v1/habits":
		w.Write([]byte(`[{"id":1,"name":"Maths","color":"#ff0000"}]`))
	case sessions && r.Method == "GET":
		s.mu.Lock()
		defer s.mu.Unlock()
		asked := r.URL.Query()["start_time"] // gte.…, lte.…, when a session is to be saved
		if len(asked) != 2 {
			w.Header().Set("Content-Range", "*/0")
			w.Write([]byte("[]"))
			return
		}
		from, _ := time.Parse(time.RFC3339, strings.TrimPrefix(asked[0], "gte."))
		to, _ := time.Parse(time.RFC3339, strings.TrimPrefix(asked[1], "lte."))
		found := []map[string]interface{}{}
		for _, row := range s.stored {
			if at, _ := time.Parse(time.RFC3339, row["start_time"].(string)); !at.Before(from) && !at.After(to) {
				joined := map[string]interface{}{"habits": map[string]string{"name": "Maths"}}
				for k, v := range row {
					joined[k] = v
				}
				found = append(found, joined)
			}
		}
		json.NewEncoder(w).Encode(found)
	case sessions && r.Method == "POST":
		body, _ := io.ReadAll(r.Body)
		var rows []map[string]interface{} // one session, or the offline hours
		if json.Unmarshal(body, &rows) != nil {
			var row map[string]interface{}
			_ = json.Unmarshal(body, &row)
			rows = append(rows, row)
		}
		for _, row := range rows {
			start, _ := time.Parse(time.RFC3339, row["start_time"].(string))
			actual, _ := row["actual_seconds"].(float64)
			reason := ""
			if mode == "refuse" {
				reason = "test"
			} else if start.Add(time.Duration(actual) * time.Second).After(now.Add(5 * time.Minute)) {
				reason = "session ends in the future"
			}
			if reason != "" {
				w.WriteHeader(400)
				json.NewEncoder(w).Encode(map[string]string{"message": reason})
				return
			}
		}
		s.mu.Lock()
		s.stored = append(s.stored, rows...)
		s.mu.Unlock()
		w.WriteHeader(201)
	default:
		w.Write([]byte(`[]`))
	}
}

// signedIn sets up an empty home signed in to a made-up server.
func signedIn(t *testing.T) *sessionServer {
	t.Helper()
	s := &sessionServer{mode: "ok", release: make(chan struct{})}
	srv := httptest.NewServer(s)
	t.Cleanup(srv.Close)
	t.Cleanup(func() { close(s.release) })
	testhome.New(t)
	t.Setenv(api.EnvSupabaseURL, srv.URL)
	t.Setenv(api.EnvSupabaseAnonKey, "test-key")
	token := "x." + base64.RawURLEncoding.EncodeToString([]byte(`{"sub":"user-a"}`)) + ".x"
	if err := api.SaveAuth(api.AuthToken{AccessToken: token, Email: "a@example.com"}); err != nil {
		t.Fatal(err)
	}
	return s
}

// open starts tpom: a new window on the same home folder.
func open(t *testing.T, c *api.Client) *testApp {
	t.Helper()
	if c == nil {
		var err error
		if c, err = api.NewClient(); err != nil {
			t.Fatal(err)
		}
	}
	a := &testApp{msgs: make(chan tea.Msg, 1000), m: New(c)}
	t.Cleanup(func() { m := a.m.(Model); m.Close() })
	a.send(tea.WindowSizeMsg{Width: 120, Height: 45})
	a.exec(a.m.(Model).Init())
	a.wait(300 * time.Millisecond)
	return a
}

// text is the screen as one line, so that wrapped messages can be searched.
func (a *testApp) text() string {
	return strings.Join(strings.Fields(strings.NewReplacer("│", " ").Replace(ansi.Strip(a.m.View()))), " ")
}

// stop runs the timer for about a second and stops it, at the save question.
func (a *testApp) stop() {
	a.key(" ")
	a.wait(1300 * time.Millisecond)
	a.key("s")
}

// yes presses y and returns how long the key took.
func (a *testApp) yes() time.Duration {
	began := time.Now()
	a.key("y")
	took := time.Since(began)
	a.wait(400 * time.Millisecond)
	return took
}

func pendingFile(t *testing.T, name string) string {
	t.Helper()
	dir, err := api.DataDir()
	if err != nil {
		t.Fatal(err)
	}
	return filepath.Join(dir, name+"_user-a.json")
}

func rowsIn(t *testing.T, path string) int {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		return 0
	}
	var rows []json.RawMessage
	if err := json.Unmarshal(data, &rows); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	return len(rows)
}

// B24: with a server that never answers, y returns at once, the session is
// already on this computer, and it arrives once when the server answers again.
func TestB24SavingNeverWaits(t *testing.T) {
	s := signedIn(t)
	a := open(t, nil)
	a.stop()
	s.set("hang")
	if took := a.yes(); took > 200*time.Millisecond {
		t.Errorf("y took %v", took)
	}
	if n := rowsIn(t, pendingFile(t, "pending_sessions")); n != 1 {
		t.Errorf("%d sessions in the pending file right after y, want 1", n)
	}
	began := time.Now()
	a.key("j")
	if took := time.Since(began); took > 200*time.Millisecond {
		t.Errorf("the next key took %v", took)
	}
	s.set("ok") // the hanging request gives up after 15 s
	a.wait(16 * time.Second)
	a.send(statsPollMsg{})
	a.wait(time.Second)
	if n := s.count(); n != 1 || rowsIn(t, pendingFile(t, "pending_sessions")) != 0 {
		t.Errorf("%d sessions on the server, want 1", n)
	}
}

// B25: a refused session is named under the tab, kept, and tried again at the
// next start.
func TestB25RefusedSessionIsShownAndKept(t *testing.T) {
	s := signedIn(t)
	a := open(t, nil)
	a.stop()
	s.set("down")
	a.yes()
	s.set("refuse")
	a.send(statsPollMsg{})
	a.wait(time.Second)
	want := "The server refused a session ("
	if text := a.text(); !strings.Contains(text, want) || !strings.Contains(text, "<0.1h): test. It is kept on this computer and tried again at the next start.") {
		t.Errorf("no message naming the reason:\n%s", text)
	}
	if n := rowsIn(t, pendingFile(t, "refused_sessions")); n != 1 {
		t.Errorf("%d sessions in the refused file, want 1", n)
	}
	s.set("ok")
	open(t, nil).wait(time.Second)
	if n := s.count(); n != 1 {
		t.Errorf("%d sessions on the server after the next start, want 1", n)
	}
	if n := rowsIn(t, pendingFile(t, "refused_sessions")); n != 0 {
		t.Errorf("%d sessions still refused", n)
	}
}

// B26: a computer 10 minutes ahead saves, ending at the server's time.
func TestB26FastComputerClockSaves(t *testing.T) {
	s := signedIn(t)
	s.behind = 10 * time.Minute
	a := open(t, nil)
	a.stop()
	a.yes()
	a.wait(500 * time.Millisecond)
	if n := s.count(); n != 1 {
		t.Fatalf("%d sessions on the server, want 1:\n%s", n, a.text())
	}
	start, _ := time.Parse(time.RFC3339, s.stored[0]["start_time"].(string))
	end := start.Add(time.Duration(s.stored[0]["actual_seconds"].(float64)) * time.Second)
	if off := end.Sub(time.Now().Add(-s.behind)); off.Abs() > 5*time.Second {
		t.Errorf("it ends %v away from the server's time", off)
	}
}

// B42b: the app names a damaged pending file that was set aside.
func TestB42DamagedPendingFileIsNamed(t *testing.T) {
	signedIn(t)
	path := pendingFile(t, "pending_sessions")
	if err := os.WriteFile(path, []byte(`[{"habit_id":1,`), 0600); err != nil {
		t.Fatal(err)
	}
	a := open(t, nil)
	a.wait(time.Second)
	aside, _ := filepath.Glob(strings.TrimSuffix(path, ".json") + ".damaged-*.json")
	if len(aside) != 1 {
		t.Fatalf("set aside: %v", aside)
	}
	screen := strings.Join(strings.Fields(strings.NewReplacer("│", "", " ", "", "\n", "").Replace(ansi.Strip(a.m.View()))), "")
	want := strings.ReplaceAll("A damaged file with unsent sessions was set aside: "+aside[0], " ", "")
	if !strings.Contains(screen, want) {
		t.Errorf("not named:\n%s", a.text())
	}
}

// B42d: two windows save the same subject with the same start second: it is the
// same time, so one session arrives, with a message. One timer runs at a time,
// so the first pauses for the other.
func TestB42TwoWindowsSameStartSecond(t *testing.T) {
	s := signedIn(t)
	a, b := open(t, nil), open(t, nil)
	time.Sleep(time.Until(time.Now().Truncate(time.Second).Add(time.Second + 20*time.Millisecond)))
	a.key(" ")
	a.key(" ")
	b.key(" ")
	b.wait(3300 * time.Millisecond) // long enough to overlap a second later, as queued
	b.key(" ")
	a.key(" ")
	a.wait(3300 * time.Millisecond)
	s.set("down")
	for _, w := range []*testApp{a, b} {
		w.key("s")
		w.yes()
	}
	s.set("ok")
	for _, w := range []*testApp{a, b} {
		w.send(statsPollMsg{})
		w.wait(time.Second)
	}
	if text := b.text(); s.count() != 1 || !strings.Contains(text, "was not saved: Maths ") {
		t.Errorf("%d sessions on the server, want 1 and a message:\n%s", s.count(), text)
	}
}

// B42a: another window moved the offline hours to the account while this one
// was open in offline use: it still saves, and the next move brings the
// session to the account once, on the same subject.
func TestB42SaveAfterAnotherWindowMovedTheHours(t *testing.T) {
	s := signedIn(t)
	off, err := api.NewOfflineClient()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := off.AddHabit("Maths", "#ff0000"); err != nil {
		t.Fatal(err)
	}
	a := open(t, off)
	account, err := api.NewClient()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := account.UploadOffline(); err != nil {
		t.Fatal(err)
	}
	a.stop()
	a.yes()
	if text := a.text(); strings.Contains(text, "Could not save") {
		t.Fatalf("not kept:\n%s", text)
	}
	sum, err := account.UploadOffline()
	if err != nil || sum.Sessions != 1 || s.count() != 1 {
		t.Errorf("the next move: %+v, %v, %d on the server", sum, err, s.count())
	}
}

// G3: offline use saves, and shows no offline text: there is nothing to send.
func TestG3OfflineUseSaves(t *testing.T) {
	s := signedIn(t)
	off, err := api.NewOfflineClient()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := off.AddHabit("Maths", "#ff0000"); err != nil {
		t.Fatal(err)
	}
	a := open(t, off)
	a.stop()
	a.yes()
	all, err := off.AllSessionsWithHabits()
	if err != nil || len(all) != 1 || all[0].HabitName != "Maths" || s.count() != 0 {
		t.Errorf("%v %+v, %d sent", err, all, s.count())
	}
	if text := a.text(); strings.Contains(text, "Offline:") {
		t.Errorf("offline use says it is offline:\n%s", text)
	}
}

// G5.1 and G5.2: the pending file is the one 0.9.1 reads and writes. A row it
// queued is sent once, and a row kept here holds only the columns it posts.
func TestG5PendingFileKeepsItsFormat(t *testing.T) {
	s := signedIn(t)
	old := `[{"actual_seconds":600,"completed":false,"habit_id":1,"overtime_seconds":0,"planned_minutes":25,"start_time":"2026-12-20T10:00:00+01:00"}]`
	path := pendingFile(t, "pending_sessions")
	if err := os.WriteFile(path, []byte(old), 0600); err != nil {
		t.Fatal(err)
	}
	s.set("nosessions")
	a := open(t, nil)
	a.stop()
	a.yes()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var rows []map[string]interface{}
	if err := json.Unmarshal(data, &rows); err != nil || len(rows) != 2 {
		t.Fatalf("%v: %s", err, data)
	}
	for _, row := range rows {
		for k := range row {
			if !strings.Contains(old, `"`+k+`"`) {
				t.Errorf("a row has a column 0.9.1 does not know: %q", k)
			}
		}
	}
	s.set("ok")
	a.send(statsPollMsg{})
	a.wait(time.Second)
	if n := s.count(); n != 2 || rowsIn(t, path) != 0 {
		t.Errorf("%d on the server, want 2", n)
	}
}
