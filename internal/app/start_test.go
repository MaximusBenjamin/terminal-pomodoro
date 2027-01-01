package app

import (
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

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/api"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/common"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/testhome"
)

// Like save_test.go these use only what the app and the api already offered,
// so they run on the old code too.

const (
	noConnection = "No connection. Trying again…"
	oldAccess    = "x.eyJzdWIiOiJ1c2VyLWEifQ.x" // {"sub":"user-a"}
)

// account is a made-up server with one subject, one session and one todo. A
// connection to it can be dropped ("down") or never answered ("hang").
type account struct {
	mu      sync.Mutex
	mode    string // ok, down, hang, slow, error
	expired bool   // the access token signed in with is too old
	empty   bool   // nothing in the account
	posted  []map[string]interface{}
	release chan struct{}
}

func (s *account) set(mode string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.mode = mode
}

func (s *account) sent() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.posted)
}

func (s *account) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	mode, expired, empty := s.mode, s.expired, s.empty
	s.mu.Unlock()
	body, _ := io.ReadAll(r.Body)
	switch mode {
	case "down":
		panic(http.ErrAbortHandler) // the connection is dropped, no reply
	case "hang":
		select {
		case <-s.release:
		case <-r.Context().Done():
		}
		panic(http.ErrAbortHandler)
	case "slow":
		time.Sleep(2 * time.Second)
	case "error":
		w.WriteHeader(400)
		w.Write([]byte(`{"message":"boom"}`))
		return
	}
	newAccess := oldAccess + "new"
	if r.URL.Path == "/auth/v1/token" {
		json.NewEncoder(w).Encode(map[string]string{"access_token": newAccess, "refresh_token": "r2"})
		return
	}
	if expired && r.Header.Get("Authorization") != "Bearer "+newAccess {
		w.WriteHeader(401)
		return
	}
	if r.URL.Path == "/rest/v1/user_settings" {
		w.Write([]byte(`{"display_name":"Ann","timezone":"UTC","daily_goal_minutes":240,"setup_done":true}`))
		return
	}
	if r.URL.Path == "/rest/v1/live_state" {
		if r.Method == "GET" {
			w.WriteHeader(406)
		}
		return
	}
	if r.URL.Path == "/rest/v1/sessions" && r.Method == "POST" {
		var row map[string]interface{}
		_ = json.Unmarshal(body, &row)
		s.mu.Lock()
		s.posted = append(s.posted, row)
		s.mu.Unlock()
		w.WriteHeader(201)
		return
	}
	if empty || r.Method != "GET" {
		w.Header().Set("Content-Range", "*/0")
		w.Write([]byte(`[]`))
		return
	}
	switch r.URL.Path {
	case "/rest/v1/habits":
		w.Write([]byte(`[{"id":1,"name":"Maths","color":"#ff0000"}]`))
	case "/rest/v1/sessions":
		if r.URL.Query().Get("start_time") != "" {
			w.Write([]byte(`[]`))
			return
		}
		start := time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)
		w.Header().Set("Content-Range", "0-0/1")
		w.Write([]byte(`[{"id":1,"habit_id":1,"planned_minutes":25,"actual_seconds":1500,"start_time":"` + start + `","habits":{"name":"Maths","color":"#ff0000"}}]`))
	case "/rest/v1/todos":
		day := api.EffectiveDate(time.Now()).Format("2006-01-02")
		w.Write([]byte(`[{"id":1,"text":"read chapter","effective_date":"` + day + `"}]`))
	default:
		w.Write([]byte(`[]`))
	}
}

// newAccount sets up an empty home signed in to a made-up server.
func newAccount(t *testing.T) *account {
	t.Helper()
	s := &account{mode: "ok", release: make(chan struct{})}
	srv := httptest.NewServer(s)
	t.Cleanup(srv.Close)
	t.Cleanup(func() { close(s.release) })
	testhome.New(t)
	t.Setenv(api.EnvSupabaseURL, srv.URL)
	t.Setenv(api.EnvSupabaseAnonKey, "test-key")
	if err := api.SaveAuth(api.AuthToken{AccessToken: oldAccess, RefreshToken: "r1", Email: "a@example.com"}); err != nil {
		t.Fatal(err)
	}
	return s
}

// on is the screen of a tab as one line, without a key being pressed.
func (a *testApp) on(tab common.Tab) string {
	m := a.m.(Model)
	m.activeTab = tab
	a2 := &testApp{m: m}
	return a2.text()
}

func cacheFile(t *testing.T) string {
	t.Helper()
	dir, err := api.DataDir()
	if err != nil {
		t.Fatal(err)
	}
	return filepath.Join(dir, "cache_user-a.json")
}

var tabNames = map[common.Tab]string{common.HabitsTab: "Habits", common.LogTab: "Log", common.TodoTab: "Todo", common.StatsTab: "Stats", common.SettingsTab: "Settings"}

// filled checks that every tab shows the account's data and no trouble.
func filled(t *testing.T, a *testApp) {
	t.Helper()
	for tab, want := range map[common.Tab]string{
		common.TimerTab: "Maths", common.HabitsTab: "Maths", common.LogTab: "0.4h",
		common.TodoTab: "read chapter", common.StatsTab: "This week", common.SettingsTab: "Maths",
	} {
		if text := a.on(tab); !strings.Contains(text, want) || strings.Contains(text, noConnection) {
			t.Errorf("tab %d did not fill:\n%s", tab, text)
		}
	}
}

// B37: opened without a connection, after one use: last time's subjects, the
// timer works, nothing says "none yet", and it recovers by itself.
func TestB37OpenedWithoutConnection(t *testing.T) {
	for _, c := range []struct {
		name, mode, cache string
		expired           bool
		fails             time.Duration // the first load gives up after this
	}{
		{name: "down", mode: "down", fails: time.Second},
		{name: "expired sign-in", mode: "down", expired: true, fails: time.Second},
		{name: "no cache file", mode: "down", cache: "none", fails: time.Second},
		{name: "damaged cache file", mode: "down", cache: `{"version":1,"habits":[`, fails: time.Second},
		{name: "never answers", mode: "hang", fails: 17 * time.Second},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := newAccount(t)
			open(t, nil).wait(time.Second) // used once
			switch c.cache {
			case "":
			case "none":
				_ = os.Remove(cacheFile(t))
			default:
				if err := os.WriteFile(cacheFile(t), []byte(c.cache), 0600); err != nil {
					t.Fatal(err)
				}
			}
			s.mu.Lock()
			s.mode, s.expired = c.mode, c.expired
			s.mu.Unlock()
			a := open(t, nil)
			a.wait(c.fails)

			for tab, empty := range map[common.Tab]string{
				common.HabitsTab: "No habits yet", common.LogTab: "No sessions yet", common.TodoTab: "No todos",
				common.StatsTab: "No sessions yet", common.SettingsTab: "No subjects.",
			} {
				if text := a.on(tab); !strings.Contains(text, noConnection) || strings.Contains(text, empty) {
					t.Errorf("%s without a connection:\n%s", tabNames[tab], text)
				}
			}
			timer := a.on(common.TimerTab)
			if strings.Contains(timer, "no subjects yet") {
				t.Errorf("timer says there are no subjects:\n%s", timer)
			}
			if c.cache == "" {
				if !strings.Contains(timer, "Maths idle") {
					t.Fatalf("no subject from last time:\n%s", timer)
				}
				a.stop()
				a.yes()
				if n := rowsIn(t, pendingFile(t, "pending_sessions")); n != 1 {
					t.Fatalf("%d sessions kept, want 1", n)
				}
			} else if !strings.Contains(timer, noConnection) {
				t.Errorf("timer without a subject:\n%s", timer)
			}

			if c.mode == "hang" {
				// The save's own try still waits, for up to 15 s: that limit
				// stays, so the connection comes back a little later.
				a.wait(6 * time.Second)
			}
			s.set("ok")
			a.wait(10 * time.Second)
			filled(t, a)
			want := 0
			if c.cache == "" {
				want = 1
			}
			if n := s.sent(); n != want {
				t.Errorf("%d sessions arrived, want %d", n, want)
			}
		})
	}
}

// B37: a server that answers with an error is named; an account that really is
// empty says so.
func TestB37ErrorAndEmptyAccount(t *testing.T) {
	s := newAccount(t)
	s.set("error")
	a := open(t, nil)
	a.wait(500 * time.Millisecond)
	for tab := range tabNames {
		if text := a.on(tab); tab != common.SettingsTab && !strings.Contains(text, "Could not load: boom") {
			t.Errorf("%s:\n%s", tabNames[tab], text)
		}
	}
	s.mu.Lock()
	s.mode, s.empty = "ok", true
	s.mu.Unlock()
	a = open(t, nil)
	a.wait(time.Second)
	for tab, want := range map[common.Tab]string{
		common.TimerTab: "no subjects yet", common.HabitsTab: "No habits yet", common.LogTab: "No sessions yet",
		common.TodoTab: "No todos yet", common.SettingsTab: "No subjects.",
	} {
		if text := a.on(tab); !strings.Contains(text, want) {
			t.Errorf("empty account, tab %d:\n%s", tab, text)
		}
	}
}

// B38: the first screen is there in under a second, whatever the network does.
func TestB38FirstScreenNeverWaits(t *testing.T) {
	for _, mode := range []string{"ok", "slow", "down", "hang"} {
		t.Run(mode, func(t *testing.T) {
			s := newAccount(t)
			open(t, nil).wait(time.Second)
			s.set(mode)
			began := time.Now()
			c, err := api.NewClient()
			if err != nil {
				t.Fatal(err)
			}
			var m tea.Model = New(c)
			m, _ = m.Update(tea.WindowSizeMsg{Width: 120, Height: 45})
			screen := m.View()
			if took := time.Since(began); took > time.Second {
				t.Errorf("the first screen took %v", took)
			}
			if !strings.Contains(screen, "Maths") {
				t.Errorf("no subject on the first screen")
			}
		})
	}
}

// G7: with 5,000 offline sessions tpom opens within 0.3 s and a key answers
// within 0.1 s.
func TestG7ManyOfflineSessions(t *testing.T) {
	newAccount(t)
	dir, err := api.DataDir()
	if err != nil {
		t.Fatal(err)
	}
	type row = map[string]interface{}
	var sessions []row
	for i := range 5000 {
		sessions = append(sessions, row{"id": i + 10, "habit_id": 1, "planned_minutes": 25, "actual_seconds": 1500,
			"start_time": time.Now().Add(-time.Duration(i+1) * time.Hour).UTC().Format(time.RFC3339)})
	}
	data, _ := json.Marshal(row{"next_id": 6000, "habits": []row{{"id": 1, "name": "Maths", "color": "#ff0000"}}, "sessions": sessions})
	if err := os.WriteFile(filepath.Join(dir, "offline.json"), data, 0600); err != nil {
		t.Fatal(err)
	}
	began := time.Now()
	c, err := api.NewOfflineClient()
	if err != nil {
		t.Fatal(err)
	}
	var m tea.Model = New(c)
	m, _ = m.Update(tea.WindowSizeMsg{Width: 158, Height: 47})
	_ = m.View()
	if took := time.Since(began); took > 300*time.Millisecond {
		t.Errorf("opening took %v", took)
	}
	began = time.Now()
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("l")})
	_ = m.View()
	if took := time.Since(began); took > 100*time.Millisecond {
		t.Errorf("a key took %v", took)
	}
}
