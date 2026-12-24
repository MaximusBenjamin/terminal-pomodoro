package cmd

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/api"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/app"
)

// quitting is an account on a made-up server, and what tpom prints on the way
// out.
func quitting(t *testing.T, handler http.HandlerFunc) (*api.Client, *strings.Builder) {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv(api.EnvSupabaseURL, srv.URL)
	t.Setenv(api.EnvSupabaseAnonKey, "test-key")
	token := "x." + base64.RawURLEncoding.EncodeToString([]byte(`{"sub":"user-a"}`)) + ".x"
	if err := api.SaveAuth(api.AuthToken{AccessToken: token}); err != nil {
		t.Fatal(err)
	}
	c, err := api.NewClient()
	if err != nil {
		t.Fatal(err)
	}
	return c, &strings.Builder{}
}

func anHour() []api.NewSession {
	return []api.NewSession{{HabitID: 1, PlannedMinutes: 60, ActualSeconds: 4320, Start: time.Now().Add(-72 * time.Minute)}}
}

// B24: quitting says what it does, and whether the session is in the account.
func TestB24QuitSaysWhereTheSessionIs(t *testing.T) {
	for _, c := range []struct {
		status int
		body   string
		want   string
	}{
		{201, ``, "Saved your session (1.2h).\n"},
		{502, ``, "Your session (1.2h) is kept on this computer. It goes to your account when tpom next has internet.\n"},
		{400, `{"message":"test"}`, ", 1h 12m): test. It is kept on this computer and tried again at the next start.\n"},
	} {
		var mu sync.Mutex
		var cleared bool
		client, out := quitting(t, func(w http.ResponseWriter, r *http.Request) {
			if strings.HasSuffix(r.URL.Path, "live_state") {
				mu.Lock()
				cleared = true
				mu.Unlock()
				return
			}
			w.WriteHeader(c.status)
			w.Write([]byte(c.body))
		})
		finishRun(client, &app.Model{}, anHour(), true, out, out)
		mu.Lock()
		got := cleared
		mu.Unlock()
		if !strings.HasPrefix(out.String(), "Saving your session…\n") || !strings.HasSuffix(out.String(), c.want) || !got {
			t.Errorf("%d: cleared=%v, printed %q", c.status, got, out.String())
		}
	}
}

// B33: a run split in two is only said to be saved when both sessions are.
func TestB33QuitWithOnePartStillWaiting(t *testing.T) {
	client, out := quitting(t, func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if strings.Contains(string(body), `"habit_id":2`) {
			w.WriteHeader(502)
		} else if r.Method == "POST" {
			w.WriteHeader(201)
		} else {
			w.Write([]byte("[]"))
		}
	})
	two := append(anHour(), api.NewSession{HabitID: 2, ActualSeconds: 600, Start: time.Now().Add(-10 * time.Minute)})
	finishRun(client, &app.Model{}, two, false, out, out)
	want := "Saving your session…\nYour session (1.4h) is kept on this computer. It goes to your account when tpom next has internet.\n"
	if out.String() != want {
		t.Errorf("printed %q", out.String())
	}
}

// B24: a server that never answers holds quitting back for at most 5 seconds,
// and the session is on disk before anything is sent.
func TestB24QuitWaitsAtMostFiveSeconds(t *testing.T) {
	release := make(chan struct{})
	var pending string
	first := make(chan []byte, 1) // the pending file at the first request
	client, out := quitting(t, func(w http.ResponseWriter, r *http.Request) {
		data, _ := os.ReadFile(pending)
		select {
		case first <- data:
		default:
		}
		<-release
	})
	t.Cleanup(func() { close(release) }) // runs before the server closes
	dir, err := api.DataDir()
	if err != nil {
		t.Fatal(err)
	}
	pending = filepath.Join(dir, "pending_sessions_user-a.json")
	began := time.Now()
	finishRun(client, &app.Model{}, anHour(), true, out, out)
	if took := time.Since(began); took > 6*time.Second {
		t.Errorf("quitting took %v", took)
	}
	var atFirstRequest []byte
	select {
	case atFirstRequest = <-first:
	default:
	}
	var rows []map[string]interface{}
	if err := json.Unmarshal(atFirstRequest, &rows); err != nil || len(rows) != 1 {
		t.Errorf("at the first request the pending file held %q", atFirstRequest)
	}
	if !strings.Contains(out.String(), "is kept on this computer") {
		t.Errorf("printed %q", out.String())
	}
}

// B42c: signed in with a damaged offline.json, tpom says so and leaves it.
func TestB42DamagedOfflineFileWhileSignedIn(t *testing.T) {
	client, _ := quitting(t, func(w http.ResponseWriter, r *http.Request) {})
	dir, err := api.DataDir()
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "offline.json")
	if err := os.WriteFile(path, []byte(`{"habits":[`), 0600); err != nil {
		t.Fatal(err)
	}
	_, err = moveOfflineData(client)
	text, ok := offlineUnread(err)
	if !ok || text != "Your offline hours could not be read: "+path+". The file was not changed." {
		t.Errorf("%v %q (from %v)", ok, text, err)
	}
	if got, _ := os.ReadFile(path); string(got) != `{"habits":[` {
		t.Errorf("the file became %q", got)
	}
	if _, ok := offlineUnread(errors.New("no network")); ok {
		t.Error("another error is called a damaged file")
	}
}
