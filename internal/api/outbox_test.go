package api

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/testhome"
)

// The names F10's tests (files_test.go, offline_test.go) use for keeping and
// sending a session, in terms of the functions that do it now.

var ErrQueued = errors.New("kept in the queue")

// CreateSession keeps one session without sending it.
func (c *Client) CreateSession(habitID, planned, actual, overtime int, completed bool, start time.Time) error {
	return c.KeepSessions([]NewSession{{habitID, planned, actual, overtime, completed, start}})
}

// insertSession keeps a queue row without sending it.
func (c *Client) insertSession(row map[string]interface{}) error {
	start, err := time.Parse(time.RFC3339, fmt.Sprint(row["start_time"]))
	if err != nil {
		return err
	}
	err = c.CreateSession(toInt(row["habit_id"]), toInt(row["planned_minutes"]), toInt(row["actual_seconds"]),
		toInt(row["overtime_seconds"]), row["completed"] == true, start)
	if err == nil {
		return ErrQueued
	}
	return err
}

func (c *Client) FlushPendingSessions() (int, error) {
	return c.SendPending().Sent, nil
}

func testClient(t *testing.T, h http.HandlerFunc) *Client {
	t.Helper()
	outboxDirOverride = t.TempDir()
	t.Cleanup(func() { outboxDirOverride = "" })
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return &Client{baseURL: srv.URL, userID: "user-a", httpClient: &http.Client{Timeout: 2 * time.Second}}
}

// otherWindow is a second window of the same account on this computer.
func otherWindow(c *Client) *Client {
	return &Client{baseURL: c.baseURL, userID: c.userID, httpClient: c.httpClient}
}

// session ran for secs seconds and ended just now.
func session(habit, secs int) NewSession {
	return NewSession{HabitID: habit, PlannedMinutes: 25, ActualSeconds: secs, Start: time.Now().Add(-time.Duration(secs) * time.Second)}
}

func keep(t *testing.T, c *Client, s ...NewSession) {
	t.Helper()
	if err := c.KeepSessions(s); err != nil {
		t.Fatal(err)
	}
}

func queued(t *testing.T, c *Client) []map[string]interface{} {
	t.Helper()
	rows, err := readOutbox(c.userID)
	if err != nil {
		t.Fatal(err)
	}
	return rows
}

func refusedRows(t *testing.T, c *Client) []refusedRow {
	t.Helper()
	entries, err := readRefused(c.userID)
	if err != nil {
		t.Fatal(err)
	}
	return entries
}

// writeSessions answers what a sender reads before posting: the sessions that
// start in the asked range, with their subjects' names.
func writeSessions(w io.Writer, q url.Values, stored []map[string]interface{}, habits []apiHabit) {
	from, _ := time.Parse(time.RFC3339, strings.TrimPrefix(q["start_time"][0], "gte."))
	to, _ := time.Parse(time.RFC3339, strings.TrimPrefix(q["start_time"][1], "lte."))
	out := []map[string]interface{}{}
	for i, s := range stored {
		at, _ := time.Parse(time.RFC3339, fmt.Sprint(s["start_time"]))
		if at.Before(from) || at.After(to) {
			continue
		}
		row := map[string]interface{}{"id": i + 1}
		for k, v := range s {
			row[k] = v
		}
		for _, h := range habits {
			if h.ID == toInt(s["habit_id"]) {
				row["habits"] = map[string]interface{}{"name": h.Name}
			}
		}
		out = append(out, row)
	}
	json.NewEncoder(w).Encode(out)
}

// pretend is a server that keeps sessions, and can be told to misbehave.
type pretend struct {
	mu       sync.Mutex
	mode     string        // ok, down, lost, lost-once, hang-once, 401, 408, 429, 500, refuse
	behind   time.Duration // how far its clock is behind this computer's
	stored   []map[string]interface{}
	gets     int
	posts    int
	habits   []apiHabit
	nextID   int
	requests int
}

func (p *pretend) set(mode string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.mode = mode
}

func (p *pretend) sessions() []map[string]interface{} {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]map[string]interface{}(nil), p.stored...)
}

func drop(w http.ResponseWriter) {
	conn, _, err := w.(http.Hijacker).Hijack()
	if err == nil {
		conn.Close()
	}
}

func (p *pretend) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.requests++
	now := time.Now().Add(-p.behind)
	w.Header().Set("Date", now.UTC().Format(http.TimeFormat))
	reply := func(status int, message string) {
		w.WriteHeader(status)
		json.NewEncoder(w).Encode(map[string]string{"message": message})
	}
	switch p.mode {
	case "down":
		drop(w)
		return
	case "401", "408", "429", "500", "502", "503", "504":
		status, _ := strconv.Atoi(p.mode)
		reply(status, "made up")
		return
	}
	switch {
	case r.URL.Path == "/rest/v1/habits" && r.Method == "GET":
		found := p.habits
		if id := strings.TrimPrefix(r.URL.Query().Get("id"), "eq."); id != "" {
			n, _ := strconv.Atoi(id)
			found = []apiHabit{{ID: n, Name: "made up"}}
			for _, h := range p.habits {
				if h.ID == n {
					found[0] = h
				}
			}
		}
		json.NewEncoder(w).Encode(found)
	case r.URL.Path == "/rest/v1/habits" && r.Method == "POST":
		var h apiHabit
		json.NewDecoder(r.Body).Decode(&h)
		p.nextID++
		h.ID = 1000 + p.nextID
		p.habits = append(p.habits, h)
		w.WriteHeader(201)
		json.NewEncoder(w).Encode([]apiHabit{h})
	case r.URL.Path == "/rest/v1/sessions" && r.Method == "GET":
		p.gets++
		writeSessions(w, r.URL.Query(), p.stored, p.habits)
	case r.URL.Path == "/rest/v1/sessions" && r.Method == "POST":
		p.posts++
		body, _ := io.ReadAll(r.Body)
		var rows []map[string]interface{}
		if json.Unmarshal(body, &rows) != nil {
			var row map[string]interface{}
			if err := json.Unmarshal(body, &row); err != nil {
				reply(400, err.Error())
				return
			}
			rows = []map[string]interface{}{row}
		}
		for _, row := range rows {
			if p.mode == "refuse" {
				reply(400, "test")
				return
			}
			at, _ := time.Parse(time.RFC3339, fmt.Sprint(row["start_time"]))
			if at.Add(seconds(row["actual_seconds"])).After(now.Add(5 * time.Minute)) {
				reply(400, "session ends in the future")
				return
			}
		}
		p.stored = append(p.stored, rows...)
		if p.mode == "lost" || p.mode == "lost-once" {
			if p.mode == "lost-once" {
				p.mode = "ok"
			}
			drop(w)
			return
		}
		w.WriteHeader(201)
	default:
		w.Write([]byte(`{}`))
	}
}

func TestFailedSaveIsKeptAndRetried(t *testing.T) {
	var online atomic.Bool
	var posts atomic.Int32
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if !online.Load() {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		if r.Method == "GET" {
			w.Write([]byte("[]"))
			return
		}
		posts.Add(1)
		w.WriteHeader(http.StatusCreated)
	})

	keep(t, c, NewSession{1, 25, 90 * 60, 65 * 60, true, time.Now()})
	if r := c.SendPending(); r.Sent != 0 || r.Left != 1 || len(r.Refused) != 0 {
		t.Fatalf("offline save: %+v, want it left in the queue", r)
	}
	if n := c.PendingSessions(); n != 1 {
		t.Fatalf("pending = %d, want 1", n)
	}

	online.Store(true)
	if r := c.SendPending(); r.Sent != 1 || r.Left != 0 || posts.Load() != 1 {
		t.Fatalf("send: %+v posts=%d", r, posts.Load())
	}
	if n := c.PendingSessions(); n != 0 {
		t.Fatalf("pending after sending = %d, want 0", n)
	}
}

func TestRefusedSaveIsNotQueued(t *testing.T) {
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		w.Write([]byte(`{"code":"23514","message":"no such luck"}`))
	})
	s := session(1, 60)
	keep(t, c, s)
	r := c.SendPending()
	if r.Sent != 0 || r.Left != 0 || len(r.Refused) != 1 {
		t.Fatalf("%+v, want one refused session", r)
	}
	if got := r.Refused[0]; got.Reason != "no such luck" || got.Seconds != 60 || got.Start.Unix() != s.Start.Unix() {
		t.Errorf("refused %+v", got)
	}
	if n := c.PendingSessions(); n != 0 {
		t.Fatalf("pending = %d, want 0", n)
	}
	entries := refusedRows(t, c)
	if len(entries) != 1 || entries[0].Reason != "no such luck" || entries[0].At.IsZero() || toInt(entries[0].Row["actual_seconds"]) != 60 {
		t.Errorf("the refused file holds %+v", entries)
	}
}

func TestFlushSkipsRowAlreadySaved(t *testing.T) {
	var posts atomic.Int32
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "GET" {
			// The earlier save did reach the server.
			w.Write([]byte(`[{"id":7,"habit_id":1,"actual_seconds":600,"start_time":"2026-12-15T09:00:00Z"}]`))
			return
		}
		posts.Add(1)
		w.WriteHeader(http.StatusCreated)
	})
	if err := writeOutbox(c.userID, []map[string]interface{}{{"habit_id": 1, "actual_seconds": 600, "start_time": "2026-12-15T10:00:00+01:00"}}); err != nil {
		t.Fatal(err)
	}
	c.SendPending()
	if posts.Load() != 0 || c.PendingSessions() != 0 {
		t.Fatalf("posts=%d pending=%d, want 0 and 0", posts.Load(), c.PendingSessions())
	}
}

func TestOutboxIsPerUser(t *testing.T) {
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
	})
	keep(t, c, session(1, 60))
	if r := c.SendPending(); r.Left != 1 {
		t.Fatalf("%+v, want it queued", r)
	}
	other := &Client{baseURL: c.baseURL, userID: "user-b", httpClient: c.httpClient}
	if n := other.PendingSessions(); n != 0 {
		t.Fatalf("another account sees %d pending sessions, want 0", n)
	}
	if n := c.PendingSessions(); n != 1 {
		t.Fatalf("owner pending = %d, want 1", n)
	}
}

// B24: keeping makes no request, writes every row at once, and gives a session
// with a taken subject and start the next free second.
func TestB24KeepNeedsNoNetwork(t *testing.T) {
	p := &pretend{mode: "ok"}
	c := testClient(t, p.ServeHTTP)
	s := session(1, 60)
	three := []NewSession{s, s, {2, 25, 60, 0, false, s.Start}}
	keep(t, c, three...)
	if p.requests != 0 {
		t.Errorf("%d requests while keeping", p.requests)
	}
	if got := three[1].Start.Sub(s.Start); got != time.Second {
		t.Errorf("the second of two equal sessions was moved by %v, want 1 s", got)
	}
	again := []NewSession{s}
	keep(t, c, again...)
	if got := again[0].Start.Sub(s.Start); got != 2*time.Second {
		t.Errorf("a third was moved by %v, want 2 s", got)
	}
	if n := len(queued(t, c)); n != 4 {
		t.Fatalf("%d rows queued, want 4", n)
	}
	// They are of the same time, so only the first has time of its own.
	if r := c.SendPending(); r.Sent != 1 || r.Left != 0 || len(p.sessions()) != 1 || len(r.Overlaps) != 3 {
		t.Errorf("%+v, %d on the server, want 1 and 3 messages", r, len(p.sessions()))
	}
}

// B24: when the file cannot be written the server is asked at once, and the
// answer is the server's.
func TestB24FailedWriteGoesStraightToTheServer(t *testing.T) {
	p := &pretend{mode: "ok"}
	c := testClient(t, p.ServeHTTP)
	outboxDirOverride = filepath.Join(t.TempDir(), "no such folder")
	keep(t, c, session(1, 60), session(2, 60))
	if len(p.sessions()) != 2 || p.posts != 1 {
		t.Fatalf("%d sessions in %d posts, want 2 in 1", len(p.sessions()), p.posts)
	}
	if r := c.SendPending(); r.Sent != 2 || r.Left != 0 {
		t.Errorf("%+v, want the 2 saved ones reported", r)
	}
	if waiting, _ := c.Waiting(session(1, 60)); waiting {
		t.Error("a session on the server is reported as waiting")
	}
	for _, mode := range []string{"down", "500", "refuse"} {
		p.set(mode)
		if err := c.KeepSessions([]NewSession{session(3, 60)}); err == nil {
			t.Errorf("%s: kept nowhere, but no error", mode)
		}
	}
}

// B25: no connection, 401, 408, 429 and 5xx keep a session in the queue. A
// refusal moves it to the refused file, and the next start tries it once more.
func TestB25RefusedIsKeptAndTriedAgain(t *testing.T) {
	p := &pretend{}
	c := testClient(t, p.ServeHTTP)
	s := session(1, 70)
	keep(t, c, s)
	for _, mode := range []string{"down", "401", "408", "429", "500"} {
		p.set(mode)
		if r := c.SendPending(); r.Left != 1 || len(r.Refused) != 0 {
			t.Fatalf("%s: %+v, want it kept in the queue", mode, r)
		}
	}
	p.set("refuse")
	if r := c.SendPending(); r.Left != 0 || len(r.Refused) != 1 || r.Refused[0].Reason != "test" {
		t.Fatalf("%+v, want it refused for test", r)
	}
	if waiting, why := c.Waiting(s); !waiting || why == nil || why.Reason != "test" {
		t.Errorf("Waiting = %v %v", waiting, why)
	}
	if r := c.SendPending(); len(r.Refused) != 0 {
		t.Errorf("reported again without a new start: %+v", r)
	}

	// The next start, the server still refusing: back where it was.
	next := otherWindow(c)
	if err := next.RequeueRefused(); err != nil {
		t.Fatal(err)
	}
	if r := next.SendPending(); len(r.Refused) != 1 || len(refusedRows(t, c)) != 1 {
		t.Fatalf("%+v, %d refused rows", r, len(refusedRows(t, c)))
	}

	// And the one after, with a server that takes it.
	p.set("ok")
	next = otherWindow(c)
	if err := next.RequeueRefused(); err != nil {
		t.Fatal(err)
	}
	if r := next.SendPending(); r.Sent != 1 || r.Left != 0 {
		t.Fatalf("%+v, want it sent", r)
	}
	if n := len(p.sessions()); n != 1 || len(refusedRows(t, c)) != 0 {
		t.Errorf("%d on the server, %d still refused", n, len(refusedRows(t, c)))
	}
}

// B25: a window that stopped between putting a refused row back and removing
// it from the refused file does not queue it twice.
func TestB25RequeueTwiceQueuesOnce(t *testing.T) {
	p := &pretend{mode: "refuse"}
	c := testClient(t, p.ServeHTTP)
	keep(t, c, session(1, 70))
	c.SendPending()
	path, _ := refusedPath(c.userID)
	refused, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"", "500"} { // untouched, or tried since
		if err := os.WriteFile(path, refused, 0600); err != nil {
			t.Fatal(err)
		}
		p.set(mode)
		if mode != "" {
			otherWindow(c).SendPending()
		}
		if err := c.RequeueRefused(); err != nil {
			t.Fatal(err)
		}
		if n := len(queued(t, c)); n != 1 {
			t.Fatalf("%d rows queued, want 1", n)
		}
	}
}

// B26: from a computer 10 minutes ahead a session arrives, ending within 5 s of
// the server's time, and once even when the reply to the moved one is lost.
func TestB26FastClock(t *testing.T) {
	for _, mode := range []string{"ok", "lost after the move"} {
		p := &pretend{mode: "ok", behind: 10 * time.Minute}
		c := testClient(t, p.ServeHTTP)
		if mode != "ok" {
			p.set("lost-once") // the refusal stores nothing, so the moved one is lost
		}
		s := session(1, 65)
		keep(t, c, s)
		r := c.SendPending()
		if mode != "ok" {
			if r.Left != 1 {
				t.Fatalf("%s: %+v, want it still queued", mode, r)
			}
			if waiting, _ := c.Waiting(s); !waiting {
				t.Errorf("%s: the moved session is not reported as waiting", mode)
			}
			r = c.SendPending()
		}
		if r.Left != 0 || len(r.Refused) != 0 {
			t.Fatalf("%s: %+v", mode, r)
		}
		got := p.sessions()
		if len(got) != 1 {
			t.Fatalf("%s: %d on the server, want 1", mode, len(got))
		}
		start, _ := time.Parse(time.RFC3339, fmt.Sprint(got[0]["start_time"]))
		off := start.Add(65 * time.Second).Sub(time.Now().Add(-10 * time.Minute))
		if off.Abs() > 5*time.Second {
			t.Errorf("%s: it ends %v away from the server's time", mode, off)
		}
		if waiting, _ := c.Waiting(s); waiting {
			t.Errorf("%s: saved, but reported as waiting", mode)
		}
	}
}

// B26: the start is moved in the file before it is posted.
func TestB26MovedStartIsWrittenFirst(t *testing.T) {
	var c *Client
	var inFile []string
	p := &pretend{mode: "ok", behind: 10 * time.Minute}
	c = testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "POST" {
			data, _ := os.ReadFile(filepath.Join(outboxDirOverride, "pending_sessions_user-a.json"))
			var rows []map[string]interface{}
			json.Unmarshal(data, &rows)
			inFile = append(inFile, fmt.Sprint(rows[0]["start_time"]))
		}
		p.ServeHTTP(w, r)
	})
	keep(t, c, session(1, 65))
	c.SendPending()
	at := func(start interface{}) int64 { return slotOf(map[string]interface{}{"start_time": start}).start }
	// The Date header has whole seconds, so the difference measured is 600 or 601.
	if len(inFile) != 2 || len(p.stored) != 1 || at(inFile[1]) != at(p.stored[0]["start_time"]) || (at(inFile[0])-at(inFile[1]))/2 != 300 {
		t.Errorf("start in the file at each post %v, stored %v", inFile, p.stored)
	}
}

// B26: a session that does not fit even by this computer's clock waits in the
// queue and is not moved again and again; a computer behind saves as before;
// and one that is not ahead takes "in the future" as a refusal.
func TestB26OtherClocks(t *testing.T) {
	p := &pretend{mode: "ok", behind: 10 * time.Minute}
	c := testClient(t, p.ServeHTTP)
	s := session(1, 3600)
	s.Start = time.Now().Truncate(time.Second) // ends in an hour
	keep(t, c, s)
	for i := 0; i < 3; i++ {
		if r := c.SendPending(); r.Left != 1 || len(r.Refused) != 0 {
			t.Fatalf("%+v, want it kept for later", r)
		}
	}
	if at := slotOf(queued(t, c)[0]).start; at != s.Start.Unix() {
		t.Errorf("start moved by %d s", at-s.Start.Unix())
	}

	p = &pretend{mode: "ok", behind: -time.Hour}
	c = testClient(t, p.ServeHTTP)
	s = session(1, 65)
	keep(t, c, s)
	if r := c.SendPending(); r.Sent != 1 || slotOf(p.sessions()[0]).start != s.Start.Unix() {
		t.Errorf("computer behind: %+v %v", r, p.sessions())
	}

	p = &pretend{mode: "ok"}
	c = testClient(t, p.ServeHTTP)
	s = session(1, 3600)
	s.Start = time.Now()
	keep(t, c, s)
	if r := c.SendPending(); len(r.Refused) != 1 || r.Left != 0 {
		t.Errorf("right clock: %+v, want it refused", r)
	}
}

// B42d: two windows save the same subject with the same start second, whether
// both are queued or the first is already sent: it is the same time, so one
// session arrives, with one message.
func TestB42TwoWindowsSameSecond(t *testing.T) {
	for _, mode := range []string{"down", "ok"} {
		p := &pretend{mode: mode}
		a := testClient(t, p.ServeHTTP)
		b := otherWindow(a)
		s := session(1, 70)
		keep(t, a, s)
		a.SendPending()
		keep(t, b, s)
		b.SendPending()
		p.set("ok")
		a.SendPending()
		b.SendPending()
		if n, notes := len(p.sessions()), a.OverlapNotes(); n != 1 || len(notes) != 1 || notes[0].Saved != 0 {
			t.Errorf("%s: %d sessions on the server and messages %+v, want 1 of each", mode, n, notes)
		}
	}
}

// A window posts its own new session without looking only while nobody else has
// posted it: after another window's try, whose reply was lost, it looks first.
func TestSendLooksAfterAnotherWindowTried(t *testing.T) {
	p := &pretend{mode: "lost"}
	a := testClient(t, p.ServeHTTP)
	keep(t, a, session(1, 70))
	otherWindow(a).SendPending() // stored, reply lost
	p.set("ok")
	if r := a.SendPending(); r.Left != 0 {
		t.Fatalf("%+v", r)
	}
	if n := len(p.sessions()); n != 1 {
		t.Errorf("%d sessions on the server, want 1", n)
	}
}

// A window with a session of its own to send waits while another window
// uploads; one without does nothing.
func TestSendWaitsOnlyForItsOwnNewSession(t *testing.T) {
	p := &pretend{mode: "ok"}
	a := testClient(t, p.ServeHTTP)
	old := otherWindow(a)
	keep(t, a, session(1, 70))
	hold, err := a.lockSending(false)
	if err != nil {
		t.Fatal(err)
	}
	if r := old.SendPending(); r.Sent != 0 || r.Left != 1 {
		t.Fatalf("while another uploads: %+v", r)
	}
	done := make(chan PendingResult)
	go func() { done <- a.SendPending() }()
	select {
	case r := <-done:
		t.Fatalf("did not wait: %+v", r)
	case <-time.After(200 * time.Millisecond):
	}
	hold()
	if r := <-done; r.Sent != 1 || r.Left != 0 {
		t.Errorf("after the other: %+v", r)
	}
}

// SaveNow says whether the session is saved, waiting or refused.
func TestSaveNow(t *testing.T) {
	p := &pretend{mode: "ok"}
	c := testClient(t, p.ServeHTTP)
	if kept, err := c.SaveNow(session(1, 60)); kept || err != nil || len(p.sessions()) != 1 {
		t.Fatalf("saved: kept=%v err=%v", kept, err)
	}
	p.set("down")
	s := session(2, 60)
	s.Start = s.Start.Add(-time.Hour)
	if kept, err := c.SaveNow(s); !kept || err != nil || len(queued(t, c)) != 1 {
		t.Fatalf("down: kept=%v err=%v", kept, err)
	}
	p.set("refuse")
	refused := session(3, 60)
	refused.Start = refused.Start.Add(-2 * time.Hour)
	if kept, err := c.SaveNow(refused); kept || err == nil || err.Error() != "test" {
		t.Fatalf("refused: kept=%v err=%v", kept, err)
	}
	// Only the one still waiting for the network is left: nothing of the refused one.
	if rows := queued(t, c); len(rows) != 1 || habitOf(rows[0]) != "2" || len(refusedRows(t, c)) != 0 {
		t.Errorf("queue %v, refused %v", rows, refusedRows(t, c))
	}
}

// signedIn is an account on a pretend server, and an offline window with one
// subject, listed as the app lists it.
func offlineAndAccount(t *testing.T) (p *pretend, account, window *Client, maths int) {
	t.Helper()
	offlineHome(t)
	p = &pretend{mode: "ok"}
	srv := httptest.NewServer(p)
	t.Cleanup(srv.Close)
	account = windowClient(srv.URL)
	window, err := NewOfflineClient()
	if err != nil {
		t.Fatal(err)
	}
	if maths, err = window.AddHabit("maths", "#fff"); err != nil {
		t.Fatal(err)
	}
	if _, err := window.ListHabits(); err != nil {
		t.Fatal(err)
	}
	return p, account, window, maths
}

// B42a: another window moved the offline hours to the account while this one
// was open: it can still save, and the next move brings the session along once,
// on the same subject.
func TestB42OfflineHoursMovedByAnotherWindow(t *testing.T) {
	for _, taken := range []bool{false, true} {
		p, account, window, maths := offlineAndAccount(t)
		if _, err := account.UploadOffline(); err != nil {
			t.Fatal(err)
		}
		_, _ = window.ListHabits() // listed again, and found gone: still remembered
		if taken {                 // a new offline file, its first subject under the same id
			fresh, err := NewOfflineClient()
			if err != nil {
				t.Fatal(err)
			}
			if _, err := fresh.AddHabit("art", "#000"); err != nil {
				t.Fatal(err)
			}
		}
		_, _ = window.AllTimeHours() // the app reads the sessions now and then
		keep(t, window, session(maths, 70))
		earlier := session(maths, 80)
		earlier.Start = earlier.Start.Add(-5 * time.Minute)
		keep(t, window, earlier)
		d, err := window.local.read()
		if err != nil {
			t.Fatal(err)
		}
		if _, err := account.UploadOffline(); err != nil {
			t.Fatal(err)
		}
		got := p.sessions()
		if len(got) != 2 {
			t.Fatalf("taken=%v: %d sessions in the account, want 2 (offline file %+v)", taken, len(got), d)
		}
		for _, s := range got {
			for _, h := range p.habits {
				if toInt(s["habit_id"]) == h.ID && h.Name != "maths" {
					t.Errorf("taken=%v: saved on %q", taken, h.Name)
				}
			}
		}
		names := map[string]int{}
		for _, h := range p.habits {
			names[h.Name]++
		}
		if names["maths"] != 1 {
			t.Errorf("taken=%v: subjects in the account %v", taken, names)
		}
	}
}

// G3: keeping in offline use writes the offline file and reports the sessions
// as saved; of two equal ones the time is saved once.
func TestG3OfflineKeep(t *testing.T) {
	p, _, window, maths := offlineAndAccount(t)
	s := session(maths, 70)
	two := []NewSession{s, s}
	keep(t, window, two...)
	if r := window.SendPending(); r.Sent != 2 || r.Left != 0 || len(r.Overlaps) != 1 {
		t.Errorf("%+v, want 2 saved and 1 message", r)
	}
	all, err := window.AllSessionsWithHabits()
	if err != nil || len(all) != 1 {
		t.Errorf("%v %+v", err, all)
	}
	if waiting, _ := window.Waiting(s); waiting || p.requests != 0 {
		t.Errorf("waiting=%v, %d requests", waiting, p.requests)
	}
	// One bad session: none of the write.
	if err := window.KeepSessions([]NewSession{session(maths, 70), session(maths+5, 70)}); err == nil {
		t.Error("an unknown subject was kept")
	}
	if all, _ := window.AllSessionsWithHabits(); len(all) != 1 {
		t.Errorf("%d sessions after a failed write, want 1", len(all))
	}
}

// --- G4: exactly once ---

const g4Role = "TPOM_TEST_G4"

// TestG4Window is not a test: it is one window of TestG4ExactlyOnce. It saves a
// few sessions, sends, and may be killed at any moment.
func TestG4Window(t *testing.T) {
	if os.Getenv(g4Role) == "" {
		return
	}
	seed, _ := strconv.ParseInt(os.Getenv(g4Role), 10, 64)
	rng := rand.New(rand.NewSource(seed))
	first, _ := strconv.Atoi(os.Getenv("TPOM_TEST_FIRST"))
	c := windowClient(os.Getenv("TPOM_TEST_URL"))
	c.httpClient = &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}}
	pause := func() { time.Sleep(time.Duration(rng.Intn(8)) * time.Millisecond) }
	next := first
	for op := 0; op < 2+rng.Intn(6); op++ {
		switch rng.Intn(5) {
		case 0, 1:
			var batch []NewSession
			var ids []string
			for n := 0; n <= rng.Intn(3)/2; n++ {
				batch = append(batch, g4Session(next))
				ids = append(ids, strconv.Itoa(next))
				next++
			}
			if err := c.KeepSessions(batch); err != nil {
				t.Fatal(err)
			}
			fmt.Println("kept", strings.Join(ids, " "))
			pause() // another window may try it before this one does
			c.SendPending()
		case 2:
			c.SendPending()
		case 3:
			kept, err := c.SaveNow(g4Session(next))
			if err != nil {
				t.Fatal(err)
			}
			fmt.Println("kept", next, kept)
			next++
		default:
			pause()
		}
	}
}

// g4Session is told apart by its length, which is its number.
func g4Session(n int) NewSession {
	return NewSession{HabitID: 1 + n%3, PlannedMinutes: 25, ActualSeconds: n,
		Start: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC).Add(time.Duration(n) * 10 * time.Minute)}
}

// G4: 1 to 4 windows, a server that drops requests and replies, fails and
// waits, and windows killed at random. Once the faults stop, every session a
// window said it had kept is on the server exactly once, and nothing else is.
//
// Not covered, as looking before posting cannot cover it: a POST still on its
// way when its window is killed, which the server takes only after another
// window has looked. So where windows are killed, the server takes a POST as
// it arrives and waits before replying.
func TestG4ExactlyOnce(t *testing.T) {
	runs := 500
	if n, err := strconv.Atoi(os.Getenv("TPOM_G4_RUNS")); err == nil {
		runs = n
	}
	seed := int64(4011)
	if n, err := strconv.ParseInt(os.Getenv("TPOM_G4_SEED"), 10, 64); err == nil {
		seed = n
	}
	t.Logf("seed %d, %d runs", seed, runs)

	var mu sync.Mutex
	var rng *rand.Rand
	var arrived map[int]int
	var faults, kills bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		fault, wait := 99, time.Duration(0)
		if faults {
			fault, wait = rng.Intn(16), time.Duration(rng.Intn(4))*time.Millisecond
		}
		late := kills && r.Method == "POST"
		mu.Unlock()
		if late {
			defer time.Sleep(wait) // the reply waits, not the request
		} else {
			time.Sleep(wait)
		}
		switch fault {
		case 0:
			drop(w) // the request never arrives
			return
		case 1:
			w.WriteHeader(500)
			return
		case 2:
			w.WriteHeader(429)
			return
		case 3:
			w.WriteHeader(401)
			return
		}
		mu.Lock()
		defer mu.Unlock() // runs before the late wait
		if r.Method == "GET" {
			var stored []map[string]interface{}
			for id := range arrived {
				stored = append(stored, g4Session(id).row())
			}
			if fault == 4 || fault == 5 {
				drop(w)
				return
			}
			if r.URL.Path == "/rest/v1/habits" { // the name, for a message
				w.Write([]byte(`[{"id":1,"name":"maths"}]`))
				return
			}
			writeSessions(w, r.URL.Query(), stored, nil)
			return
		}
		var row map[string]interface{}
		if err := json.NewDecoder(r.Body).Decode(&row); err != nil {
			w.WriteHeader(500) // the window was killed while sending
			return
		}
		arrived[toInt(row["actual_seconds"])]++
		if fault >= 4 && fault <= 7 {
			drop(w) // stored, the reply is lost
			return
		}
		w.WriteHeader(201)
	}))
	defer srv.Close()

	totalKept, totalArrived, killed := 0, 0, 0
	for run := 0; run < runs; run++ {
		pick := rand.New(rand.NewSource(seed + int64(run)))
		testhome.New(t)
		mu.Lock()
		killing := run%4 != 0 // some runs have no kills, and slow requests
		rng, arrived, faults, kills = rand.New(rand.NewSource(seed+int64(run)+1<<32)), map[int]int{}, true, killing
		mu.Unlock()

		kept := map[int]bool{}
		var keptMu sync.Mutex
		var wg sync.WaitGroup
		windows := 1 + pick.Intn(4)
		for n := 0; n < windows; n++ {
			cmd := exec.Command(os.Args[0], "-test.run=^TestG4Window$", "-test.timeout=1m")
			cmd.Env = append(os.Environ(),
				fmt.Sprintf("%s=%d", g4Role, pick.Int63()), fmt.Sprintf("TPOM_TEST_FIRST=%d", 1+n*100), "TPOM_TEST_URL="+srv.URL)
			out, err := cmd.StdoutPipe()
			if err != nil {
				t.Fatal(err)
			}
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			var kill *time.Timer
			if killing && pick.Intn(2) == 0 {
				killed++
				kill = time.AfterFunc(time.Duration(pick.Intn(150))*time.Millisecond, func() { _ = cmd.Process.Kill() })
			}
			wg.Add(1)
			go func() {
				defer wg.Done()
				var all strings.Builder
				for lines := bufio.NewScanner(out); lines.Scan(); {
					all.WriteString(lines.Text() + "\n")
					if rest, ok := strings.CutPrefix(lines.Text(), "kept "); ok {
						keptMu.Lock()
						for _, f := range strings.Fields(rest) {
							if id, err := strconv.Atoi(f); err == nil {
								kept[id] = true
							}
						}
						keptMu.Unlock()
					}
				}
				if err := cmd.Wait(); err != nil && kill == nil {
					t.Errorf("run %d (seed %d): a window failed: %v\n%s", run, seed, err, all.String())
				}
				if kill != nil {
					kill.Stop()
				}
			}()
		}
		wg.Wait()

		mu.Lock()
		faults = false
		mu.Unlock()
		last := windowClient(srv.URL)
		for tries := 0; last.PendingSessions() > 0; tries++ {
			if tries > 5 {
				t.Fatalf("run %d (seed %d): %d sessions never left", run, seed, last.PendingSessions())
			}
			last.SendPending()
		}

		mu.Lock()
		for id := range kept {
			if arrived[id] != 1 {
				t.Errorf("run %d (seed %d): session %d was said to be kept, arrived %d times", run, seed, id, arrived[id])
			}
		}
		for id, n := range arrived {
			// One kept by a window killed before it could say so arrives once.
			if n > 1 || id < 1 || id > 400 {
				t.Errorf("run %d (seed %d): session %d arrived %d times", run, seed, id, n)
			}
		}
		totalKept, totalArrived = totalKept+len(kept), totalArrived+len(arrived)
		mu.Unlock()
		// No two of these share any time: a message would mean that a session
		// on the server was not taken for itself.
		if notes := last.OverlapNotes(); len(notes) != 0 {
			t.Errorf("run %d (seed %d): messages %+v", run, seed, notes)
		}
		if t.Failed() {
			return
		}
	}
	t.Logf("%d runs, %d windows told to die, %d sessions said to be kept, %d arrived", runs, killed, totalKept, totalArrived)
}

// A session that waits says why, unless it is for want of a connection, which
// a gateway's 502, 503 and 504 are too. It stays queued, is sent once when the
// server takes it, and the reason is not written to disk.
func TestWaitingSessionSaysWhy(t *testing.T) {
	testhome.New(t) // no auth.json: a refused token means signed out
	p := &pretend{}
	c := testClient(t, p.ServeHTTP)
	s := session(1, 60)
	keep(t, c, s)
	try := func(mode, reason string) {
		t.Helper()
		p.set(mode)
		if res := c.SendPending(); res.Left != 1 || res.Reason != reason || res.Msg().Reason != reason {
			t.Errorf("%s: %+v, want the reason %q", mode, res, reason)
		}
		rows := queued(t, c)
		if len(rows) != 1 || len(rows[0]) != len(s.row()) {
			t.Fatalf("%s: queued %v", mode, rows)
		}
	}
	try("down", "")
	try("429", "made up")
	try("down", "") // the reason changes with the failure
	try("500", "made up")
	for _, gateway := range []string{"502", "503", "504"} {
		try("500", "made up")
		try(gateway, "")
	}
	try("500", "made up")
	served := c.httpClient
	c.httpClient = &http.Client{Timeout: time.Nanosecond}
	try("ok", "") // a timeout
	c.httpClient = served
	c.refreshToken = "r"
	try("401", "You signed out in another window.")
	c.refreshToken = ""

	p.set("ok")
	for range 2 {
		if res := c.SendPending(); res.Left != 0 || res.Reason != "" {
			t.Errorf("after: %+v", res)
		}
	}
	if n := len(p.sessions()); n != 1 {
		t.Errorf("%d sessions on the server, want 1", n)
	}
}

// A reply without a message gives its status.
func TestWaitReasonWithoutAMessage(t *testing.T) {
	if got := waitReason(&APIError{Status: 429, Body: "<html>"}); got != "server error 429" {
		t.Errorf("%q", got)
	}
}
