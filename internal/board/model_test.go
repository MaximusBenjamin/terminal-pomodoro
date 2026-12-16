package board

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/api"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/common"
	tea "github.com/charmbracelet/bubbletea"
)

type fakeClient struct {
	members []api.BoardMember
	err     error
	offline bool
	reads   int
}

func (f *fakeClient) Offline() bool { return f.offline }
func (f *fakeClient) Board() ([]api.BoardMember, error) {
	f.reads++
	return f.members, f.err
}

func key(s string) tea.KeyMsg {
	switch s {
	case "right":
		return tea.KeyMsg{Type: tea.KeyRight}
	}
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)}
}

// loaded returns the board after its first read.
func loaded(f *fakeClient) Model {
	m := New(f)
	m.width, m.height = 100, 30
	m.now = func() time.Time { return now }
	m, _ = m.Update(m.load()())
	return m
}

func everyone() *fakeClient {
	return &fakeClient{members: []api.BoardMember{
		{DisplayName: "Alex", IsMe: true, TodayKey: "2026-12-16", Days: map[string]float64{"2026-12-16": 2}},
		{DisplayName: "Mei", TodayKey: "2026-12-16", Days: map[string]float64{"2026-12-15": 3},
			StudyingSince: tp(now.Add(-80 * time.Minute))},
	}}
}

func TestBoardShowsEveryoneRankedAndWhoIsStudying(t *testing.T) {
	m := loaded(everyone())
	v := m.View()
	for _, s := range []string{"Everyone", "2 people", "Mei", "Alex (you)", "studying 1h 20m",
		"Everyone with an account sees your hours per day, whether you met your daily goal"} {
		if !strings.Contains(v, s) {
			t.Errorf("board lacks %q:\n%s", s, v)
		}
	}
	// This week: Mei (3h and 1h20m running) ranks above Alex (2h); today
	// it is the other way.
	if strings.Index(v, "Mei") > strings.Index(v, "Alex (you)") {
		t.Errorf("week: Mei should rank first:\n%s", v)
	}
	m, _ = m.Update(key("right"))
	if v := m.View(); strings.Index(v, "Alex (you)") > strings.Index(v, "Mei") {
		t.Errorf("today: Alex should rank first:\n%s", v)
	}
}

func TestAloneSaysFriendsAppearLater(t *testing.T) {
	f := everyone()
	f.members = f.members[:1]
	if v := loaded(f).View(); !strings.Contains(v, "Nobody else yet") {
		t.Errorf("alone:\n%s", v)
	}
}

func TestLoadErrorKeepsTheLastBoard(t *testing.T) {
	f := everyone()
	m := loaded(f)
	f.err = errors.New("offline")
	m, _ = m.Update(m.load()())
	v := m.View()
	if !strings.Contains(v, "Mei") || !strings.Contains(v, "Could not refresh: offline") {
		t.Errorf("want the last board and the error:\n%s", v)
	}
}

func TestFirstLoadErrorOffersRetry(t *testing.T) {
	m := loaded(&fakeClient{err: errors.New("boom")})
	if v := m.View(); !strings.Contains(v, "Could not load the board: boom") || !strings.Contains(v, "try again") {
		t.Errorf("first load failed:\n%s", v)
	}
}

func TestPollsOnlyWhileShowing(t *testing.T) {
	f := everyone()
	m := loaded(f)
	if _, cmd := m.Update(pollMsg{}); cmd == nil {
		t.Fatal("the poll must re-arm")
	}
	reads := f.reads
	m.SetActive(true)
	_, cmd := m.Update(pollMsg{})
	for _, msg := range cmd().(tea.BatchMsg) {
		if msg != nil {
			done := make(chan tea.Msg, 1)
			go func() { done <- msg() }()
			select {
			case <-done:
			case <-time.After(50 * time.Millisecond):
			}
		}
	}
	if f.reads != reads+1 {
		t.Errorf("reads %d, want %d", f.reads, reads+1)
	}
}

func TestNoticeFades(t *testing.T) {
	m := loaded(everyone())
	m.SetNotice("hello")
	m.now = func() time.Time { return now.Add(noticeFor + time.Second) }
	m, _ = m.Update(clockMsg{})
	if m.notice != "" {
		t.Errorf("notice still shown: %q", m.notice)
	}
}

func TestOfflineOffersSignIn(t *testing.T) {
	m := New(&fakeClient{offline: true})
	m.width, m.height = 80, 24
	if !strings.Contains(m.View(), "sign in or create an account") {
		t.Fatalf("offline board:\n%s", m.View())
	}
	_, cmd := m.Update(key("s"))
	if cmd == nil {
		t.Fatal("s should ask to sign in")
	}
	if _, ok := cmd().(common.SignInRequestMsg); !ok {
		t.Error("s should send SignInRequestMsg")
	}
}
