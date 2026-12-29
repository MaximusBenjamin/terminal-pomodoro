package app

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/api"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/common"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/testhome"
)

// The Board says "Only you see this row" as Settings has it: not before the
// server has answered, not while a change is under way, and again when the
// change is refused.
func TestBoardFollowsThePublicBoardSwitch(t *testing.T) {
	var listed, refuse atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/rest/v1/user_settings" && r.Method == "GET":
			fmt.Fprintf(w, `{"display_name":"Ann","timezone":"UTC","daily_goal_minutes":240,"setup_done":true,"listed":%v}`, listed.Load())
		case r.URL.Path == "/rest/v1/user_settings":
			if refuse.Load() {
				w.WriteHeader(503)
				return
			}
			var row struct{ Listed *bool }
			_ = json.NewDecoder(r.Body).Decode(&row)
			if row.Listed != nil {
				listed.Store(*row.Listed)
			}
		case r.URL.Path == "/rest/v1/rpc/board_page":
			w.Write([]byte(`{"listed":1,"people":1,"rows":[{"user_id":"u1","display_name":"Ann","is_me":true,"minutes":60,"rank":1,"position":1}]}`))
		default:
			w.Write([]byte(`[]`))
		}
	}))
	t.Cleanup(srv.Close)
	testhome.New(t)
	t.Setenv(api.EnvSupabaseURL, srv.URL)
	t.Setenv(api.EnvSupabaseAnonKey, "made-up-key")

	token := "x." + base64.RawURLEncoding.EncodeToString([]byte(`{"sub":"user-a"}`)) + ".x"
	if err := api.SaveAuth(api.AuthToken{AccessToken: token, Email: "a@example.com"}); err != nil {
		t.Fatal(err)
	}
	c, err := api.NewClient()
	if err != nil {
		t.Fatal(err)
	}
	var m tea.Model = sized(New(c), 80, 24)
	var run func(cmd tea.Cmd)
	run = func(cmd tea.Cmd) {
		if cmd == nil {
			return
		}
		got := make(chan tea.Msg, 1)
		go func() { got <- cmd() }()
		select {
		case msg := <-got:
			if batch, ok := msg.(tea.BatchMsg); ok {
				for _, c := range batch {
					run(c)
				}
			} else if msg != nil {
				var next tea.Cmd
				m, next = m.Update(msg)
				run(next)
			}
		case <-time.After(300 * time.Millisecond): // a timer: not waited for
		}
	}
	on := func(tab common.Tab) string {
		am := m.(Model)
		am.setTab(tab)
		return ansi.Strip(am.View())
	}
	says := func() bool { return strings.Contains(on(common.BoardTab), "Only you see this row") }
	pressV := func() tea.Cmd {
		am := m.(Model)
		am.setTab(common.SettingsTab)
		next, cmd := send(am, "v")
		m = next
		return cmd
	}

	am := m.(Model)
	run(am.board.Refresh())
	if says() {
		t.Fatalf("says it before the settings are read:\n%s", on(common.BoardTab))
	}
	am = m.(Model)
	run(am.settings.Init())
	if !says() {
		t.Fatalf("hidden, and the board does not say so:\n%s", on(common.BoardTab))
	}
	cmd := pressV() // on: not said from the press on
	if says() {
		t.Errorf("says it while the change is under way:\n%s", on(common.BoardTab))
	}
	run(cmd)
	if !listed.Load() || says() {
		t.Errorf("listed %v:\n%s", listed.Load(), on(common.BoardTab))
	}
	refuse.Store(true)
	run(pressV()) // off, refused
	if !listed.Load() || says() {
		t.Errorf("refused: listed %v:\n%s", listed.Load(), on(common.BoardTab))
	}
	refuse.Store(false)
	cmd = pressV() // off: not said before the server has it
	if says() {
		t.Errorf("says it while you are still on the board:\n%s", on(common.BoardTab))
	}
	run(cmd)
	if listed.Load() || !says() {
		t.Errorf("off: listed %v:\n%s", listed.Load(), on(common.BoardTab))
	}
}
