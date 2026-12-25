package api

import (
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/common"
)

// B37/B38: the subjects and "setup is done" are remembered from each good read,
// opening asks the server nothing, and a damaged file counts as empty.
func TestB37SubjectsAndSetupAreRemembered(t *testing.T) {
	var requests atomic.Int32
	var fail atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		switch {
		case fail.Load():
			w.WriteHeader(500)
		case r.URL.Path == "/rest/v1/habits":
			w.Write([]byte(`[{"id":1,"name":"Maths","color":"#ff0000","counts_for_streak":true}]`))
		default:
			w.Write([]byte(`{"setup_done":true}`))
		}
	}))
	t.Cleanup(srv.Close)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv(EnvSupabaseURL, srv.URL)
	t.Setenv(EnvSupabaseAnonKey, "test-key")
	token := "x." + base64.RawURLEncoding.EncodeToString([]byte(`{"sub":"user-a"}`)) + ".x"
	if err := SaveAuth(AuthToken{AccessToken: token, RefreshToken: "r1"}); err != nil {
		t.Fatal(err)
	}
	c, err := NewClient()
	if err != nil {
		t.Fatal(err)
	}
	if habits := c.CachedHabits(); habits != nil || c.SetupDone() || requests.Load() != 0 {
		t.Fatalf("a new home: %v, setup %v, %d requests", habits, c.SetupDone(), requests.Load())
	}
	if _, err := c.ListHabits(); err != nil {
		t.Fatal(err)
	}
	if _, err := c.GetProfile(); err != nil {
		t.Fatal(err)
	}
	fail.Store(true) // a failed read changes nothing
	_, _ = c.ListHabits()
	_, _ = c.GetProfile()

	want := common.Habit{ID: 1, Name: "Maths", Color: "#ff0000", CountsForStreak: true}
	if got := c.CachedHabits(); len(got) != 1 || got[0] != want || !c.SetupDone() {
		t.Errorf("remembered %+v, setup %v", got, c.SetupDone())
	}
	dir, err := DataDir()
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "cache_user-a.json")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"version":1,"habits":[{"id":1,"name":"Maths","color":"#ff0000","archived":false,"counts_for_streak":true}],"setup_done":true}`; string(data) != want {
		t.Errorf("the file is %s", data)
	}
	for _, damaged := range []string{`{"version":1,"habits":[`, `{"version":2,"setup_done":true}`} {
		if err := os.WriteFile(path, []byte(damaged), 0600); err != nil {
			t.Fatal(err)
		}
		if c.CachedHabits() != nil || c.SetupDone() {
			t.Errorf("%s does not count as empty", damaged)
		}
	}
}

// B37: no reply is "no connection"; a reply is named.
func TestB37LoadProblem(t *testing.T) {
	for _, c := range []struct {
		err  error
		want string
	}{
		{nil, ""},
		{errNoConnection, common.NoConnection},
		{errSessionExpired, "Could not load: session expired, please run: tpom login"},
		{&APIError{Status: 400, Body: `{"message":"boom"}`}, "Could not load: boom"},
		{&APIError{Status: 502, Body: "<html>\n<body>Bad gateway</body>"}, "Could not load: server error 502"},
	} {
		if got := LoadProblem(c.err); got != c.want {
			t.Errorf("%v: %q, want %q", c.err, got, c.want)
		}
	}
}

// B37: the subjects and the settings arrive side by side: remembering one does
// not undo the other.
func TestB37RememberedSideBySide(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	c := NewClientWithToken("x." + base64.RawURLEncoding.EncodeToString([]byte(`{"sub":"user-a"}`)) + ".x")
	for i := 1; i <= 200; i++ {
		var wg sync.WaitGroup
		wg.Add(2)
		go func() {
			defer wg.Done()
			c.remember(func(r *remembered) { r.Habits = make([]apiHabit, i) })
		}()
		go func() {
			defer wg.Done()
			c.remember(func(r *remembered) { r.SetupDone = i%2 == 0 })
		}()
		wg.Wait()
		if len(c.CachedHabits()) != i || c.SetupDone() != (i%2 == 0) {
			t.Fatalf("round %d: %d subjects, setup %v", i, len(c.CachedHabits()), c.SetupDone())
		}
	}
}
