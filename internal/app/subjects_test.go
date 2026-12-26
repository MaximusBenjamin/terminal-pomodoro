package app

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/api"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/common"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/testhome"
)

// subjects is a made-up account whose subjects another device can change.
type subjects struct {
	mu      sync.Mutex
	names   map[int]string // by id; not listed when archived
	failGet bool
	posted  int // subjects added
	saved   []int
}

func (s *subjects) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case r.URL.Path == "/rest/v1/habits" && r.Method == "GET":
		if s.failGet {
			http.Error(w, `{"message":"made-up failure"}`, 500)
			return
		}
		var ids []int
		for id := range s.names {
			ids = append(ids, id)
		}
		slices.SortFunc(ids, func(a, b int) int { return strings.Compare(strings.ToLower(s.names[a]), strings.ToLower(s.names[b])) })
		rows := []string{}
		for _, id := range ids {
			rows = append(rows, fmt.Sprintf(`{"id":%d,"name":%q,"color":"#ff9e64","counts_for_streak":true}`, id, s.names[id]))
		}
		fmt.Fprintf(w, "[%s]", strings.Join(rows, ","))
	case r.URL.Path == "/rest/v1/habits" && r.Method == "POST":
		var row struct{ Name string }
		_ = json.NewDecoder(r.Body).Decode(&row)
		s.posted++
		s.names[100+s.posted] = row.Name
		fmt.Fprintf(w, `[{"id":%d}]`, 100+s.posted)
	case r.URL.Path == "/rest/v1/sessions" && r.Method == "POST":
		var row struct {
			Habit int `json:"habit_id"`
		}
		_ = json.NewDecoder(r.Body).Decode(&row)
		s.saved = append(s.saved, row.Habit)
		w.WriteHeader(201)
	case r.URL.Path == "/rest/v1/live_state" && r.Method == "GET":
		w.WriteHeader(406)
	case r.Method == "GET":
		w.Header().Set("Content-Range", "*/0")
		w.Write([]byte(`[]`))
	}
}

// elsewhere is what another device does: add a subject, or archive one ("").
func (s *subjects) elsewhere(id int, name string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if name == "" {
		delete(s.names, id)
	} else {
		s.names[id] = name
	}
}

func withSubjects(t *testing.T, names ...string) (*testApp, *subjects) {
	t.Helper()
	s := &subjects{names: map[int]string{}}
	for i, n := range names {
		s.names[i+1] = n
	}
	srv := httptest.NewServer(s)
	t.Cleanup(srv.Close)
	testhome.New(t)
	t.Setenv(api.EnvSupabaseURL, srv.URL)
	t.Setenv(api.EnvSupabaseAnonKey, "test-key")
	token := "x." + base64.RawURLEncoding.EncodeToString([]byte(`{"sub":"user-a"}`)) + ".x"
	if err := api.SaveAuth(api.AuthToken{AccessToken: token, Email: "a@example.com"}); err != nil {
		t.Fatal(err)
	}
	return open(t, nil), s
}

// on shows tab t without what opening it does.
func (a *testApp) show(t common.Tab) {
	m := a.m.(Model)
	m.setTab(t)
	a.m = m
}

// poll is the 30-second background reload.
func (a *testApp) poll() {
	a.send(statsPollMsg{})
	a.wait(300 * time.Millisecond)
}

func (a *testApp) typed(keys ...string) {
	for _, k := range keys {
		if k == "enter" {
			a.send(tea.KeyMsg{Type: tea.KeyEnter})
		} else {
			a.key(k)
		}
	}
	a.wait(300 * time.Millisecond)
}

// selected is the line with the cursor.
func (a *testApp) selected() string {
	for _, line := range strings.Split(a.m.View(), "\n") {
		if _, after, ok := strings.Cut(line, "▸"); ok {
			return strings.Trim(ansi.Strip(after), " │")
		}
	}
	return ""
}

// timerSubjects goes through the subjects the timer offers.
func (a *testApp) timerSubjects() string {
	a.show(common.TimerTab)
	var seen string
	for range 6 {
		a.key("j")
		seen += a.text()
	}
	return seen
}

func TestSubjectsChangedElsewhere(t *testing.T) {
	a, s := withSubjects(t, "Art", "Maths")
	s.elsewhere(3, "Latin")
	s.elsewhere(1, "")
	a.show(common.HabitsTab)
	a.poll()
	for name, tab := range map[string]common.Tab{"Habits": common.HabitsTab, "Settings": common.SettingsTab} {
		a.show(tab)
		if got := a.text(); !strings.Contains(got, "Latin") || strings.Contains(got, "Art") {
			t.Errorf("%s after the background reload: %s", name, got)
		}
	}
	if got := a.timerSubjects(); !strings.Contains(got, "Latin") || strings.Contains(got, "Art") {
		t.Errorf("Timer after the background reload: %s", got)
	}
	// Opening Habits shows a change at once.
	s.elsewhere(4, "Greek")
	a.show(common.BoardTab)
	a.typed("l")
	if got := a.text(); !strings.Contains(got, "Greek") {
		t.Errorf("opening Habits: %s", got)
	}
}

func TestSubjectReloadDisturbsNothing(t *testing.T) {
	a, s := withSubjects(t, "Art", "Maths", "Zoo")
	a.show(common.HabitsTab)
	a.typed("j") // Maths
	a.typed("a", "B", "i")
	s.elsewhere(4, "Algebra")
	a.poll()
	if got := a.text(); !strings.Contains(got, "New: > Bi") || !strings.Contains(got, "Algebra") {
		t.Errorf("while typing: %s", got)
	}
	a.send(tea.KeyMsg{Type: tea.KeyEsc})
	if got := a.selected(); got != "Maths" {
		t.Errorf("selected %q after the list moved, not Maths", got)
	}
	a.typed("d")
	s.elsewhere(5, "Aaa")
	a.poll()
	if got := a.text(); !strings.Contains(got, `Archive "Maths"?`) {
		t.Errorf("the question went: %s", got)
	}
	a.typed("x")

	s.elsewhere(2, "") // the selected one
	a.poll()
	if got := a.selected(); got != "Zoo" && got != "Art" {
		t.Errorf("the cursor is on %q, not a neighbour", got)
	}
	// A reload that fails keeps the list and says nothing.
	before := a.text()
	s.mu.Lock()
	s.failGet = true
	s.mu.Unlock()
	a.poll()
	if got := a.text(); got != before {
		t.Errorf("a failed background reload shows:\n%s\nbefore:\n%s", got, before)
	}
	s.mu.Lock()
	s.failGet = false
	s.mu.Unlock()
	for _, id := range []int{1, 3, 4, 5} {
		s.elsewhere(id, "")
	}
	a.poll()
	a.typed("j", "k", "d")
	if got := a.text(); !strings.Contains(got, "No habits yet") {
		t.Errorf("empty list: %s", got)
	}
}

func TestRunningSubjectArchivedElsewhere(t *testing.T) {
	a, s := withSubjects(t, "Art", "Maths")
	a.key(" ")
	a.wait(1300 * time.Millisecond)
	s.elsewhere(1, "")
	a.poll()
	if m := a.m.(Model); !m.timer.IsRunning() || !strings.Contains(a.text(), "Art") {
		t.Fatalf("the run stopped: %s", a.text())
	}
	a.typed("s", "y")
	a.wait(500 * time.Millisecond)
	s.mu.Lock()
	defer s.mu.Unlock()
	if !slices.Equal(s.saved, []int{1}) {
		t.Errorf("saved on %v, want Art (1)", s.saved)
	}
}

func TestNoSecondSubjectOfTheSameName(t *testing.T) {
	a, s := withSubjects(t, "Art")
	a.show(common.HabitsTab)
	s.elsewhere(2, "Latin")
	a.typed("a", "l", "a", "t", "i", "n", "enter")
	if got := a.text(); s.posted != 0 || !strings.Contains(got, "You already have Latin.") || !strings.Contains(got, " Latin ") {
		t.Errorf("%d added: %s", s.posted, got)
	}
	s.mu.Lock()
	s.failGet = true
	s.mu.Unlock()
	a.typed("a", "G", "r", "e", "e", "k", "enter")
	if got := a.text(); s.posted != 0 || !strings.Contains(got, "New: > Greek") || !strings.Contains(got, "made-up failure") {
		t.Errorf("check failed, %d added: %s", s.posted, got)
	}
	s.mu.Lock()
	s.failGet = false
	s.mu.Unlock()
	a.typed("enter")
	if got := a.text(); s.posted != 1 || strings.Contains(got, "made-up failure") || !strings.Contains(got, "Greek") {
		t.Errorf("%d added: %s", s.posted, got)
	}
}
