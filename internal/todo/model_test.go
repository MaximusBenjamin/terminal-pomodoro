package todo

import (
	"encoding/json"
	"fmt"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/api"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/common"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/testhome"
	tea "github.com/charmbracelet/bubbletea"
)

// row is one todo on the pretend server.
type row struct {
	ID            int       `json:"id"`
	Text          string    `json:"text"`
	Completed     bool      `json:"completed"`
	EffectiveDate string    `json:"effective_date"`
	CreatedAt     time.Time `json:"created_at"`
}

// server is a pretend todos table. Its requests are answered when a command
// runs, so a test chooses the order in which answers reach the model.
type server struct {
	mu         sync.Mutex
	rows       []row
	nextID     int
	failReads  bool
	failWrites bool
}

func (s *server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if (r.Method == http.MethodGet && s.failReads) || (r.Method != http.MethodGet && s.failWrites) {
		http.Error(w, `{"message":"boom"}`, http.StatusInternalServerError)
		return
	}
	id, _ := strconv.Atoi(strings.TrimPrefix(r.URL.Query().Get("id"), "eq."))
	switch r.Method {
	case http.MethodGet:
		day := strings.TrimPrefix(r.URL.Query().Get("effective_date"), "eq.")
		out := []row{}
		for _, t := range s.rows {
			if t.EffectiveDate == day {
				out = append(out, t)
			}
		}
		sort.SliceStable(out, func(i, j int) bool { return out[i].CreatedAt.Before(out[j].CreatedAt) })
		_ = json.NewEncoder(w).Encode(out)
	case http.MethodPost:
		var t row
		_ = json.NewDecoder(r.Body).Decode(&t)
		s.nextID++
		t.ID, t.CreatedAt = s.nextID, time.Now()
		s.rows = append(s.rows, t)
		_ = json.NewEncoder(w).Encode([]row{t})
	case http.MethodPatch:
		var body struct {
			Text      *string `json:"text"`
			Completed *bool   `json:"completed"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		for i := range s.rows {
			if s.rows[i].ID != id {
				continue
			}
			if body.Text != nil {
				s.rows[i].Text = *body.Text
			}
			if body.Completed != nil {
				s.rows[i].Completed = *body.Completed
			}
		}
		w.WriteHeader(http.StatusNoContent)
	case http.MethodDelete:
		s.removeLocked(id)
		w.WriteHeader(http.StatusNoContent)
	}
}

// add puts a todo on the day that many days before today. A lower order sorts
// higher in the list.
func (s *server) add(daysAgo int, text string, order int) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.nextID++
	s.rows = append(s.rows, row{
		ID:            s.nextID,
		Text:          text,
		EffectiveDate: today().AddDate(0, 0, -daysAgo).Format("2006-01-02"),
		CreatedAt:     time.Unix(int64(1_700_000_000+order), 0),
	})
	return s.nextID
}

func (s *server) removeLocked(id int) {
	for i := range s.rows {
		if s.rows[i].ID == id {
			s.rows = append(s.rows[:i], s.rows[i+1:]...)
			return
		}
	}
}

func (s *server) remove(id int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.removeLocked(id)
}

func (s *server) ids() []int {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []int
	for _, t := range s.rows {
		out = append(out, t.ID)
	}
	sort.Ints(out)
	return out
}

func (s *server) fail(reads, writes bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.failReads, s.failWrites = reads, writes
}

func today() time.Time { return api.EffectiveDate(time.Now().Local()) }

// newClient starts the pretend server and returns a client for it. HOME is an
// empty folder, so nothing of the person running the tests is read or written.
func newClient(t *testing.T) (*server, *api.Client) {
	t.Helper()
	s := &server{}
	hs := httptest.NewServer(s)
	t.Cleanup(hs.Close)
	testhome.New(t)
	t.Setenv(api.EnvSupabaseURL, hs.URL)
	t.Setenv(api.EnvSupabaseAnonKey, "test")
	return s, api.NewClientWithToken("test")
}

func press(m Model, key string) (Model, tea.Cmd) {
	msg := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(key)}
	switch key {
	case "left":
		msg = tea.KeyMsg{Type: tea.KeyLeft}
	case "right":
		msg = tea.KeyMsg{Type: tea.KeyRight}
	case "enter":
		msg = tea.KeyMsg{Type: tea.KeyEnter}
	}
	return m.Update(msg)
}

// deliver runs a command and hands its answer to the model.
func deliver(m Model, cmd tea.Cmd) Model {
	m, _ = m.Update(cmd())
	return m
}

func reload(m Model) Model {
	m, cmd := m.Update(common.TodoRefreshMsg{})
	return deliver(m, cmd)
}

// shown returns the texts of the todos on screen.
func shown(m Model) []string {
	var out []string
	for _, line := range strings.Split(m.View(), "\n") {
		for _, box := range []string{"[ ] ", "[✓] "} {
			if _, text, ok := strings.Cut(line, box); ok {
				out = append(out, text)
			}
		}
	}
	return out
}

// daysAgo is how far before today the day under the header is.
func daysAgo(m Model) int {
	n := 0
	for d := m.viewingDate; d.Before(today()); d = d.AddDate(0, 0, 1) {
		n++
	}
	return n
}

// checkDay fails when a todo of another day is under the header. The seeded
// texts start with "d<days ago>-".
func checkDay(t *testing.T, m Model, when string) {
	t.Helper()
	prefix := fmt.Sprintf("d%d-", daysAgo(m))
	for _, text := range shown(m) {
		if !strings.HasPrefix(text, prefix) {
			t.Fatalf("%s: %q is listed %d days ago", when, text, daysAgo(m))
		}
	}
}

func seedDays(s *server, days int) {
	for d := 0; d <= days; d++ {
		s.add(d, fmt.Sprintf("d%d-first", d), 1)
		s.add(d, fmt.Sprintf("d%d-second", d), 2)
	}
}

func TestB17RepliesInEveryOrder(t *testing.T) {
	s, c := newClient(t)
	seedDays(s, 3)
	for _, order := range [][3]int{{0, 1, 2}, {0, 2, 1}, {1, 0, 2}, {1, 2, 0}, {2, 0, 1}, {2, 1, 0}} {
		m := New(c)
		var cmds [3]tea.Cmd
		for i := range cmds {
			m, cmds[i] = press(m, "left")
		}
		for _, i := range order {
			m = deliver(m, cmds[i])
			checkDay(t, m, fmt.Sprintf("order %v", order))
		}
		if got := strings.Join(shown(m), ","); got != "d3-first,d3-second" {
			t.Errorf("order %v: list is %q, want that of 3 days ago", order, got)
		}
	}
}

// Over many random runs of keys, answers in any order and failures: the list
// belongs to the header, and a day that has todos is never called empty.
func TestB17RandomKeysRepliesAndFailures(t *testing.T) {
	s, c := newClient(t)
	const steps = 40
	seedDays(s, steps)
	keys := []string{"left", "left", "left", "right", "right", "0", " ", "j"}
	for run := 0; run < 500; run++ {
		rng := rand.New(rand.NewSource(int64(run)))
		s.fail(rng.Intn(4) == 0, false)
		m := New(c)
		var pending []tea.Cmd
		for step := 0; step < steps; step++ {
			var cmd tea.Cmd
			switch {
			case len(pending) > 0 && rng.Intn(2) == 0:
				i := rng.Intn(len(pending))
				s.fail(rng.Intn(5) == 0, rng.Intn(5) == 0)
				m = deliver(m, pending[i])
				pending = append(pending[:i], pending[i+1:]...)
			case rng.Intn(8) == 0:
				m, cmd = m.Update(common.TodoRefreshMsg{})
			default:
				m, cmd = press(m, keys[rng.Intn(len(keys))])
			}
			if cmd != nil {
				pending = append(pending, cmd)
			}
			when := fmt.Sprintf("seed %d, step %d", run, step)
			checkDay(t, m, when)
			if strings.Contains(m.View(), "No todos") {
				t.Fatalf("%s: a day with todos is called empty:\n%s", when, m.View())
			}
		}
		s.fail(false, false)
		for _, i := range rng.Perm(len(pending)) {
			m = deliver(m, pending[i])
			checkDay(t, m, fmt.Sprintf("seed %d, draining", run))
		}
		m = reload(m)
		if got := shown(m); len(got) != 2 {
			t.Fatalf("seed %d: after a reload the list is %q", run, got)
		}
		checkDay(t, m, fmt.Sprintf("seed %d, at the end", run))
	}
}

func TestB17LoadingUntilTheListIsThere(t *testing.T) {
	s, c := newClient(t)
	s.add(0, "d0-first", 1)
	m := New(c)

	// To yesterday: the list of today goes at once.
	m, yesterday := press(m, "left")
	if v := m.View(); !strings.Contains(v, "  Loading…") || strings.Contains(v, "d0-first") || strings.Contains(v, "No todos") {
		t.Fatalf("while loading yesterday:\n%s", v)
	}
	if _, cmd := press(m, " "); cmd != nil {
		t.Error("space did something while loading")
	}

	// Back to today, where e and d apply too.
	m, todayCmd := press(m, "right")
	if !strings.Contains(m.View(), "Loading…") {
		t.Fatalf("while loading today:\n%s", m.View())
	}
	for _, key := range []string{" ", "e", "d"} {
		next, cmd := press(m, key)
		if cmd != nil || next.IsEditing() || next.IsConfirming() {
			t.Errorf("%q did something while loading", key)
		}
	}

	// The late answer for yesterday changes nothing.
	m = deliver(m, yesterday)
	if !strings.Contains(m.View(), "Loading…") {
		t.Errorf("after yesterday's answer:\n%s", m.View())
	}
	m = deliver(m, todayCmd)
	if got := strings.Join(shown(m), ","); got != "d0-first" || strings.Contains(m.View(), "Loading…") {
		t.Errorf("after today's answer:\n%s", m.View())
	}

	// A day that loads with nothing on it still says so.
	m, cmd := press(m, "left")
	m = deliver(m, cmd)
	if !strings.Contains(m.View(), "No todos this day.") {
		t.Errorf("an empty day:\n%s", m.View())
	}
}

func TestB17FailedLoadIsNotAnEmptyDay(t *testing.T) {
	s, c := newClient(t)
	seedDays(s, 1)

	check := func(when string, m Model) {
		t.Helper()
		v := m.View()
		if !strings.Contains(v, "Could not load: ") || strings.Contains(v, "No todos") || strings.Contains(v, "Loading…") {
			t.Errorf("%s:\n%s", when, v)
		}
	}

	s.fail(true, false)
	m := reload(New(c))
	check("first load", m)

	m, cmd := press(m, "left")
	if v := m.View(); strings.Contains(v, "Could not load") || !strings.Contains(v, "Loading…") {
		t.Errorf("the old day's warning stays on the new day:\n%s", v)
	}
	m = deliver(m, cmd)
	check("another day", m)

	s.fail(false, false)
	m = reload(m)
	if len(shown(m)) != 2 || strings.Contains(m.View(), "Could not load") {
		t.Errorf("after the server is back:\n%s", m.View())
	}

	// A failed reload of the day on screen keeps its list.
	s.fail(true, false)
	m = reload(m)
	if len(shown(m)) != 2 || !strings.Contains(m.View(), "Could not load: ") {
		t.Errorf("a failed reload:\n%s", m.View())
	}
}

func TestB17FailedChange(t *testing.T) {
	s, c := newClient(t)
	seedDays(s, 1)

	changes := []struct {
		name, warning string
		keys          []string
	}{
		{"toggle", "Failed to toggle", []string{" "}},
		{"add", "Failed to add", []string{"a", "z", "enter"}},
		{"edit", "Failed to edit", []string{"e", "enter"}},
		{"delete", "Failed to delete", []string{"d", "y"}},
	}
	for _, change := range changes {
		s.fail(false, false)
		m := reload(New(c))
		var cmd tea.Cmd
		for _, key := range change.keys {
			m, cmd = press(m, key)
		}
		s.fail(false, true)
		m = deliver(m, cmd)
		if len(shown(m)) != 2 || !strings.Contains(m.View(), "⚠ "+change.warning) {
			t.Errorf("%s: the list should stay, with a warning:\n%s", change.name, m.View())
		}
	}

	// The failure of a change made on another day is not about this one.
	s.fail(false, false)
	m := reload(New(c))
	m, toggle := press(m, " ")
	m, yesterday := press(m, "left")
	m = deliver(m, yesterday)
	s.fail(false, true)
	m = deliver(m, toggle)
	if v := m.View(); strings.Contains(v, "Failed to toggle") {
		t.Errorf("today's failure is shown on yesterday:\n%s", v)
	}
	checkDay(t, m, "after today's failed toggle")
}

func TestB18DeleteQuestionStaysWithItsTodo(t *testing.T) {
	s, c := newClient(t)
	s.add(0, "Write essay", 10)
	s.add(0, "Read", 20)
	m := reload(New(c))
	m, _ = press(m, "d")

	s.add(0, "Added on the phone", 1) // sorts above the one asked about
	m = reload(m)
	if !strings.Contains(m.View(), `Delete "Write essay"?`) {
		t.Fatalf("the question moved:\n%s", m.View())
	}
	m, cmd := press(m, "y")
	m = deliver(m, cmd)
	if got := strings.Join(shown(m), ","); got != "Added on the phone,Read" {
		t.Errorf("after y the list is %q", got)
	}
}

func TestB18DeletedElsewhereFirst(t *testing.T) {
	s, c := newClient(t)
	essay := s.add(0, "Write essay", 10)
	s.add(0, "Read", 20)
	m := reload(New(c))
	m, _ = press(m, "d")

	s.remove(essay)
	m = reload(m)
	if !strings.Contains(m.View(), `Delete "Write essay"?`) {
		t.Fatalf("the question moved:\n%s", m.View())
	}
	m, cmd := press(m, "y")
	m = deliver(m, cmd)
	if got := strings.Join(shown(m), ","); got != "Read" || strings.Contains(m.View(), "⚠") {
		t.Errorf("y should remove nothing else and show no warning:\n%s", m.View())
	}
}

func TestB18CursorStaysOnItsTodo(t *testing.T) {
	s, c := newClient(t)
	s.add(0, "Write essay", 10)
	read := s.add(0, "Read", 20)
	s.add(0, "Run", 30)
	m := reload(New(c))
	m, _ = press(m, "j")

	selected := func(m Model) string {
		for _, line := range strings.Split(m.View(), "\n") {
			if strings.Contains(line, "▸ ") {
				_, text, _ := strings.Cut(line, "] ")
				return text
			}
		}
		return ""
	}

	above := s.add(0, "Added on the phone", 1)
	m = reload(m)
	if got := selected(m); got != "Read" {
		t.Errorf("after an add above, the cursor is on %q", got)
	}
	s.remove(above)
	m = reload(m)
	if got := selected(m); got != "Read" {
		t.Errorf("after a removal above, the cursor is on %q", got)
	}
	s.remove(read)
	m = reload(m)
	if got := selected(m); got != "Run" {
		t.Errorf("when it is gone the cursor keeps its line, but is on %q", got)
	}
}

// Over many random lists and changes from elsewhere while the question is
// open: y removes the todo the question names, and no other.
func TestB18RandomReloadsDuringTheQuestion(t *testing.T) {
	s, c := newClient(t)
	for run := 0; run < 500; run++ {
		rng := rand.New(rand.NewSource(int64(run)))
		s.mu.Lock()
		s.rows = nil
		s.mu.Unlock()
		add := func() { s.add(0, fmt.Sprintf("t%d", rng.Int()), rng.Intn(1000)) }
		for i := rng.Intn(5) + 1; i > 0; i-- {
			add()
		}
		m := reload(New(c))
		for i := rng.Intn(6); i > 0; i-- {
			m, _ = press(m, "j")
		}
		asked := m.todos[m.cursor]
		m, _ = press(m, "d")
		for i := rng.Intn(6); i > 0; i-- {
			switch ids := s.ids(); {
			case rng.Intn(2) == 0 || len(ids) == 0:
				add()
			default:
				s.remove(ids[rng.Intn(len(ids))])
			}
			m = reload(m)
		}
		if want := fmt.Sprintf("Delete \"%s\"?", asked.Text); !strings.Contains(m.View(), want) {
			t.Fatalf("seed %d: want %s:\n%s", run, want, m.View())
		}
		var want []int
		for _, id := range s.ids() {
			if id != asked.ID {
				want = append(want, id)
			}
		}
		m, cmd := press(m, "y")
		if cmd == nil {
			t.Fatalf("seed %d: y did nothing", run)
		}
		m = deliver(m, cmd)
		if got := s.ids(); fmt.Sprint(got) != fmt.Sprint(want) {
			t.Fatalf("seed %d: left %v, want %v", run, got, want)
		}
	}
}
