// These tests drive the whole app (cases B8 and B9): the subject list is
// shared by the Habits, Timer and Settings tabs, so only the app can show
// that they agree.
package habits_test

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/api"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/app"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/common"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/testhome"
	tea "github.com/charmbracelet/bubbletea"
)

// server is a made-up account: subjects and sessions, in memory.
type server struct {
	mu       sync.Mutex
	nextID   int
	habits   []row
	sessions []int // habit_id of each saved session
	// delay slows every subject request; failWrite and failRead answer 500.
	delay               time.Duration
	failWrite, failRead bool
	failReadOnceStored  bool // set failRead with the next subject added
}

type row struct {
	ID       int    `json:"id"`
	Name     string `json:"name"`
	Color    string `json:"color"`
	Archived bool   `json:"archived"`
	Counts   bool   `json:"counts_for_streak"`
}

func (s *server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	delay := s.delay
	s.mu.Unlock()
	if r.URL.Path == "/rest/v1/habits" {
		time.Sleep(delay)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case r.URL.Path == "/rest/v1/habits" && r.Method == "GET":
		if s.failRead {
			http.Error(w, `{"message":"made-up failure"}`, 500)
			return
		}
		out := []row{}
		for _, h := range s.habits {
			if !h.Archived {
				out = append(out, h)
			}
		}
		sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
		_ = json.NewEncoder(w).Encode(out)
	case r.URL.Path == "/rest/v1/habits":
		if s.failWrite {
			http.Error(w, `{"message":"made-up failure"}`, 500)
			return
		}
		var body row
		_ = json.NewDecoder(r.Body).Decode(&body)
		if r.Method == "POST" {
			s.add(body.Name)
			s.failRead = s.failRead || s.failReadOnceStored
			_ = json.NewEncoder(w).Encode(s.habits[len(s.habits)-1:])
			return
		}
		id, _ := strconv.Atoi(strings.TrimPrefix(r.URL.Query().Get("id"), "eq."))
		for i := range s.habits {
			if s.habits[i].ID == id {
				s.habits[i].Archived = true
			}
		}
	case r.URL.Path == "/rest/v1/sessions" && r.Method == "POST":
		var body struct {
			HabitID int `json:"habit_id"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		s.sessions = append(s.sessions, body.HabitID)
		w.WriteHeader(201)
	default:
		fmt.Fprint(w, "[]")
	}
}

func (s *server) add(name string) {
	s.nextID++
	s.habits = append(s.habits, row{ID: s.nextID, Name: name, Color: "#ff9e64", Counts: true})
}

func (s *server) set(f func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f()
}

// names lists the subjects that are (or are not) archived, sorted.
func (s *server) names(archived bool) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []string{}
	for _, h := range s.habits {
		if h.Archived == archived {
			out = append(out, h.Name)
		}
	}
	sort.Strings(out)
	return out
}

// sandbox gives the test an empty home folder. The server address is set too,
// so that nothing can reach the real one.
func sandbox(t *testing.T) {
	t.Helper()
	testhome.New(t)
	t.Setenv(api.EnvSupabaseURL, "http://127.0.0.1:1")
	t.Setenv(api.EnvSupabaseAnonKey, "made-up-key")
}

var envMu sync.Mutex

// newAccount starts a server with these subjects and a client signed in to it.
// Call sandbox first.
func newAccount(t *testing.T, subjects ...string) (*server, *api.Client) {
	t.Helper()
	s := &server{}
	for _, n := range subjects {
		s.add(n)
	}
	ts := httptest.NewServer(s)
	t.Cleanup(ts.Close)
	envMu.Lock()
	defer envMu.Unlock()
	os.Setenv(api.EnvSupabaseURL, ts.URL) // sandbox restores it
	claims := base64.RawURLEncoding.EncodeToString([]byte(`{"sub":"made-up-user"}`))
	return s, api.NewClientWithToken("x." + claims + ".x")
}

// tpom is the running app.
type tpom struct {
	m    tea.Model
	wait time.Duration // how long a command may take before it is left behind
}

// start opens the app in a large window and runs what it runs at start.
func start(t *testing.T, c *api.Client) *tpom {
	t.Helper()
	// Shorter than a tick or a cursor blink.
	a := open(c, 450*time.Millisecond)
	t.Cleanup(func() { m := a.m.(app.Model); m.Close() })
	return a
}

func open(c *api.Client, wait time.Duration) *tpom {
	a := &tpom{m: app.New(c), wait: wait}
	a.send(tea.WindowSizeMsg{Width: 158, Height: 47})
	a.run(a.m.Init())
	return a
}

func (a *tpom) send(msg tea.Msg) tea.Cmd {
	m, cmd := a.m.Update(msg)
	a.m = m
	return cmd
}

func keyMsg(key string) tea.KeyMsg {
	switch key {
	case "enter":
		return tea.KeyMsg{Type: tea.KeyEnter}
	case "esc":
		return tea.KeyMsg{Type: tea.KeyEsc}
	case " ":
		return tea.KeyMsg{Type: tea.KeySpace, Runes: []rune(" ")}
	}
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(key)}
}

// press sends a key and returns its command without running it.
func (a *tpom) press(key string) tea.Cmd { return a.send(keyMsg(key)) }

// keys presses each key and lets everything it started finish.
func (a *tpom) keys(keys ...string) {
	for _, k := range keys {
		a.run(a.press(k))
	}
}

// exec runs commands and returns their messages. Commands that only wait
// (the clock, the cursor blink, the 30 s refresh) are left behind.
func exec(cmd tea.Cmd, limit time.Duration) []tea.Msg {
	if cmd == nil {
		return nil
	}
	done := make(chan tea.Msg, 1)
	go func() { done <- cmd() }()
	select {
	case msg := <-done:
		switch msg := msg.(type) {
		case nil:
			return nil
		case tea.BatchMsg:
			out := make([][]tea.Msg, len(msg))
			var wg sync.WaitGroup
			for i, c := range msg {
				wg.Add(1)
				go func() {
					defer wg.Done()
					out[i] = exec(c, limit)
				}()
			}
			wg.Wait()
			return slices.Concat(out...)
		}
		return []tea.Msg{msg}
	case <-time.After(limit):
		return nil
	}
}

// run lets cmd and all that follows from it finish.
func (a *tpom) run(cmd tea.Cmd) {
	for _, msg := range exec(cmd, a.wait) {
		a.run(a.send(msg))
	}
}

// show switches to a tab and returns the screen.
func (a *tpom) show(tab common.Tab) string {
	m := a.m.(app.Model)
	m.StartOn(tab)
	a.m = m
	return m.View()
}

// add types a new subject on Habits; the command is returned unrun.
func (a *tpom) add(name string) tea.Cmd {
	a.show(common.HabitsTab)
	a.press("a")
	for _, r := range name {
		a.press(string(r))
	}
	return a.press("enter")
}

// cursorOn moves the Habits cursor to a subject.
func (a *tpom) cursorOn(t *testing.T, name string) {
	t.Helper()
	a.show(common.HabitsTab)
	for range 50 {
		if strings.Contains(a.show(common.HabitsTab), "▸ "+name) {
			return
		}
		a.press("j")
	}
	t.Fatalf("no subject %q on Habits:\n%s", name, a.show(common.HabitsTab))
}

var subjectRe = regexp.MustCompile(`Alpha|Beta|Gamma|Delta|sub\d`)

func sorted(found map[string]bool) []string {
	out := []string{}
	for n := range found {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

// habitsList, settingsList and timerList read the subjects each tab offers.
func (a *tpom) habitsList() []string {
	out := []string{}
	for _, line := range strings.Split(a.show(common.HabitsTab), "\n") {
		f := strings.Fields(strings.Trim(line, "│ "))
		if len(f) > 0 && f[0] == "▸" {
			f = f[1:]
		}
		if len(f) == 1 && subjectRe.MatchString(f[0]) {
			out = append(out, f[0])
		}
	}
	sort.Strings(out)
	return out
}

func (a *tpom) settingsList() []string {
	found := map[string]bool{}
	for _, line := range strings.Split(a.show(common.SettingsTab), "\n") {
		if strings.Contains(line, "[✓]") || strings.Contains(line, "[ ] ") {
			found[subjectRe.FindString(line)] = true
		}
	}
	return sorted(found)
}

func (a *tpom) timerSubject() string { return subjectRe.FindString(a.show(common.TimerTab)) }

// timerList goes through the Timer's subjects with j (idle only).
func (a *tpom) timerList() []string {
	found := map[string]bool{}
	for range 20 {
		a.show(common.TimerTab)
		a.press("j")
		if n := a.timerSubject(); n != "" {
			found[n] = true
		}
	}
	return sorted(found)
}

func (a *tpom) wantEverywhere(t *testing.T, want ...string) {
	t.Helper()
	sort.Strings(want)
	for tab, got := range map[string][]string{"Habits": a.habitsList(), "Settings": a.settingsList(), "Timer": a.timerList()} {
		if !slices.Equal(got, want) {
			t.Errorf("%s lists %v, want %v", tab, got, want)
		}
	}
}

func TestB8NewAndArchivedSubjectShowEverywhere(t *testing.T) {
	sandbox(t)
	_, c := newAccount(t, "Alpha", "Beta", "Gamma")
	a := start(t, c)
	a.wantEverywhere(t, "Alpha", "Beta", "Gamma")

	a.run(a.add("Delta"))
	a.wantEverywhere(t, "Alpha", "Beta", "Delta", "Gamma")

	a.cursorOn(t, "Delta")
	a.keys("d", "y")
	a.wantEverywhere(t, "Alpha", "Beta", "Gamma")
}

func TestB8FirstSubjectCanBeTimedAtOnce(t *testing.T) {
	sandbox(t)
	_, c := newAccount(t)
	a := start(t, c)
	if v := a.show(common.TimerTab); !strings.Contains(v, "no subjects yet: add one in Habits") {
		t.Errorf("Timer without subjects:\n%s", v)
	}

	a.run(a.add("Alpha"))
	a.show(common.TimerTab)
	a.keys(" ")
	if v := a.show(common.TimerTab); !strings.Contains(v, "running") || !strings.Contains(v, "Alpha") {
		t.Errorf("the first subject does not run:\n%s", v)
	}
}

func TestB8SlowServerDoesNotFreezeTheKeys(t *testing.T) {
	sandbox(t)
	s, c := newAccount(t, "Alpha", "Beta")
	a := start(t, c)
	s.set(func() { s.delay = 3 * time.Second })

	for _, step := range []string{"add", "archive"} {
		var cmd tea.Cmd
		var began time.Time
		if step == "add" {
			a.show(common.HabitsTab)
			for _, k := range []string{"a", "G", "a", "m", "m", "a"} {
				a.press(k)
			}
			began = time.Now()
			cmd = a.press("enter")
		} else {
			a.cursorOn(t, "Beta")
			a.press("d")
			began = time.Now()
			cmd = a.press("y")
		}
		if took := time.Since(began); took > 200*time.Millisecond {
			t.Fatalf("%s: the key took %v, want it back within 0.2 s", step, took)
		}
		v := a.show(common.HabitsTab)
		if !strings.Contains(v, "Saving…") || strings.Contains(v, "New: ") || strings.Contains(v, `Archive "`) {
			t.Errorf("%s: want the field closed and Saving…:\n%s", step, v)
		}
		before := strings.Index(v, "▸")
		a.press("j")
		if strings.Index(a.show(common.HabitsTab), "▸") == before {
			t.Errorf("%s: j did not move the cursor while saving", step)
		}
		// The write answers after 3 s, the reload 3 s later.
		for _, msg := range exec(cmd, 10*time.Second) {
			cmd = a.send(msg)
		}
		if v := a.show(common.HabitsTab); strings.Contains(v, "Saving…") {
			t.Errorf("%s: still Saving… after the answer:\n%s", step, v)
		}
		s.set(func() { s.delay = 0 })
		a.run(cmd)
		s.set(func() { s.delay = 3 * time.Second })
	}
}

// A reload that puts another subject above the one in the question must not
// move the question to it.
func TestB9ArchiveQuestionKeepsItsSubject(t *testing.T) {
	sandbox(t)
	s, c := newAccount(t, "Gamma", "Delta")
	a := start(t, c)
	held := a.add("Alpha") // the answer and the reload have not come yet
	a.cursorOn(t, "Gamma")
	a.press("d")
	a.run(held)

	if v := a.show(common.HabitsTab); !strings.Contains(v, `Archive "Gamma"?`) {
		t.Errorf("the question moved to another subject:\n%s", v)
	}
	a.keys("y")
	if got := s.names(true); !slices.Equal(got, []string{"Gamma"}) {
		t.Errorf("archived %v, want only Gamma", got)
	}
}

func TestB9ArchivingTheRunningSubject(t *testing.T) {
	sandbox(t)
	s, c := newAccount(t, "Alpha", "Gamma")
	a := start(t, c)
	a.cursorOn(t, "Gamma")
	a.keys("enter", " ") // Gamma on the timer, and start
	a.send(tickOf(t, a))
	a.cursorOn(t, "Gamma")
	a.keys("d", "y")

	if v := a.show(common.TimerTab); !strings.Contains(v, "Gamma") || !strings.Contains(v, "running") {
		t.Errorf("the run lost its subject:\n%s", v)
	}
	a.keys("s", "y")
	s.set(func() {
		if len(s.sessions) != 1 || s.sessions[0] != 2 {
			t.Errorf("sessions saved on subjects %v, want one on Gamma (id 2)", s.sessions)
		}
	})
	if got := a.timerSubject(); got != "Alpha" {
		t.Errorf("after the run the idle timer shows %q, want Alpha", got)
	}
}

// tickOf returns the next tick of the running timer, so a session has time on it.
func tickOf(t *testing.T, a *tpom) tea.Msg {
	t.Helper()
	a.show(common.TimerTab)
	a.press(" ") // pause
	cmd := a.press(" ")
	for _, msg := range exec(cmd, 3*time.Second) {
		return msg
	}
	t.Fatal("no tick")
	return nil
}

func TestB8ErrorsKeepTheirTextAndTheLists(t *testing.T) {
	sandbox(t)
	s, c := newAccount(t, "Alpha", "Beta")
	a := start(t, c)

	s.set(func() { s.failWrite = true })
	a.run(a.add("Delta"))
	if v := a.show(common.HabitsTab); !strings.Contains(v, "Failed to add habit") {
		t.Errorf("add:\n%s", v)
	}
	a.cursorOn(t, "Beta")
	a.keys("d", "y")
	if v := a.show(common.HabitsTab); !strings.Contains(v, "Failed to archive habit") {
		t.Errorf("archive:\n%s", v)
	}
	a.wantEverywhere(t, "Alpha", "Beta")

	// The change is stored but the list cannot be read: every tab keeps its own.
	s.set(func() { s.failWrite, s.failReadOnceStored = false, true })
	a.run(a.add("Gamma"))
	a.wantEverywhere(t, "Alpha", "Beta")
	a.run(a.add("gamma")) // stored already, though not listed yet
	if v := a.show(common.HabitsTab); !strings.Contains(v, "You already have Gamma.") {
		t.Errorf("a second Gamma was accepted:\n%s", v)
	}
	s.set(func() { s.failRead, s.failReadOnceStored = false, false })
	a.run(a.add("Delta"))
	a.wantEverywhere(t, "Alpha", "Beta", "Delta", "Gamma")
}

func TestB8AlreadyHaveLineClears(t *testing.T) {
	sandbox(t)
	_, c := newAccount(t, "Alpha")
	a := start(t, c)
	line := "You already have Alpha."
	for _, keys := range [][]string{{"a"}, {"esc"}, {"a", "enter"}} {
		a.run(a.add("alpha"))
		if v := a.show(common.HabitsTab); !strings.Contains(v, line) {
			t.Fatalf("no %q:\n%s", line, v)
		}
		for _, k := range keys {
			a.press(k)
		}
		if v := a.show(common.HabitsTab); strings.Contains(v, line) {
			t.Errorf("after %v the line stays:\n%s", keys, v)
		}
		a.press("esc")
	}
}

func TestB8SameNameTwiceWhileSaving(t *testing.T) {
	sandbox(t)
	s, c := newAccount(t)
	a := start(t, c)
	first := a.add("Alpha")
	second := a.add("alpha")
	a.run(first)
	a.run(second)
	if got := s.names(false); !slices.Equal(got, []string{"Alpha"}) {
		t.Errorf("subjects %v, want one Alpha", got)
	}
}

// Whatever the order in which the answers arrive, once all of them are in,
// every tab lists what the account holds (when reads work) and the same as
// the other tabs (when some fail); no name is active twice, and only subjects
// named in a question are archived.
func TestB8AnswersInAnyOrder(t *testing.T) {
	sandbox(t)
	for seed := range 300 {
		t.Run(strconv.Itoa(seed), func(t *testing.T) {
			t.Parallel()
			r := rand.New(rand.NewSource(int64(seed)))
			faults := seed%2 == 1
			s, c := newAccount(t, "sub0", "sub1")
			// At start only the cached list has to arrive, and there are many runs.
			a := open(c, 100*time.Millisecond)
			// The read at the start may take longer than that.
			first, err := c.ListHabits()
			if err != nil {
				t.Fatal(err)
			}
			a.send(common.HabitsLoadedMsg{Habits: first})

			var todo []tea.Cmd // started, not yet run
			var mail []tea.Msg // run, answer not yet delivered
			queue := func(cmd tea.Cmd) {
				if cmd != nil {
					todo = append(todo, cmd)
				}
			}
			runOne := func() {
				if len(todo) == 0 {
					return
				}
				i := r.Intn(len(todo))
				cmd := todo[i]
				todo = slices.Delete(todo, i, i+1)
				if faults {
					s.set(func() { s.failRead, s.failWrite = r.Intn(5) == 0, r.Intn(5) == 0 })
				}
				msg := cmd() // nothing here waits: see the keys below
				if b, ok := msg.(tea.BatchMsg); ok {
					todo = append(todo, b...)
				} else if msg != nil {
					mail = append(mail, msg)
				}
			}
			deliver := func() {
				if len(mail) == 0 {
					return
				}
				i := r.Intn(len(mail))
				msg := mail[i]
				mail = slices.Delete(mail, i, i+1)
				queue(a.send(msg))
			}
			asked := map[string]int{}
			question := regexp.MustCompile(`Archive "(sub\d)"\?`)

			for range 60 {
				switch r.Intn(7) {
				case 0: // add; the cursor blink command of "a" is not kept
					a.show(common.HabitsTab)
					a.press("esc")
					a.press("a")
					for _, k := range fmt.Sprintf("sub%d", r.Intn(6)) {
						a.press(string(k))
					}
					queue(a.press("enter"))
				case 1:
					a.show(common.HabitsTab)
					a.press("d")
				case 2:
					if m := question.FindStringSubmatch(a.show(common.HabitsTab)); m != nil {
						asked[m[1]]++
						queue(a.press("y"))
					}
				case 3:
					a.show(common.HabitsTab)
					a.press("j")
				case 4:
					runOne()
				default:
					deliver()
				}
			}
			for len(todo)+len(mail) > 0 {
				runOne()
				deliver()
			}
			a.show(common.HabitsTab)
			a.press("esc")

			active := s.names(false)
			if d := slices.Compact(slices.Clone(active)); len(d) != len(active) {
				t.Errorf("a name is active twice: %v", active)
			}
			got := a.habitsList()
			if !faults {
				a.wantEverywhere(t, active...)
			} else {
				a.wantEverywhere(t, got...)
			}
			for _, n := range s.names(true) {
				if asked[n]--; asked[n] < 0 {
					t.Errorf("%s was archived without being asked about", n)
				}
			}
			if v := a.show(common.HabitsTab); strings.Contains(v, "Saving…") {
				t.Errorf("still Saving…:\n%s", v)
			}
		})
	}
}
