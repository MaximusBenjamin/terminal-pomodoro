package log

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/api"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/common"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/testhome"
)

// fakeAccount is a made-up account: subjects and sessions, in memory.
type fakeAccount struct {
	mu       sync.Mutex
	habits   []fakeHabit
	sessions []fakeSession
	nextID   int
	// Each of these answers its requests with 500.
	failSessions, failHabits, failDelete bool
	patches                              int
	// mode is how the sessions table misbehaves: "down", "lost" (stored, the
	// reply dropped), "refuse" or "hang" (no answer, for 30 s). While hold is open, writes wait for it (at
	// most 3 s) and then fail.
	mode string
	hold chan struct{}
	held int // writes that have waited
	// failOlder fails the reading of every session, which pages by id; the
	// newest 100 still load. recents and pages count the two kinds of reading.
	failOlder      bool
	recents, pages int
}

type fakeHabit struct {
	ID       int    `json:"id"`
	Name     string `json:"name"`
	Color    string `json:"color"`
	Archived bool   `json:"archived"`
}

type fakeSession struct {
	ID       int        `json:"id"`
	HabitID  int        `json:"habit_id"`
	Planned  int        `json:"planned_minutes"`
	Actual   int        `json:"actual_seconds"`
	Overtime int        `json:"overtime_seconds"`
	Start    time.Time  `json:"start_time"`
	Habit    *fakeHabit `json:"habits,omitempty"`
}

func (a *fakeAccount) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	if a.mode == "hang" && r.URL.Path == "/rest/v1/sessions" {
		a.mu.Unlock()
		_, _ = io.Copy(io.Discard, r.Body)
		select {
		case <-r.Context().Done():
		case <-time.After(30 * time.Second):
		}
		return
	}
	hold := a.hold
	if hold != nil && r.Method != "GET" {
		a.held++
	}
	a.mu.Unlock()
	if hold != nil && r.Method != "GET" {
		select {
		case <-hold:
		case <-time.After(3 * time.Second):
		}
		http.Error(w, `{"message":"made-up failure"}`, 502)
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	fail := func() { http.Error(w, `{"message":"made-up failure"}`, 500) }
	id, _ := strconv.Atoi(strings.TrimPrefix(r.URL.Query().Get("id"), "eq."))
	if status, err := strconv.Atoi(a.mode); err == nil && r.URL.Path == "/rest/v1/sessions" {
		http.Error(w, `{"message":"made-up failure"}`, status)
		return
	}
	if a.mode == "down" && r.URL.Path == "/rest/v1/sessions" {
		http.Error(w, `{"message":"made-up failure"}`, 502)
		return
	}
	switch {
	case r.URL.Path == "/rest/v1/habits" && r.Method == "GET":
		if a.failHabits {
			fail()
			return
		}
		out := []fakeHabit{}
		for _, h := range a.habits {
			if !h.Archived {
				out = append(out, h)
			}
		}
		_ = json.NewEncoder(w).Encode(out)
	case r.URL.Path == "/rest/v1/sessions" && r.Method == "GET":
		if a.failSessions {
			fail()
			return
		}
		out := slices.Clone(a.sessions)
		// "Is it already there?" asks for one subject and start.
		if at, err := time.Parse(time.RFC3339, strings.TrimPrefix(r.URL.Query().Get("start_time"), "eq.")); err == nil {
			habit := r.URL.Query().Get("habit_id")
			out = slices.DeleteFunc(out, func(s fakeSession) bool {
				return !s.Start.Equal(at) || habit != "eq."+strconv.Itoa(s.HabitID)
			})
		}
		slices.SortStableFunc(out, func(x, y fakeSession) int { return y.Start.Compare(x.Start) })
		for i := range out {
			for _, h := range a.habits {
				if h.ID == out[i].HabitID {
					out[i].Habit = &h
				}
			}
		}
		w.Header().Set("Content-Range", fmt.Sprintf("*/%d", len(out)))
		q := r.URL.Query()
		if q.Get("order") == "id" { // a page of all of them
			if a.failOlder {
				fail()
				return
			}
			a.pages++
			slices.SortFunc(out, func(x, y fakeSession) int { return x.ID - y.ID })
			after, _ := strconv.Atoi(strings.TrimPrefix(q.Get("id"), "gt."))
			out = slices.DeleteFunc(out, func(s fakeSession) bool { return s.ID <= after })
		}
		if limit, err := strconv.Atoi(q.Get("limit")); err == nil {
			if limit == 100 {
				a.recents++
			}
			out = out[:min(limit, len(out))]
		}
		_ = json.NewEncoder(w).Encode(out)
	case r.URL.Path == "/rest/v1/sessions" && r.Method == "DELETE" && id != 0:
		if a.failDelete {
			fail()
			return
		}
		a.sessions = slices.DeleteFunc(a.sessions, func(s fakeSession) bool { return s.ID == id })
		w.WriteHeader(204)
	case r.URL.Path == "/rest/v1/sessions" && r.Method == "PATCH" && id != 0:
		a.patches++
		changed := []fakeSession{}
		for i := range a.sessions {
			if a.sessions[i].ID == id {
				_ = json.NewDecoder(r.Body).Decode(&a.sessions[i])
				changed = append(changed, a.sessions[i])
			}
		}
		_ = json.NewEncoder(w).Encode(changed)
	case r.URL.Path == "/rest/v1/sessions" && r.Method == "POST":
		var s fakeSession
		_ = json.NewDecoder(r.Body).Decode(&s)
		if a.mode == "refuse" {
			http.Error(w, `{"message":"test"}`, 400)
			return
		}
		a.nextID++
		s.ID = a.nextID
		a.sessions = append(a.sessions, s)
		if a.mode == "lost" {
			if conn, _, err := w.(http.Hijacker).Hijack(); err == nil {
				conn.Close()
			}
			return
		}
		w.WriteHeader(201)
	default:
		http.Error(w, "unexpected request "+r.Method+" "+r.URL.String(), 400)
	}
}

func (a *fakeAccount) set(f func()) {
	a.mu.Lock()
	defer a.mu.Unlock()
	f()
}

func (a *fakeAccount) habit(name string, archived bool) int {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.nextID++
	a.habits = append(a.habits, fakeHabit{ID: a.nextID, Name: name, Color: "#ff9e64", Archived: archived})
	return a.nextID
}

func (a *fakeAccount) session(habitID, secs int, start time.Time) int {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.nextID++
	a.sessions = append(a.sessions, fakeSession{ID: a.nextID, HabitID: habitID, Planned: 25, Actual: secs, Start: start})
	return a.nextID
}

func (a *fakeAccount) remove(id int) {
	a.set(func() {
		a.sessions = slices.DeleteFunc(a.sessions, func(s fakeSession) bool { return s.ID == id })
	})
}

func (a *fakeAccount) ids() []int {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := []int{}
	for _, s := range a.sessions {
		out = append(out, s.ID)
	}
	slices.Sort(out)
	return out
}

// rows is every session, to the byte.
func (a *fakeAccount) rows() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	b, _ := json.Marshal(a.sessions)
	return string(b)
}

func (a *fakeAccount) row(id int) fakeSession {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, s := range a.sessions {
		if s.ID == id {
			return s
		}
	}
	return fakeSession{}
}

func emptyHome(t *testing.T) {
	t.Helper()
	testhome.New(t)
}

// newFakeAccount serves a made-up account and returns a client signed in to
// it. Nothing can reach the real server: the address is the test server's.
func newFakeAccount(t *testing.T) (*fakeAccount, *api.Client) {
	t.Helper()
	emptyHome(t)
	a := &fakeAccount{}
	ts := httptest.NewServer(a)
	t.Cleanup(ts.Close)
	t.Setenv(api.EnvSupabaseURL, ts.URL)
	t.Setenv(api.EnvSupabaseAnonKey, "made-up-key")
	claims := base64.RawURLEncoding.EncodeToString([]byte(`{"sub":"made-up-user"}`))
	return a, api.NewClientWithToken("x." + claims + ".x")
}

// daysAgo is a whole minute in the past.
func daysAgo(days, hour, minute int) time.Time {
	d := time.Now().AddDate(0, 0, -days)
	return time.Date(d.Year(), d.Month(), d.Day(), hour, minute, 0, 0, time.Local)
}

// drive runs cmd and hands the Log what the app would.
func drive(m Model, cmd tea.Cmd) Model {
	if cmd == nil {
		return m
	}
	switch msg := cmd().(type) {
	case common.StatsRefreshMsg: // the app answers it by reloading the Log
		m, cmd = m.Update(common.LogRefreshMsg{})
		return drive(m, cmd)
	case nil:
		return m
	default:
		m, cmd = m.Update(msg)
		return drive(m, cmd)
	}
}

func open(c *api.Client) Model {
	m := New(c)
	m, _ = m.Update(tea.WindowSizeMsg{Width: 150, Height: 39})
	return drive(m, m.Init())
}

func reload(m Model) Model {
	m, cmd := m.Update(common.LogRefreshMsg{})
	return drive(m, cmd)
}

func press(m Model, keys ...string) Model {
	for _, k := range keys {
		msg := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)}
		switch k {
		case "enter":
			msg = tea.KeyMsg{Type: tea.KeyEnter}
		case "esc":
			msg = tea.KeyMsg{Type: tea.KeyEsc}
		}
		var cmd tea.Cmd
		m, cmd = m.Update(msg)
		m = drive(m, cmd)
	}
	return m
}

func screen(m Model) string { return ansi.Strip(m.View()) }

// question is the line asking about a delete, or "".
func question(m Model) string {
	for _, line := range strings.Split(screen(m), "\n") {
		if strings.Contains(line, `Delete "`) {
			return strings.TrimSpace(line)
		}
	}
	return ""
}

// selectSession moves the cursor to a session.
func selectSession(t *testing.T, m Model, id int) Model {
	t.Helper()
	for range len(m.sessions) {
		if m.sessions[m.cursor].ID == id {
			return m
		}
		m = press(m, "j")
	}
	t.Fatalf("no session %d in the list", id)
	return m
}

// --- B5: the delete question stays with its session ---

func TestB5QuestionStaysWithItsSession(t *testing.T) {
	// How the list can change under an open question. The app sends the same
	// reload for the 30-second refresh, a queued upload and a session end.
	ways := map[string]func(m Model, change func()) Model{
		"reload while the question is open": func(m Model, change func()) Model {
			m = press(m, "d")
			change()
			return reload(m)
		},
		"reload under way when d is pressed": func(m Model, change func()) Model {
			change()
			m, slow := m.Update(common.LogRefreshMsg{})
			m = press(m, "d")
			return drive(m, slow)
		},
	}
	for name, way := range ways {
		t.Run(name, func(t *testing.T) {
			a, c := newFakeAccount(t)
			maths, art := a.habit("Maths", false), a.habit("Art", false)
			first := a.session(maths, 42*60, daysAgo(1, 5, 35))
			older := a.session(maths, 25*60, daysAgo(2, 9, 0))
			m := open(c)
			var added int
			m = way(m, func() { added = a.session(art, 70*60, daysAgo(0, 0, 1).Add(-time.Minute)) })

			if q := question(m); !strings.Contains(q, "Maths (0.7h)") {
				t.Fatalf("question is %q, want the Maths session", q)
			}
			m = press(m, "y")
			if got, want := a.ids(), []int{older, added}; !slices.Equal(got, want) {
				t.Fatalf("after y the account has %v, want %v (deleted: %d)", got, want, first)
			}
		})
	}
}

func TestB5DeletedElsewhereFirst(t *testing.T) {
	a, c := newFakeAccount(t)
	maths, art := a.habit("Maths", false), a.habit("Art", false)
	first := a.session(maths, 42*60, daysAgo(1, 5, 35))
	other := a.session(art, 70*60, daysAgo(2, 18, 58))
	m := press(open(c), "d")
	a.remove(first)
	m = reload(m)
	if q := question(m); !strings.Contains(q, "Maths (0.7h)") {
		t.Fatalf("question is %q, want the Maths session", q)
	}
	m = press(m, "y")
	if got := a.ids(); !slices.Equal(got, []int{other}) {
		t.Fatalf("after y the account has %v, want only %d", got, other)
	}
	if strings.Contains(screen(m), "⚠") {
		t.Fatalf("y on a session that is gone gave a warning:\n%s", screen(m))
	}
}

func TestB5CursorStaysOnItsSession(t *testing.T) {
	a, c := newFakeAccount(t)
	maths := a.habit("Maths", false)
	a.session(maths, 60, daysAgo(1, 10, 0))
	chosen := a.session(maths, 60, daysAgo(2, 10, 0))
	next := a.session(maths, 60, daysAgo(3, 10, 0))
	m := selectSession(t, open(c), chosen)

	a.session(maths, 60, daysAgo(0, 0, 1).Add(-time.Hour))
	m = reload(m)
	if got := m.sessions[m.cursor].ID; got != chosen {
		t.Fatalf("after a reload the cursor is on session %d, want %d", got, chosen)
	}
	line := m.cursor
	a.remove(chosen)
	m = reload(m)
	if m.cursor != line || m.sessions[m.cursor].ID != next {
		t.Fatalf("session gone: cursor on line %d, want line %d", m.cursor, line)
	}
}

// TestB5Generated changes the list at random, with reloads that arrive late,
// around d and y. Always: the question does not change, y removes the session
// it names and no other, and a reload keeps the cursor on its session, or on
// its line when the session is gone.
func TestB5Generated(t *testing.T) {
	a, c := newFakeAccount(t)
	maths := a.habit("Maths", false)
	const runs = 600
	for seed := range runs {
		r := rand.New(rand.NewSource(int64(seed)))
		a.set(func() { a.sessions = nil })
		add := func() {
			a.session(maths, 60*(1+r.Intn(900)), daysAgo(1+r.Intn(20), r.Intn(24), r.Intn(60)))
		}
		for range 1 + r.Intn(6) {
			add()
		}
		m := open(c)
		var late []tea.Msg // replies to reloads that are still on their way

		deliver := func(msg tea.Msg) {
			if msg == nil {
				return
			}
			id, line := 0, m.cursor
			if m.cursor < len(m.sessions) {
				id = m.sessions[m.cursor].ID
			}
			m, _ = m.Update(msg)
			want := min(line, max(0, len(m.sessions)-1))
			if i := slices.IndexFunc(m.sessions, func(s api.SessionWithHabit) bool { return s.ID == id }); i >= 0 {
				want = i
			}
			if m.cursor != want {
				t.Fatalf("seed %d: after a reload the cursor is on line %d, want %d", seed, m.cursor, want)
			}
		}
		churn := func() {
			for range r.Intn(8) {
				switch r.Intn(6) {
				case 0:
					add()
				case 1:
					if ids := a.ids(); len(ids) > 0 {
						a.remove(ids[r.Intn(len(ids))])
					}
				case 2: // a reload starts
					late = append(late, m.loadData())
				case 3, 4: // one of them arrives, in any order
					if len(late) > 0 {
						i := r.Intn(len(late))
						msg := late[i]
						late = slices.Delete(late, i, i+1)
						deliver(msg)
					}
				case 5:
					if m.mode == modeNormal {
						m = press(m, []string{"j", "k"}[r.Intn(2)])
					}
				}
			}
		}

		churn()
		if len(m.sessions) == 0 {
			continue
		}
		chosen := m.sessions[m.cursor].ID
		m = press(m, "d")
		asked := question(m)
		churn()
		if got := question(m); got != asked {
			t.Fatalf("seed %d: the question changed from %q to %q", seed, asked, got)
		}
		want := slices.DeleteFunc(a.ids(), func(id int) bool { return id == chosen })
		if _, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("y")}); cmd != nil {
			cmd() // the delete runs beside the program
		}
		if got := a.ids(); !slices.Equal(got, want) {
			t.Fatalf("seed %d: y on %q left %v, want %v", seed, asked, got, want)
		}
	}
}

// --- B6: editing ---

func TestB6EnterWithoutAChangeSavesNothing(t *testing.T) {
	cases := []struct {
		name, subject string
		archived      bool
		secs          int
	}{
		{"42 seconds", "Maths", false, 42},
		{"archived subject", "Old", true, 1812},
		{"subject SAT", "SAT", false, 1812},
		{"ordinary", "Maths", false, 1812},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			a, c := newFakeAccount(t)
			id := a.habit(tc.subject, tc.archived)
			a.habit("Art", false)
			a.session(id, tc.secs, daysAgo(3, 14, 5).Add(37*time.Second))
			m := open(c)
			before := a.rows()
			m = press(m, "e", "enter")
			if m.IsEditing() {
				t.Fatalf("the editor stayed open:\n%s", screen(m))
			}
			if a.patches != 0 || a.rows() != before {
				t.Fatalf("%d PATCH requests; rows %s, were %s", a.patches, a.rows(), before)
			}
		})
	}
}

// The same without an account: the offline file stays as it is, to the byte.
func TestB6OfflineFileUntouched(t *testing.T) {
	emptyHome(t)
	t.Setenv(api.EnvSupabaseURL, "http://127.0.0.1:1")
	t.Setenv(api.EnvSupabaseAnonKey, "made-up-key")
	c, err := api.NewOfflineClient()
	if err != nil {
		t.Fatal(err)
	}
	old, err := c.AddHabit("Old", "#ff9e64")
	if err != nil {
		t.Fatal(err)
	}
	if err := c.CreateManualSession(old, daysAgo(3, 14, 5), daysAgo(3, 14, 6), 42); err != nil {
		t.Fatal(err)
	}
	if err := c.ArchiveHabit(old); err != nil {
		t.Fatal(err)
	}
	file := func() []byte {
		dir, err := api.DataDir()
		if err != nil {
			t.Fatal(err)
		}
		b, err := os.ReadFile(filepath.Join(dir, "offline.json"))
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	before := file()
	m := press(open(c), "e", "enter")
	if m.IsEditing() {
		t.Fatalf("the editor stayed open:\n%s", screen(m))
	}
	if !bytes.Equal(file(), before) {
		t.Fatalf("offline.json changed:\n%s\nwas:\n%s", file(), before)
	}
}

func TestB6ChangeTheTimeOfAnArchivedSubject(t *testing.T) {
	a, c := newFakeAccount(t)
	old := a.habit("Old", true)
	a.habit("Art", false)
	id := a.session(old, 1812, daysAgo(3, 14, 5))
	m := press(open(c), "e")
	m.input.SetValue(strings.Replace(m.input.Value(), "14:05", "15:10", 1))
	m = press(m, "enter")
	if m.IsEditing() {
		t.Fatalf("not saved:\n%s", screen(m))
	}
	got := a.row(id)
	if got.HabitID != old || got.Actual != 1812 || !got.Start.Equal(daysAgo(3, 15, 10)) {
		t.Fatalf("saved %+v, want the archived subject, 1812 s, 15:10", got)
	}
}

// TestB6Generated changes only the start time of random sessions, among
// subjects with difficult names, some archived. Always: saved, on the same
// subject, with the same length to the second.
func TestB6Generated(t *testing.T) {
	a, c := newFakeAccount(t)
	names := []string{"SAT", "May", "5 am club", "Mathematics", "Mathematics II"}
	for seed := range 500 {
		r := rand.New(rand.NewSource(int64(seed)))
		a.set(func() { a.habits, a.sessions = nil, nil })
		own := r.Intn(len(names))
		var ownID int
		for i, n := range names {
			archived := r.Intn(3) == 0
			if id := a.habit(n, archived); i == own {
				ownID = id
			}
		}
		secs := 1 + r.Intn(59)
		if r.Intn(2) == 0 {
			secs = 60 + r.Intn(maxSessionSecs-59)
		}
		day, hour := 2+r.Intn(20), 4+r.Intn(4)
		id := a.session(ownID, secs, daysAgo(day, hour, 0))
		m := press(open(c), "e")
		text := m.input.Value()
		changed := strings.Replace(text, fmt.Sprintf(" %02d:00 ", hour), fmt.Sprintf(" %02d:30 ", hour), 1)
		m.input.SetValue(changed)
		m = press(m, "enter")
		got := a.row(id)
		if m.IsEditing() || got.HabitID != ownID || got.Actual != secs || !got.Start.Equal(daysAgo(day, hour, 30)) {
			t.Fatalf("seed %d: %q on %q: habit %d (want %d), %d s (want %d), start %v\n%s",
				seed, changed, names[own], got.HabitID, ownID, got.Actual, secs, got.Start, screen(m))
		}
	}
}

// --- B7: the Log after a failure ---

func TestB7FailedReloadKeepsTheSessions(t *testing.T) {
	a, c := newFakeAccount(t)
	maths := a.habit("Maths", false)
	a.session(maths, 1800, daysAgo(1, 10, 0))
	m := open(c)
	a.set(func() { a.failSessions, a.failHabits = true, true })
	m = reload(m)
	s := screen(m)
	if !strings.Contains(s, "Maths") || strings.Contains(s, "No sessions yet") || !strings.Contains(s, "Could not load: ") {
		t.Fatalf("want the session and a warning:\n%s", s)
	}
	m = press(m, "j")
	if !strings.Contains(screen(m), "Could not load: ") {
		t.Fatalf("a key removed the warning while the list is old:\n%s", screen(m))
	}
	a.set(func() { a.failSessions, a.failHabits = false, false })
	if s := screen(reload(m)); strings.Contains(s, "Could not load") {
		t.Fatalf("the warning stayed after a good reload:\n%s", s)
	}
}

func TestB7FirstLoadFails(t *testing.T) {
	a, c := newFakeAccount(t)
	a.failSessions = true
	if s := screen(open(c)); !strings.Contains(s, "Could not load: ") {
		t.Fatalf("no warning:\n%s", s)
	}
}

func TestB7OnlyTheSubjectsFail(t *testing.T) {
	a, c := newFakeAccount(t)
	maths, art := a.habit("Maths", false), a.habit("Art", false)
	a.session(maths, 1800, daysAgo(2, 10, 0))
	m := open(c)
	a.session(art, 1800, daysAgo(1, 10, 0))
	a.set(func() { a.failHabits = true })
	m = reload(m)
	s := screen(m)
	if !strings.Contains(s, "Art") || !strings.Contains(s, "Could not load: ") {
		t.Fatalf("want the new session and a warning:\n%s", s)
	}
	m = press(m, "a")
	m.input.SetValue("30m maths yesterday")
	m = press(m, "enter")
	if m.IsEditing() || len(a.ids()) != 3 {
		t.Fatalf("the subjects were lost:\n%s", screen(m))
	}
}

func TestB7FailedDeleteStaysUntilTheNextKey(t *testing.T) {
	a, c := newFakeAccount(t)
	maths := a.habit("Maths", false)
	a.session(maths, 1800, daysAgo(1, 10, 0))
	a.session(maths, 1800, daysAgo(2, 10, 0))
	m := open(c)
	a.set(func() { a.failDelete = true })
	m = press(m, "d", "y") // and the reload that follows
	m = reload(m)
	if s := screen(m); !strings.Contains(s, "⚠ Failed to delete session") {
		t.Fatalf("the failed delete is not shown:\n%s", s)
	}
	m = press(m, "j")
	if s := screen(m); strings.Contains(s, "Failed to delete") {
		t.Fatalf("the warning stayed after a key:\n%s", s)
	}
}

func TestB7ColumnsLineUp(t *testing.T) {
	was := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.TrueColor)
	t.Cleanup(func() { lipgloss.SetColorProfile(was) })

	a, c := newFakeAccount(t)
	// 9, 11, 3 and 14 characters, and one that is wider than it is long.
	names := []string{"Economics", "Mathematics", "Art", "Home economics", "数学"}
	for i, n := range names {
		a.session(a.habit(n, false), []int{42, 1800, 3900, 57600, 60}[i], daysAgo(i+1, 10, 0))
	}
	m := open(c)
	if !strings.Contains(m.View(), "\x1b[") {
		t.Fatal("the screen has no colours, so this proves nothing")
	}
	columns := map[string][]int{}
	for _, line := range strings.Split(screen(m), "\n") {
		for i, n := range names {
			if at := strings.Index(line, n); at >= 0 {
				duration := common.Hours([]float64{42, 1800, 3900, 57600, 60}[i] / 3600)
				end := strings.LastIndex(line, duration)
				columns["name"] = append(columns["name"], lipgloss.Width(line[:at]))
				columns["time spent"] = append(columns["time spent"], lipgloss.Width(line[:end]))
			}
		}
	}
	for column, at := range columns {
		if len(at) != len(names) || slices.Min(at) != slices.Max(at) {
			t.Errorf("the %s column does not line up: %v\n%s", column, at, screen(m))
		}
	}
	if len(columns) != 2 {
		t.Fatalf("no sessions on screen:\n%s", screen(m))
	}
}

// leftOnThisComputer is what waits or was refused.
func leftOnThisComputer(t *testing.T, c *api.Client) (pending int, refused []string) {
	t.Helper()
	dir, err := api.DataDir()
	if err != nil {
		t.Fatal(err)
	}
	refused, _ = filepath.Glob(filepath.Join(dir, "refused_sessions_*.json"))
	return c.PendingSessions(), refused
}

// enter opens the add field, types text and presses enter.
func enter(m Model, text string) Model {
	m = press(m, "a")
	m.input.SetValue(text)
	return press(m, "enter")
}

const keptLine = "Offline: session kept on this computer, will save when back online"

func (a *fakeAccount) starts() []time.Time {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := []time.Time{}
	for _, s := range a.sessions {
		out = append(out, s.Start)
	}
	slices.SortFunc(out, func(x, y time.Time) int { return x.Compare(y) })
	return out
}

// B27: a reply lost, or no server: the field closes with the offline text, and
// the session is in the account once.
func TestB27HandLoggedOnce(t *testing.T) {
	for _, mode := range []string{"lost", "down"} {
		t.Run(mode, func(t *testing.T) {
			a, c := newFakeAccount(t)
			a.habit("math", false)
			m := open(c)
			a.set(func() { a.mode = mode })
			m = enter(m, "30m math")
			if m.IsEditing() || !strings.Contains(screen(m), keptLine) {
				t.Errorf("want the field closed with the offline text:\n%s", screen(m))
			}
			if m.IsEditing() {
				m = press(m, "enter") // what one does when it did not work
			}
			a.set(func() { a.mode = "" })
			c.SendPending() // what the app does 30 s later
			if n := len(a.ids()); n != 1 {
				t.Errorf("%d sessions in the account, want 1", n)
			}
			if pending, _ := leftOnThisComputer(t, c); pending != 0 {
				t.Errorf("%d still waiting", pending)
			}
		})
	}
}

// B27: with a server that does not answer, enter returns at once, the field
// says so and ignores a second enter, and esc frees the keys. The result then
// shows as a line.
func TestB27KeysKeepWorking(t *testing.T) {
	a, c := newFakeAccount(t)
	maths := a.habit("math", false)
	a.session(maths, 600, daysAgo(2, 9, 0))
	m := open(c)
	hold := make(chan struct{})
	a.set(func() { a.hold = hold })
	m = press(m, "a")
	m.input.SetValue("30m math")

	began := time.Now()
	m, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if took := time.Since(began); took > 200*time.Millisecond {
		t.Fatalf("enter took %v", took)
	}
	ended := make(chan tea.Msg, 1)
	go func() { ended <- cmd() }()
	for waiting := 0; waiting == 0; time.Sleep(time.Millisecond) {
		a.set(func() { waiting = a.held })
	}
	if !strings.Contains(screen(m), "Add: Saving…") {
		t.Errorf("no Saving…:\n%s", screen(m))
	}
	if again, second := m.Update(tea.KeyMsg{Type: tea.KeyEnter}); second != nil || !again.IsEditing() {
		t.Error("a second enter did something")
	}
	m = press(m, "esc")
	if m.IsEditing() {
		t.Fatal("esc did not close the field")
	}
	m = press(m, "a", "esc", "j", "k")
	close(hold)
	a.set(func() { a.hold = nil })
	msg := <-ended
	m = drive(m, func() tea.Msg { return msg })
	if !strings.Contains(screen(m), keptLine) {
		t.Errorf("the result is not shown:\n%s", screen(m))
	}
	if m = press(m, "j"); strings.Contains(screen(m), keptLine) {
		t.Errorf("the line stayed after a key:\n%s", screen(m))
	}
	c.SendPending()
	if n := len(a.ids()); n != 2 {
		t.Errorf("%d sessions in the account, want 2", n)
	}
}

// B27: a refused session stays in the field with the reason, and nothing is
// left in the files. Entered again it starts when it would have.
func TestB27RefusedStaysInTheField(t *testing.T) {
	a, c := newFakeAccount(t)
	a.habit("math", false)
	m := open(c)
	a.set(func() { a.mode = "refuse" })
	m = enter(m, "30m math 9:00 yesterday")
	if !m.IsEditing() || !strings.Contains(screen(m), "30m math 9:00 yesterday") || !strings.Contains(screen(m), "Could not save session: test") {
		t.Fatalf("want the text and the reason:\n%s", screen(m))
	}
	if pending, refused := leftOnThisComputer(t, c); pending != 0 || len(refused) != 0 {
		t.Errorf("left on this computer: %d waiting, %v", pending, refused)
	}
	a.set(func() { a.mode = "" })
	m = press(m, "enter")
	if got := a.starts(); m.IsEditing() || len(got) != 1 || !got[0].Equal(daysAgo(1, 9, 0)) {
		t.Errorf("saved with starts %v", got)
	}
}

// B27: refused after esc: the reason is a line in the Log.
func TestB27RefusedAfterEsc(t *testing.T) {
	a, c := newFakeAccount(t)
	a.habit("math", false)
	m := open(c)
	a.set(func() { a.mode = "refuse" })
	m = press(m, "a")
	m.input.SetValue("30m math")
	m, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if cmd == nil {
		t.Fatal("nothing to run")
	}
	m = press(m, "esc")
	m = drive(m, cmd)
	if m.IsEditing() || !strings.Contains(screen(m), "Could not save session: test") {
		t.Errorf("want a line in the Log:\n%s", screen(m))
	}
}

// B28: without a typed time the same entry twice is two sessions side by side,
// also with no server, when the second reply is lost, and before the list has
// reloaded (then the server's sessions show the first).
func TestB28TwiceSideBySide(t *testing.T) {
	const text = "30m math yesterday"
	for _, mode := range []string{"online", "down", "second lost", "not reloaded"} {
		t.Run(mode, func(t *testing.T) {
			a, c := newFakeAccount(t)
			a.habit("math", false)
			m := open(c)
			switch mode {
			case "down":
				a.set(func() { a.mode = "down" })
				m = enter(enter(m, text), text)
			case "second lost":
				m = enter(m, text)
				a.set(func() { a.mode = "lost" })
				m = enter(m, text)
			case "not reloaded":
				m = press(m, "a")
				m.input.SetValue(text)
				m, first := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
				if first != nil {
					first() // saved, but the Log never hears of it
				}
				m = press(m, "esc")
				enter(m, text)
			default:
				m = enter(enter(m, text), text)
			}
			a.set(func() { a.mode = "" })
			c.SendPending()
			got := a.starts()
			want := []time.Time{daysAgo(1, 11, 0), daysAgo(1, 11, 30)}
			if notes := c.OverlapNotes(); !slices.EqualFunc(got, want, time.Time.Equal) || len(notes) != 0 {
				t.Errorf("starts in the account %v with messages %+v, want 11:00 and 11:30 yesterday", got, notes)
			}
		})
	}
}

// The rule behind B27 and B28, over made-up runs: whatever the server does, and
// in whatever order the saves and the 30-second sends run, an entry that was not
// refused every time is in the account exactly once, and no two share a start.
func TestB28Generated(t *testing.T) {
	entries := []struct {
		text, habit string
		start       time.Time
	}{
		{"30m math 9:00 yesterday", "math", daysAgo(1, 9, 0)},
		{"30m math 10:00 yesterday", "math", daysAgo(1, 10, 0)},
		{"30m art 11:00 yesterday", "art", daysAgo(1, 11, 0)},
	}
	for seed := range 200 {
		t.Run(strconv.Itoa(seed), func(t *testing.T) {
			r := rand.New(rand.NewSource(int64(seed)))
			a, c := newFakeAccount(t)
			ids := map[string]int{"math": a.habit("math", false), "art": a.habit("art", false)}
			m := open(c)
			now := "" // the server's mode
			mode := func(modes ...string) {
				now = modes[r.Intn(len(modes))]
				a.set(func() { a.mode = now })
			}
			want := make([]int, len(entries))
			// late are saves that esc left behind: they run in any order.
			type save struct {
				entry int
				cmd   tea.Cmd
			}
			var late []save
			deliver := func(entry int, msg tea.Msg) {
				if now != "refuse" { // the mode it was saved under
					want[entry]++
				}
				m = drive(m, func() tea.Msg { return msg })
			}
			for range 2 + r.Intn(7) {
				mode("", "down", "lost", "refuse")
				if m.IsEditing() { // a refused text is still in its field
					m = press(m, "esc")
				}
				i := r.Intn(len(entries))
				m = press(m, "a")
				m.input.SetValue(entries[i].text)
				var cmd tea.Cmd
				m, cmd = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
				if cmd == nil {
					t.Fatalf("nothing to save:\n%s", screen(m))
				}
				if r.Intn(3) == 0 {
					m = press(m, "esc")
					late = append(late, save{i, cmd})
				} else {
					deliver(i, cmd())
				}
				if len(late) > 0 && r.Intn(3) == 0 {
					j := r.Intn(len(late))
					s := late[j]
					late = slices.Delete(late, j, j+1)
					deliver(s.entry, s.cmd())
				}
				if r.Intn(3) == 0 {
					mode("", "down", "lost")
					c.SendPending()
				}
				if r.Intn(2) == 0 && !m.IsEditing() {
					mode("", "down")
					m = reload(m)
				}
			}
			mode("", "down", "lost", "refuse")
			msgs := make([]tea.Msg, len(late)) // the rest at the same time
			var wg sync.WaitGroup
			for j, s := range late {
				wg.Add(1)
				go func() {
					defer wg.Done()
					msgs[j] = s.cmd()
				}()
			}
			wg.Wait()
			for j, s := range late {
				deliver(s.entry, msgs[j])
			}
			a.set(func() { a.mode = "" })
			c.SendPending()

			for i := range want {
				want[i] = min(want[i], 1) // typed again, it is the same time
			}
			got := make([]int, len(entries))
			seen := map[[2]int64]bool{} // subject and start
			a.set(func() {
				for _, s := range a.sessions {
					if key := [2]int64{int64(s.HabitID), s.Start.Unix()}; seen[key] {
						t.Errorf("two sessions start at %v", s.Start)
					} else {
						seen[key] = true
					}
					for i, e := range entries {
						if after := s.Start.Sub(e.start); s.HabitID == ids[e.habit] && after >= 0 && after < time.Minute {
							got[i]++
						}
					}
				}
			})
			if !slices.Equal(got, want) || len(seen) != want[0]+want[1]+want[2] {
				t.Errorf("in the account per entry %v (%d in all), want %v", got, len(seen), want)
			}
			if pending, _ := leftOnThisComputer(t, c); pending != 0 {
				t.Errorf("%d still waiting", pending)
			}
		})
	}
}

// Changing and deleting do not freeze either. A failed change keeps its text,
// a failed delete says so, and both can be left with esc.
func TestF12ChangeAndDeleteDoNotFreeze(t *testing.T) {
	a, c := newFakeAccount(t)
	maths := a.habit("math", false)
	id := a.session(maths, 600, daysAgo(2, 9, 0))
	m := open(c)
	quick := func(m Model, key tea.KeyMsg) (Model, tea.Cmd) {
		t.Helper()
		began := time.Now()
		m, cmd := m.Update(key)
		if took := time.Since(began); took > 200*time.Millisecond || cmd == nil {
			t.Fatalf("%q took %v", key.String(), took)
		}
		return m, cmd
	}
	enterKey := tea.KeyMsg{Type: tea.KeyEnter}
	yes := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("y")}
	// fail runs cmd against a server that fails every write.
	fail := func(cmd tea.Cmd) tea.Cmd {
		hold := make(chan struct{})
		close(hold)
		a.set(func() { a.hold = hold })
		msg := cmd()
		a.set(func() { a.hold = nil })
		return func() tea.Msg { return msg }
	}

	m = press(m, "e")
	m.input.SetValue("20m math 9:00 " + daysAgo(2, 9, 0).Format("2006-01-02"))
	m, cmd := quick(m, enterKey)
	if !strings.Contains(screen(m), "Edit: Saving…") {
		t.Errorf("no Saving…:\n%s", screen(m))
	}
	m = drive(m, fail(cmd))
	if !m.IsEditing() || !strings.Contains(screen(m), "20m math") || !strings.Contains(screen(m), "Could not save session: ") {
		t.Errorf("the text of a failed change did not stay:\n%s", screen(m))
	}
	m = press(m, "enter")
	if m.IsEditing() || a.row(id).Actual != 1200 {
		t.Errorf("not changed: %+v\n%s", a.row(id), screen(m))
	}

	m = press(m, "d")
	m, cmd = quick(m, yes)
	if !strings.Contains(screen(m), "Deleting…") {
		t.Errorf("no Deleting…:\n%s", screen(m))
	}
	if _, again := m.Update(yes); again != nil {
		t.Error("y asked for the delete twice")
	}
	m = press(m, "x")
	if strings.Contains(screen(m), "Deleting…") {
		t.Errorf("the question stayed:\n%s", screen(m))
	}
	m = drive(m, fail(cmd))
	if !strings.Contains(screen(m), "Failed to delete session") || len(a.ids()) != 1 {
		t.Errorf("want the failure shown:\n%s", screen(m))
	}
	m = press(m, "d", "y")
	if len(a.ids()) != 0 || strings.Contains(screen(m), "Failed") {
		t.Errorf("not deleted:\n%s", screen(m))
	}
}

// Without an account a hand-logged session is saved at once, the same time
// typed twice is refused the second time, and nothing is said about being
// offline.
func TestF12HandLogInOfflineUse(t *testing.T) {
	emptyHome(t)
	t.Setenv(api.EnvSupabaseURL, "http://127.0.0.1:1")
	t.Setenv(api.EnvSupabaseAnonKey, "made-up-key")
	c, err := api.NewOfflineClient()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.AddHabit("math", "#ff9e64"); err != nil {
		t.Fatal(err)
	}
	m := enter(open(c), "30m math 9:00 yesterday")
	if m.IsEditing() || strings.Contains(screen(m), "Offline:") {
		t.Errorf("\n%s", screen(m))
	}
	m = enter(m, "30m math 9:00 yesterday")
	all, err := c.AllSessionsWithHabits()
	if err != nil || len(all) != 1 || len(c.OverlapNotes()) != 0 {
		t.Errorf("%v %+v", err, all)
	}
	if !m.IsEditing() || !strings.Contains(screen(m), "That overlaps math 09:00-09:30") || strings.Contains(screen(m), "Offline:") {
		t.Errorf("\n%s", screen(m))
	}
}

// T5: the field takes the width of the window, and a resize while typing
// keeps the text and the cursor.
func TestResizeWhileTyping(t *testing.T) {
	_, c := newFakeAccount(t)
	m := press(open(c), "a")
	m.input.SetValue(strings.Repeat("x", 45) + "Z")
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyLeft})
	at := m.input.Position()
	m, _ = m.Update(tea.WindowSizeMsg{Width: 32, Height: 6})
	if m.input.Value() != strings.Repeat("x", 45)+"Z" || m.input.Position() != at {
		t.Errorf("text %q, cursor %d, was %d", m.input.Value(), m.input.Position(), at)
	}
	if w := lipgloss.Width(m.input.View()); w > 32 || !strings.Contains(ansi.Strip(m.input.View()), "xZ") {
		t.Errorf("the field is %d wide: %q", w, ansi.Strip(m.input.View()))
	}
}

// --- T6: the Log reaches the oldest session ---

// longLog is an account with n sessions, an hour apart, and their ids, newest
// first.
func longLog(t *testing.T, n int) (*fakeAccount, *api.Client, []int) {
	t.Helper()
	a, c := newFakeAccount(t)
	habit := a.habit("math", false)
	newest := time.Now().Truncate(time.Minute).Add(-time.Hour)
	ids := make([]int, n)
	for i := n - 1; i >= 0; i-- {
		ids[i] = a.session(habit, 600, newest.Add(-time.Duration(i)*time.Hour))
	}
	return a, c, ids
}

// times presses a key n times.
func times(m Model, key string, n int) Model {
	for range n {
		m = press(m, key)
	}
	return m
}

// on is the id of the selected session.
func on(m Model) int { return m.sessions[m.cursor].ID }

const loadingLine = "loading older sessions…"

func TestEverySessionIsReached(t *testing.T) {
	for _, n := range []int{1, 99, 100, 101, 130, 2500} {
		a, c, ids := longLog(t, n)
		m := open(c)
		for i := 1; i < n; i++ {
			if m = press(m, "j"); on(m) != ids[i] {
				t.Fatalf("%d sessions, %d times j: on %d, want %d", n, i, on(m), ids[i])
			}
		}
		if m = press(m, "j"); on(m) != ids[0] {
			t.Errorf("%d sessions: j at the end does not go to the first", n)
		}
		if m = press(m, "k"); on(m) != ids[n-1] {
			t.Errorf("%d sessions: k on the first row does not go to the oldest", n)
		}
		want := 0 // one reading of all of them, a page per 1,000
		if n >= 100 {
			want = n/1000 + 1
		}
		if a.pages != want {
			t.Errorf("%d sessions: %d pages read, want %d", n, a.pages, want)
		}

		// From a fresh start, k alone.
		a.pages = 0
		m = open(c)
		if m = press(m, "k"); on(m) != ids[n-1] {
			t.Errorf("%d sessions: k at once is on %d, want the oldest", n, on(m))
		}
		if strings.Contains(screen(m), loadingLine) {
			t.Errorf("%d sessions: still says it is loading", n)
		}
	}
}

func TestLoadingOlderIsSaid(t *testing.T) {
	_, c, ids := longLog(t, 130)
	m := open(c)
	m, load := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("k")})
	lines := strings.Split(screen(m), "\n")
	if !strings.Contains(lines[len(lines)-1], loadingLine) || on(m) != ids[0] {
		t.Fatalf("while loading:\n%s", screen(m))
	}
	// Moving on meanwhile takes back the wish for the oldest.
	m = press(m, "j")
	m = drive(m, load)
	if on(m) != ids[1] || len(m.sessions) != 130 || strings.Contains(screen(m), loadingLine) {
		t.Errorf("on %d of %d:\n%s", on(m), len(m.sessions), screen(m))
	}
}

func TestLoadingOlderFails(t *testing.T) {
	for _, key := range []string{"j", "k"} {
		a, c, ids := longLog(t, 130)
		m := open(c)
		a.set(func() { a.failOlder = true })
		if key == "j" {
			m = times(m, "j", 99)
		} else {
			m = press(m, "k")
		}
		for try := range 2 {
			if len(m.sessions) != 100 || !strings.Contains(screen(m), "Could not load: made-up failure") ||
				strings.Contains(screen(m), loadingLine) || try > 0 && on(m) != ids[map[string]int{"j": 99, "k": 0}[key]] {
				t.Fatalf("%s: %d sessions, on %d:\n%s", key, len(m.sessions), m.cursor, screen(m))
			}
			m = press(m, key) // the next press there tries again
		}
		a.set(func() { a.failOlder = false })
		m = press(m, key)
		want := map[string]int{"j": 99, "k": 129}[key]
		if len(m.sessions) != 130 || on(m) != ids[want] || strings.Contains(screen(m), "Could not load") {
			t.Errorf("%s: %d sessions, row %d:\n%s", key, len(m.sessions), m.cursor, screen(m))
		}
	}
}

func TestReloadKeepsTheOlderSessions(t *testing.T) {
	a, c, ids := longLog(t, 130)
	m := times(open(c), "j", 120)
	other := func() { a.session(a.habits[0].ID, 600, time.Now().Add(-10*time.Minute)) }
	other()
	if m = reload(m); on(m) != ids[120] || len(m.sessions) != 131 {
		t.Errorf("row %d of %d is on %d, want %d", m.cursor, len(m.sessions), on(m), ids[120])
	}
	a.remove(ids[120])
	row := m.cursor
	if m = reload(m); m.cursor != row || on(m) != ids[121] {
		t.Errorf("selected one gone: row %d is on %d, want row %d on %d", m.cursor, on(m), row, ids[121])
	}

	// Near the top only the newest 100 are asked for.
	m = times(m, "k", m.cursor-5)
	a.pages, a.recents = 0, 0
	if m = reload(m); a.pages != 0 || a.recents != 1 || len(m.sessions) != 100 {
		t.Errorf("row 5: %d pages, %d readings of the newest, %d sessions", a.pages, a.recents, len(m.sessions))
	}
}

// Replies can arrive in any order; none may cut the list under the cursor.
func TestLateReloadKeepsTheOlderSessions(t *testing.T) {
	_, c, ids := longLog(t, 130)
	// One asked for before the older ones were, answering after them.
	m := open(c)
	early := m.loadData()
	m = times(m, "j", 120)
	if m, _ = m.Update(early); len(m.sessions) != 130 || on(m) != ids[120] {
		t.Errorf("early: %d sessions, on %d", len(m.sessions), on(m))
	}
	// One asked for near the top, answering when the cursor is far down.
	m = times(m, "k", 115)
	short := m.loadData()
	m = times(m, "j", 115)
	if m, _ = m.Update(short); len(m.sessions) != 130 || on(m) != ids[120] {
		t.Errorf("short: %d sessions, on %d", len(m.sessions), on(m))
	}
	// A reload while the older ones are on the way asks for all as well.
	m = open(c)
	m = times(m, "j", 98)
	m, older := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("j")})
	m = reload(m)
	m = drive(m, older)
	if len(m.sessions) != 130 || on(m) != ids[99] {
		t.Errorf("meanwhile: %d sessions, on %d", len(m.sessions), on(m))
	}
}

func TestEditAndDeleteAnOldSession(t *testing.T) {
	a, c, ids := longLog(t, 130)
	m := press(times(open(c), "j", 120), "e")
	m.input.SetValue("25m math " + a.row(ids[120]).Start.Local().Format("15:04 2006-01-02"))
	if m = press(m, "enter"); m.IsEditing() || a.row(ids[120]).Actual != 1500 || on(m) != ids[120] || len(m.sessions) != 130 {
		t.Fatalf("edit: %d seconds, row %d of %d:\n%s", a.row(ids[120]).Actual, m.cursor, len(m.sessions), screen(m))
	}
	m = press(m, "d", "y")
	if len(m.sessions) != 129 || m.cursor != 120 || on(m) != ids[121] {
		t.Errorf("delete: row %d of %d is on %d:\n%s", m.cursor, len(m.sessions), on(m), screen(m))
	}
}

func TestEverySessionIsReachedOffline(t *testing.T) {
	emptyHome(t)
	c, err := api.NewOfflineClient()
	if err != nil {
		t.Fatal(err)
	}
	id, err := c.AddHabit("math", "#ff9e64")
	if err != nil {
		t.Fatal(err)
	}
	var sessions []api.NewSession
	for i := range 130 {
		sessions = append(sessions, api.NewSession{HabitID: id, ActualSeconds: 600,
			Start: time.Now().Add(-time.Duration(i+1) * time.Hour)})
	}
	if err := c.KeepSessions(sessions); err != nil {
		t.Fatal(err)
	}
	m := open(c)
	m = press(m, "k")
	if len(m.sessions) != 130 || m.cursor != 129 {
		t.Errorf("row %d of %d", m.cursor, len(m.sessions))
	}
}

func TestDateHeadingOfAnotherYear(t *testing.T) {
	a, c := newFakeAccount(t)
	old := daysAgo(400, 10, 0)
	a.session(a.habit("math", false), 600, old)
	if m := open(c); !strings.Contains(screen(m), old.Format("Mon, Jan 2, 2006")) {
		t.Errorf("\n%s", screen(m))
	}
}

// Moving among 5,000 sessions, key and screen, takes under 50 ms.
func TestKeysStayQuickInALongLog(t *testing.T) {
	_, c, ids := longLog(t, 5000)
	m := press(open(c), "k")
	if on(m) != ids[4999] {
		t.Fatalf("%d sessions, row %d", len(m.sessions), m.cursor)
	}
	began := time.Now()
	for range 40 {
		m = press(m, "k")
		_ = m.View()
	}
	each := time.Since(began) / 40
	t.Logf("%v a key", each)
	if each > 50*time.Millisecond {
		t.Errorf("%v a key", each)
	}
}

// Whatever keys, reloads, failures, other devices and late replies come in
// what order: a reply does not move the selection off a session that is still
// there, and afterwards every session is reached.
func TestLongLogGenerated(t *testing.T) {
	seed := rand.Int63()
	if s := os.Getenv("TPOM_SEED"); s != "" {
		seed, _ = strconv.ParseInt(s, 10, 64)
	}
	cases := 60
	if s := os.Getenv("TPOM_CASES"); s != "" {
		cases, _ = strconv.Atoi(s)
	}
	t.Logf("seed %d", seed)
	r := rand.New(rand.NewSource(seed))
	for n := range cases {
		a, c, ids := longLog(t, r.Intn(260))
		habit := a.habits[0].ID
		m := open(c)
		var waiting []tea.Msg // answered by the account, not yet by the Log
		var said []string
		ask := func(cmd tea.Cmd) {
			if cmd != nil {
				waiting = append(waiting, cmd())
			}
		}
		deliver := func(i int) {
			msg := waiting[i]
			waiting = slices.Delete(waiting, i, i+1)
			before, row, wish := 0, m.cursor, m.toOldest
			if len(m.sessions) > 0 {
				before = on(m)
			}
			m, _ = m.Update(msg)
			// A reply from before a change may lack the session; near the top
			// that moves the selection, further down nothing may.
			there := slices.ContainsFunc(msg.(sessionsLoadedMsg).sessions, func(s api.SessionWithHabit) bool { return s.ID == before })
			if before != 0 && !wish && a.row(before).ID != 0 && (row >= recent || there) &&
				(len(m.sessions) == 0 || on(m) != before) {
				t.Fatalf("seed %d, case %d: a reply moved the selection from %d (row %d) to row %d: %v", seed, n, before, row, m.cursor, said)
			}
		}
		for range 60 {
			do := r.Intn(10)
			said = append(said, strconv.Itoa(do))
			switch do {
			case 0, 1, 2:
				key := []string{"j", "k"}[r.Intn(2)]
				for range 1 + r.Intn(40)*r.Intn(4) {
					var cmd tea.Cmd
					m, cmd = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(key)})
					ask(cmd)
				}
			case 3:
				ask(m.loadData)
			case 4, 5:
				if len(waiting) > 0 {
					deliver(r.Intn(len(waiting)))
				}
			case 6: // another device logs one, now or back in time
				ids = append(ids, a.session(habit, 600, time.Now().Add(-time.Duration(r.Intn(400))*time.Hour-time.Duration(r.Intn(3600))*time.Second)))
			case 7:
				if len(ids) > 0 {
					a.remove(ids[r.Intn(len(ids))])
				}
			case 8:
				a.set(func() { a.failOlder = !a.failOlder })
			case 9:
				a.set(func() { a.failSessions = !a.failSessions })
			}
		}
		a.set(func() { a.failOlder, a.failSessions = false, false })
		for len(waiting) > 0 {
			deliver(r.Intn(len(waiting)))
		}
		m = reload(m)
		seen := map[int]bool{}
		for range len(a.ids()) + recent + 2 {
			if m = press(m, "j"); len(m.sessions) > 0 {
				seen[on(m)] = true
			}
		}
		for _, id := range a.ids() {
			if id != habit && !seen[id] {
				t.Fatalf("seed %d, case %d: session %d of %d was not reached: %v", seed, n, id, len(a.ids()), said)
			}
		}
	}
}

// The Log's line about a waiting session gives the reason, changes with it and
// goes once it is sent.
func TestLogSaysWhyASessionWaits(t *testing.T) {
	for _, c := range []struct{ mode, want string }{
		{"429", "Not sent yet (made-up failure)."},
		{"500", "Not sent yet (made-up failure)."},
		{"502", keptLine},
		{"503", keptLine},
		{"504", keptLine},
	} {
		a, client := newFakeAccount(t)
		a.habit("math", false)
		m := open(client)
		a.set(func() { a.mode = c.mode })
		m = enter(m, "30m math")
		if !strings.Contains(screen(m), c.want) {
			t.Errorf("%s: want %q:\n%s", c.mode, c.want, screen(m))
		}
		a.set(func() { a.mode = "down" })
		m, _ = m.Update(client.SendPending().Msg())
		if !strings.Contains(screen(m), keptLine) {
			t.Errorf("%s, then no connection:\n%s", c.mode, screen(m))
		}
		a.set(func() { a.mode = "" })
		m, _ = m.Update(client.SendPending().Msg())
		if s := screen(m); strings.Contains(s, "Offline:") || strings.Contains(s, "Not sent") {
			t.Errorf("%s, then sent:\n%s", c.mode, s)
		}
		if n := len(a.ids()); n != 1 {
			t.Errorf("%s: %d sessions in the account, want 1", c.mode, n)
		}
	}
}
