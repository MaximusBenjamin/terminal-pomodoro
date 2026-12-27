package api

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/testhome"
)

// A change that matches no row says the row is gone, and a lost reply does not.
func TestChangeOfWhatIsGone(t *testing.T) {
	reply := `[]`
	var rules, prefer []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rules = append(rules, r.Header.Get("X-Tpom-Rules"))
		prefer = append(prefer, r.Header.Get("Prefer"))
		if reply == "" {
			panic(http.ErrAbortHandler)
		}
		w.Write([]byte(reply))
	}))
	defer srv.Close()
	c := windowClient(srv.URL)
	changes := map[string]func() error{
		"session": func() error { return c.UpdateSession(1, 1, time.Now().Add(-time.Hour), 60, 0) },
		"toggle":  func() error { return c.ToggleTodo(1, true) },
		"edit":    func() error { return c.EditTodo(1, "read") },
	}
	for name, change := range changes {
		reply = `[]`
		if err := change(); !errors.Is(err, ErrGone) {
			t.Errorf("%s of a row that is gone: %v", name, err)
		}
		reply = `[{"id":1}]`
		if err := change(); err != nil {
			t.Errorf("%s: %v", name, err)
		}
		reply = ""
		if err := change(); err == nil || errors.Is(err, ErrGone) {
			t.Errorf("%s with the reply lost: %v", name, err)
		}
	}

	rules, prefer, reply = nil, nil, `[{"id":1}]`
	if err := changes["session"](); err != nil {
		t.Fatal(err)
	}
	// The next request with the rules' header asks for nothing back.
	if _, err := c.doRequest("GET", "/next", nil, rulesHeader); err != nil {
		t.Fatal(err)
	}
	if rules[0] != "1" || prefer[0] != "return=representation" || rules[1] != "1" || prefer[1] != "" {
		t.Errorf("X-Tpom-Rules %q, Prefer %q", rules, prefer)
	}
}

func TestOfflineChangeOfWhatIsGone(t *testing.T) {
	testhome.New(t)
	c, err := NewOfflineClient()
	if err != nil {
		t.Fatal(err)
	}
	id, err := c.AddHabit("maths", "#ff9e64")
	if err != nil {
		t.Fatal(err)
	}
	for name, err := range map[string]error{
		"session": c.UpdateSession(99, id, time.Now().Add(-time.Hour), 60, 0),
		"toggle":  c.ToggleTodo(99, true),
		"edit":    c.EditTodo(99, "read"),
	} {
		if !errors.Is(err, ErrGone) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if err := errors.Join(c.DeleteSession(99), c.DeleteTodo(99)); err != nil {
		t.Errorf("deleting what is gone: %v", err)
	}
}
