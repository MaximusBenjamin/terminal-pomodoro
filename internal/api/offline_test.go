package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/common"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/testhome"
)

// offlineHome points HOME at a temporary folder, so the offline file is a
// fresh one, never the real ~/.pomo.
func offlineHome(t *testing.T) {
	t.Helper()
	testhome.New(t)
	t.Setenv(EnvSupabaseURL, "")
	t.Setenv(EnvSupabaseAnonKey, "")
}

func TestOfflineClientKeepsEverythingInTheFile(t *testing.T) {
	offlineHome(t)
	if HasOfflineData() {
		t.Fatal("fresh home has offline data")
	}
	c, err := NewOfflineClient()
	if err != nil {
		t.Fatal(err)
	}
	if !c.Offline() || !HasOfflineData() {
		t.Fatal("offline client should create the file")
	}
	maths, _ := c.AddHabit("maths", "#fff")
	bio, _ := c.AddHabit("biology", "#000")
	now := time.Now()
	if err := c.CreateSession(maths, 50, 3000, 0, true, now.Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := c.CreateManualSession(bio, now.Add(-3*time.Hour), now.Add(-2*time.Hour), 1800); err != nil {
		t.Fatal(err)
	}
	if err := c.CreateSession(maths, 50, 60, 0, true, now.Add(time.Hour)); err == nil {
		t.Error("a session ending in the future was kept")
	}

	// A new client (the next start) reads the same file.
	c, _ = NewOfflineClient()
	hs, _ := c.ListHabits()
	if len(hs) != 2 || hs[0].Name != "biology" {
		t.Errorf("habits %v", hs)
	}
	all, _ := c.AllTimeHours()
	if all < 1.33 || all > 1.34 {
		t.Errorf("all-time hours %v, want 1.33", all)
	}
	ss, _ := c.ListSessionsWithHabits(10)
	if len(ss) != 2 || ss[0].HabitName != "maths" {
		t.Errorf("sessions %+v", ss)
	}
	if err := c.UpdateSession(ss[0].ID, bio, ss[0].StartTime, 600, 0); err != nil {
		t.Fatal(err)
	}
	if err := c.DeleteSession(ss[1].ID); err != nil {
		t.Fatal(err)
	}
	ss, _ = c.ListSessionsWithHabits(10)
	if len(ss) != 1 || ss[0].HabitName != "biology" || ss[0].ActualSecs != 600 {
		t.Errorf("after edit and delete %+v", ss)
	}

	td, err := c.AddTodo("read")
	if err != nil {
		t.Fatal(err)
	}
	_ = c.ToggleTodo(td.ID, true)
	todos, _ := c.ListTodos(EffectiveDate(time.Now().Local()))
	if len(todos) != 1 || !todos[0].Completed || todos[0].CompletedAt == nil {
		t.Errorf("todos %+v", todos)
	}

	_ = c.SaveProfile(map[string]interface{}{"daily_goal_minutes": 150, "setup_done": true})
	_ = c.SetLeeway(2)
	p, _ := c.GetProfile()
	if p.DailyGoalMinutes != 150 || !p.SetupDone || p.LeewayPerWeek != 2 {
		t.Errorf("profile %+v", p)
	}

	if _, err := c.Board(); !errors.Is(err, ErrOffline) {
		t.Errorf("board offline: %v", err)
	}
	if ls, err := c.GetLiveState(); ls != nil || err != nil {
		t.Errorf("live state offline: %v %v", ls, err)
	}
	if err := c.StartLiveState(maths, 50, now); err != nil {
		t.Errorf("live timer offline should be a no-op: %v", err)
	}
}

func TestUploadOfflineMovesItToTheAccount(t *testing.T) {
	offlineHome(t)
	off, _ := NewOfflineClient()
	maths, _ := off.AddHabit("Maths", "#fff")
	_, _ = off.AddHabit("art", "#000")
	_ = off.CreateSession(maths, 50, 3600, 0, true, time.Now().Add(-2*time.Hour))
	_, _ = off.AddTodo("read")

	var mu sync.Mutex
	var posted []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		body, _ := io.ReadAll(r.Body)
		switch {
		case r.Method == "GET" && strings.HasPrefix(r.URL.Path, "/rest/v1/habits"):
			w.Write([]byte(`[{"id":7,"name":"maths","color":"#abc"}]`))
		case r.Method == "POST" && r.URL.Path == "/rest/v1/habits":
			posted = append(posted, "habit "+string(body))
			w.Write([]byte(`[{"id":8,"name":"art"}]`))
		case r.Method == "POST":
			posted = append(posted, r.URL.Path+" "+string(body))
			w.WriteHeader(201)
		case r.URL.Path == "/rest/v1/user_settings":
			w.Write([]byte(`{"setup_done":true}`))
		case r.URL.Path == "/rest/v1/sessions" || r.URL.Path == "/rest/v1/todos":
			w.Write([]byte(`[]`))
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	c := &Client{baseURL: srv.URL, userID: "u1", httpClient: srv.Client()}

	sum, err := c.UploadOffline()
	if err != nil {
		t.Fatal(err)
	}
	if sum.Sessions != 1 || sum.Habits != 1 || sum.Todos != 1 || sum.Hours != 1 {
		t.Errorf("summary %+v", sum)
	}
	var sessions string
	for _, p := range posted {
		if strings.HasPrefix(p, "/rest/v1/sessions ") {
			sessions = strings.TrimPrefix(p, "/rest/v1/sessions ")
		}
	}
	var rows []map[string]interface{}
	if err := json.Unmarshal([]byte(sessions), &rows); err != nil || len(rows) != 1 || rows[0]["habit_id"] != float64(7) {
		t.Errorf("sessions posted %q (%v): want one, on the account's own maths (7)", sessions, err)
	}
	if HasOfflineData() {
		t.Error("the offline file is still there: it would be uploaded again")
	}
	dir, _ := DataDir()
	if backups, _ := filepath.Glob(filepath.Join(dir, "offline-uploaded-*.json")); len(backups) != 1 {
		t.Errorf("backups %v", backups)
	}
	if _, err := os.Stat(filepath.Join(dir, offlineFile)); !os.IsNotExist(err) {
		t.Errorf("offline file: %v", err)
	}
}

func TestUploadOfflineKeepsTheFileWhenSessionsFail(t *testing.T) {
	offlineHome(t)
	off, _ := NewOfflineClient()
	h, _ := off.AddHabit("maths", "#fff")
	_ = off.CreateSession(h, 50, 3600, 0, true, time.Now().Add(-2*time.Hour))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == "GET":
			w.Write([]byte(`[{"id":7,"name":"maths"}]`))
		default:
			w.WriteHeader(503)
		}
	}))
	defer srv.Close()
	c := &Client{baseURL: srv.URL, userID: "u1", httpClient: srv.Client()}
	if _, err := c.UploadOffline(); err == nil {
		t.Fatal("want an error")
	}
	if !HasOfflineData() {
		t.Error("the offline file is gone after a failed upload")
	}
}

// --- B55: moving offline hours to an account ---

// movedTo is a server with an account that offline hours move to. It caps a
// reply at 1,000 rows and takes a request whole or not at all, as PostgREST
// does, and checks the rules for sessions as the database does.
type movedTo struct {
	mu       sync.Mutex
	everyone bool // F28: the rules without the header too
	habits   []apiHabit
	sessions []apiSession
	todos    []apiTodo
	nextID   int
	posts    int           // requests that added sessions
	ahead    time.Duration // the server's clock, against this computer's
	// fault says what happens to a request: "" (nothing), "500", "429" (no
	// hint), or "lost" (done, and the reply never comes).
	fault func(request string) string
}

func (s *movedTo) id() int { s.nextID++; return 100 + s.nextID }

// locked runs fn while no request is being answered: for what a test reads or
// changes once the first one was sent.
func (s *movedTo) locked(fn func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	fn()
}

func (s *movedTo) failing(fault func(request string) string) { s.locked(func() { s.fault = fault }) }

func (s *movedTo) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	request := r.Method + " " + strings.TrimPrefix(r.URL.Path, "/rest/v1/")
	now := time.Now().Add(s.ahead)
	w.Header().Set("Date", now.UTC().Format(http.TimeFormat))
	fault := ""
	if s.fault != nil {
		fault = s.fault(request)
	}
	switch fault {
	case "500", "429":
		status := 500
		if fault == "429" {
			status = 429
		}
		w.WriteHeader(status)
		w.Write([]byte(`{"message":"made up"}`))
		return
	}
	reply := func(status int, v any) {
		if fault == "lost" {
			drop(w)
			return
		}
		w.WriteHeader(status)
		if v != nil {
			json.NewEncoder(w).Encode(v)
		}
	}
	var rows []map[string]json.RawMessage
	if r.Method == "POST" {
		body, _ := io.ReadAll(r.Body)
		if json.Unmarshal(body, &rows) != nil {
			var row map[string]json.RawMessage
			json.Unmarshal(body, &row)
			rows = []map[string]json.RawMessage{row}
		}
		for _, row := range rows {
			same := len(row) == len(rows[0])
			for key := range row {
				_, ok := rows[0][key]
				same = same && ok
			}
			if !same {
				reply(400, map[string]string{"message": "All object keys must match"})
				return
			}
		}
	}
	decode := func(row map[string]json.RawMessage, into any) {
		data, _ := json.Marshal(row)
		if err := json.Unmarshal(data, into); err != nil {
			panic(err)
		}
	}
	switch request {
	case "GET habits":
		reply(200, s.habits)
	case "PATCH habits":
		// The server takes no change without a filter on the row.
		id, ok := strings.CutPrefix(r.URL.Query().Get("id"), "eq.")
		if !ok {
			reply(400, map[string]string{"message": "UPDATE requires a WHERE clause"})
			return
		}
		body, _ := io.ReadAll(r.Body)
		for i := range s.habits {
			if strconv.Itoa(s.habits[i].ID) == id {
				json.Unmarshal(body, &s.habits[i])
			}
		}
		reply(204, nil)
	case "POST habits":
		var h apiHabit
		decode(rows[0], &h)
		h.ID = s.id()
		s.habits = append(s.habits, h)
		reply(201, []apiHabit{h})
	case "GET sessions":
		out := []apiSession{}
		for _, se := range s.sessions {
			if inRange(r.URL.Query()["start_time"], se.StartTime) {
				for _, h := range s.habits {
					if h.ID == se.HabitID {
						hc := h
						se.Habit = &hc
					}
				}
				out = append(out, se)
			}
		}
		slices.SortFunc(out, func(a, b apiSession) int {
			if c := a.StartTime.Compare(b.StartTime); c != 0 {
				return c
			}
			return a.ID - b.ID
		})
		reply(200, out[:min(len(out), 1000)])
	case "POST sessions":
		var add []apiSession
		for _, row := range rows {
			var se apiSession
			decode(row, &se)
			// What the table and its trigger refuse.
			refused := ""
			switch {
			case se.ActualSeconds < 1 || se.ActualSeconds > 57600 || se.OvertimeSeconds < 0 ||
				se.OvertimeSeconds > se.ActualSeconds || se.PlannedMinutes < 0 || se.PlannedMinutes > 1440:
				refused = "violates check constraint"
			case se.StartTime.Add(time.Duration(se.ActualSeconds) * time.Second).After(now.Add(5 * time.Minute)):
				refused = "session ends in the future"
			case se.StartTime.Before(time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)):
				refused = "session starts before 2020"
			}
			if refused != "" {
				reply(400, map[string]string{"message": refused})
				return
			}
			if s.everyone || r.Header.Get("X-Tpom-Rules") != "" {
				hint := ""
				if se.ActualSeconds > longestSpan {
					hint = "tpom_too_long"
				}
				n := Span{Start: se.StartTime, Seconds: se.ActualSeconds}
				for _, o := range append(slices.Clone(s.sessions), add...) {
					if Overlaps(n, Span{Start: o.StartTime, Seconds: o.ActualSeconds}) {
						hint = "tpom_overlap"
					}
				}
				if hint != "" {
					reply(429, map[string]string{"message": "rules", "hint": hint})
					return
				}
			}
			add = append(add, se)
		}
		for i := range add {
			add[i].ID = s.id()
		}
		s.posts++
		s.sessions = append(s.sessions, add...)
		reply(201, nil)
	case "GET todos":
		out := []apiTodo{}
		for _, t := range s.todos {
			if inRange(r.URL.Query()["created_at"], t.CreatedAt) {
				out = append(out, t)
			}
		}
		slices.SortFunc(out, func(a, b apiTodo) int {
			if c := a.CreatedAt.Compare(b.CreatedAt); c != 0 {
				return c
			}
			return a.ID - b.ID
		})
		reply(200, out[:min(len(out), 1000)])
	case "POST todos":
		for _, row := range rows {
			t := apiTodo{CreatedAt: time.Now()} // the database's default
			decode(row, &t)
			t.ID = s.id()
			// The database keeps microseconds.
			t.CreatedAt = t.CreatedAt.Round(time.Microsecond)
			s.todos = append(s.todos, t)
		}
		reply(201, nil)
	default:
		reply(200, map[string]any{"setup_done": true})
	}
}

// inRange reports whether t passes PostgREST's gte. and lte. filters.
func inRange(filters []string, t time.Time) bool {
	for _, f := range filters {
		op, value, _ := strings.Cut(f, ".")
		at, err := time.Parse(time.RFC3339, value)
		if err != nil {
			panic(err)
		}
		if op == "gte" && t.Before(at) || op == "lte" && t.After(at) {
			return false
		}
	}
	return true
}

// moving is offline use with the subjects maths and art, and an account that
// has maths.
func moving(t *testing.T) (s *movedTo, account, off *Client, maths, art int) {
	t.Helper()
	offlineHome(t)
	s = &movedTo{habits: []apiHabit{{ID: 7, Name: "Maths"}}}
	srv := httptest.NewServer(s)
	t.Cleanup(srv.Close)
	account = windowClient(srv.URL)
	off, err := NewOfflineClient()
	if err != nil {
		t.Fatal(err)
	}
	maths, _ = off.AddHabit("maths", "#fff")
	art, _ = off.AddHabit("art", "#000")
	return s, account, off, maths, art
}

// someDay is a day in the past that all made-up times are on.
var someDay = time.Date(2026, 3, 10, 0, 0, 0, 0, time.UTC)

func onDay(hour, minute int) time.Time {
	return someDay.Add(time.Duration(hour*60+minute) * time.Minute)
}

// stored puts a session in the offline file as it is, as older versions did:
// without any rule.
func stored(t *testing.T, off *Client, habit int, start time.Time, seconds int) {
	t.Helper()
	err := off.local.update(func(d *offlineData) error {
		d.Sessions = append(d.Sessions, apiSession{ID: d.newID(), HabitID: habit, PlannedMinutes: 25,
			ActualSeconds: seconds, Completed: true, StartTime: start.UTC(), CreatedAt: start.UTC()})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// has puts a session in the account, saved there by another computer.
func (s *movedTo) has(habit int, start time.Time, seconds int) {
	s.locked(func() {
		s.sessions = append(s.sessions, apiSession{ID: s.id(), HabitID: habit, ActualSeconds: seconds, StartTime: start})
	})
}

func (s *movedTo) name(id int) string {
	for _, h := range s.habits {
		if h.ID == id {
			return strings.ToLower(h.Name)
		}
	}
	return "?"
}

// held is the account's sessions as "subject hh:mm:ss seconds", by start.
func (s *movedTo) held() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for _, se := range s.sessions {
		out = append(out, fmt.Sprintf("%s %s %d", s.name(se.HabitID), se.StartTime.UTC().Format("15:04:05"), se.ActualSeconds))
	}
	slices.SortFunc(out, func(a, b string) int { return strings.Compare(strings.Fields(a)[1]+a, strings.Fields(b)[1]+b) })
	return out
}

func move(t *testing.T, account *Client) OfflineSummary {
	t.Helper()
	sum, err := account.UploadOffline()
	if err != nil {
		t.Fatal(err)
	}
	if HasOfflineData() {
		t.Fatal("the offline file is still there")
	}
	return sum
}

// cutOff moves with the reply to the sessions lost, so that the file stays, and
// then again.
func moveCutOff(t *testing.T, s *movedTo, account *Client, between func()) OfflineSummary {
	t.Helper()
	s.failing(func(request string) string {
		if request == "POST sessions" {
			return "lost"
		}
		return ""
	})
	if _, err := account.UploadOffline(); err == nil || !HasOfflineData() {
		t.Fatalf("a move with a lost reply: %v", err)
	}
	s.failing(nil)
	if between != nil {
		between()
	}
	return move(t, account)
}

func wantHeld(t *testing.T, s *movedTo, want ...string) {
	t.Helper()
	if got := s.held(); !slices.Equal(got, want) {
		t.Errorf("the account holds\n  %s\nwant\n  %s", strings.Join(got, "\n  "), strings.Join(want, "\n  "))
	}
}

// tenSessions is B55's offline file: two of them overlap each other and one
// lasts 5 hours.
func tenSessions(t *testing.T, off *Client, maths, art int) []string {
	t.Helper()
	stored(t, off, maths, onDay(0, 0).Add(123456789*time.Nanosecond), 1800)
	stored(t, off, art, onDay(1, 0), 1500)
	stored(t, off, maths, onDay(2, 0), 3600)
	stored(t, off, art, onDay(2, 30), 3600) // overlaps the one before
	stored(t, off, maths, onDay(4, 0), 5*3600)
	for hour := 10; hour < 15; hour++ {
		stored(t, off, art, onDay(hour, 0).Add(999*time.Millisecond), 600+hour)
	}
	return []string{"maths 00:00:00 1800", "art 01:00:00 1500", "maths 02:00:00 3600", "art 02:30:00 3600",
		"maths 04:00:00 18000", "art 10:00:00 610", "art 11:00:00 611", "art 12:00:00 612", "art 13:00:00 613", "art 14:00:00 614"}
}

// B55.1: into an empty account all ten arrive unchanged.
func TestB55EmptyAccountGetsThemAsTheyAre(t *testing.T) {
	s, account, off, maths, art := moving(t)
	want := tenSessions(t, off, maths, art)
	if sum := move(t, account); sum.Sessions != 10 {
		t.Errorf("summary %+v", sum)
	}
	wantHeld(t, s, want...)
	if notes := account.OverlapNotes(); len(notes) != 0 {
		t.Errorf("messages %+v", notes)
	}
}

// B55.2: a session the account has across one of them cuts that one, with the
// message. The other nine arrive unchanged.
func TestB55CutToWhatTheAccountLeavesFree(t *testing.T) {
	s, account, off, maths, art := moving(t)
	want := tenSessions(t, off, maths, art)
	s.has(7, onDay(0, 50), 900) // 00:50-01:05, across art 01:00-01:25
	sum := move(t, account)
	want[1] = "art 01:05:00 1200"
	want = slices.Insert(want, 1, "maths 00:50:00 900")
	wantHeld(t, s, want...)
	if sum.Sessions != 10 || sum.Hours < 8.6 {
		t.Errorf("summary %+v", sum)
	}
	notes := account.OverlapNotes()
	if len(notes) != 1 || notes[0].Name != "art" || notes[0].Seconds != 1500 || notes[0].Saved != 1200 ||
		len(notes[0].Others) != 1 || notes[0].Others[0].Name != "Maths" {
		t.Errorf("messages %+v", notes)
	}
}

// B55.3: the reply to the sessions is lost: ten sessions, not twenty.
func TestB55LostReplyAddsNothingTwice(t *testing.T) {
	s, account, off, maths, art := moving(t)
	want := tenSessions(t, off, maths, art)
	if sum := moveCutOff(t, s, account, nil); sum.Sessions != 10 {
		t.Errorf("the text would name %d sessions, want 10", sum.Sessions)
	}
	wantHeld(t, s, want...)
}

// B55.4: once the rules hold for everyone (F28), everything still arrives: 5
// hours as 2+2+1 and the overlapping pair cut, with a message. Also when the
// reply to that is lost.
func TestB55RulesForEveryone(t *testing.T) {
	for _, lost := range []bool{false, true} {
		s, account, off, maths, art := moving(t)
		s.everyone = true
		tenSessions(t, off, maths, art)
		var sum OfflineSummary
		if lost {
			posts := 0
			s.failing(func(request string) string {
				if request == "POST sessions" {
					if posts++; posts == 2 {
						return "lost"
					}
				}
				return ""
			})
			if _, err := account.UploadOffline(); err == nil {
				t.Fatal("want an error")
			}
			s.failing(nil)
			account.DropOverlapNotes("2@" + fmt.Sprint(onDay(2, 30).Unix()))
			for _, n := range account.OverlapNotes() {
				account.DropOverlapNotes(n.ID) // seen
			}
		}
		sum = move(t, account)
		wantHeld(t, s, "maths 00:00:00 1800", "art 01:00:00 1500", "maths 02:00:00 3600", "art 03:00:00 1800",
			"maths 04:00:00 7200", "maths 06:00:00 7200", "maths 08:00:00 3600",
			"art 10:00:00 610", "art 11:00:00 611", "art 12:00:00 612", "art 13:00:00 613", "art 14:00:00 614")
		if sum.Sessions != 10 {
			t.Errorf("lost=%v: summary %+v", lost, sum)
		}
		notes := account.OverlapNotes()
		if !lost && (len(notes) != 1 || notes[0].Saved != 1800 || notes[0].Others[0].Name != "Maths") || lost && len(notes) != 0 {
			t.Errorf("lost=%v: messages %+v", lost, notes)
		}
	}
}

// Before F28 a 429 without a hint (too many requests) is not taken for the
// rules: nothing is cut, and the file stays.
func TestB55AnyOther429Waits(t *testing.T) {
	s, account, off, maths, art := moving(t)
	tenSessions(t, off, maths, art)
	posts := 0
	s.failing(func(request string) string {
		if request == "POST sessions" {
			posts++
			return "429"
		}
		return ""
	})
	if _, err := account.UploadOffline(); err == nil || !HasOfflineData() || len(s.held()) != 0 {
		t.Errorf("err %v, holds %v", err, s.held())
	}
	s.locked(func() {
		if posts != 1 {
			t.Errorf("%d requests with sessions, want 1", posts)
		}
	})
}

// B55.5: 3,000 sessions, and 1,500 of them in the account already, with replies
// capped at 1,000 rows.
func TestB55ThreeThousandSessions(t *testing.T) {
	s, account, off, maths, _ := moving(t)
	err := off.local.update(func(d *offlineData) error {
		for i := range 3000 {
			d.Sessions = append(d.Sessions, apiSession{ID: d.newID(), HabitID: maths, ActualSeconds: 600,
				StartTime: someDay.Add(time.Duration(i) * time.Hour)})
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3000; i += 2 {
		s.has(7, someDay.Add(time.Duration(i)*time.Hour), 600)
	}
	if sum := move(t, account); sum.Sessions != 3000 {
		t.Errorf("summary %+v", sum)
	}
	if got := len(s.held()); got != 3000 {
		t.Errorf("%d sessions in the account, want 3000", got)
	}
}

// B55.7: sessions that are cut, moved by tries that were cut off: the pieces
// are there once, the text counts every session, and a message names the other
// session, never the session's own pieces, also when the first message was seen
// and cleared.
func TestB55CutSessionsAreKnownByWhatWasSent(t *testing.T) {
	for _, c := range []struct {
		name string
		// file fills the offline file and the account, and returns how many
		// sessions the file holds.
		file func(t *testing.T, s *movedTo, off *Client, maths, art int) int
		want []string
		cut  int // the length of the session the one message is about
	}{
		{"one of the ten", func(t *testing.T, s *movedTo, off *Client, maths, art int) int {
			tenSessions(t, off, maths, art)
			s.has(7, onDay(0, 50), 900)
			return 10
		}, []string{"maths 00:00:00 1800", "maths 00:50:00 900", "art 01:05:00 1200", "maths 02:00:00 3600",
			"art 02:30:00 3600", "maths 04:00:00 18000", "art 10:00:00 610", "art 11:00:00 611",
			"art 12:00:00 612", "art 13:00:00 613", "art 14:00:00 614"}, 1500},
		{"it overlaps another of the file", func(t *testing.T, s *movedTo, off *Client, maths, art int) int {
			stored(t, off, maths, onDay(2, 0), 3600)
			stored(t, off, art, onDay(2, 30), 3600)
			s.has(8, onDay(3, 15), 3600)
			return 2
		}, []string{"maths 02:00:00 3600", "art 02:30:00 2700", "art 03:15:00 3600"}, 3600},
		{"the account's is inside it, same subject", func(t *testing.T, s *movedTo, off *Client, maths, art int) int {
			stored(t, off, maths, onDay(2, 0), 3600)
			s.has(7, onDay(2, 10), 600)
			return 1
		}, []string{"maths 02:00:00 600", "maths 02:10:00 600", "maths 02:20:00 2400"}, 3600},
	} {
		for _, seen := range []bool{false, true} {
			// again: before the second try another session is logged in a
			// window left in offline use, which is cut too, and that try's
			// reply is lost as well.
			for _, again := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s, seen=%v, again=%v", c.name, seen, again), func(t *testing.T) {
					s, account, off, maths, art := moving(t)
					s.habits = append(s.habits, apiHabit{ID: 8, Name: "art"})
					sessions, want := c.file(t, s, off, maths, art), c.want
					look := func() {
						if seen {
							for _, n := range account.OverlapNotes() {
								account.DropOverlapNotes(n.ID)
							}
						}
					}
					sum := moveCutOff(t, s, account, func() {
						look()
						if !again {
							return
						}
						stored(t, off, art, onDay(20, 0), 3600)
						s.has(7, onDay(20, 30), 3600)
						sessions, want = sessions+1, append(slices.Clone(want), "art 20:00:00 1800", "maths 20:30:00 3600")
						s.failing(func(request string) string {
							if request == "POST sessions" {
								return "lost"
							}
							return ""
						})
						if _, err := account.UploadOffline(); err == nil {
							t.Fatal("a second move with a lost reply succeeded")
						}
						s.failing(nil)
						look()
					})
					wantHeld(t, s, want...)
					if sum.Sessions != sessions {
						t.Errorf("the text counts %d sessions of %d", sum.Sessions, sessions)
					}
					var about []int
					for _, n := range account.OverlapNotes() {
						about = append(about, n.Seconds)
						if len(n.Others) != 1 {
							t.Errorf("a message names more than the other session: %+v", n)
						}
					}
					slices.Sort(about)
					wanted := []int{}
					if !seen {
						wanted = append(wanted, c.cut)
						if again {
							wanted = append(wanted, 3600)
						}
						slices.Sort(wanted)
					}
					if !slices.Equal(about, wanted) {
						t.Errorf("messages about %v, want %v: %+v", about, wanted, account.OverlapNotes())
					}
				})
			}
		}
	}
}

// B55.7: one piece in the account shows that the request was stored: a piece
// removed there since is not sent again.
func TestB55ARemovedPieceStaysRemoved(t *testing.T) {
	s, account, off, maths, _ := moving(t)
	stored(t, off, maths, onDay(2, 0), 3600)
	s.has(7, onDay(2, 10), 600)
	sum := moveCutOff(t, s, account, func() {
		s.locked(func() {
			s.sessions = slices.DeleteFunc(s.sessions, func(se apiSession) bool { return se.StartTime.Equal(onDay(2, 0)) })
		})
	})
	wantHeld(t, s, "maths 02:10:00 600", "maths 02:20:00 2400")
	if sum.Sessions != 1 || sum.Hours != 3000.0/3600 {
		t.Errorf("summary %+v", sum)
	}
}

// B55: when what is about to be sent cannot be noted, nothing is sent and the
// offline file stays. Here the data folder turns read-only after the database
// refused 5 hours in one piece.
func TestB55NothingIsSentWithoutItsNote(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a folder cannot be made read-only there")
	}
	s, account, off, maths, _ := moving(t)
	s.everyone = true
	stored(t, off, maths, onDay(2, 0), 5*3600)
	dir := filepath.Dir(off.local.path)
	posts := 0
	s.failing(func(request string) string {
		if request == "POST sessions" {
			posts++
			if err := os.Chmod(dir, 0500); err != nil {
				t.Error(err)
			}
		}
		return ""
	})
	_, err := account.UploadOffline()
	_ = os.Chmod(dir, 0700)
	held := s.held()
	s.locked(func() {
		if err == nil || posts != 1 || len(held) != 0 || !HasOfflineData() {
			t.Errorf("err %v, %d requests, holds %v", err, posts, held)
		}
	})
}

// twoTodos adds a to-do that is done and one that is not.
func twoTodos(t *testing.T, off *Client) {
	t.Helper()
	read, err := off.AddTodo("read")
	if err != nil {
		t.Fatal(err)
	}
	if err := off.ToggleTodo(read.ID, true); err != nil {
		t.Fatal(err)
	}
	if _, err := off.AddTodo("write"); err != nil {
		t.Fatal(err)
	}
}

// B55.8: the request for the to-dos fails, or its reply is lost: the offline
// file stays, and after the next try the to-dos are there once, no session
// doubled.
func TestB55ToDosMoveOrTheFileStays(t *testing.T) {
	for _, c := range [][2]string{{"POST todos", "500"}, {"POST todos", "lost"}, {"GET todos", "500"}} {
		s, account, off, maths, art := moving(t)
		want := tenSessions(t, off, maths, art)
		twoTodos(t, off)
		s.failing(func(request string) string {
			if request == c[0] {
				return c[1]
			}
			return ""
		})
		if _, err := account.UploadOffline(); err == nil || !HasOfflineData() {
			t.Errorf("%v: %v, offline file there: %v", c, err, HasOfflineData())
			continue
		}
		s.failing(nil)
		sum := move(t, account)
		wantHeld(t, s, want...)
		s.locked(func() {
			if len(s.todos) != 2 || sum.Todos != 2 || sum.Sessions != 10 {
				t.Errorf("%v: %d to-dos, summary %+v", c, len(s.todos), sum)
			}
			for _, td := range s.todos {
				if td.Completed != (td.Text == "read") || (td.CompletedAt != nil) != td.Completed {
					t.Errorf("%v: to-do %+v", c, td)
				}
			}
		})
	}
}

// B55.9: a message from offline use that was not seen is shown once after the
// move, also when the move was cut off and done again.
func TestB55UnseenOfflineMessagesMoveAlong(t *testing.T) {
	for _, c := range []string{"", "POST sessions", "GET user_settings"} {
		s, account, off, maths, art := moving(t)
		keep(t, off, NewSession{HabitID: maths, ActualSeconds: 3600, Start: onDay(2, 0)})
		keep(t, off, NewSession{HabitID: art, ActualSeconds: 3600, Start: onDay(2, 30)}) // cut in offline.json
		if n := len(off.OverlapNotes()); n != 1 {
			t.Fatalf("%d offline messages", n)
		}
		path := off.local.notesPath()
		if c != "" {
			s.failing(func(request string) string {
				if request == c {
					return "lost"
				}
				return ""
			})
			_, _ = account.UploadOffline()
			s.failing(nil)
		}
		if HasOfflineData() {
			move(t, account)
		}
		if notes := account.OverlapNotes(); len(notes) != 1 || notes[0].Name != "art" || notes[0].Saved != 1800 {
			t.Errorf("cut off at %q: messages of the account %+v", c, notes)
		}
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Errorf("cut off at %q: overlaps_offline.json is left: %v", c, err)
		}
	}
}

// B55.10: a window left open in offline use logs a session after another window
// moved the hours. The next move brings it along once, on the same subject.
func TestB55SecondMove(t *testing.T) {
	s, account, off, maths, _ := moving(t)
	if _, err := off.ListHabits(); err != nil {
		t.Fatal(err)
	}
	stored(t, off, maths, onDay(2, 0), 1800)
	move(t, account)
	if _, err := off.LogSession(NewSession{HabitID: maths, ActualSeconds: 1800, Start: onDay(5, 0)}, false, nil, onDay(12, 0)); err != nil {
		t.Fatal(err)
	}
	if !HasOfflineData() {
		t.Fatal("no new offline file")
	}
	move(t, account)
	wantHeld(t, s, "maths 02:00:00 1800", "maths 05:00:00 1800")
}

// listed is the subjects c lists, as "name number".
func listed(t *testing.T, c *Client) []string {
	t.Helper()
	hs, err := c.ListHabits()
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, h := range hs {
		out = append(out, fmt.Sprintf("%s %d", h.Name, h.ID))
	}
	return out
}

// B59: a window left open in offline use keeps the subjects it has shown after
// another window moved the offline hours, and can save on them. Looking writes
// nothing, and only what is used moves again.
func TestB59WindowLeftOpenKeepsItsSubjects(t *testing.T) {
	s, account, off, maths, art := moving(t)
	gym, _ := off.AddHabit("gym", "#111")
	before := listed(t, off)
	stored(t, off, maths, onDay(2, 0), 1800)
	move(t, account)
	s.locked(func() { // removed in the account since, and not used here
		s.habits = slices.DeleteFunc(s.habits, func(h apiHabit) bool { return h.Name == "gym" })
	})

	if got := listed(t, off); !slices.Equal(got, before) {
		t.Errorf("after the move %v, before %v", got, before)
	}
	for _, id := range []int{maths, art, gym} {
		if _, err := off.GetHabit(id); err != nil {
			t.Errorf("subject %d: %v", id, err)
		}
	}
	if HasOfflineData() {
		t.Error("looking made an offline file")
	}

	for hour, id := range map[int]int{5: maths, 7: art} {
		if _, err := off.LogSession(NewSession{HabitID: id, ActualSeconds: 1800, Start: onDay(hour, 0)}, false, nil, onDay(23, 0)); err != nil {
			t.Errorf("typed on subject %d: %v", id, err)
		}
	}
	keep(t, off, NewSession{HabitID: art, ActualSeconds: 600, Start: onDay(9, 0)}) // a timer run
	if got := listed(t, off); !slices.Equal(got, before) {
		t.Errorf("after saving %v, before %v", got, before)
	}

	move(t, account)
	wantHeld(t, s, "maths 02:00:00 1800", "maths 05:00:00 1800", "art 07:00:00 1800", "art 09:00:00 600")
	s.locked(func() {
		if len(s.habits) != 2 {
			t.Errorf("subjects of the account %+v, want Maths and art", s.habits)
		}
	})
}

// B59.3: a subject added after the move gets its own number, before and after a
// first save, and takes no one's place.
func TestB59NewSubjectGetsItsOwnNumber(t *testing.T) {
	for _, saveFirst := range []bool{false, true} {
		_, account, off, maths, art := moving(t)
		gym, _ := off.AddHabit("gym", "#111")
		listed(t, off)
		move(t, account)
		if saveFirst {
			keep(t, off, NewSession{HabitID: maths, ActualSeconds: 600, Start: onDay(5, 0)})
		}
		bio, err := off.AddHabit("bio", "#111")
		if err != nil {
			t.Fatal(err)
		}
		want := []string{fmt.Sprint("art ", art), fmt.Sprint("bio ", bio), fmt.Sprint("gym ", gym), fmt.Sprint("maths ", maths)}
		if got := listed(t, off); bio == maths || bio == art || bio == gym || !slices.Equal(got, want) {
			t.Errorf("saved first %v: listed %v, want %v", saveFirst, got, want)
		}
	}
}

// B59.4: a subject that moved away can still be archived, and be taken out of
// the streak.
func TestB59ArchiveAndStreak(t *testing.T) {
	_, account, off, maths, art := moving(t)
	listed(t, off)
	move(t, account)
	if err := off.ArchiveHabit(art); err != nil {
		t.Errorf("archive: %v", err)
	}
	if got, want := listed(t, off), []string{fmt.Sprint("maths ", maths)}; !slices.Equal(got, want) {
		t.Errorf("after archiving %v, want %v", got, want)
	}
	if err := off.SetHabitCountsForStreak(maths, false); err != nil {
		t.Errorf("streak: %v", err)
	}
	if h, err := off.GetHabit(maths); err != nil || h.CountsForStreak {
		t.Errorf("%+v %v: want it out of the streak", h, err)
	}
}

// B59 on generated cases: a window left in offline use adds, archives and saves
// while another one moves the hours at random moments. It always lists its own
// subjects under the numbers it knows them by, and in the end every session is
// in the account once, on its subject.
func TestB59Generated(t *testing.T) {
	for seed := range uint64(100) {
		r := rand.New(rand.NewPCG(seed, 30))
		s, account, off, maths, art := moving(t)
		ids, live := map[string]int{"maths": maths, "art": art}, []string{"art", "maths"}
		var want []string
		var did []string
		listed(t, off)
		for step := range 25 {
			i := r.IntN(len(live) + 1)
			name := ""
			if i < len(live) {
				name = live[i]
			}
			var err error
			switch op := r.IntN(6); {
			case op == 0:
				did = append(did, "move")
				move(t, account)
			case op == 1 || name == "":
				name = fmt.Sprintf("s%02d", step)
				did = append(did, "add "+name)
				ids[name], err = off.AddHabit(name, "#111")
				live = append(live, name)
				slices.Sort(live)
			case op == 2:
				did = append(did, "archive "+name)
				err = off.ArchiveHabit(ids[name])
				live = slices.Delete(live, i, i+1)
			case op == 3:
				did = append(did, "streak "+name)
				err = off.SetHabitCountsForStreak(ids[name], r.IntN(2) == 0)
			default:
				did = append(did, "save "+name)
				n := NewSession{HabitID: ids[name], ActualSeconds: 600, Start: onDay(0, 20*step)}
				if op == 4 {
					_, err = off.LogSession(n, false, nil, onDay(23, 0))
				} else {
					keep(t, off, n)
				}
				want = append(want, fmt.Sprintf("%s %s 600", name, n.Start.Format("15:04:05")))
			}
			var names []string
			for _, n := range live {
				names = append(names, fmt.Sprintf("%s %d", n, ids[n]))
			}
			if got := listed(t, off); err != nil || !slices.Equal(got, names) {
				t.Fatalf("seed %d after %v: %v, listed %v, want %v", seed, did, err, got, names)
			}
		}
		move(t, account)
		if got := s.held(); !slices.Equal(got, want) {
			t.Fatalf("seed %d after %v:\nthe account holds %v\nwant %v", seed, did, got, want)
		}
		seen := map[string]bool{}
		s.locked(func() {
			for _, h := range s.habits {
				if seen[strings.ToLower(h.Name)] {
					t.Fatalf("seed %d after %v: %q is twice in the account", seed, did, h.Name)
				}
				seen[strings.ToLower(h.Name)] = true
			}
		})
	}
}

// B55 on generated cases: random offline files and accounts, moved through
// requests that fail or lose their reply at random, over several tries, with
// messages seen at random and sessions logged between tries in a window left in
// offline use. In the end every session and to-do is there once, cut only to
// what the account had.
func TestB55Generated(t *testing.T) {
	seed := uint64(time.Now().UnixNano())
	t.Log("seed", seed)
	r := rand.New(rand.NewPCG(seed, 0))
	thrice := 0
	defer func() {
		t.Log("moves that took three tries or more:", thrice)
		if !t.Failed() && thrice == 0 {
			t.Error("no move took three tries")
		}
	}()
	for round := range 600 {
		s, account, off, maths, art := moving(t)
		s.everyone = round%3 == 0
		s.habits = append(s.habits, apiHabit{ID: 8, Name: "art"})
		type made struct {
			habit int
			span  Span
		}
		// Sessions of another computer: they do not overlap each other.
		var before []Span
		for i := range r.IntN(5) {
			before = append(before, Span{HabitID: 7 + r.IntN(2), Start: onDay(i*3, r.IntN(120)), Seconds: 1 + r.IntN(3600)})
		}
		var offline []made
		for range 1 + r.IntN(8) {
			habit := []int{maths, art}[r.IntN(2)]
			span := Span{HabitID: map[int]int{maths: 7, art: 8}[habit], Start: onDay(r.IntN(12), r.IntN(60)).Add(time.Duration(r.IntN(60_000)) * time.Millisecond),
				Seconds: 1 + r.IntN([]int{30, 3600, 4 * 3600}[r.IntN(3)])}
			span.Start = span.Start.Truncate(time.Second)
			if slices.ContainsFunc(offline, func(m made) bool { return m.span == span }) {
				continue
			}
			offline = append(offline, made{habit, span})
			stored(t, off, habit, span.Start.Add(time.Duration(r.IntN(1000))*time.Millisecond), span.Seconds)
		}
		for _, o := range before {
			s.has(o.HabitID, o.Start, o.Seconds)
		}
		todos := r.IntN(3)
		for i := range todos {
			if _, err := off.AddTodo(fmt.Sprint("to-do ", i)); err != nil {
				t.Fatal(err)
			}
		}
		faults, seen := r.IntN(8), false
		bad := rand.New(rand.NewPCG(seed, uint64(round)+1)) // for the server's side
		s.failing(func(string) string {
			if faults > 0 && bad.IntN(3) == 0 {
				faults--
				return []string{"500", "lost", "lost"}[bad.IntN(3)]
			}
			return ""
		})
		tries, later, sum := 0, 0, OfflineSummary{}
		for HasOfflineData() {
			var err error
			if sum, err = account.UploadOffline(); err != nil && r.IntN(2) == 0 {
				for _, n := range account.OverlapNotes() {
					account.DropOverlapNotes(n.ID)
					seen = true
				}
			}
			if tries++; tries > 40 {
				t.Fatalf("round %d: never moved: %v", round, err)
			}
			// Far from all the others, and half taken in the account: it is
			// cut, so the next try has something new to note.
			if err != nil && later < 2 && r.IntN(3) == 0 {
				span := Span{HabitID: 8, Start: onDay(20+2*later, 0), Seconds: 3600}
				taken := Span{HabitID: 7, Start: onDay(20+2*later, 30), Seconds: 3600}
				stored(t, off, art, span.Start, span.Seconds)
				s.has(taken.HabitID, taken.Start, taken.Seconds)
				offline, before = append(offline, made{art, span}), append(before, taken)
				later++
			}
		}
		if tries > 2 {
			thrice++
		}
		fail := func(format string, args ...any) {
			t.Fatalf("round %d (everyone=%v, %d tries): %s\nbefore %+v\noffline %+v\naccount %v\nmessages %+v",
				round, s.everyone, tries, fmt.Sprintf(format, args...), before, offline, s.held(), account.OverlapNotes())
		}
		var rows []Span
		stored := 0
		s.locked(func() {
			stored = len(s.todos)
			for _, se := range s.sessions {
				rows = append(rows, Span{HabitID: se.HabitID, Start: se.StartTime, Seconds: se.ActualSeconds})
			}
		})
		if stored != todos {
			fail("%d to-dos, want %d", stored, todos)
		}
		if !s.everyone {
			want := slices.Clone(before)
			there := 0
			for _, m := range offline {
				pieces, clashes := Cut(m.span, before)
				if clashes != nil {
					if len(pieces) > 0 {
						there++
					}
					if !seen && !slices.ContainsFunc(account.OverlapNotes(), func(n common.Overlap) bool { return n.Start.Equal(m.span.Start) }) {
						fail("no message about %+v", m.span)
					}
				} else {
					there++
				}
				want = append(want, pieces...)
			}
			key := func(spans []Span) []string {
				var out []string
				for _, p := range spans {
					out = append(out, fmt.Sprint(p.HabitID, p.Start.Unix(), p.Seconds))
				}
				slices.Sort(out)
				return out
			}
			if !slices.Equal(key(rows), key(want)) {
				fail("holds %v, want %v", key(rows), key(want))
			}
			if sum.Sessions != there {
				fail("the text counts %d sessions, want %d", sum.Sessions, there)
			}
			// A session with nothing free is cut again at a later try, and
			// may then be told of what was saved meanwhile.
			for _, n := range account.OverlapNotes() {
				for _, o := range n.Others {
					if n.Saved == 0 {
						break
					}
					if !slices.ContainsFunc(before, func(b Span) bool { return b.Start.Equal(o.Start) && b.Seconds == o.Seconds }) {
						fail("a message names a session of the file: %+v", n)
					}
				}
			}
			continue
		}
		for i, a := range rows {
			if a.Seconds > longestSpan {
				fail("a session of %d s", a.Seconds)
			}
			for _, b := range rows[i+1:] {
				if Overlaps(a, b) {
					fail("%+v overlaps %+v", a, b)
				}
			}
		}
		// Every offline second is in the account, but for rests under 10 s.
		for _, m := range offline {
			taken := slices.Clone(rows)
			slices.SortFunc(taken, func(a, b Span) int { return a.Start.Compare(b.Start) })
			free := m.span.Start
			for _, o := range append(taken, Span{Start: m.span.End()}) {
				to := o.Start
				if to.After(m.span.End()) {
					to = m.span.End()
				}
				if to.Sub(free) >= shortPiece*time.Second {
					fail("%v of %+v is nowhere, from %v", to.Sub(free), m.span, free)
				}
				if o.End().After(free) {
					free = o.End()
				}
			}
		}
	}
}

// --- sessions the database would refuse ---

// atStart is what the app does with the queue at each start.
func atStart(t *testing.T, account *Client) PendingResult {
	t.Helper()
	if err := account.RequeueRefused(); err != nil {
		t.Fatal(err)
	}
	return account.SendPending()
}

func TestOneRefusedOfflineSessionDoesNotBlockTheRest(t *testing.T) {
	s, account, off, maths, art := moving(t)
	stored(t, off, maths, onDay(1, 0), 1800)
	later := time.Now().Add(48 * time.Hour).Truncate(time.Second)
	stored(t, off, art, later, 1500)
	stored(t, off, maths, onDay(3, 0), 600)

	if sum := move(t, account); sum.Sessions != 2 || sum.Hours != float64(2400)/3600 {
		t.Errorf("summary %+v", sum)
	}
	wantHeld(t, s, "maths 01:00:00 1800", "maths 03:00:00 600")
	if n := len(queued(t, account)); n != 1 {
		t.Fatalf("%d sessions queued, want 1", n)
	}
	for start := range 3 {
		res := atStart(t, account)
		if len(res.Refused) != 1 || res.Refused[0].Reason != "session ends in the future" {
			t.Fatalf("start %d: %+v", start, res)
		}
		if q, r := queued(t, account), refusedRows(t, account); len(q) != 0 || len(r) != 1 {
			t.Fatalf("start %d: queued %v, refused %v", start, q, r)
		}
	}
	// The server's clock is past its end by then.
	s.locked(func() { s.ahead = 72 * time.Hour })
	for range 2 {
		atStart(t, account)
	}
	if got := len(s.held()); got != 3 {
		t.Errorf("the account holds %d sessions, want 3: %v", got, s.held())
	}
	if q, r := queued(t, account), refusedRows(t, account); len(q)+len(r) != 0 {
		t.Errorf("still here: %v %v", q, r)
	}
}

// Each limit of the database: what is over it stays, what is on it moves.
func TestOfflineSessionsAtTheLimits(t *testing.T) {
	first := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	rows := []struct {
		name                      string
		start                     time.Time
		actual, overtime, planned int
		moves                     bool
	}{
		{"1 s", onDay(0, 0), 1, 0, 25, true},
		{"57,600 s", onDay(24, 0), 57600, 0, 25, true},
		{"all overtime", onDay(48, 0), 600, 600, 25, true},
		{"planned 0", onDay(72, 0), 600, 0, 0, true},
		{"planned 1,440", onDay(96, 0), 600, 0, 1440, true},
		{"2020", first, 600, 0, 25, true},
		{"0 s", onDay(120, 0), 0, 0, 25, false},
		{"57,601 s", onDay(144, 0), 57601, 0, 25, false},
		{"overtime above the length", onDay(168, 0), 600, 601, 25, false},
		{"overtime below 0", onDay(192, 0), 600, -1, 25, false},
		{"planned 1,441", onDay(216, 0), 600, 0, 1441, false},
		{"planned below 0", onDay(240, 0), 600, 0, -1, false},
		{"2019", first.Add(-time.Second), 600, 0, 25, false},
	}
	s, account, off, maths, _ := moving(t)
	moves := 0
	for _, row := range rows {
		err := off.local.update(func(d *offlineData) error {
			d.Sessions = append(d.Sessions, apiSession{ID: d.newID(), HabitID: maths, ActualSeconds: row.actual,
				OvertimeSeconds: row.overtime, PlannedMinutes: row.planned, StartTime: row.start})
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		if row.moves {
			moves++
		}
	}
	if sum := move(t, account); sum.Sessions != moves {
		t.Errorf("summary %+v, want %d sessions", sum, moves)
	}
	kept := map[int64]bool{}
	for _, row := range queued(t, account) {
		kept[sessionOf(row).Start.Unix()] = true
	}
	for _, row := range rows {
		if kept[row.start.Unix()] == row.moves {
			t.Errorf("%s: set aside %v", row.name, kept[row.start.Unix()])
		}
	}
	if got := len(s.held()); got != moves {
		t.Errorf("the account holds %d, want %d: %v", got, moves, s.held())
	}
}

// What ends in the future is judged by the server's clock, with a minute to
// spare.
func TestOfflineSessionInTheFutureByTheServersClock(t *testing.T) {
	for _, c := range []struct {
		name         string
		server, ends time.Duration // the server's clock, and the end, from this computer's now
		moves        bool
	}{
		{"30 s ahead", 0, 30 * time.Second, true},
		{"2 min ahead", 0, 2 * time.Minute, false},
		{"computer fast, 30 s ahead of the server", -10 * time.Minute, -10*time.Minute + 30*time.Second, true},
		{"computer fast, 2 min ahead of the server", -10 * time.Minute, -8 * time.Minute, false},
		{"computer slow", 10 * time.Minute, 9 * time.Minute, true},
	} {
		s, account, off, maths, _ := moving(t)
		s.ahead = c.server
		stored(t, off, maths, time.Now().Add(c.ends-time.Hour), 3600)
		sum := move(t, account)
		if (sum.Sessions == 1) != c.moves || (len(queued(t, account)) == 0) != c.moves {
			t.Errorf("%s: summary %+v, queued %v", c.name, sum, queued(t, account))
		}
	}
}

// A refusal of the whole request leaves everything where it is.
func TestFailedMoveSetsNothingAside(t *testing.T) {
	for _, fault := range []string{"429", "500", "no connection"} {
		s, account, off, maths, _ := moving(t)
		stored(t, off, maths, onDay(1, 0), 1800)
		stored(t, off, maths, time.Now().Add(48*time.Hour), 1500)
		url := account.baseURL
		if fault == "no connection" {
			account.baseURL = deadURL
		}
		s.failing(func(request string) string {
			if request == "POST sessions" {
				return fault
			}
			return ""
		})
		if _, err := account.UploadOffline(); err == nil || !HasOfflineData() {
			t.Errorf("%s: %v", fault, err)
		}
		if q, r := queued(t, account), refusedRows(t, account); len(q)+len(r)+len(s.held()) != 0 {
			t.Errorf("%s: queued %v, refused %v, account %v", fault, q, r, s.held())
		}
		account.baseURL = url
		s.failing(nil)
		if sum := move(t, account); sum.Sessions != 1 || len(queued(t, account)) != 1 {
			t.Errorf("%s: then %+v, queued %v", fault, sum, queued(t, account))
		}
	}
}

// A queue that cannot be written keeps the offline file.
func TestOfflineFileStaysWhenTheQueueCannotBeWritten(t *testing.T) {
	_, account, off, maths, _ := moving(t)
	stored(t, off, maths, time.Now().Add(48*time.Hour), 1500)
	path, err := outboxPath(account.userID)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := account.UploadOffline(); err == nil || !HasOfflineData() {
		t.Fatalf("err %v, offline file there: %v", err, HasOfflineData())
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	move(t, account)
	if n := len(queued(t, account)); n != 1 {
		t.Errorf("%d sessions queued, want 1", n)
	}
}

// blockBackup keeps the offline file from being set aside for the next seconds,
// as when tpom is stopped just before that.
func blockBackup(t *testing.T) (unblock func()) {
	t.Helper()
	dir, err := DataDir()
	if err != nil {
		t.Fatal(err)
	}
	var made []string
	for i := range 30 {
		name := filepath.Join(dir, "offline-uploaded-"+time.Now().Add(time.Duration(i)*time.Second).Format("20060102-150405")+".json")
		if os.MkdirAll(filepath.Join(name, "x"), 0700) == nil {
			made = append(made, name)
		}
	}
	return func() {
		for _, name := range made {
			os.RemoveAll(name)
		}
	}
}

// blockQueue keeps the queue from being written, as when tpom is stopped just
// before that. It cannot while there is a queue file.
func blockQueue(t *testing.T, account *Client) (unblock func()) {
	t.Helper()
	path, err := outboxPath(account.userID)
	if err != nil {
		t.Fatal(err)
	}
	if os.Mkdir(path, 0700) != nil {
		return func() {}
	}
	return func() {
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
	}
}

// With a fast clock a session that has just ended is set aside, and the queue
// sends it at an earlier start. A move stopped on the way, at whatever step,
// with starts of the app before it is tried again, stores it once.
func TestStoppedMoveWithAFastClockStoresOnce(t *testing.T) {
	for _, fast := range []time.Duration{2 * time.Minute, 10 * time.Minute, time.Hour} {
		for _, stop := range []string{"before the queue", "before the file is set aside"} {
			for _, later := range []bool{false, true} { // by the retry the time has passed
				name := fmt.Sprint(fast, " fast, stopped ", stop, ", later ", later)
				s, account, off, maths, _ := moving(t)
				s.ahead = -fast
				stored(t, off, maths, time.Now().Add(-30*time.Minute).Truncate(time.Second), 1800)
				var unblock func()
				if stop == "before the queue" {
					unblock = blockQueue(t, account)
				} else {
					unblock = blockBackup(t)
				}
				if _, err := account.UploadOffline(); err == nil || !HasOfflineData() {
					t.Fatalf("%s: the move was not stopped: %v", name, err)
				}
				unblock()
				res := atStart(t, account)
				if len(s.held()) != 0 {
					t.Errorf("%s: sent before the move was over: %v", name, s.held())
				}
				if res.Left > 0 && res.Reason != "your offline hours have not finished moving" {
					t.Errorf("%s: waits for %q", name, res.Reason)
				}
				if later {
					s.locked(func() { s.ahead = 0 })
				}
				move(t, account)
				atStart(t, account)
				if got := s.held(); len(got) != 1 || !strings.HasSuffix(got[0], " 1800") {
					t.Errorf("%s: the account holds %v", name, got)
				}
				if q, r := queued(t, account), refusedRows(t, account); len(q)+len(r) != 0 {
					t.Errorf("%s: queued %v, refused %v", name, q, r)
				}
			}
		}
	}
}

// Random offline files with sessions that move and sessions the database
// refuses, moved over tries with requests that fail or lose their reply, and
// tries stopped just before the queue or just before the file is set aside,
// with starts of the app in between, on a computer whose clock may be fast and
// sessions that have just ended by it. In the end each good session is in the
// account once, and each refused one is once in the queue or the refused file.
func TestRefusedOfflineSessionsGenerated(t *testing.T) {
	seed := uint64(time.Now().UnixNano())
	if n, err := strconv.ParseUint(os.Getenv("TPOM_TEST_SEED"), 10, 64); err == nil {
		seed = n
	}
	t.Log("seed", seed)
	r := rand.New(rand.NewPCG(seed, 0))
	rounds := 150
	if n, err := strconv.Atoi(os.Getenv("TPOM_TEST_ROUNDS")); err == nil {
		rounds = n
	}
	for round := range rounds {
		s, account, off, maths, _ := moving(t)
		// The account may have the subject archived, or twice.
		archivedThere, twice, archivedHere := r.IntN(2) == 0, r.IntN(4) == 0, r.IntN(3) == 0
		s.habits[0].Archived = archivedThere
		if twice {
			s.habits = append(s.habits, apiHabit{ID: 8, Name: "MATHS", Archived: !archivedThere})
			if r.IntN(2) == 0 {
				slices.Reverse(s.habits)
			}
		}
		if archivedHere {
			if err := off.ArchiveHabit(maths); err != nil {
				t.Fatal(err)
			}
		}
		var good, bad []string // "start length"
		// A fast clock, and sessions that ended by it in that margin: more
		// than the margin apart, as the queue moves one back by it. Each has a
		// length of its own, over those of the others.
		recent := map[int]bool{}
		if r.IntN(2) == 0 {
			fast := time.Duration(2+r.IntN(60)) * time.Minute
			s.ahead = -fast
			end := time.Now().Add(-time.Duration(r.Int64N(int64(fast / 2)))).Truncate(time.Second)
			for i := range 1 + r.IntN(3) {
				length := 4000 + i
				start := end.Add(-time.Duration(length) * time.Second)
				stored(t, off, maths, start, length)
				recent[length] = true
				end = start.Add(-fast - 10*time.Minute)
			}
		}
		for i := range 1 + r.IntN(8) {
			start := onDay(24*i, r.IntN(600))
			se := apiSession{HabitID: maths, ActualSeconds: 1 + r.IntN(3600), PlannedMinutes: 25, StartTime: start}
			refused := true
			switch r.IntN(8) {
			case 0:
				se.StartTime = time.Now().Add(time.Duration(48+24*i) * time.Hour).Truncate(time.Second).UTC()
			case 1:
				se.StartTime = start.AddDate(-10, 0, 0)
			case 2:
				se.PlannedMinutes = 1441
			case 3:
				se.OvertimeSeconds = se.ActualSeconds + 1
			default:
				refused = false
			}
			err := off.local.update(func(d *offlineData) error {
				se.ID = d.newID()
				d.Sessions = append(d.Sessions, se)
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
			key := fmt.Sprint(se.StartTime.Unix(), " ", se.ActualSeconds)
			if refused {
				bad = append(bad, key)
			} else {
				good = append(good, key)
			}
		}
		faults := r.IntN(8)
		server := rand.New(rand.NewPCG(seed, uint64(round)+1))
		s.failing(func(string) string {
			if faults > 0 && server.IntN(3) == 0 {
				faults--
				return []string{"500", "lost", "lost"}[server.IntN(3)]
			}
			return ""
		})
		stops := r.IntN(3)
		for tries := 0; HasOfflineData(); tries++ {
			if tries > 40 {
				t.Fatalf("seed %d round %d: never moved", seed, round)
			}
			unblock := func() {}
			if stops > 0 && r.IntN(2) == 0 {
				stops--
				if r.IntN(2) == 0 {
					unblock = blockQueue(t, account)
				} else {
					unblock = blockBackup(t)
				}
			}
			account.UploadOffline()
			unblock()
			if r.IntN(2) == 0 {
				atStart(t, account)
			}
			if r.IntN(3) == 0 { // the time has passed, or the clock is right again
				s.locked(func() { s.ahead = 0 })
			}
		}
		s.failing(nil)
		s.locked(func() { s.ahead = 0 })
		atStart(t, account)

		var there, here []string
		s.locked(func() {
			// The sessions are on the active one if there is one; an archived
			// one is brought back only for a subject active offline.
			on, back := 7, archivedThere && !archivedHere && !twice
			if twice && archivedThere {
				on = 8
			}
			for _, h := range s.habits {
				archived := h.ID == 7 && archivedThere && !back || h.ID == 8 && twice && !archivedThere
				if (h.ID == 7 || h.ID == 8) && h.Archived != archived {
					t.Errorf("seed %d round %d: subject %d archived %v", seed, round, h.ID, h.Archived)
				}
			}
			for _, se := range s.sessions {
				if se.HabitID != on {
					t.Errorf("seed %d round %d: a session on subject %d, want %d", seed, round, se.HabitID, on)
				}
				// A recent one may be at an earlier start: by its length.
				if recent[se.ActualSeconds] {
					delete(recent, se.ActualSeconds)
				} else {
					there = append(there, fmt.Sprint(se.StartTime.Unix(), " ", se.ActualSeconds))
				}
			}
			if len(recent) != 0 {
				t.Errorf("seed %d round %d: recent sessions not in the account: %v", seed, round, recent)
			}
		})
		rows := queued(t, account)
		for _, e := range refusedRows(t, account) {
			rows = append(rows, e.Row)
		}
		for _, row := range rows {
			n := sessionOf(row)
			here = append(here, fmt.Sprint(n.Start.Unix(), " ", n.ActualSeconds))
		}
		for _, l := range [][]string{good, bad, there, here} {
			slices.Sort(l)
		}
		if !slices.Equal(there, good) || !slices.Equal(here, bad) {
			t.Fatalf("seed %d round %d:\naccount %v\nwant    %v\nhere    %v\nwant    %v", seed, round, there, good, here, bad)
		}
	}
}

// A subject studied offline is one the person sees after the move.
func TestSubjectStudiedOfflineIsActiveAfterTheMove(t *testing.T) {
	active, archived := apiHabit{ID: 7, Name: "Math"}, apiHabit{ID: 8, Name: "MATH", Archived: true}
	for _, c := range []struct {
		name     string
		account  []apiHabit
		archived bool // offline
		on       int  // the subject the session ends up on; 0 for a new one
		want     bool // that one archived
	}{
		{"archived there", []apiHabit{archived}, false, 8, false},
		{"active and archived", []apiHabit{active, archived}, false, 7, false},
		{"archived and active", []apiHabit{archived, active}, false, 7, false},
		{"archived on both", []apiHabit{archived}, true, 8, true},
		{"none", nil, false, 0, false},
	} {
		s, account, off, _, _ := moving(t)
		s.habits = slices.Clone(c.account)
		math, err := off.AddHabit("math", "#fff")
		if err != nil {
			t.Fatal(err)
		}
		if c.archived {
			if err := off.ArchiveHabit(math); err != nil {
				t.Fatal(err)
			}
		}
		stored(t, off, math, onDay(1, 0), 1800)
		move(t, account)
		s.locked(func() {
			on := s.sessions[0].HabitID
			if c.on != 0 && on != c.on {
				t.Errorf("%s: the session is on %d, want %d", c.name, on, c.on)
			}
			named := 0
			for _, h := range s.habits {
				if strings.EqualFold(h.Name, "math") {
					named++
				}
				if h.ID == on && h.Archived != c.want {
					t.Errorf("%s: archived %v", c.name, h.Archived)
				}
				if h.ID == 8 && on != 8 && !h.Archived {
					t.Errorf("%s: the other one was brought back", c.name)
				}
			}
			if named != max(1, len(c.account)) {
				t.Errorf("%s: %d subjects named math", c.name, named)
			}
		})
	}
}

// A subject that cannot be brought back keeps everything here for the next try.
func TestMoveWaitsWhenASubjectCannotBeBroughtBack(t *testing.T) {
	s, account, off, maths, _ := moving(t)
	s.habits[0].Archived = true
	stored(t, off, maths, onDay(1, 0), 1800)
	s.failing(func(request string) string {
		if request == "PATCH habits" {
			return "500"
		}
		return ""
	})
	if _, err := account.UploadOffline(); err == nil || !HasOfflineData() || len(s.held()) != 0 {
		t.Fatalf("err %v, account %v", err, s.held())
	}
	s.failing(nil)
	move(t, account)
	wantHeld(t, s, "maths 01:00:00 1800")
	s.locked(func() {
		if s.habits[0].Archived {
			t.Error("still archived")
		}
	})
}
