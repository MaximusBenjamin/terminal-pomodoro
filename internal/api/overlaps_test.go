package api

import (
	"encoding/json"
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// F24. These tests look only at what arrives on a made-up server and at the
// files in the data folder, so that they run on the code before F24 too.

// kept is a session as the made-up server or a test holds it.
type kept struct {
	habit, planned, seconds int
	start                   time.Time
	phone                   bool // saved by another device, not by this computer
}

func (k kept) span() Span { return Span{HabitID: k.habit, Start: k.start, Seconds: k.seconds} }

func (k kept) end() time.Time { return k.span().End() }

func (k kept) row() map[string]interface{} {
	return map[string]interface{}{
		"habit_id": k.habit, "planned_minutes": k.planned, "actual_seconds": k.seconds,
		"overtime_seconds": 0, "completed": false, "start_time": k.start.Format(time.RFC3339),
	}
}

var subjectNames = map[int]string{1: "Maths", 2: "Art", 3: "Bio", 4: "Phone"}

// on is a time on the day the tables are on.
func on(clock string) time.Time {
	t, err := time.Parse("2006-01-02 15:04:05", "2026-01-05 "+clock)
	if err != nil {
		t, err = time.Parse("2006-01-02 15:04", "2026-01-05 "+clock)
	}
	if err != nil {
		panic(err)
	}
	return t
}

// between is a session of habit from one time of that day to another.
func between(habit int, from, to string) kept {
	return kept{habit: habit, seconds: int(on(to).Sub(on(from)) / time.Second), start: on(from)}
}

// database is a server with the sessions of one account. With rules it checks
// the rules for sessions as the database of F22 does.
type database struct {
	mu     sync.Mutex
	rules  bool
	refuse bool // every new session is refused for good
	busy   bool // every new session is answered 429, without a hint
	stored []kept
	looks  int // reads of sessions
	posts  int
	seen   int // reads and posts of sessions
	// fault, if set, is asked about the n-th of them: "drop" (it never
	// arrives), "lost" (the reply is), or an HTTP status.
	fault func(n int) string
	// after is called with each read once it is answered, before anything else.
	after func(r *http.Request)
}

// add stores what another device saved.
func (d *database) add(s ...kept) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, k := range s {
		k.phone = true
		d.stored = append(d.stored, k)
	}
}

// mine is the sessions this computer saved, by start: "Maths 14:20:00-15:00:00".
func (d *database) mine() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	var mine []kept
	for _, s := range d.stored {
		if !s.phone {
			mine = append(mine, s)
		}
	}
	slices.SortFunc(mine, func(a, b kept) int { return a.start.Compare(b.start) })
	out := []string{}
	for _, s := range mine {
		out = append(out, fmt.Sprintf("%s %s-%s", subjectNames[s.habit],
			s.start.UTC().Format("15:04:05"), s.end().UTC().Format("15:04:05")))
	}
	return out
}

// refusal is the rule of F22 for a new session, "" when it may be stored.
func (d *database) refusal(n kept) string {
	if n.seconds > 7200 {
		return "tpom_too_long"
	}
	for _, o := range d.stored {
		if Overlaps(n.span(), o.span()) {
			return "tpom_overlap"
		}
	}
	return ""
}

func (d *database) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/rest/v1/habits" {
		id, _ := strconv.Atoi(strings.TrimPrefix(r.URL.Query().Get("id"), "eq."))
		fmt.Fprintf(w, `[{"id":%d,"name":%q}]`, id, subjectNames[id])
		return
	}
	if r.URL.Path != "/rest/v1/sessions" {
		w.Write([]byte("[]"))
		return
	}
	body, err := io.ReadAll(r.Body)
	if err != nil {
		w.WriteHeader(500) // the window was killed while sending
		return
	}
	d.mu.Lock()
	d.seen++
	n, fault, after := d.seen, "", d.after
	if d.fault != nil {
		fault = d.fault(n)
	}
	d.mu.Unlock()
	if status, err := strconv.Atoi(fault); err == nil {
		w.WriteHeader(status)
		w.Write([]byte(`{"message":"made up"}`))
		return
	}
	if fault == "drop" {
		drop(w)
		return
	}
	if r.Method == "GET" {
		reply := d.answer(r)
		if after != nil {
			after(r)
		}
		if fault == "lost" {
			drop(w)
			return
		}
		w.Write(reply)
		return
	}
	var rows []map[string]interface{}
	if json.Unmarshal(body, &rows) != nil {
		var row map[string]interface{}
		if err := json.Unmarshal(body, &row); err != nil {
			w.WriteHeader(500)
			return
		}
		rows = append(rows, row)
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.posts++
	if d.busy {
		w.WriteHeader(429)
		return
	}
	if d.refuse {
		w.WriteHeader(400)
		w.Write([]byte(`{"message":"made up"}`))
		return
	}
	for _, row := range rows {
		s := sessionKept(row)
		if d.rules && r.Header.Get("X-Tpom-Rules") != "" {
			if hint := d.refusal(s); hint != "" {
				w.WriteHeader(429)
				fmt.Fprintf(w, `{"code":"PT429","hint":%q,"message":"refused"}`, hint)
				return
			}
		}
		d.stored = append(d.stored, s)
	}
	if fault == "lost" {
		drop(w)
		return
	}
	w.WriteHeader(201)
}

func sessionKept(row map[string]interface{}) kept {
	start, _ := time.Parse(time.RFC3339, fmt.Sprint(row["start_time"]))
	return kept{habit: toInt(row["habit_id"]), planned: toInt(row["planned_minutes"]),
		seconds: toInt(row["actual_seconds"]), start: start}
}

// answer answers a read: of one subject and start (before F24), or of the
// sessions that start in a range.
func (d *database) answer(r *http.Request) []byte {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.looks++
	q := r.URL.Query()
	when := func(op string) (time.Time, bool) {
		for _, v := range q["start_time"] {
			if rest, ok := strings.CutPrefix(v, op+"."); ok {
				t, err := time.Parse(time.RFC3339, rest)
				return t, err == nil
			}
		}
		return time.Time{}, false
	}
	exact, one := when("eq")
	from, _ := when("gte")
	to, ranged := when("lte")
	out := []map[string]interface{}{}
	for i, s := range d.stored {
		if one && (!s.start.Equal(exact) || q.Get("habit_id") != "eq."+strconv.Itoa(s.habit)) ||
			ranged && (s.start.Before(from) || s.start.After(to)) {
			continue
		}
		row := s.row()
		row["id"], row["habits"] = i+1, map[string]string{"name": subjectNames[s.habit]}
		out = append(out, row)
	}
	reply, _ := json.Marshal(out)
	return reply
}

// noted is one message of overlaps_<user>.json.
type noted struct {
	ID      string    `json:"id"`
	Name    string    `json:"name"`
	Start   time.Time `json:"start"`
	Seconds int       `json:"seconds"`
	Saved   int       `json:"saved"`
	Others  []struct {
		Name    string    `json:"name"`
		Start   time.Time `json:"start"`
		Seconds int       `json:"seconds"`
	} `json:"others"`
}

func messages(t *testing.T, path string) []noted {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var notes []noted
	if err := json.Unmarshal(data, &notes); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	return notes
}

// said is a message as one line: "Maths 14:00:00 3600s, 2400s saved: Art".
func said(notes []noted) []string {
	out := []string{}
	for _, n := range notes {
		var others []string
		for _, o := range n.Others {
			others = append(others, o.Name)
		}
		out = append(out, fmt.Sprintf("%s %s %ds, %ds saved: %s", n.Name, n.Start.UTC().Format("15:04:05"),
			n.Seconds, n.Saved, strings.Join(others, ", ")))
	}
	return out
}

// onThisComputer is an account on a new database, and its messages file.
func onThisComputer(t *testing.T, rules bool) (*database, *Client, string) {
	t.Helper()
	offlineHome(t)
	d := &database{rules: rules}
	srv := httptest.NewServer(d)
	t.Cleanup(srv.Close)
	c := windowClient(srv.URL)
	c.httpClient = &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}}
	dir, err := DataDir()
	if err != nil {
		t.Fatal(err)
	}
	return d, c, filepath.Join(dir, "overlaps_user-a.json")
}

// sendAll sends until nothing waits.
func sendAll(t *testing.T, c *Client) {
	t.Helper()
	for try := 0; ; try++ {
		if r := c.SendPending(); r.Left == 0 {
			return
		} else if try > 8 {
			t.Fatalf("%+v: still waiting", r)
		}
	}
}

func timed(s kept) NewSession {
	return NewSession{HabitID: s.habit, PlannedMinutes: 25, ActualSeconds: s.seconds, Start: s.start}
}

// b49 is the table of case B49: the timer ran on Maths 14:00-15:00, and one
// other session was saved before.
var b49 = []struct {
	name   string
	before kept
	mine   []string
	said   []string
}{
	{"over the start", between(2, "13:30", "14:20"), []string{"Maths 14:20:00-15:00:00"},
		[]string{"Maths 14:00:00 3600s, 2400s saved: Art"}},
	{"inside", between(2, "14:20", "14:40"), []string{"Maths 14:00:00-14:20:00", "Maths 14:40:00-15:00:00"},
		[]string{"Maths 14:00:00 3600s, 2400s saved: Art"}},
	{"over all of it", between(2, "13:55", "15:10"), []string{},
		[]string{"Maths 14:00:00 3600s, 0s saved: Art"}},
	{"45 s inside", between(2, "14:00", "14:00:45"), []string{"Maths 14:00:45-15:00:00"},
		[]string{"Maths 14:00:00 3600s, 3555s saved: Art"}},
	{"45 s shared of 30 min", between(2, "13:30", "14:00:45"), []string{"Maths 14:00:00-15:00:00"}, []string{}},
	{"back to back", between(2, "15:00", "15:30"), []string{"Maths 14:00:00-15:00:00"}, []string{}},
}

// B49: each row, saved at once, saved while there is no connection, with each
// reply in turn lost, and (with the rules of F22) with the other session
// arriving between the look and the post.
func TestB49OverlapAtSaving(t *testing.T) {
	for _, row := range b49 {
		for _, rules := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, rules %v", row.name, rules), func(t *testing.T) {
				check := func(how string, d *database, path string) {
					t.Helper()
					if got := d.mine(); !slices.Equal(got, row.mine) {
						t.Errorf("%s: on the server %q, want %q", how, got, row.mine)
					}
					if got := said(messages(t, path)); !slices.Equal(got, row.said) {
						t.Errorf("%s: messages %q, want %q", how, got, row.said)
					}
				}
				save := func(c *Client) { keep(t, c, timed(between(1, "14:00", "15:00"))) }

				d, c, path := onThisComputer(t, rules)
				d.add(row.before)
				save(c)
				sendAll(t, c)
				check("at once", d, path)

				d, c, path = onThisComputer(t, rules)
				d.add(row.before)
				down := true
				d.fault = func(int) string {
					if down {
						return "drop"
					}
					return ""
				}
				save(c)
				if r := c.SendPending(); r.Left != 1 {
					t.Errorf("no connection: %+v, want it to wait", r)
				}
				d.mu.Lock() // fault reads it under this lock
				down = false
				d.mu.Unlock()
				sendAll(t, c)
				check("sent later", d, path)

				for lost := 1; lost <= 6; lost++ {
					d, c, path = onThisComputer(t, rules)
					d.add(row.before)
					d.fault = func(n int) string {
						if n == lost {
							return "lost"
						}
						return ""
					}
					save(c)
					sendAll(t, c)
					check(fmt.Sprintf("reply %d lost", lost), d, path)
				}

				if rules {
					d, c, path = onThisComputer(t, rules)
					var once sync.Once
					d.after = func(*http.Request) { once.Do(func() { d.add(row.before) }) }
					save(c)
					sendAll(t, c)
					check("arriving between the look and the post", d, path)
				}
			})
		}
	}
}

// pendingRows writes rows as 0.9.1 leaves them in the queue.
func pendingRows(t *testing.T, c *Client, sessions ...kept) {
	t.Helper()
	var rows []map[string]interface{}
	for _, s := range sessions {
		rows = append(rows, s.row())
	}
	if err := writeOutbox(c.userID, rows); err != nil {
		t.Fatal(err)
	}
}

// B50 (a, b): waiting sessions of 3 and 5 hours from an older version arrive in
// pieces of 2 hours, once, also when a reply is lost; one that the server has
// already is not added again.
func TestB50LongSessionsFromBefore(t *testing.T) {
	three, five := between(1, "01:00", "04:00"), between(2, "05:00", "10:00")
	want := []string{"Maths 01:00:00-03:00:00", "Maths 03:00:00-04:00:00",
		"Art 05:00:00-07:00:00", "Art 07:00:00-09:00:00", "Art 09:00:00-10:00:00"}
	for lost := 0; lost <= 12; lost++ {
		d, c, path := onThisComputer(t, lost%2 == 0)
		d.fault = func(n int) string {
			if n == lost {
				return "lost"
			}
			return ""
		}
		pendingRows(t, c, three, five)
		sendAll(t, c)
		if got := d.mine(); !slices.Equal(got, want) {
			t.Errorf("reply %d lost: on the server %q, want %q", lost, got, want)
		}
		if got := messages(t, path); len(got) != 0 {
			t.Errorf("reply %d lost: no time is lost, but a message: %+v", lost, got)
		}
	}

	d, c, path := onThisComputer(t, false)
	d.add(three) // 0.9.1 stored it, the reply was lost
	pendingRows(t, c, three)
	sendAll(t, c)
	if d.posts != 0 || len(messages(t, path)) != 0 {
		t.Errorf("stored already: %d posts, messages %+v", d.posts, messages(t, path))
	}
}

// B50 (c): a refused row that overlaps is cut at the next start.
func TestB50RefusedRowThatOverlaps(t *testing.T) {
	d, c, path := onThisComputer(t, false)
	keep(t, c, timed(between(1, "14:00", "15:00")))
	d.refuse = true
	if r := c.SendPending(); len(r.Refused) != 1 {
		t.Fatalf("%+v, want it refused", r)
	}
	d.refuse = false
	d.add(between(2, "13:30", "14:20"))
	if err := c.RequeueRefused(); err != nil {
		t.Fatal(err)
	}
	sendAll(t, c)
	if got, want := d.mine(), []string{"Maths 14:20:00-15:00:00"}; !slices.Equal(got, want) {
		t.Errorf("on the server %q, want %q", got, want)
	}
	if got := said(messages(t, path)); len(got) != 1 {
		t.Errorf("messages %q", got)
	}
}

// B50 (d): in offline use two windows save overlapping runs, one with its clock
// changed: the second is cut in the offline file, with the message.
func TestB50OfflineOverlap(t *testing.T) {
	offlineHome(t)
	a, err := NewOfflineClient()
	if err != nil {
		t.Fatal(err)
	}
	b, err := NewOfflineClient()
	if err != nil {
		t.Fatal(err)
	}
	maths, err := a.AddHabit("Maths", "#fff")
	if err != nil {
		t.Fatal(err)
	}
	keep(t, a, timed(between(maths, "14:00", "15:00")))
	keep(t, b, timed(between(maths, "13:30", "14:20"))) // its clock was set back
	all, err := a.AllSessionsWithHabits()
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, s := range all {
		got = append(got, s.StartTime.UTC().Format("15:04")+"-"+s.EndTime.UTC().Format("15:04"))
	}
	if want := []string{"14:00-15:00", "13:30-14:00"}; !slices.Equal(got, want) {
		t.Errorf("in the offline file %q, want %q", got, want)
	}
	dir, err := DataDir()
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"Maths 13:30:00 3000s, 1800s saved: Maths"}
	if got := said(messages(t, filepath.Join(dir, "overlaps_offline.json"))); !slices.Equal(got, want) {
		t.Errorf("messages %q, want %q", got, want)
	}

	// A session of 3 hours is kept in pieces.
	keep(t, a, timed(between(maths, "01:00", "04:00")))
	if all, _ = a.AllSessionsWithHabits(); len(all) != 4 || all[2].ActualSecs != 3600 || all[3].ActualSecs != 7200 {
		t.Errorf("3 hours kept as %+v", all)
	}
}

// B50 (e): a 429 without the hint (T3's limits) makes the row wait, uncut.
func TestB50OtherRefusalsWait(t *testing.T) {
	d, c, path := onThisComputer(t, true)
	d.busy = true
	keep(t, c, timed(between(1, "14:00", "15:00")))
	for i := 0; i < 3; i++ {
		if r := c.SendPending(); r.Left != 1 || len(r.Refused) != 0 {
			t.Fatalf("%+v, want it to wait", r)
		}
	}
	rows := queued(t, c)
	if len(rows) != 1 || toInt(rows[0]["actual_seconds"]) != 3600 || len(messages(t, path)) != 0 {
		t.Errorf("queue %v, messages %+v", rows, messages(t, path))
	}
	if d.posts != 3 {
		t.Errorf("%d posts in 3 rounds: a plain 429 waits for the next one", d.posts)
	}
}

// The refusal for an overlap is tried again at most three times in a round.
func TestB49RefusedAgainAndAgain(t *testing.T) {
	d, c, _ := onThisComputer(t, false)
	posts := 0
	var srv http.HandlerFunc = func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "POST" {
			posts++
			w.WriteHeader(429)
			w.Write([]byte(`{"hint":"tpom_overlap"}`))
			return
		}
		d.ServeHTTP(w, r)
	}
	s := httptest.NewServer(srv)
	t.Cleanup(s.Close)
	c.baseURL = s.URL
	keep(t, c, timed(between(1, "14:00", "15:00")))
	if r := c.SendPending(); r.Left != 1 || len(r.Refused) != 0 || posts != 4 {
		t.Errorf("%+v after %d posts, want it kept after 1 and 3 more", r, posts)
	}
}

// A cut-off save is not hidden by another session with its subject and start
// second: only one of the same length is that session.
func TestF24CutOffSaveWithAnotherSessionAtItsStart(t *testing.T) {
	long, short := between(1, "14:00", "14:15"), between(1, "14:00", "14:10")
	for _, offline := range []bool{false, true} {
		d, c, _ := onThisComputer(t, false)
		if offline {
			var err error
			if c, err = NewOfflineClient(); err != nil {
				t.Fatal(err)
			}
			if _, err := c.AddHabit("Maths", "#fff"); err != nil {
				t.Fatal(err)
			}
		}
		keep(t, c, timed(short)) // another window's
		r := newRun(t, c, long.start, "saving", long.seconds)
		r.Note.Sessions = []NewSession{timed(long)}
		c.FinishSaving(r)
		c.SendPending()

		var until time.Time
		total := 0
		if offline {
			all, err := c.AllSessionsWithHabits()
			if err != nil {
				t.Fatal(err)
			}
			for _, s := range all {
				total += s.ActualSecs
				if s.EndTime.After(until) {
					until = s.EndTime
				}
			}
		} else {
			for _, s := range d.stored {
				total += s.seconds
				if s.end().After(until) {
					until = s.end()
				}
			}
		}
		if until.Before(long.end()) || total > long.seconds+1 {
			t.Errorf("offline %v: %d s saved up to %v, want 14:00-14:15 once", offline, total, until.UTC().Format("15:04:05"))
		}

		// The same session again adds nothing.
		keep(t, c, timed(between(1, "16:00", "16:10")))
		r = newRun(t, c, on("16:00"), "saving", 600)
		r.Note.Sessions = []NewSession{timed(between(1, "16:00", "16:10"))}
		c.FinishSaving(r)
		if !offline && c.PendingSessions() != 1 {
			t.Errorf("queued %v", queued(t, c))
		}
		if offline {
			if all, _ := c.AllSessionsWithHabits(); len(all) != 3 {
				t.Errorf("offline: %+v", all)
			}
		}
	}
}

// B51 (e) in one process: the message is written once, keeps what was saved
// when a later try finds nothing free, and adds what a piece lost later.
func TestB51MessageWrittenOnce(t *testing.T) {
	d, c, path := onThisComputer(t, false)
	d.add(between(2, "14:20", "14:40"))
	whole := timed(between(1, "14:00", "15:00"))
	keep(t, c, whole)
	rows := queued(t, c)
	sendAll(t, c)
	first := said(messages(t, path))
	// Killed after the message and before the row was replaced.
	d.stored = d.stored[:1]
	if err := writeOutbox(c.userID, rows); err != nil {
		t.Fatal(err)
	}
	sendAll(t, c)
	if got := said(messages(t, path)); len(first) != 1 || !slices.Equal(got, first) {
		t.Errorf("messages %q after %q", got, first)
	}
	// The whole session queued again, though its pieces are on the server.
	if err := writeOutbox(c.userID, rows); err != nil {
		t.Fatal(err)
	}
	sendAll(t, c)
	if got := said(messages(t, path)); !slices.Equal(got, first) || len(d.mine()) != 2 {
		t.Errorf("messages %q after %q, on the server %q", got, first, d.mine())
	}

	// A piece that is cut again, as another device saved into it meanwhile.
	d.stored = d.stored[:1]
	pieces := []kept{between(1, "14:00", "14:20"), between(1, "14:40", "15:00")}
	pendingRows(t, c, pieces...)
	d.add(between(3, "14:05", "14:10"))
	sendAll(t, c)
	want := []string{"Maths 14:00:00 3600s, 2100s saved: Art, Bio"}
	if got := said(messages(t, path)); !slices.Equal(got, want) {
		t.Errorf("messages %q, want %q", got, want)
	}

	// Killed after the piece's message and before its row was replaced, with one
	// more session saved meanwhile: what the piece had lost is counted once.
	d.stored = d.stored[:1]
	d.add(between(3, "14:05", "14:10"), between(3, "14:15", "14:18"))
	pendingRows(t, c, pieces...)
	sendAll(t, c)
	if got := said(messages(t, path)); len(got) != 1 || !strings.Contains(got[0], " 1920s saved") {
		t.Errorf("messages %q, want 1920 s saved", got)
	}

	// Another window's shorter session of the same second changes nothing.
	d.stored = []kept{between(1, "14:00", "14:30"), between(2, "14:00", "15:00")}
	before := said(messages(t, path))
	pendingRows(t, c, between(1, "14:00", "14:20"))
	sendAll(t, c)
	if got := said(messages(t, path)); !slices.Equal(got, before) {
		t.Errorf("messages %q, want %q", got, before)
	}

	// Killed after the message and before the row was replaced, and another
	// device saved the rest meanwhile: the message does not claim what is not
	// there.
	d.stored = []kept{between(2, "13:00", "16:00")}
	if err := writeOutbox(c.userID, rows); err != nil {
		t.Fatal(err)
	}
	sendAll(t, c)
	if got := said(messages(t, path)); len(got) != 1 || !strings.Contains(got[0], " 0s saved") {
		t.Errorf("messages %q, want nothing saved", got)
	}
}

// sendRole marks the window that B51 kills while it sends.
const sendRole = "TPOM_TEST_SEND"

func TestB51SendingWindow(t *testing.T) {
	url := os.Getenv(sendRole)
	if url == "" {
		return
	}
	c := windowClient(url)
	c.SendPending()
}

// B51 (e): killed between every two steps of sending, a later window saves
// every free second once, and the message is there.
func TestB51KilledBetweenEveryTwoSteps(t *testing.T) {
	want := []string{"Maths 14:00:00-14:20:00", "Maths 14:40:00-15:00:00"}
	wantSaid := []string{"Maths 14:00:00 3600s, 2400s saved: Art"}
	for step := 1; step <= 5; step++ { // look, 2 pieces: look and post
		for _, applied := range []bool{false, true} {
			d, c, path := onThisComputer(t, step%2 == 0)
			d.add(between(2, "14:20", "14:40"))
			keep(t, c, timed(between(1, "14:00", "15:00")))

			var cmd *exec.Cmd
			var exit error
			started, dead := make(chan struct{}), make(chan struct{})
			kill := func() {
				<-started // cmd is set
				_ = cmd.Process.Kill()
				<-dead
			}
			var srv http.HandlerFunc = func(w http.ResponseWriter, r *http.Request) {
				d.mu.Lock()
				n := d.seen + 1
				d.mu.Unlock()
				if r.URL.Path != "/rest/v1/sessions" || n != step {
					d.ServeHTTP(w, r)
					return
				}
				if applied {
					rec := httptest.NewRecorder()
					d.ServeHTTP(rec, r)
					kill()
					return
				}
				kill()
				d.mu.Lock()
				d.seen++
				d.mu.Unlock()
			}
			s := httptest.NewServer(srv)
			cmd = exec.Command(os.Args[0], "-test.run=^TestB51SendingWindow$")
			cmd.Env = append(os.Environ(), sendRole+"="+s.URL)
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			close(started)
			go func() { exit = cmd.Wait(); close(dead) }()
			<-dead
			s.Close()
			if exit == nil {
				t.Fatalf("step %d: the window was not killed", step)
			}

			sendAll(t, c)
			if got := d.mine(); !slices.Equal(got, want) {
				t.Errorf("killed at step %d (applied %v): on the server %q, want %q", step, applied, got, want)
			}
			if got := said(messages(t, path)); !slices.Equal(got, wantSaid) {
				t.Errorf("killed at step %d (applied %v): messages %q", step, applied, got)
			}
		}
	}
}

// --- G14: counted once, never lost ---

const g14Role = "TPOM_TEST_G14"

// g14Batch is what a window saves at once: the parts of one timer run, or a
// session typed by hand.
type g14Batch struct {
	Hand     bool
	Sessions []NewSession // PlannedMinutes tells them apart
}

// TestG14Window is not a test: it is one window of TestG14CountedOnce.
func TestG14Window(t *testing.T) {
	if os.Getenv(g14Role) == "" {
		return
	}
	var batches []g14Batch
	if err := json.Unmarshal([]byte(os.Getenv(g14Role)), &batches); err != nil {
		t.Fatal(err)
	}
	seed, _ := strconv.ParseInt(os.Getenv("TPOM_TEST_SEED"), 10, 64)
	rng := rand.New(rand.NewSource(seed))
	c := windowClient(os.Getenv("TPOM_TEST_URL"))
	c.httpClient = &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}}
	for _, b := range batches {
		var ids []string
		for _, s := range b.Sessions {
			ids = append(ids, strconv.Itoa(s.PlannedMinutes))
		}
		if b.Hand {
			if _, err := c.SaveNow(b.Sessions[0]); err != nil {
				t.Fatal(err)
			}
			fmt.Println("kept", ids[0])
		} else {
			if err := c.KeepSessions(b.Sessions); err != nil {
				t.Fatal(err)
			}
			fmt.Println("kept", strings.Join(ids, " "))
		}
		time.Sleep(time.Duration(rng.Intn(5)) * time.Millisecond)
		if rng.Intn(3) > 0 {
			c.SendPending()
		}
	}
}

// G14: 1 to 4 windows and a phone save sessions that overlap, with pauses and
// sessions typed by hand, against a server that drops requests and replies and
// fails, with and without the rules of F22, and windows are killed at random.
// At the end everything uploads. Always: no two sessions of this computer
// overlap (with F22 none overlaps a phone's either); every counted second is
// stored once, or lies in another stored session, or was a rest under 10 s;
// every session that was cut has a message with the right length; nothing is
// left in the queue.
func TestG14CountedOnce(t *testing.T) {
	runs := 500
	if n, err := strconv.Atoi(os.Getenv("TPOM_G14_RUNS")); err == nil {
		runs = n
	}
	seed := int64(2412)
	if n, err := strconv.ParseInt(os.Getenv("TPOM_G14_SEED"), 10, 64); err == nil {
		seed = n
	}
	t.Logf("seed %d, %d runs", seed, runs)
	var total struct{ sessions, kept, cut, phone, killed, refusals int }

	for run := 0; run < runs; run++ {
		rng := rand.New(rand.NewSource(seed + int64(run)))
		d, last, path := onThisComputer(t, run%2 == 0)
		day := on("06:00")

		// What the windows save, each session with a start second of its own.
		var planned []kept
		used := map[time.Time]bool{}
		next := func(start time.Time, habit, seconds int) NewSession {
			for used[start] {
				start = start.Add(time.Second)
			}
			used[start] = true
			id := len(planned) + 1
			planned = append(planned, kept{habit: habit, planned: id, seconds: seconds, start: start})
			return NewSession{HabitID: habit, PlannedMinutes: id, ActualSeconds: seconds, Start: start}
		}
		someStart := func() time.Time { return day.Add(time.Duration(rng.Intn(4*3600)) * time.Second) }
		someLength := func() int {
			if rng.Intn(4) == 0 {
				return 1 + rng.Intn(90)
			}
			return 60 + rng.Intn(2400)
		}
		windows := make([][]g14Batch, 1+rng.Intn(4))
		for w := range windows {
			for range 1 + rng.Intn(4) {
				b := g14Batch{Hand: rng.Intn(5) == 0}
				start, parts := someStart(), 1+rng.Intn(3)/2
				if b.Hand {
					parts = 1
				}
				for range parts {
					seconds := someLength()
					if !b.Hand && rng.Intn(40) == 0 {
						seconds = 2*3600 + 1 + rng.Intn(2*3600) // from an older version
					}
					s := next(start, 1+rng.Intn(3), seconds)
					b.Sessions = append(b.Sessions, s)
					start = s.Start.Add(time.Duration(seconds+rng.Intn(2)*(300+rng.Intn(600))) * time.Second)
				}
				windows[w] = append(windows[w], b)
			}
		}

		// The phone saves what is free for it, at any moment: most often just
		// after this computer has looked. It has a subject of its own, so that
		// none of its sessions is one of this computer's, saved already.
		var mu sync.Mutex
		phoneRng := rand.New(rand.NewSource(seed + int64(run) + 1<<32))
		phone := func(start time.Time) {
			d.mu.Lock()
			defer d.mu.Unlock()
			n := Span{HabitID: 4, Start: start, Seconds: 30 + phoneRng.Intn(900)}
			var others []Span
			for _, s := range d.stored {
				others = append(others, s.span())
			}
			pieces, _ := Cut(n, others)
			for _, p := range pieces {
				d.stored = append(d.stored, kept{habit: p.HabitID, seconds: p.Seconds, start: p.Start, phone: true})
			}
		}
		d.after = func(r *http.Request) {
			mu.Lock()
			defer mu.Unlock()
			from, err := time.Parse(time.RFC3339, strings.TrimPrefix(r.URL.Query()["start_time"][0], "gte."))
			if err != nil {
				from = day.Add(-16 * time.Hour)
			}
			if phoneRng.Intn(8) == 0 {
				phone(from.Add(16*time.Hour + time.Duration(phoneRng.Intn(600)-200)*time.Second))
			}
		}
		for range rng.Intn(3) { // and before the timer is saved at all
			phone(someStart())
		}
		faults := rand.New(rand.NewSource(seed + int64(run) + 2<<32))
		d.fault = func(int) string { // under d.mu
			return []string{"drop", "lost", "500", "429", "401", "", "", "", "", "", "", "", "", "", "", ""}[faults.Intn(16)]
		}

		said, killed := map[int]bool{}, 0
		var saidMu sync.Mutex
		var wg sync.WaitGroup
		for _, batches := range windows {
			data, err := json.Marshal(batches)
			if err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command(os.Args[0], "-test.run=^TestG14Window$", "-test.timeout=1m")
			cmd.Env = append(os.Environ(), g14Role+"="+string(data), "TPOM_TEST_URL="+last.baseURL,
				fmt.Sprintf("TPOM_TEST_SEED=%d", rng.Int63()))
			var out strings.Builder
			cmd.Stdout = &out
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			var kill *time.Timer
			if rng.Intn(3) == 0 {
				killed++
				kill = time.AfterFunc(time.Duration(rng.Intn(120))*time.Millisecond, func() { _ = cmd.Process.Kill() })
			}
			wg.Add(1)
			go func() {
				defer wg.Done()
				err := cmd.Wait()
				if kill != nil {
					kill.Stop()
				} else if err != nil {
					t.Errorf("run %d (seed %d): a window failed: %v\n%s", run, seed, err, out.String())
				}
				saidMu.Lock()
				defer saidMu.Unlock()
				for _, line := range strings.Split(out.String(), "\n") {
					if rest, ok := strings.CutPrefix(line, "kept "); ok {
						for _, f := range strings.Fields(rest) {
							id, _ := strconv.Atoi(f)
							said[id] = true
						}
					}
				}
			}()
		}
		wg.Wait()
		d.mu.Lock()
		d.fault, d.after = nil, nil
		d.mu.Unlock()
		sendAll(t, last)

		d.mu.Lock()
		stored := slices.Clone(d.stored)
		d.mu.Unlock()
		notes := messages(t, path)
		bad := func(format string, args ...any) {
			t.Errorf("run %d (seed %d, rules %v): "+format, append([]any{run, seed, d.rules}, args...)...)
		}
		show := func(s kept) string {
			return fmt.Sprintf("%d: subject %d %s+%ds phone=%v", s.planned, s.habit, s.start.UTC().Format("15:04:05"), s.seconds, s.phone)
		}

		// No two sessions of this computer overlap.
		for i, a := range stored {
			for _, b := range stored[i+1:] {
				if (!a.phone && !b.phone || d.rules) && Overlaps(a.span(), b.span()) {
					bad("overlap: %s and %s", show(a), show(b))
				}
			}
		}
		if len(refusedRows(t, last)) != 0 {
			bad("refused rows %v", refusedRows(t, last))
		}
		for _, s := range planned {
			var pieces []kept
			sum := 0
			for _, k := range stored {
				if !k.phone && k.planned == s.planned {
					if k.start.Before(s.start) || k.end().After(s.end()) || k.habit != s.habit {
						bad("%s is outside its session %s", show(k), show(s))
					}
					pieces, sum = append(pieces, k), sum+k.seconds
				}
			}
			if sum > s.seconds {
				bad("%s is stored for %d s", show(s), sum)
			}
			if !said[s.planned] && len(pieces) == 0 {
				continue // its window was killed before it was kept
			}
			total.kept++
			// Every second of it is taken, but for rests under 10 s.
			covering := slices.Clone(stored)
			slices.SortFunc(covering, func(a, b kept) int { return a.start.Compare(b.start) })
			from := s.start
			for _, k := range append(covering, kept{start: s.end()}) {
				to := k.start
				if to.After(s.end()) {
					to = s.end()
				}
				if gap := to.Sub(from); gap >= 10*time.Second {
					bad("%s: %v from %s is nowhere", show(s), gap, from.UTC().Format("15:04:05"))
				}
				if k.end().After(from) {
					from = k.end()
				}
			}
			// What was cut has a message with the right length.
			if len(pieces) == 1 && pieces[0].seconds == s.seconds {
				continue
			}
			total.cut++
			if s.seconds > 7200 {
				continue // in pieces of 2 hours, which have their own messages
			}
			var main *noted
			lost, alone := 0, true
			for i, n := range notes {
				if n.ID == fmt.Sprintf("%d@%d", s.habit, s.start.Unix()) {
					main = &notes[i]
					lost += n.Seconds - n.Saved
				}
			}
			for _, o := range planned {
				if o.planned != s.planned && o.habit == s.habit && o.start.Before(s.end()) && s.start.Before(o.end()) {
					// Messages about a piece of either look alike, and two of
					// one second share one.
					alone = false
				}
			}
			for _, n := range notes {
				if alone && strings.HasPrefix(n.ID, strconv.Itoa(s.habit)+"@") && n.Start.After(s.start) && n.Start.Before(s.end()) {
					lost += n.Seconds - n.Saved
				}
			}
			switch {
			case main == nil || alone && main.Seconds != s.seconds:
				bad("%s was cut to %d s without its message: %+v", show(s), sum, main)
			case alone && lost != s.seconds-sum:
				bad("%s: %d s of it stored, the messages say %d s were not: %+v", show(s), sum, lost, notes)
			}
		}
		total.sessions += len(planned)
		for _, k := range stored {
			if k.phone {
				total.phone++
			}
		}
		total.killed += killed
		if t.Failed() {
			return
		}
	}
	t.Logf("%d runs: %d sessions, %d of them kept, %d cut, %d from the phone, %d windows told to die",
		runs, total.sessions, total.kept, total.cut, total.phone, total.killed)
}
