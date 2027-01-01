package api

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/testhome"
)

// signIn is a made-up sign-in server with a data server behind it. Like the
// real one it spends a refresh token when it renews a sign-in, and ends the
// sign-in when a spent one comes back.
type signIn struct {
	mu       sync.Mutex
	mode     string            // how renewing goes: ok, down, empty or a status
	wait     time.Duration     // how long renewing takes
	hold     chan struct{}     // renewing waits until this is closed
	asked    chan struct{}     // told when a renewal arrives, if set
	n        int               // numbers the tokens
	access   map[string]string // access token still good -> account
	refresh  map[string]string // refresh token not yet spent -> its sign-in
	accounts map[string]string // sign-in -> account
	ended    map[string]bool   // sign-ins a spent token came back to
	spent    map[string]string // spent refresh token -> its sign-in
	renewals int               // renewals asked for
	reused   int               // spent refresh tokens presented
	wrong    []string          // requests made with another account's sign-in
}

// newSignIn starts the server and points an empty home folder at it.
func newSignIn(t *testing.T) *signIn {
	t.Helper()
	s := &signIn{mode: "ok", access: map[string]string{}, refresh: map[string]string{},
		accounts: map[string]string{}, ended: map[string]bool{}, spent: map[string]string{}}
	srv := httptest.NewServer(s)
	t.Cleanup(srv.Close)
	testhome.New(t)
	t.Setenv(EnvSupabaseURL, srv.URL)
	t.Setenv(EnvSupabaseAnonKey, "test-key")
	return s
}

// tokens makes a new pair for a sign-in. Call it while holding mu.
func (s *signIn) tokens(id string) AuthToken {
	s.n++
	account := s.accounts[id]
	claims := fmt.Sprintf(`{"sub":%q,"n":%d}`, account, s.n)
	a := "x." + base64.RawURLEncoding.EncodeToString([]byte(claims)) + ".x"
	r := fmt.Sprintf("refresh-%d", s.n)
	s.access[a], s.refresh[r] = account, id
	return AuthToken{AccessToken: a, RefreshToken: r, Email: account + "@example.test"}
}

// login is a new sign-in as account, saved as `tpom login` saves it.
func (s *signIn) login(t *testing.T, account string) AuthToken {
	t.Helper()
	s.mu.Lock()
	id := fmt.Sprintf("sign-in-%d", s.n)
	s.accounts[id] = account
	tok := s.tokens(id)
	s.mu.Unlock()
	if err := SaveAuth(tok); err != nil {
		t.Fatal(err)
	}
	return tok
}

// expire makes every access token too old.
func (s *signIn) expire() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.access = map[string]string{}
}

func (s *signIn) set(mode string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.mode = mode
}

func (s *signIn) counts() (renewals, reused int, wrong []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.renewals, s.reused, s.wrong
}

func (s *signIn) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/auth/v1/token" {
		s.data(w, r)
		return
	}
	var body struct {
		RefreshToken string `json:"refresh_token"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	s.mu.Lock()
	s.renewals++
	wait, hold, asked := s.wait, s.hold, s.asked
	s.mu.Unlock()
	if asked != nil {
		asked <- struct{}{}
	}
	if hold != nil {
		<-hold
	}
	time.Sleep(wait)

	s.mu.Lock()
	defer s.mu.Unlock()
	switch s.mode {
	case "down":
		drop(w)
		return
	case "empty": // a page that is not the sign-in server answering
		w.Write([]byte(`{}`))
		return
	case "ok":
	default:
		var status int
		fmt.Sscan(s.mode, &status)
		w.WriteHeader(status)
		return
	}
	id, ok := s.refresh[body.RefreshToken]
	if !ok {
		if id, ok = s.spent[body.RefreshToken]; ok {
			s.reused++
			s.ended[id] = true
		}
		w.WriteHeader(400)
		return
	}
	if s.ended[id] {
		w.WriteHeader(400)
		return
	}
	delete(s.refresh, body.RefreshToken)
	s.spent[body.RefreshToken] = id
	tok := s.tokens(id)
	json.NewEncoder(w).Encode(map[string]string{"access_token": tok.AccessToken, "refresh_token": tok.RefreshToken})
}

func (s *signIn) data(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	account, ok := s.access[strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")]
	if !ok {
		w.WriteHeader(401)
		return
	}
	// A window of account N asks for the todos of the year 2000+N (see ask),
	// and names its account in what it posts.
	want := ""
	if day := strings.TrimPrefix(r.URL.Query().Get("effective_date"), "eq."); len(day) > 3 {
		want = "account-" + day[3:4]
	}
	if r.Method == "POST" {
		want = "account-1"
	}
	if want != "" && want != account {
		s.wrong = append(s.wrong, fmt.Sprintf("%s %s as %s", r.Method, r.URL.Path, account))
	}
	w.Write([]byte(`[]`))
}

// ask is one request by a window of account-n.
func ask(c *Client, n int) error {
	_, err := c.ListTodos(time.Date(2000+n, 1, 1, 0, 0, 0, 0, time.Local))
	return err
}

func openWindow(t *testing.T) *Client {
	t.Helper()
	c, err := NewClient()
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// authFile is auth.json as it is now, nil when there is none.
func authFile(t *testing.T) []byte {
	t.Helper()
	path, err := authFilePath()
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return data
}

const (
	sayExpired   = "session expired, please run: tpom login"
	saySignedOut = "You signed out in another window."
	sayNoNetwork = "no connection"
)

func says(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// together makes 20 requests at once and returns what each one said.
func together(c *Client) map[string]int {
	var wg sync.WaitGroup
	var mu sync.Mutex
	got := map[string]int{}
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			err := ask(c, 1)
			mu.Lock()
			defer mu.Unlock()
			got[says(err)]++
		}()
	}
	wg.Wait()
	return got
}

// B36: 20 requests at once with an old sign-in cause one renewal, also when it
// fails.
func TestB36ManyRequestsOneRenewal(t *testing.T) {
	for _, c := range []struct{ mode, want string }{{"ok", ""}, {"429", sayNoNetwork}} {
		t.Run(c.mode, func(t *testing.T) {
			s := newSignIn(t)
			s.login(t, "account-1")
			w := openWindow(t)
			before, _, _ := s.counts()
			s.expire()
			s.set(c.mode)
			s.wait = 300 * time.Millisecond
			got := together(w)
			renewals, reused, _ := s.counts()
			if got[c.want] != 20 || renewals-before != 1 || reused != 0 {
				t.Errorf("replies %v, %d renewals, %d spent tokens; want 20 %q, 1, 0", got, renewals-before, reused, c.want)
			}
		})
	}
}

// B36: three windows, one sign-in that keeps expiring: none is signed out.
func TestB36ThreeWindowsStaySignedIn(t *testing.T) {
	s := newSignIn(t)
	s.login(t, "account-1")
	windows := []*Client{openWindow(t), openWindow(t), openWindow(t)}
	before, _, _ := s.counts()
	for round := 0; round < 10; round++ {
		s.expire()
		for i := range windows {
			if err := ask(windows[(round+i)%3], 1); err != nil {
				t.Fatalf("round %d: %v", round, err)
			}
		}
	}
	// Two windows at the very same moment.
	s.wait = 100 * time.Millisecond
	s.expire()
	var wg sync.WaitGroup
	for _, w := range windows[:2] {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := ask(w, 1); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if renewals, reused, _ := s.counts(); renewals-before != 11 || reused != 0 {
		t.Errorf("%d renewals, %d spent tokens; want one for each expiry (11), 0", renewals-before, reused)
	}
}

// The sign-in another window saved can itself be old by now: it is renewed.
func TestB36SavedSignInOldToo(t *testing.T) {
	s := newSignIn(t)
	s.login(t, "account-1")
	a, b := openWindow(t), openWindow(t)
	s.expire()
	if err := ask(a, 1); err != nil {
		t.Fatal(err)
	}
	s.expire()
	before, _, _ := s.counts()
	if err := ask(b, 1); err != nil {
		t.Fatal(err)
	}
	if renewals, reused, _ := s.counts(); renewals-before != 1 || reused != 0 {
		t.Errorf("%d renewals, %d spent tokens; want 1, 0", renewals-before, reused)
	}
}

// B36: no network, 429 and 5xx keep everything, and it recovers by itself.
func TestB36NoConnectionKeepsTheSignIn(t *testing.T) {
	for _, mode := range []string{"down", "429", "500", "502", "503", "404", "empty"} {
		t.Run(mode, func(t *testing.T) {
			s := newSignIn(t)
			s.login(t, "account-1")
			s.set(mode)
			w := openWindow(t) // started while renewing fails
			s.expire()
			before := authFile(t)
			if got := says(ask(w, 1)); got != sayNoNetwork {
				t.Errorf("said %q, want %q", got, sayNoNetwork)
			}
			if !bytes.Equal(authFile(t), before) {
				t.Errorf("auth.json became %q", authFile(t))
			}
			s.set("ok")
			if err := ask(w, 1); err != nil {
				t.Errorf("after the connection came back: %v", err)
			}
		})
	}
}

// B36: only a refusal by the sign-in server says the session expired.
func TestB36RefusedSignInHasExpired(t *testing.T) {
	for _, mode := range []string{"400", "401", "403"} {
		t.Run(mode, func(t *testing.T) {
			s := newSignIn(t)
			s.login(t, "account-1")
			w := openWindow(t)
			s.expire()
			s.set(mode)
			before := authFile(t)
			if got := says(ask(w, 1)); got != sayExpired {
				t.Errorf("said %q, want %q", got, sayExpired)
			}
			if !bytes.Equal(authFile(t), before) {
				t.Errorf("auth.json became %q", authFile(t))
			}
		})
	}
}

// B36: after signing out, or in as someone else, in another window, this one
// writes nothing and sends nothing to the other account.
func TestB36SignedOutElsewhere(t *testing.T) {
	s := newSignIn(t)
	s.login(t, "account-1")
	w := openWindow(t)
	if err := w.KeepSessions([]NewSession{session(1, 60)}); err != nil {
		t.Fatal(err)
	}
	refused := func(when string) {
		t.Helper()
		s.expire()
		before := authFile(t)
		renewals, _, _ := s.counts()
		if got := says(ask(w, 1)); got != saySignedOut {
			t.Errorf("%s: said %q, want %q", when, got, saySignedOut)
		}
		if r := w.SendPending(); r.Sent != 0 || r.Left != 1 || len(r.Refused) != 0 {
			t.Errorf("%s: %+v, want the session kept", when, r)
		}
		if after, _, _ := s.counts(); after != renewals {
			t.Errorf("%s: %d renewals, want none", when, after-renewals)
		}
		if !bytes.Equal(authFile(t), before) {
			t.Errorf("%s: auth.json became %q", when, authFile(t))
		}
	}
	if err := Logout(); err != nil {
		t.Fatal(err)
	}
	refused("signed out")
	s.login(t, "account-2")
	s.expire()
	other := authFile(t)
	refused("signed in as someone else")
	if !bytes.Equal(authFile(t), other) {
		t.Errorf("auth.json became %q", authFile(t))
	}
	if _, _, wrong := s.counts(); wrong != nil {
		t.Errorf("requests under another account: %q", wrong)
	}
	// Back to the first account: the window goes on, and the session arrives.
	s.login(t, "account-1")
	s.expire()
	if r := w.SendPending(); r.Sent != 1 || r.Left != 0 {
		t.Errorf("signed in again: %+v", r)
	}
}

// Signing out or in waits for a renewal under way, so the renewal cannot bring
// the old sign-in back afterwards.
func TestB36SigningOutDuringARenewal(t *testing.T) {
	for _, then := range []string{"signed out", "account-2"} {
		t.Run(then, func(t *testing.T) {
			s := newSignIn(t)
			s.login(t, "account-1")
			w := openWindow(t)
			s.expire()
			s.hold, s.asked = make(chan struct{}), make(chan struct{}, 8)
			asked := make(chan error)
			go func() { asked <- ask(w, 1) }()
			<-s.asked
			changed := make(chan struct{})
			go func() {
				defer close(changed)
				if then == "signed out" {
					if err := Logout(); err != nil {
						t.Error(err)
					}
					return
				}
				s.login(t, then)
			}()
			select {
			case <-changed:
			case <-time.After(300 * time.Millisecond):
			}
			close(s.hold)
			<-asked
			<-changed
			got, err := LoadAuth()
			if then == "signed out" && authFile(t) != nil {
				t.Errorf("signed in again: %q", authFile(t))
			}
			if then != "signed out" && (err != nil || userIDFromJWT(got.AccessToken) != then) {
				t.Errorf("auth.json is for %q (%v), want %q", userIDFromJWT(got.AccessToken), err, then)
			}
		})
	}
}

// diskFull stops the data folder from taking new files, as a full disk does,
// until the returned func is called. auth.lock is there already and still works.
func diskFull(t *testing.T) (fine func()) {
	t.Helper()
	path, err := authFilePath()
	if err != nil {
		t.Fatal(err)
	}
	chmod := func(mode os.FileMode) {
		if err := os.Chmod(filepath.Dir(path), mode); err != nil {
			t.Fatal(err)
		}
	}
	chmod(0500)
	fine = func() { chmod(0700) }
	t.Cleanup(fine)
	return fine
}

// B36: a renewed sign-in that could not be written leaves auth.json behind the
// window. It renews its own, not the spent one in the file, also twice in a
// row, and the file is right again once the disk is.
func TestB36UnsavedRenewal(t *testing.T) {
	s := newSignIn(t)
	s.login(t, "account-1")
	w := openWindow(t)
	renew := func(when string, w *Client) {
		t.Helper()
		s.expire()
		if err := ask(w, 1); err != nil {
			t.Fatalf("%s: %v", when, err)
		}
	}
	fine := diskFull(t)
	renew("disk full", w)
	renew("still full", w)
	fine()
	renew("disk fine again", w)
	renew("a window opened afterwards", openWindow(t))
	renew("the first one after it", w)
	if _, reused, _ := s.counts(); reused != 0 {
		t.Errorf("%d spent tokens used", reused)
	}
}

// B36, generated: one window while the disk fills up and frees again, with
// random expiries, faults, sign-outs and requests at once. Always: no spent
// refresh token is presented and nobody is told their session expired.
func TestB36GeneratedUnsaved(t *testing.T) {
	const runs = 100
	seed := time.Now().UnixNano()
	t.Logf("seed %d, %d runs", seed, runs)
	for run := 0; run < runs; run++ {
		rng := rand.New(rand.NewSource(seed + int64(run)))
		t.Run(fmt.Sprint(run), func(t *testing.T) {
			s := newSignIn(t)
			s.login(t, "account-1")
			w := openWindow(t)
			fine := func() {}
			signedIn, mode := true, "ok"
			var steps []string
			for step := 0; step < 30; step++ {
				switch rng.Intn(8) {
				case 0, 1:
					s.expire()
					steps = append(steps, "expire")
				case 2:
					fine = diskFull(t)
					steps = append(steps, "disk full")
				case 3:
					fine()
					steps = append(steps, "disk fine")
				case 4:
					mode = []string{"ok", "ok", "down", "500"}[rng.Intn(4)]
					s.set(mode)
					steps = append(steps, mode)
				case 5: // signing out or in needs a disk that works
					fine()
					if signedIn = !signedIn; signedIn {
						s.login(t, "account-1")
					} else if err := Logout(); err != nil {
						t.Fatal(err)
					}
					steps = append(steps, fmt.Sprintf("disk fine, signed in: %v", signedIn))
				default:
					n := 1 + rng.Intn(4)
					errs := make([]error, n)
					var wg sync.WaitGroup
					for i := range errs {
						wg.Add(1)
						go func() {
							defer wg.Done()
							errs[i] = ask(w, 1)
						}()
					}
					wg.Wait()
					steps = append(steps, fmt.Sprintf("%d requests", n))
					for _, err := range errs {
						got := says(err)
						if got != "" && !(got == saySignedOut && !signedIn) && !(got == sayNoNetwork && mode != "ok") {
							t.Fatalf("after %v: a request said %q", steps, got)
						}
					}
				}
				if _, reused, _ := s.counts(); reused != 0 {
					t.Fatalf("after %v: %d spent tokens", steps, reused)
				}
			}
		})
		if t.Failed() {
			t.Fatalf("seed %d, run %d", seed, run)
		}
	}
}

// B36, generated: three windows, random expiries, faults, sign-outs and
// requests at once. Always: no spent refresh token is presented, a window
// writes and sends nothing under another account, nobody is told their session
// expired, and a failed renewal leaves auth.json as it was.
func TestB36Generated(t *testing.T) {
	const runs = 300
	seed := time.Now().UnixNano()
	t.Logf("seed %d, %d runs", seed, runs)
	for run := 0; run < runs; run++ {
		rng := rand.New(rand.NewSource(seed + int64(run)))
		t.Run(fmt.Sprint(run), func(t *testing.T) { randomRun(t, rng) })
		if t.Failed() {
			t.Fatalf("seed %d, run %d", seed, run)
		}
	}
}

func randomRun(t *testing.T, rng *rand.Rand) {
	s := newSignIn(t)
	s.login(t, "account-1")
	signedIn := 1 // the account in auth.json, 0 when signed out
	windows := []*Client{openWindow(t), openWindow(t), openWindow(t)}
	var steps []string
	mode := "ok"
	fail := func(format string, args ...interface{}) {
		t.Helper()
		t.Fatalf("after %v: "+format, append([]interface{}{steps}, args...)...)
	}
	for step := 0; step < 25; step++ {
		switch rng.Intn(8) {
		case 0, 1:
			s.expire()
			steps = append(steps, "expire")
		case 2:
			mode = []string{"ok", "ok", "ok", "down", "429", "500"}[rng.Intn(6)]
			s.set(mode)
			steps = append(steps, mode)
		case 3:
			if rng.Intn(2) == 0 {
				if err := Logout(); err != nil {
					fail("%v", err)
				}
				signedIn = 0
			} else {
				signedIn = 1 + rng.Intn(5)/4 // mostly the windows' own
				s.login(t, fmt.Sprintf("account-%d", signedIn))
			}
			steps = append(steps, fmt.Sprintf("signed in: %d", signedIn))
		default:
			before := authFile(t)
			n := 1 + rng.Intn(6)
			errs := make([]error, n)
			var wg sync.WaitGroup
			for i := range errs {
				w := windows[rng.Intn(len(windows))]
				wg.Add(1)
				go func() {
					defer wg.Done()
					errs[i] = ask(w, 1)
				}()
			}
			wg.Wait()
			steps = append(steps, fmt.Sprintf("%d requests", n))
			for _, err := range errs {
				switch got := says(err); {
				case got == "":
				case got == saySignedOut && signedIn != 1:
				case got == sayNoNetwork && mode != "ok" && signedIn == 1:
				default:
					fail("a request said %q (mode %s, signed in %d)", got, mode, signedIn)
				}
			}
			after := authFile(t)
			if (signedIn != 1 || mode != "ok") && !bytes.Equal(before, after) {
				fail("auth.json changed from %q to %q", before, after)
			}
			if signedIn != 0 {
				got, err := LoadAuth()
				if err != nil || userIDFromJWT(got.AccessToken) != fmt.Sprintf("account-%d", signedIn) || got.RefreshToken == "" {
					fail("auth.json %q (%v)", after, err)
				}
			} else if after != nil {
				fail("auth.json is back: %q", after)
			}
		}
		if _, reused, wrong := s.counts(); reused != 0 || wrong != nil {
			fail("%d spent tokens, %q", reused, wrong)
		}
	}
}

func TestHadAccount(t *testing.T) {
	testhome.New(t)
	if _, err := NewOfflineClient(); err != nil {
		t.Fatal(err)
	}
	if HadAccount() {
		t.Error("offline use is no account")
	}
	if err := SaveAuth(AuthToken{AccessToken: "t"}); err != nil {
		t.Fatal(err)
	}
	if err := Logout(); err != nil {
		t.Fatal(err)
	}
	if !HadAccount() {
		t.Error("signed out again")
	}

	dir, err := DataDir()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(dir, "auth.lock"), filepath.Join(dir, "auth.json")); err != nil {
		t.Fatal(err)
	}
	if !HadAccount() {
		t.Error("signed in before there were lock files")
	}
}
