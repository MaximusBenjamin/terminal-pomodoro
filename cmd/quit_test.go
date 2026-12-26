package cmd

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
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

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/api"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/app"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/testhome"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/timer"
)

// quitting is an account on a made-up server, and what tpom prints on the way
// out.
func quitting(t *testing.T, handler http.HandlerFunc) (*api.Client, *strings.Builder) {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	testhome.New(t)
	t.Setenv(api.EnvSupabaseURL, srv.URL)
	t.Setenv(api.EnvSupabaseAnonKey, "test-key")
	token := "x." + base64.RawURLEncoding.EncodeToString([]byte(`{"sub":"user-a"}`)) + ".x"
	if err := api.SaveAuth(api.AuthToken{AccessToken: token}); err != nil {
		t.Fatal(err)
	}
	c, err := api.NewClient()
	if err != nil {
		t.Fatal(err)
	}
	return c, &strings.Builder{}
}

func anHour() []api.NewSession {
	return []api.NewSession{{HabitID: 1, PlannedMinutes: 60, ActualSeconds: 4320, Start: time.Now().Add(-72 * time.Minute)}}
}

// B24: quitting says what it does, and whether the session is in the account.
func TestB24QuitSaysWhereTheSessionIs(t *testing.T) {
	for _, c := range []struct {
		status int
		body   string
		want   string
	}{
		{201, ``, "Saved your session (1.2h).\n"},
		{502, ``, "Your session (1.2h) is kept on this computer. It goes to your account when tpom next has internet.\n"},
		{400, `{"message":"test"}`, ", 1h 12m): test. It is kept on this computer and tried again at the next start.\n"},
	} {
		var mu sync.Mutex
		var cleared bool
		client, out := quitting(t, func(w http.ResponseWriter, r *http.Request) {
			if strings.HasSuffix(r.URL.Path, "live_state") {
				mu.Lock()
				cleared = true
				mu.Unlock()
				return
			}
			if r.Method == "GET" {
				w.Write([]byte("[]"))
				return
			}
			w.WriteHeader(c.status)
			w.Write([]byte(c.body))
		})
		finishRun(client, &app.Model{}, anHour(), true, out, out)
		mu.Lock()
		got := cleared
		mu.Unlock()
		if !strings.HasPrefix(out.String(), "Saving your session…\n") || !strings.HasSuffix(out.String(), c.want) || !got {
			t.Errorf("%d: cleared=%v, printed %q", c.status, got, out.String())
		}
	}
}

// B49: quitting says what was not saved, in place of "Saved your session".
func TestB49QuitPrintsTheCut(t *testing.T) {
	mine := anHour() // 1h 12m
	start := mine[0].Start.Truncate(time.Second)
	for _, c := range []struct {
		name          string
		before, until time.Duration // the session saved before, from the start of mine
		want          string
	}{
		{"part of it", -30 * time.Minute, 20 * time.Minute, ": 52m saved. The other 20m overlap Art "},
		{"all of it", -5 * time.Minute, 80 * time.Minute, " was not saved: Art "},
	} {
		posted := 0
		client, out := quitting(t, func(w http.ResponseWriter, r *http.Request) {
			switch {
			case r.URL.Path == "/rest/v1/habits":
				w.Write([]byte(`[{"id":1,"name":"Maths","color":"#ff0000"}]`))
			case r.URL.Path == "/rest/v1/sessions" && r.Method == "GET":
				fmt.Fprintf(w, `[{"id":9,"habit_id":2,"actual_seconds":%d,"start_time":%q,"habits":{"name":"Art"}}]`,
					int((c.until - c.before).Seconds()), start.Add(c.before).UTC().Format(time.RFC3339))
			case r.Method == "POST":
				posted++
				w.WriteHeader(201)
			}
		})
		finishRun(client, &app.Model{}, []api.NewSession{{HabitID: 1, ActualSeconds: 4320, Start: start}}, false, out, out)
		if got := out.String(); !strings.HasPrefix(got, "Saving your session…\nMaths ") || !strings.Contains(got, c.want) ||
			!strings.HasSuffix(got, ". To change that, edit the Log.\n") || strings.Contains(got, "Saved your session") {
			t.Errorf("%s: printed %q", c.name, got)
		}
		if want := map[string]int{"part of it": 1, "all of it": 0}[c.name]; posted != want {
			t.Errorf("%s: %d sessions posted, want %d", c.name, posted, want)
		}
	}
}

// B33: a run split in two is only said to be saved when both sessions are.
func TestB33QuitWithOnePartStillWaiting(t *testing.T) {
	client, out := quitting(t, func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if strings.Contains(string(body), `"habit_id":2`) {
			w.WriteHeader(502)
		} else if r.Method == "POST" {
			w.WriteHeader(201)
		} else {
			w.Write([]byte("[]"))
		}
	})
	two := append(anHour(), api.NewSession{HabitID: 2, ActualSeconds: 600, Start: time.Now().Add(-90 * time.Minute)})
	finishRun(client, &app.Model{}, two, false, out, out)
	want := "Saving your session…\nYour session (1.4h) is kept on this computer. It goes to your account when tpom next has internet.\n"
	if out.String() != want {
		t.Errorf("printed %q", out.String())
	}
}

// B35: quitting takes its turn behind a write that is still on its way. Nothing
// arrives after it, as tpom is gone by then, and the live status ends idle.
func TestB35QuitWaitsItsTurn(t *testing.T) {
	for name, keys := range map[string]string{"while running": " ", "just after stop": " sx"} {
		var mu sync.Mutex
		var got []string
		client, out := quitting(t, func(w http.ResponseWriter, r *http.Request) {
			switch {
			case strings.HasSuffix(r.URL.Path, "live_state") && r.Method != "GET":
				var row struct{ State string }
				_ = json.NewDecoder(r.Body).Decode(&row)
				if row.State == "running" {
					time.Sleep(500 * time.Millisecond)
				}
				mu.Lock()
				got = append(got, row.State)
				mu.Unlock()
			case strings.HasSuffix(r.URL.Path, "habits"):
				w.Write([]byte(`[{"id":1,"name":"Maths"}]`))
			default:
				w.Write([]byte("[]"))
			}
		})
		if _, err := client.ListHabits(); err != nil { // used once: the subjects are known
			t.Fatal(err)
		}
		var m tea.Model = app.New(client)
		for i, key := range keys {
			next, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{key}})
			m = next
			if i == 0 {
				for _, c := range cmd().(tea.BatchMsg) {
					go c() // the start, on its way
				}
				time.Sleep(100 * time.Millisecond)
			} // the later commands never run: tpom quits first
		}
		am := m.(app.Model)
		leave := am.LeaveLive()
		finishRun(leaving{client, leave}, &am, nil, leave != nil, out, out)
		mu.Lock()
		before := strings.Join(got, " ")
		mu.Unlock()
		time.Sleep(700 * time.Millisecond)
		mu.Lock()
		if after := strings.Join(got, " "); before != "running idle" || after != before {
			t.Errorf("%s: arrived %q by the time tpom is gone, %q in all", name, before, after)
		}
		mu.Unlock()
	}
}

// B24: a server that never answers holds quitting back for at most 5 seconds,
// and the session is on disk before anything is sent.
func TestB24QuitWaitsAtMostFiveSeconds(t *testing.T) {
	release := make(chan struct{})
	var pending string
	first := make(chan []byte, 1) // the pending file at the first request
	client, out := quitting(t, func(w http.ResponseWriter, r *http.Request) {
		data, _ := os.ReadFile(pending)
		select {
		case first <- data:
		default:
		}
		<-release
	})
	t.Cleanup(func() { close(release) }) // runs before the server closes
	dir, err := api.DataDir()
	if err != nil {
		t.Fatal(err)
	}
	pending = filepath.Join(dir, "pending_sessions_user-a.json")
	began := time.Now()
	finishRun(client, &app.Model{}, anHour(), true, out, out)
	if took := time.Since(began); took > 6*time.Second {
		t.Errorf("quitting took %v", took)
	}
	var atFirstRequest []byte
	select {
	case atFirstRequest = <-first:
	default:
	}
	var rows []map[string]interface{}
	if err := json.Unmarshal(atFirstRequest, &rows); err != nil || len(rows) != 1 {
		t.Errorf("at the first request the pending file held %q", atFirstRequest)
	}
	if !strings.Contains(out.String(), "is kept on this computer") {
		t.Errorf("printed %q", out.String())
	}
}

// B42c: signed in with a damaged offline.json, tpom says so and leaves it.
func TestB42DamagedOfflineFileWhileSignedIn(t *testing.T) {
	client, _ := quitting(t, func(w http.ResponseWriter, r *http.Request) {})
	dir, err := api.DataDir()
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "offline.json")
	if err := os.WriteFile(path, []byte(`{"habits":[`), 0600); err != nil {
		t.Fatal(err)
	}
	_, err = moveOfflineData(client)
	text, ok := offlineUnread(err)
	if !ok || text != "Your offline hours could not be read: "+path+". The file was not changed." {
		t.Errorf("%v %q (from %v)", ok, text, err)
	}
	if got, _ := os.ReadFile(path); string(got) != `{"habits":[` {
		t.Errorf("the file became %q", got)
	}
	if _, ok := offlineUnread(errors.New("no network")); ok {
		t.Error("another error is called a damaged file")
	}
}

func sideBySide(cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	go func() {
		if batch, ok := cmd().(tea.BatchMsg); ok {
			for _, c := range batch {
				sideBySide(c)
			}
		}
	}()
}

// B35: quitting while the last write is being sent and nothing else waits: it
// has arrived when tpom is gone. And a switch of subject is written.
func TestB35QuitWaitsForTheWriteBeingSent(t *testing.T) {
	var mu sync.Mutex
	var got []string
	sending := make(chan struct{}, 1)
	client, out := quitting(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "live_state") && r.Method != "GET":
			var row struct {
				State string
				Habit int `json:"habit_id"`
			}
			_ = json.NewDecoder(r.Body).Decode(&row)
			if row.State == "idle" {
				sending <- struct{}{}
				time.Sleep(500 * time.Millisecond)
			}
			if row.State == "" && row.Habit == 2 {
				row.State = "switch"
			}
			mu.Lock()
			got = append(got, row.State)
			mu.Unlock()
		case strings.HasSuffix(r.URL.Path, "habits"):
			w.Write([]byte(`[{"id":1,"name":"Maths"},{"id":2,"name":"Art"}]`))
		default:
			w.Write([]byte("[]"))
		}
	})
	if _, err := client.ListHabits(); err != nil { // used once: the subjects are known
		t.Fatal(err)
	}
	var m tea.Model = app.New(client)
	for _, key := range " jsx" {
		next, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{key}})
		m = next
		sideBySide(cmd)
		time.Sleep(50 * time.Millisecond)
	}
	<-sending
	am := m.(app.Model)
	leave := am.LeaveLive()
	finishRun(leaving{client, leave}, &am, nil, leave != nil, out, out)
	mu.Lock()
	defer mu.Unlock()
	if s := strings.Join(got, " "); s != "running switch idle" {
		t.Errorf("arrived %q by the time tpom is gone", s)
	}
}

// B60: quitting lets go of the running timer's lock, but only after its live
// status is taken down: another window's timer could be wiped otherwise.
func TestB60QuitFreesTheTimerLast(t *testing.T) {
	clearing, answer := make(chan bool, 1), make(chan bool)
	client, out := quitting(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "live_state") && r.Method != "GET" {
			select {
			case clearing <- true:
			default:
			}
			<-answer
		}
		w.Write([]byte(`[{"id":1,"name":"Maths"}]`))
	})
	if _, err := client.ListHabits(); err != nil { // used once: the subjects are known
		t.Fatal(err)
	}
	var m tea.Model = app.New(client)
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(" ")})
	am := m.(app.Model)
	leave := am.LeaveLive()
	gone := make(chan bool)
	go func() {
		defer close(gone)
		finishRun(leaving{client, leave}, &am, nil, leave != nil, out, out)
	}()
	select {
	case <-clearing:
	case <-time.After(5 * time.Second):
		t.Fatal("the live status is not taken down")
	}
	if unlock, ok := client.LockRunning(); ok {
		unlock()
		t.Error("the lock is free while the live status is still being taken down")
	}
	close(answer)
	<-gone
	unlock, ok := client.LockRunning()
	if !ok {
		t.Fatal("the lock is still held after quitting")
	}
	unlock()
}

// A second ctrl+c at the quit question does what closing the window does: it
// never throws away a session of a minute or more.
func TestSecondCtrlC(t *testing.T) {
	for _, c := range []struct {
		name        string
		seconds     int // studied; 0 starts no timer
		keys        []string
		quits       bool
		keeps, save bool // SessionToSave has it; quitting stores it
	}{
		{"running", 300, []string{"ctrl+c", "ctrl+c"}, true, true, true},
		{"at save this session?", 300, []string{"s", "ctrl+c", "ctrl+c"}, true, true, true},
		{"30 seconds", 30, []string{"ctrl+c", "ctrl+c"}, true, true, false},
		{"y drops", 300, []string{"ctrl+c", "y"}, true, false, false},
		{"s saves a short one", 30, []string{"ctrl+c", "s"}, true, true, true},
		{"another key stays", 300, []string{"ctrl+c", "x"}, false, true, true},
		{"no timer", 0, []string{"ctrl+c"}, true, false, false},
	} {
		client, _ := quitting(t, func(w http.ResponseWriter, r *http.Request) {
			if strings.HasSuffix(r.URL.Path, "habits") {
				w.Write([]byte(`[{"id":1,"name":"Maths"}]`))
				return
			}
			w.Write([]byte("[]"))
		})
		if _, err := client.ListHabits(); err != nil { // used once: the subjects are known
			t.Fatal(err)
		}
		var m tea.Model = app.New(client)
		press := func(key string) tea.Cmd {
			msg := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(key)}
			if key == "ctrl+c" {
				msg = tea.KeyMsg{Type: tea.KeyCtrlC}
			}
			next, cmd := m.Update(msg)
			m = next
			return cmd
		}
		if c.seconds > 0 {
			var tick tea.Msg
			for _, cmd := range press(" ")().(tea.BatchMsg) {
				if cmd != nil {
					if msg, ok := cmd().(timer.TickMsg); ok {
						tick = msg
					}
				}
			}
			if tick == nil {
				t.Fatal("no tick")
			}
			for range c.seconds {
				m, _ = m.Update(tick)
			}
		}
		var last tea.Cmd
		for _, key := range c.keys {
			last = press(key)
		}
		quits := false
		if last != nil {
			_, quits = last().(tea.QuitMsg)
		}
		am := m.(app.Model)
		unsaved, stored := am.SessionToSave(), toSave(am)
		if quits != c.quits || (len(unsaved) > 0) != c.keeps || (len(stored) > 0) != c.save {
			t.Errorf("%s: quits=%v, to save %d s, stored %d s", c.name, quits, seconds(unsaved), seconds(stored))
		} else if c.save && seconds(stored) != c.seconds {
			t.Errorf("%s: %d s stored of %d", c.name, seconds(stored), c.seconds)
		}
		am.Close()
	}
}

// Ending with SIGINT is no error to report; a real one and a panic still are.
func TestInterruptIsNoError(t *testing.T) {
	// As Bubble Tea wraps them.
	if err := endError(fmt.Errorf("%w: %w", tea.ErrProgramKilled, tea.ErrInterrupted)); err != nil {
		t.Errorf("SIGINT: %v", err)
	}
	for _, real := range []error{fmt.Errorf("%w: %w", tea.ErrProgramKilled, tea.ErrProgramPanic), errors.New("no terminal")} {
		if err := endError(real); err != real {
			t.Errorf("%v became %v", real, err)
		}
	}
}

// A move of the offline hours that fails at start says so, with the reason.
func TestStartSaysThatTheOfflineMoveFailed(t *testing.T) {
	client, _ := quitting(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "GET" {
			w.Write([]byte("[]"))
			return
		}
		w.WriteHeader(500)
		w.Write([]byte(`{"message":"made up"}`))
	})
	offline, err := api.NewOfflineClient()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := offline.AddHabit("maths", "#fff"); err != nil {
		t.Fatal(err)
	}
	notice, warning := moveAtStart(client)
	want := "Your offline hours are still on this computer, not in your account (adding subject \"maths\": " +
		"API error 500: {\"message\":\"made up\"}). tpom tries again when it starts."
	if notice != "" || warning != want {
		t.Errorf("notice %q, warning %q", notice, warning)
	}
	if !api.HasOfflineData() {
		t.Error("the offline file is gone")
	}
}

// The line after quitting gives the reason too, but for want of a connection.
func TestQuitSaysWhyTheSessionWaits(t *testing.T) {
	const offline = "Your session (1.2h) is kept on this computer. It goes to your account when tpom next has internet.\n"
	const refused = "Not sent yet (made up). The session is kept on this computer.\n"
	for status, want := range map[int]string{429: refused, 500: refused, 502: offline, 503: offline, 504: offline} {
		client, out := quitting(t, func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(status)
			w.Write([]byte(`{"message":"made up"}`))
		})
		finishRun(client, &app.Model{}, anHour(), false, out, out)
		if got := out.String(); got != "Saving your session…\n"+want || client.PendingSessions() != 1 {
			t.Errorf("%d: printed %q, %d queued", status, got, client.PendingSessions())
		}
	}
}
