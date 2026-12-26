package settings

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/api"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/common"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/habits"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/testhome"
)

// server keeps the streak settings. A write can be refused ("503"), or stored
// with its reply lost ("lost").
type server struct {
	mu          sync.Mutex
	leeway, min int
	counts      map[int]bool
	mode        string
}

func (s *server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if r.Method == "GET" {
		if r.URL.Path == "/rest/v1/habits" {
			fmt.Fprintf(w, `[{"id":1,"name":"Maths","counts_for_streak":%v},{"id":2,"name":"Art","counts_for_streak":%v}]`, s.counts[1], s.counts[2])
			return
		}
		fmt.Fprintf(w, `{"display_name":"Ann","timezone":"UTC","daily_goal_minutes":240,"streak_min_minutes":%d,"leeway_days_per_week":%d,"setup_done":true}`, s.min, s.leeway)
		return
	}
	if s.mode == "503" {
		w.WriteHeader(503)
		return
	}
	var row struct {
		Leeway *int  `json:"leeway_days_per_week"`
		Min    *int  `json:"streak_min_minutes"`
		Counts *bool `json:"counts_for_streak"`
	}
	_ = json.NewDecoder(r.Body).Decode(&row)
	if row.Leeway != nil {
		s.leeway = *row.Leeway
	}
	if row.Min != nil {
		s.min = *row.Min
	}
	if row.Counts != nil {
		id, _ := strconv.Atoi(strings.TrimPrefix(r.URL.Query().Get("id"), "eq."))
		s.counts[id] = *row.Counts
	}
	if s.mode == "lost" {
		panic(http.ErrAbortHandler)
	}
}

func (s *server) set(mode string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.mode = mode
}

// reload is the reading again of everything Settings shows.
func reload(t *testing.T, m Model) Model {
	t.Helper()
	for _, cmd := range m.Init()().(tea.BatchMsg) {
		if msg := cmd(); msg != nil {
			m, _ = m.Update(msg)
		}
	}
	asked := time.Now()
	habits, err := m.client.ListHabits()
	m, _ = m.Update(common.HabitsLoadedMsg{Habits: habits, Err: err, Asked: asked})
	return m
}

func signedInSettings(t *testing.T) (Model, *server) {
	t.Helper()
	s := &server{leeway: 1, min: 30, counts: map[int]bool{1: true, 2: true}}
	srv := httptest.NewServer(s)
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
	m, _ := New(c).Update(tea.WindowSizeMsg{Width: 100, Height: 40})
	return reload(t, m), s
}

func press(m Model, key string) (Model, tea.Cmd) {
	return m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(key)})
}

// drain carries out cmd and what follows from it.
func drain(m Model, cmd tea.Cmd) Model {
	for cmd != nil {
		m, cmd = m.Update(cmd())
	}
	return m
}

var saved = []struct {
	name, key string
	presses   int
	shown     func(Model) int
	stored    func(*server) int
	other     func(*server) // another device changes it
}{
	{"leeway", "+", 3, Model.Leeway,
		func(s *server) int { return s.leeway }, func(s *server) { s.leeway = 6 }},
	{"day minimum", "]", 3, func(m Model) int { return m.streakMin },
		func(s *server) int { return s.min }, func(s *server) { s.min = 195 }},
	{"check mark", " ", 2, func(m Model) int { return number(m.habits[0].CountsForStreak) },
		func(s *server) int { return number(s.counts[1]) }, func(s *server) { s.counts[1] = false }},
}

func TestSettingsShowWhatIsSaved(t *testing.T) {
	for _, c := range saved {
		t.Run(c.name+"/refused", func(t *testing.T) {
			m, s := signedInSettings(t)
			old := c.shown(m)
			path, _ := filePath()
			before, _ := os.ReadFile(path)
			s.set("503")
			m, cmd := press(m, c.key)
			m = drain(m, cmd)
			after, _ := os.ReadFile(path)
			if c.shown(m) != old || c.stored(s) != old || string(after) != string(before) {
				t.Errorf("shows %d, server %d, want %d; file %q, was %q", c.shown(m), c.stored(s), old, after, before)
			}
			if view := ansi.Strip(m.View()); !strings.Contains(view, "Not saved: ") {
				t.Errorf("does not say so:\n%s", view)
			}
			s.set("")
			m, cmd = press(m, c.key)
			if view := ansi.Strip(m.View()); strings.Contains(view, "Not saved") {
				t.Errorf("the next press leaves the message:\n%s", view)
			}
			m = drain(m, cmd)
			local, err := Load()
			if c.shown(m) == old || c.stored(s) != c.shown(m) || err != nil || c.name == "leeway" && local.LeewayDaysPerWeek != c.shown(m) {
				t.Errorf("saved: shows %d, server %d, file %+v %v", c.shown(m), c.stored(s), local, err)
			}
		})

		// Quick presses with a slow server: one request at a time.
		for _, second := range []string{"", "503"} {
			t.Run(c.name+"/quick "+second, func(t *testing.T) {
				m, s := signedInSettings(t)
				m, first := press(m, c.key)
				sent := c.shown(m)
				for range c.presses - 1 {
					var cmd tea.Cmd
					if m, cmd = press(m, c.key); cmd != nil {
						t.Fatal("a second request while one is under way")
					}
				}
				last := c.shown(m)
				m, next := m.Update(first())
				s.set(second)
				m = drain(m, next)
				want := last
				if second != "" {
					want = sent
				}
				if c.shown(m) != want || c.stored(s) != want {
					t.Errorf("shows %d, server %d, want %d", c.shown(m), c.stored(s), want)
				}
			})
		}

		t.Run(c.name+"/reload during a write", func(t *testing.T) {
			m, s := signedInSettings(t)
			m, cmd := press(m, c.key)
			shown := c.shown(m)
			c.other(s)
			m = reload(t, m)
			if c.shown(m) != shown {
				t.Errorf("the screen jumped from %d to %d", shown, c.shown(m))
			}
			m = drain(m, cmd)
			m = reload(t, m)
			if c.shown(m) != c.stored(s) {
				t.Errorf("shows %d, server %d", c.shown(m), c.stored(s))
			}
		})
	}
}

// A subject archived elsewhere while its check mark is saved: nothing more is
// written to it.
func TestCheckMarkOfASubjectThatIsGone(t *testing.T) {
	m, s := signedInSettings(t)
	m, cmd := press(m, " ")
	m, _ = m.Update(common.HabitsLoadedMsg{Habits: []common.Habit{{ID: 2, Name: "Art", CountsForStreak: true}}})
	m = drain(m, cmd)
	if s.counts[1] || len(m.saving) != 0 {
		t.Errorf("server %v, under way %v", s.counts, m.saving)
	}
}

// Offline the file on this computer is the server: as before.
func TestSettingsOffline(t *testing.T) {
	testhome.New(t)
	c, err := api.NewOfflineClient()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.AddHabit("Maths", "#ff0000"); err != nil {
		t.Fatal(err)
	}
	m := reload(t, New(c))
	for _, key := range []string{"+", "]", " "} {
		var cmd tea.Cmd
		m, cmd = press(m, key)
		m = drain(m, cmd)
	}
	p, err := c.GetProfile()
	habits, _ := c.ListHabits()
	local, _ := Load()
	if err != nil || p.LeewayPerWeek != 1 || p.StreakMinMinutes != 15 || habits[0].CountsForStreak || local.LeewayDaysPerWeek != 1 || m.lastErr != "" {
		t.Errorf("stored %+v %+v %+v %v, message %q", p, habits, local, err, m.lastErr)
	}
}

// Random presses, delays, refusals, lost replies and reloads: when all is
// quiet, the screen and the server agree. After a lost reply the server may
// have the new value, which the next reload shows.
func TestSettingsGenerated(t *testing.T) {
	seed := time.Now().UnixNano()
	if v := os.Getenv("TPOM_TEST_SEED"); v != "" {
		seed, _ = strconv.ParseInt(v, 10, 64)
	}
	t.Logf("TPOM_TEST_SEED=%d", seed)
	rng := rand.New(rand.NewSource(seed))
	m, s := signedInSettings(t)
	keys := []string{"+", "-", "[", "]", " ", "j", "k"}
	rounds, _ := strconv.Atoi(os.Getenv("TPOM_TEST_ROUNDS"))
	for round := range max(rounds, 200) {
		var waiting []tea.Cmd // requests not yet made
		var answers []tea.Msg // replies not yet arrived
		var trace []string
		lost := false
		step := func(deliverOnly bool) {
			switch n := rng.Intn(10); {
			case n < 4 && !deliverOnly:
				key := keys[rng.Intn(len(keys))]
				trace = append(trace, "press "+key)
				var cmd tea.Cmd
				if m, cmd = press(m, key); cmd != nil {
					waiting = append(waiting, cmd)
				}
			case n == 4 && !deliverOnly:
				trace = append(trace, "reload")
				m = reload(t, m)
			case n < 8 && len(waiting) > 0:
				i := rng.Intn(len(waiting))
				mode := []string{"", "", "503", "lost"}[rng.Intn(4)]
				lost = lost || mode == "lost"
				s.set(mode)
				trace = append(trace, "request "+mode)
				answers = append(answers, waiting[i]())
				s.set("")
				waiting = append(waiting[:i], waiting[i+1:]...)
			case len(answers) > 0:
				i := rng.Intn(len(answers))
				trace = append(trace, fmt.Sprintf("reply %v", answers[i]))
				var cmd tea.Cmd
				if m, cmd = m.Update(answers[i]); cmd != nil {
					waiting = append(waiting, cmd)
				}
				answers = append(answers[:i], answers[i+1:]...)
			}
		}
		for range 1 + rng.Intn(30) {
			step(false)
		}
		for len(waiting)+len(answers) > 0 {
			step(true)
		}
		if lost {
			m = reload(t, m)
		}
		ok := m.Leeway() == s.leeway && m.streakMin == s.min && len(m.saving) == 0
		for _, h := range m.habits {
			ok = ok && h.CountsForStreak == s.counts[h.ID]
		}
		if !ok {
			t.Fatalf("seed %d round %d: screen %d %d %+v, server %d %d %v, under way %v\n%s", seed, round,
				m.Leeway(), m.streakMin, m.habits, s.leeway, s.min, s.counts, m.saving, strings.Join(trace, "\n"))
		}
	}
}

// asked is a reading of everything Settings shows that it has not had yet.
func asked(m Model) []tea.Msg {
	msgs := []tea.Msg{habits.New(m.client).Init()()}
	for _, cmd := range m.Init()().(tea.BatchMsg) {
		msgs = append(msgs, cmd())
	}
	return msgs
}

func answer(m Model, msgs []tea.Msg) Model {
	for _, msg := range msgs {
		m, _ = m.Update(msg)
	}
	return m
}

// A read of the settings that is answered late never leaves an older value than
// the server's: not after a write that is then refused, nor after one that was
// stored since the read began.
func TestLateReadOfSettings(t *testing.T) {
	for _, key := range []string{"+", "]", " "} {
		for _, when := range []string{"another device's, write refused", "older than a write, next one refused", "older than a write"} {
			m, s := signedInSettings(t)
			if when == "another device's, write refused" {
				s.leeway, s.min, s.counts[1] = 4, 90, false
			}
			late := asked(m)
			m, cmd := press(m, key)
			switch when {
			case "another device's, write refused":
				m = answer(m, late)
				s.set("503")
				m = drain(m, cmd)
			case "older than a write, next one refused":
				m = drain(m, cmd)
				m, cmd = press(m, key)
				m = answer(m, late)
				s.set("503")
				m = drain(m, cmd)
			default:
				m = answer(drain(m, cmd), late)
			}
			file, err := Load()
			if err != nil {
				t.Fatal(err)
			}
			if m.Leeway() != s.leeway || file.LeewayDaysPerWeek != s.leeway || m.streakMin != s.min ||
				m.habits[0].CountsForStreak != s.counts[1] {
				t.Errorf("%q, %s: shows leeway %d (file %d), minimum %d, check %v; the server has %d, %d, %v", key, when,
					m.Leeway(), file.LeewayDaysPerWeek, m.streakMin, m.habits[0].CountsForStreak, s.leeway, s.min, s.counts[1])
			}
		}
	}
}
