package api

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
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

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/testhome"
)

// jwt is a made-up access token of the user id; name makes it another one.
func jwt(id, name string) string {
	return name + "." + base64.RawURLEncoding.EncodeToString([]byte(`{"sub":"`+id+`"}`)) + ".x"
}

// files is every file under dir, by its path within dir, without the lock
// files a test itself cannot help making.
func files(t *testing.T, dir string) map[string]string {
	t.Helper()
	all := map[string]string{}
	_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			name, _ := filepath.Rel(dir, path)
			all[filepath.ToSlash(name)] = string(data)
		}
		return nil
	})
	return all
}

// deletedHome is a computer where user-a, about to be deleted, and user-b have
// used tpom, with offline hours that never moved.
type deletedHome struct {
	home, data  string
	goes, stays []string // within data
	replies     func(w http.ResponseWriter)
	requests    int
}

func newDeletedHome(t *testing.T) (*Client, *deletedHome) {
	t.Helper()
	h := &deletedHome{replies: func(w http.ResponseWriter) { w.WriteHeader(204) }}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/rest/v1/rpc/delete_my_account" || r.Method != "POST" {
			w.WriteHeader(400)
			return
		}
		h.requests++
		h.replies(w)
	}))
	t.Cleanup(srv.Close)
	h.home = testhome.New(t)
	t.Setenv(EnvSupabaseURL, srv.URL)
	t.Setenv(EnvSupabaseAnonKey, "made-up-key")
	if err := SaveAuth(AuthToken{AccessToken: jwt("user-a", "t"), Email: "a@example.com"}); err != nil {
		t.Fatal(err)
	}
	c, err := NewClient()
	if err != nil {
		t.Fatal(err)
	}
	h.data, err = DataDir()
	if err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"pending_sessions_", "refused_sessions_"} {
		h.goes = append(h.goes, kind+"user-a.json", kind+"user-a.lock", kind+"user-a.damaged-20261229-120000.json")
		h.stays = append(h.stays, kind+"user-ax.json", kind+"user-a-2.json", kind+"user-ax.lock",
			kind+"user-b.json", kind+"user-b.damaged-20261229-120000.json")
	}
	h.goes = append(h.goes, "pending_sessions_user-a.send.lock", "overlaps_user-a.json", "cache_user-a.json", "cache_user-a.lock",
		"cache_user-a.json.tmp-123", "runs/user-a/1-aaaa.json", "runs/user-a/1-aaaa.lock", "runs/user-a/running.lock")
	h.stays = append(h.stays, "overlaps_user-b.json", "cache_user-ax.json", "runs/user-ax/1-aaaa.json", "runs/user-b/1-aaaa.json",
		"runs/offline/1-aaaa.json", "pomo.db", "settings.json", "offline-uploaded-20261001-120000.json", "overlaps_offline.json")
	for _, name := range append(slices.Clone(h.goes), h.stays...) {
		writeFile(t, filepath.Join(h.data, name), "content of "+name)
	}
	writeFile(t, filepath.Join(h.data, "offline.json"), `{"next_id":3,"sessions":[{"id":1,"habit_id":1,"actual_seconds":600}]}`)
	writeFile(t, filepath.Join(h.home, "tpom-export-2026-12-29", "tpom-data.json"), "{}")
	h.stays = append(h.stays, "auth.lock", "offline.lock")
	return c, h
}

func writeFile(t *testing.T, path, data string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
}

// Only a 204 deletes. Anything else leaves every file as it was.
func TestDeleteAccountReplies(t *testing.T) {
	status := func(code int, body string) func(http.ResponseWriter) {
		return func(w http.ResponseWriter) { w.WriteHeader(code); w.Write([]byte(body)) }
	}
	for name, c := range map[string]struct {
		reply   func(http.ResponseWriter)
		unknown bool
		says    string
	}{
		"deleted":    {reply: status(204, "")},
		"reply lost": {reply: func(http.ResponseWriter) { panic(http.ErrAbortHandler) }, unknown: true},
		"500":        {reply: status(500, `{"message":"boom"}`), unknown: true},
		"not a 204":  {reply: status(200, "<html>sign in to this network</html>"), unknown: true},
		"403":        {reply: status(403, `{"message":"permission denied"}`), says: "permission denied"},
		"404":        {reply: status(404, `{"message":"no such function"}`), says: "no such function"},
		"no server":  {unknown: true},
	} {
		t.Run(name, func(t *testing.T) {
			client, h := newDeletedHome(t)
			before := files(t, h.home)
			if c.reply != nil {
				h.replies = c.reply
			} else {
				client.baseURL = "http://127.0.0.1:1"
			}
			err := client.DeleteAccount()
			switch {
			case c.unknown:
				if !errors.Is(err, ErrDeleteUnknown) {
					t.Errorf("got %v", err)
				}
			case c.says != "":
				if err == nil || err.Error() != c.says {
					t.Errorf("got %v, want %q", err, c.says)
				}
			case err != nil:
				t.Error(err)
			}
			after := files(t, h.home)
			delete(after, ".pomo/backends/"+filepath.Base(h.data)+"/auth.lock")
			delete(before, ".pomo/backends/"+filepath.Base(h.data)+"/auth.lock")
			if fmt.Sprint(after) != fmt.Sprint(before) {
				t.Errorf("files changed:\n%v\nwere\n%v", after, before)
			}
		})
	}
}

// After a lost reply the account may be gone, and then the sign-in can no
// longer be renewed: that does not say the account is still there.
func TestDeleteAccountSignInOver(t *testing.T) {
	c, h := newDeletedHome(t) // its server refuses every renewal
	c.refreshToken = "spent"
	if err := SaveAuth(AuthToken{AccessToken: c.authToken, RefreshToken: "spent"}); err != nil {
		t.Fatal(err)
	}
	h.replies = func(w http.ResponseWriter) { w.WriteHeader(401) }
	err := c.DeleteAccount()
	if err == nil || !strings.Contains(err.Error(), "cannot tell whether your account was deleted") {
		t.Errorf("got %v", err)
	}
}

// A second try after a lost reply is answered 204 too, and finishes.
func TestDeleteAccountTriedAgain(t *testing.T) {
	c, h := newDeletedHome(t)
	h.replies = func(http.ResponseWriter) { panic(http.ErrAbortHandler) }
	if err := c.DeleteAccount(); !errors.Is(err, ErrDeleteUnknown) {
		t.Fatal(err)
	}
	h.replies = func(w http.ResponseWriter) { w.WriteHeader(204) }
	if err := c.DeleteAccount(); err != nil || h.requests != 2 {
		t.Fatal(err, h.requests)
	}
}

func TestRemoveDeletedAccount(t *testing.T) {
	c, h := newDeletedHome(t)
	before := files(t, h.data)
	kept, left := c.RemoveDeletedAccount()
	if len(left) != 0 {
		t.Errorf("left %v", left)
	}
	after := files(t, h.data)
	moved := "offline-not-moved-" + time.Now().Format("2006-01-02") + ".json"
	want := map[string]string{moved: before["offline.json"]}
	for _, name := range h.stays {
		want[name] = before[name]
	}
	if fmt.Sprint(after) != fmt.Sprint(want) {
		t.Errorf("left on the computer:\n%v\nwant\n%v", after, want)
	}
	if _, err := os.Stat(filepath.Join(h.data, "runs", "user-a")); !errors.Is(err, os.ErrNotExist) {
		t.Error("the folder of the runs stays", err)
	}
	wantKept := []string{filepath.Join(h.home, "tpom-export-2026-12-29"), filepath.Join(h.data, "offline-uploaded-20261001-120000.json"),
		filepath.Join(h.data, "pomo.db"), filepath.Join(h.data, moved)}
	if !slices.Equal(kept, wantKept) {
		t.Errorf("kept %v\nwant %v", kept, wantKept)
	}
}

// Several files of a kind are named once, with their number. offline.json never
// takes the place of an earlier one.
func TestRemoveDeletedAccountKeepsEarlierFiles(t *testing.T) {
	c, h := newDeletedHome(t)
	moved := "offline-not-moved-" + time.Now().Format("2006-01-02")
	writeFile(t, filepath.Join(h.data, moved+".json"), "earlier")
	writeFile(t, filepath.Join(h.home, "tpom-export-2026-12-29-2", "tpom-data.json"), "{}")
	kept, _ := c.RemoveDeletedAccount()
	got := files(t, h.data)
	if got[moved+".json"] != "earlier" || !strings.Contains(got[moved+"-2.json"], `"actual_seconds":600`) {
		t.Errorf("offline files: %q and %q", got[moved+".json"], got[moved+"-2.json"])
	}
	for _, want := range []string{filepath.Join(h.home, "tpom-export-*") + " (2)", filepath.Join(h.data, "offline-not-moved-*.json") + " (2)"} {
		if !slices.Contains(kept, want) {
			t.Errorf("kept %v, without %q", kept, want)
		}
	}
}

// Another window signed in to another account meanwhile: its sign-in stays.
func TestRemoveDeletedAccountKeepsAnotherSignIn(t *testing.T) {
	c, _ := newDeletedHome(t)
	other := AuthToken{AccessToken: jwt("user-b", "t"), Email: "b@example.com"}
	if err := SaveAuth(other); err != nil {
		t.Fatal(err)
	}
	c.RemoveDeletedAccount()
	if got, err := LoadAuth(); err != nil || got != other {
		t.Errorf("sign-in %+v %v", got, err)
	}
}

// A file that cannot be removed is named, and the rest goes.
func TestRemoveDeletedAccountNamesWhatStays(t *testing.T) {
	c, h := newDeletedHome(t)
	stuck := filepath.Join(h.data, "cache_user-a.json")
	removeAll := removePath
	t.Cleanup(func() { removePath = removeAll })
	removePath = func(path string) error {
		if path == stuck {
			return errors.New("in use")
		}
		return removeAll(path)
	}
	_, left := c.RemoveDeletedAccount()
	got := files(t, h.data)
	if !slices.Equal(left, []string{stuck}) || got["pending_sessions_user-a.json"] != "" || got["auth.json"] != "" {
		t.Errorf("left %v, files %v", left, got)
	}
}

// tpom killed after any one file step starts again, and a new account gets
// nothing of the old one.
func TestKilledWhileRemoving(t *testing.T) {
	removeAll := removePath
	t.Cleanup(func() { removePath = removeAll })
	for after := 0; ; after++ {
		c, h := newDeletedHome(t)
		steps, killed := 0, false
		removePath = func(path string) error {
			if steps == after {
				killed = true
				panic("killed")
			}
			steps++
			return removeAll(path)
		}
		func() {
			defer func() { _ = recover() }()
			c.RemoveDeletedAccount()
		}()
		if err := SaveAuth(AuthToken{AccessToken: jwt("user-new", "t"), Email: "a@example.com"}); err != nil {
			t.Fatal(err)
		}
		next, err := NewClient()
		if err != nil {
			t.Fatal(err)
		}
		if runs := next.FreeRuns(); HasOfflineData() || next.PendingSessions() != 0 || len(runs) != 0 {
			t.Errorf("after %d steps: offline %v, waiting %d, runs %d", after, HasOfflineData(), next.PendingSessions(), len(runs))
		}
		if !killed {
			if steps < 10 {
				t.Errorf("only %d steps in %s", steps, h.data)
			}
			return
		}
	}
}

// --- two computers ---

// cloud is one Supabase project: accounts, the sessions in them, and what each
// computer can do to it.
type cloud struct {
	mu       sync.Mutex
	accounts map[string]string // email to user id, of the accounts there are
	refresh  map[string]string // refresh token to user id
	expired  map[string]bool   // access tokens
	rows     []sharedRow
	next     int
	down     bool // no computer reaches it
	lost     bool // the next delete is made, its reply lost
}

type sharedRow struct {
	user  string
	start time.Time
	row   map[string]interface{}
}

func (s *cloud) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.down {
		w.WriteHeader(503)
		return
	}
	var body map[string]interface{}
	_ = json.NewDecoder(r.Body).Decode(&body)
	signedIn := func(id string) {
		s.next++
		refresh := fmt.Sprint("r", s.next)
		s.refresh[refresh] = id
		fmt.Fprintf(w, `{"access_token":%q,"refresh_token":%q}`, jwt(id, fmt.Sprint("a", s.next)), refresh)
	}
	switch r.URL.Path {
	case "/auth/v1/signup", "/auth/v1/token":
		if r.URL.Query().Get("grant_type") == "refresh_token" {
			id, ok := s.refresh[fmt.Sprint(body["refresh_token"])]
			if !ok {
				w.WriteHeader(400)
				return
			}
			delete(s.refresh, fmt.Sprint(body["refresh_token"]))
			signedIn(id)
			return
		}
		email := fmt.Sprint(body["email"])
		if r.URL.Path == "/auth/v1/signup" && s.accounts[email] == "" {
			s.next++
			s.accounts[email] = fmt.Sprint("user-", s.next)
		}
		if s.accounts[email] == "" {
			w.WriteHeader(400)
			return
		}
		signedIn(s.accounts[email])
		return
	}
	access := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	user := userIDFromJWT(access)
	if s.expired[access] {
		w.WriteHeader(401)
		return
	}
	there := false
	for _, id := range s.accounts {
		there = there || id == user
	}
	switch {
	case r.URL.Path == "/rest/v1/rpc/delete_my_account":
		for email, id := range s.accounts {
			if id == user {
				delete(s.accounts, email)
			}
		}
		for token, id := range s.refresh {
			if id == user {
				delete(s.refresh, token)
			}
		}
		s.rows = slices.DeleteFunc(s.rows, func(r sharedRow) bool { return r.user == user })
		if s.lost {
			s.lost = false
			panic(http.ErrAbortHandler)
		}
		w.WriteHeader(204)
	case r.URL.Path == "/rest/v1/sessions" && r.Method == "GET":
		out := []map[string]interface{}{}
		q := r.URL.Query()["start_time"]
		for i, row := range s.rows {
			from, _ := time.Parse(time.RFC3339, strings.TrimPrefix(q[0], "gte."))
			to, _ := time.Parse(time.RFC3339, strings.TrimPrefix(q[1], "lte."))
			if row.user != user || row.start.Before(from) || row.start.After(to) {
				continue
			}
			out = append(out, map[string]interface{}{"id": i + 1, "habit_id": row.row["habit_id"],
				"start_time": row.row["start_time"], "actual_seconds": row.row["actual_seconds"]})
		}
		_ = json.NewEncoder(w).Encode(out)
	case r.URL.Path == "/rest/v1/sessions" && r.Method == "POST":
		if !there { // the foreign key
			w.WriteHeader(409)
			fmt.Fprint(w, `{"code":"23503","message":"violates foreign key constraint"}`)
			return
		}
		start, _ := time.Parse(time.RFC3339, fmt.Sprint(body["start_time"]))
		s.rows = append(s.rows, sharedRow{user, start, body})
		w.WriteHeader(201)
	case r.URL.Path == "/rest/v1/habits":
		fmt.Fprint(w, `[{"id":1,"name":"Maths"}]`)
	default:
		w.WriteHeader(404)
	}
}

// computer is one of the two: a home of its own and the window open there.
type computer struct {
	home string
	c    *Client
	run  *Run // the timer running here
	at   time.Time
}

// Random starts, stops, saves without a connection, restarts and sign-ins on
// two computers, the account deleted on one at a random moment, then a new one
// with the same email on both: the new account holds only sessions made after
// it was made, and no session is in two accounts.
func TestDeletedWithASecondComputer(t *testing.T) {
	seeds := []int64{1, 2, time.Now().UnixNano()}
	if v := os.Getenv("TPOM_TEST_SEED"); v != "" {
		seed, _ := strconv.ParseInt(v, 10, 64)
		seeds = []int64{seed}
	}
	rounds, _ := strconv.Atoi(os.Getenv("TPOM_TEST_ROUNDS"))
	var made, waitingAtDelete, stored int
	for _, seed := range seeds {
		t.Logf("TPOM_TEST_SEED=%d", seed)
		rng := rand.New(rand.NewSource(seed))
		for round := range max(rounds, 70) {
			m, w, n := twoComputers(t, rng, fmt.Sprintf("seed %d round %d", seed, round))
			made, waitingAtDelete, stored = made+m, waitingAtDelete+w, stored+n
		}
	}
	t.Logf("%d sessions made, %d still waiting at a delete, %d in the new accounts", made, waitingAtDelete, stored)
	if waitingAtDelete == 0 || stored == 0 {
		t.Error("the rounds prove nothing")
	}
}

func twoComputers(t *testing.T, rng *rand.Rand, where string) (made, waiting, inNew int) {
	s := &cloud{accounts: map[string]string{}, refresh: map[string]string{}, expired: map[string]bool{}}
	srv := httptest.NewServer(s)
	defer srv.Close()
	t.Setenv(EnvSupabaseURL, srv.URL)
	t.Setenv(EnvSupabaseAnonKey, "made-up-key")
	var trace []string
	fail := func(format string, args ...interface{}) {
		t.Fatalf("%s: %s\n%s", where, fmt.Sprintf(format, args...), strings.Join(trace, "\n"))
	}
	var pcs [2]*computer
	at := func(i int) *computer {
		t.Setenv("HOME", pcs[i].home)
		t.Setenv("USERPROFILE", pcs[i].home)
		return pcs[i]
	}
	signIn := func(pc *computer, auth func(string, string) (AuthToken, error)) {
		token, err := auth("a@example.com", "made-up")
		if err != nil {
			return // no such account, or no connection
		}
		if err := SaveAuth(token); err != nil {
			fail("%v", err)
		}
		// Another window: the old one and its timer are gone.
		pc.run.Free()
		pc.run = nil
		if pc.c, err = NewClient(); err != nil {
			fail("%v", err)
		}
	}
	for i := range pcs {
		pcs[i] = &computer{home: t.TempDir(), at: time.Date(2026, 1, 1+i*10, 0, 0, 0, 0, time.UTC)}
		pc := at(i)
		auth := Login
		if i == 0 {
			auth = Register
		}
		signIn(pc, auth)
	}
	old := s.accounts["a@example.com"]
	// madeFor is the account signed in where and when each session was made.
	madeFor := map[int64]string{}
	record := func(pc *computer) (NewSession, bool) {
		if pc.c == nil {
			return NewSession{}, false
		}
		pc.at = pc.at.Add(time.Hour)
		madeFor[pc.at.Unix()] = pc.c.userID
		made++
		return NewSession{HabitID: 1, PlannedMinutes: 25, ActualSeconds: 600, Completed: true, Start: pc.at}, true
	}
	note := func(pc *computer, n NewSession) {
		pc.run = pc.c.NewRun(n.Start)
		if pc.run != nil {
			pc.run.Note = RunNote{State: "running", Elapsed: n.ActualSeconds, Parts: []RunPart{{HabitID: 1, Start: n.Start}}, Sessions: []NewSession{n}}
			_ = pc.run.Write(false)
		}
	}
	step := func(i int) {
		pc := at(i)
		switch action := rng.Intn(9); action {
		case 0: // start a timer
			if n, ok := record(pc); ok && pc.run == nil {
				trace = append(trace, fmt.Sprintf("%d start", i))
				note(pc, n)
			}
		case 1: // stop it
			if pc.run != nil {
				trace = append(trace, fmt.Sprintf("%d stop", i))
				pc.run.Saving(pc.run.Note.Sessions)
				_, _ = pc.c.SaveNow(pc.run.Note.Sessions[0])
				pc.run.Remove()
				pc.run = nil
			}
		case 2, 3: // a session saved, with or without a connection
			if n, ok := record(pc); ok {
				s.down = action == 3
				trace = append(trace, fmt.Sprintf("%d save, down %v", i, s.down))
				_, _ = pc.c.SaveNow(n)
				s.down = false
			}
		case 4: // the window is closed and tpom opened again
			if pc.c != nil {
				trace = append(trace, fmt.Sprintf("%d restart", i))
				pc.run.Free()
				pc.run = nil
				c, err := NewClient()
				if err != nil {
					pc.c = nil // not signed in
					break
				}
				pc.c = c
				for _, r := range c.FreeRuns() {
					r.Note.State = "saving"
					c.FinishSaving(r)
				}
				_ = c.RequeueRefused()
				c.SendPending()
			}
		case 5: // sign in again
			trace = append(trace, fmt.Sprintf("%d sign in", i))
			signIn(pc, Login)
		case 6: // the sign-in grows old
			if pc.c != nil {
				access, _ := pc.c.tokens()
				s.expired[access] = true
			}
		case 7:
			if pc.c != nil {
				pc.c.SendPending()
			}
		}
	}
	for range rng.Intn(14) {
		step(rng.Intn(2))
	}
	// Delete, on a computer that can still sign in.
	d := rng.Intn(2)
	pc := at(d)
	pc.run.Free()
	pc.run = nil
	signIn(pc, Login)
	waiting = pc.c.PendingSessions()
	at(1 - d)
	if other := pcs[1-d].c; other != nil {
		waiting += other.PendingSessions()
	}
	at(d)
	s.lost = rng.Intn(3) == 0
	trace = append(trace, fmt.Sprintf("%d delete, reply lost %v", d, s.lost))
	err := pc.c.DeleteAccount()
	if errors.Is(err, ErrDeleteUnknown) {
		err = pc.c.DeleteAccount()
	}
	if err != nil {
		fail("delete: %v", err)
	}
	if _, left := pc.c.RemoveDeletedAccount(); len(left) != 0 {
		fail("left %v", left)
	}
	pc.c = nil
	for range rng.Intn(8) {
		step(1 - d)
	}
	// The same email again, on both.
	first := rng.Intn(2)
	signIn(at(first), Register)
	signIn(at(1-first), Login)
	id := s.accounts["a@example.com"]
	if id == "" || id == old {
		fail("no new account")
	}
	for range rng.Intn(20) {
		step(rng.Intn(2))
	}
	for i := range pcs {
		pc := at(i)
		pc.run.Free()
		pc.run = nil
		if pc.c != nil {
			_ = pc.c.RequeueRefused()
			pc.c.SendPending()
		}
	}
	for _, r := range s.rows {
		if r.user != id || madeFor[r.start.Unix()] != id {
			fail("account %s holds the session of %v, made for %s", r.user, r.start, madeFor[r.start.Unix()])
		}
		inNew++
	}
	return made, waiting, inNew
}
