package app

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/common"
)

// How the server answers a read or a write of the public board.
const (
	atOnce  = iota
	delayed // answers when let go
	failed  // the same, with an error; a write is not stored
	lost    // the same, then drops the connection; a write is stored
	never   // no answer: the program gives up after 15 seconds
)

type slowServer struct {
	mu          sync.Mutex
	listed      bool
	read, write int
	letGo       chan struct{}
}

func (s *slowServer) set(listed bool, read, write int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.listed, s.read, s.write = listed, read, write
}

func (s *slowServer) is() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.listed
}

func (s *slowServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	switch r.URL.Path {
	case "/rest/v1/rpc/board_page":
		w.Write([]byte(`{"listed":2,"people":1,"rows":[{"user_id":"u2","display_name":"Bob","minutes":60,"rank":1,"position":1},{"user_id":"u1","display_name":"Ann","is_me":true,"minutes":0,"position":2}]}`))
		return
	case "/rest/v1/user_settings":
	default:
		w.Write([]byte(`[]`))
		return
	}
	s.mu.Lock()
	how := s.read
	if r.Method != "GET" {
		how = s.write
	}
	s.mu.Unlock()
	switch how {
	case never:
		<-r.Context().Done()
		return
	case delayed, failed, lost:
		<-s.letGo
	}
	if how == failed {
		w.WriteHeader(500)
		return
	}
	s.mu.Lock()
	if r.Method != "GET" {
		s.listed = strings.Contains(string(body), `"listed":true`)
	}
	listed := s.listed
	s.mu.Unlock()
	if how == lost {
		panic(http.ErrAbortHandler)
	}
	if r.Method == "GET" {
		fmt.Fprintf(w, `{"display_name":"Ann","timezone":"UTC","daily_goal_minutes":240,"setup_done":true,"listed":%v}`, listed)
	}
}

// inFlight starts cmd; its answer is taken from the channel.
func inFlight(cmd tea.Cmd) chan tea.Msg {
	got := make(chan tea.Msg, 1)
	go func() { got <- cmd() }()
	return got
}

// signedInOn is the app at 80 by 24 on a slow server, with the board and the
// settings read.
func signedInOn(t *testing.T, listed bool) (*tea.Model, *slowServer) {
	t.Helper()
	s := &slowServer{listed: listed, letGo: make(chan struct{})}
	m := new(tea.Model)
	run := appOn(t, m, s.ServeHTTP)
	am := (*m).(Model)
	run(am.board.Refresh())
	am = (*m).(Model)
	run(am.settings.Init())
	return m, s
}

func viewOf(m tea.Model, tab common.Tab) string {
	am := m.(Model)
	am.setTab(tab) // a look, without reading again
	return ansi.Strip(am.View())
}

// Every text either screen has about who sees you.
var aboutYou = []string{
	"board: yes.", "board: no.", "Only you see your hours", "board: saving…", "board: checking…", "board: could not check.",
	"finish a timer & join", "Only you see this row", "checking who sees you", "who sees you: unknown",
}

// wantScreens checks which of those the two screens have: these and no other.
func wantScreens(t *testing.T, m tea.Model, when string, want ...string) {
	t.Helper()
	views := viewOf(m, common.SettingsTab) + viewOf(m, common.BoardTab)
	for _, text := range aboutYou {
		expected := false
		for _, w := range want {
			expected = expected || w == text
		}
		if strings.Contains(views, text) != expected {
			t.Errorf("%s: %q shown %v, want %v:\n%s", when, text, !expected, expected, views)
		}
	}
}

var (
	saysListed    = []string{"board: yes.", "finish a timer & join"}
	saysHidden    = []string{"board: no.", "Only you see your hours", "Only you see this row"}
	saysSaving    = []string{"board: saving…", "checking who sees you"}
	saysChecking  = []string{"board: checking…", "checking who sees you"}
	saysUnchecked = []string{"board: could not check.", "who sees you: unknown"}
)

func says(listed bool) []string {
	if listed {
		return saysListed
	}
	return saysHidden
}

// From the key v until the server has answered, neither "yes" nor "no" is
// claimed, in either direction; nor after a change without a good answer until
// it has been read back.
func TestPublicBoardSwitchClaimsNothingUnanswered(t *testing.T) {
	for _, c := range []struct {
		name        string
		write, read int
	}{
		{"delayed", delayed, atOnce},
		{"failed", failed, delayed},
		{"failed, read fails", failed, failed},
		{"reply lost", lost, delayed},
		{"reply lost, read fails", lost, failed},
		{"never answered", never, never},
	} {
		for _, was := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s, was listed %v", c.name, was), func(t *testing.T) {
				m, s := signedInOn(t, was)
				wantScreens(t, *m, "before", says(was)...)
				s.set(was, c.read, c.write)

				am := (*m).(Model)
				am.setTab(common.SettingsTab)
				next, cmd := send(am, "v")
				*m = next
				write := inFlight(cmd)
				wantScreens(t, *m, "sent", saysSaving...)
				// Nothing more is sent, and the questions do not open on the
				// choice from before.
				for _, key := range []string{"v", "p"} {
					if _, cmd := send((*m).(Model), key); cmd != nil {
						t.Errorf("%s does something while saving", key)
					}
				}
				if c.write != never {
					s.letGo <- struct{}{}
				}
				next, cmd = (*m).Update(<-write)
				*m = next

				if c.write == delayed {
					wantScreens(t, *m, "answered", says(!was)...)
					return
				}
				read := inFlight(cmd)
				wantScreens(t, *m, "no good answer", saysChecking...)
				if c.read != never {
					s.letGo <- struct{}{}
				}
				next, _ = (*m).Update(<-read)
				*m = next

				if c.read != delayed {
					wantScreens(t, *m, "not read back", saysUnchecked...)
					// What is safe to ask for stays possible.
					if view := viewOf(*m, common.SettingsTab); strings.Contains(view, "[v] hide") != was {
						t.Errorf("was listed %v:\n%s", was, view)
					}
					// The next read that works says what the server has.
					has := s.is()
					s.set(has, atOnce, atOnce)
					next, _ = (*m).Update((*m).(Model).settings.ReadProfile())
					*m = next
				}
				wantScreens(t, *m, "read back", says(s.is())...)
				if view := viewOf(*m, common.SettingsTab); strings.Contains(view, "Not saved") != (s.is() == was) {
					t.Errorf("server listed %v, was %v:\n%s", s.is(), was, view)
				}
			})
		}
	}
}

// While the choice is read again, and when that fails, the Board keeps its
// table and selected row, and a hidden person is never told how to join.
func TestBoardNoteWhileTheChoiceIsReadAgain(t *testing.T) {
	sameNote := strings.NewReplacer("finish a timer & join", "NOTE", "Only you see this row", "NOTE",
		"checking who sees you", "NOTE", "who sees you: unknown", "NOTE")
	for name, read := range map[string]int{"delayed": delayed, "failed": failed, "never answered": never} {
		for _, listed := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, listed %v", name, listed), func(t *testing.T) {
				m, s := signedInOn(t, listed)
				am := (*m).(Model)
				am.setTab(common.BoardTab)
				*m = am
				table := sameNote.Replace(viewOf(*m, common.BoardTab))
				same := func(when string) {
					t.Helper()
					if got := sameNote.Replace(viewOf(*m, common.BoardTab)); got != table {
						t.Errorf("%s: the board changed:\n%s\nwas:\n%s", when, got, table)
					}
				}
				s.set(listed, read, atOnce)
				next, cmd := send((*m).(Model), "r")
				*m = next
				var profile chan tea.Msg
				for i, c := range cmd().(tea.BatchMsg) {
					if i == 1 { // the board itself, then the profile
						profile = inFlight(c)
					} else {
						next, _ = (*m).Update(c())
						*m = next
					}
				}
				if listed {
					wantScreens(t, *m, "reading", "board: yes.", "checking who sees you")
				} else {
					wantScreens(t, *m, "reading", saysChecking...)
				}
				same("reading")
				if read != never {
					s.letGo <- struct{}{}
				}
				next, _ = (*m).Update(<-profile)
				*m = next
				same("answered")
				switch {
				case read == delayed:
					wantScreens(t, *m, "answered", says(listed)...)
				case listed:
					// Settings keeps the "yes" it last read, which errs on the
					// careful side.
					wantScreens(t, *m, "read failed", "board: yes.", "who sees you: unknown")
				default:
					wantScreens(t, *m, "read failed", saysUnchecked...)
				}
			})
		}
	}
}
