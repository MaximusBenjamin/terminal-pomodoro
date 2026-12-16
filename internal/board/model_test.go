package board

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/api"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/common"
	tea "github.com/charmbracelet/bubbletea"
)

type fakeClient struct {
	members  []api.BoardMember
	profiles map[string]api.UserProfile
	err      error
	offline  bool
	reads    int
	opened   []string
}

func (f *fakeClient) Offline() bool { return f.offline }
func (f *fakeClient) Board() ([]api.BoardMember, error) {
	f.reads++
	return f.members, f.err
}
func (f *fakeClient) UserProfile(id string) (api.UserProfile, error) {
	f.opened = append(f.opened, id)
	p, ok := f.profiles[id]
	if !ok {
		return api.UserProfile{}, api.ErrNoProfile
	}
	return p, nil
}

func key(s string) tea.KeyMsg {
	switch s {
	case "right":
		return tea.KeyMsg{Type: tea.KeyRight}
	case "left":
		return tea.KeyMsg{Type: tea.KeyLeft}
	case "up":
		return tea.KeyMsg{Type: tea.KeyUp}
	case "down":
		return tea.KeyMsg{Type: tea.KeyDown}
	case "enter":
		return tea.KeyMsg{Type: tea.KeyEnter}
	case "esc":
		return tea.KeyMsg{Type: tea.KeyEsc}
	}
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)}
}

// run runs a command and feeds what it sends back into the model, one
// level of batches deep, skipping timers.
func run(m Model, cmd tea.Cmd) Model {
	if cmd == nil {
		return m
	}
	msg := runQuick(cmd)
	if batch, ok := msg.(tea.BatchMsg); ok {
		for _, c := range batch {
			if c != nil {
				if mm := runQuick(c); mm != nil {
					m, _ = m.Update(mm)
				}
			}
		}
		return m
	}
	if msg != nil {
		m, _ = m.Update(msg)
	}
	return m
}

func runQuick(cmd tea.Cmd) tea.Msg {
	done := make(chan tea.Msg, 1)
	go func() { done <- cmd() }()
	select {
	case msg := <-done:
		return msg
	case <-time.After(50 * time.Millisecond):
		return nil
	}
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
	alex := member("Alex", "2026-12-16", map[string]float64{"2026-12-16": 2})
	alex.IsMe = true
	alex.TotalHours = 300
	mei := member("Mei", "2026-12-16", map[string]float64{"2026-12-15": 3})
	mei.TotalHours = 40
	mei.StudyingSince = tp(now.Add(-80 * time.Minute))
	return &fakeClient{
		members: []api.BoardMember{alex, mei},
		profiles: map[string]api.UserProfile{
			"id-Mei": {UserID: "id-Mei", DisplayName: "Mei", TodayKey: "2026-12-16", TotalHours: 40,
				CurrentStreak: 4, Subjects: []api.ProfileSubject{{Name: "algorithms", Hours: 30, MonthHours: 9}}},
			"id-Alex": {UserID: "id-Alex", DisplayName: "Alex", IsMe: true, TodayKey: "2026-12-16", TotalHours: 300},
		},
	}
}

func TestBoardShowsTwoLeaderboardsAndWhoIsStudying(t *testing.T) {
	m := loaded(everyone())
	v := m.View()
	for _, s := range []string{"Everyone", "2 people", "This week", "All time", "Mei", "Alex (you)",
		"studying now", "Mei 1h 20m", "enter profile"} {
		if !strings.Contains(v, s) {
			t.Errorf("board lacks %q:\n%s", s, v)
		}
	}
	// No goals, streak columns or explanations on the board.
	for _, s := range []string{"goal", "Streak", "Everyone with an account sees", "Nobody else yet", "M T W T F S S"} {
		if strings.Contains(v, s) {
			t.Errorf("board still shows %q:\n%s", s, v)
		}
	}
}

func TestNarrowBoardSwitchesBetweenLeaderboards(t *testing.T) {
	m := loaded(everyone())
	m.width = 42
	v := m.View()
	if !strings.Contains(v, "▾ This week") || strings.Count(v, "hours") != 1 {
		t.Fatalf("narrow: want one leaderboard, this week:\n%s", v)
	}
	// This week: Mei (3h and 1h20m running) ranks above Alex (2h).
	if strings.Index(v, "Mei") > strings.Index(v, "Alex") {
		t.Errorf("week: Mei should rank first:\n%s", v)
	}
	m, _ = m.Update(key("right"))
	v = m.View()
	if !strings.Contains(v, "▾ All time") || strings.Index(v, "Alex") > strings.Index(v, "Mei") {
		t.Errorf("all time: Alex (300h) should rank first:\n%s", v)
	}
}

func TestSelectionStartsOnYouAndOpensProfiles(t *testing.T) {
	f := everyone()
	m := loaded(f)
	if m.selected != "id-Alex" {
		t.Fatalf("selected %q, want you", m.selected)
	}
	m, _ = m.Update(key("up")) // this week: Mei is above you
	if m.selected != "id-Mei" {
		t.Fatalf("after up: selected %q, want Mei", m.selected)
	}
	// Resting on a row reads its profile for the preview line.
	m, cmd := m.Update(hoverMsg{seq: m.hoverSeq})
	m = run(m, cmd)
	if c := m.profiles["id-Mei"]; c == nil || !c.ok {
		t.Fatal("hovering did not read the profile")
	}
	v := m.View()
	for _, s := range []string{"▸ Mei", "Lv 4", "4d streak", "mostly algorithms"} {
		if !strings.Contains(v, s) {
			t.Errorf("preview lacks %q:\n%s", s, v)
		}
	}
	m, cmd = m.Update(key("enter"))
	m = run(m, cmd)
	if !m.ProfileOpen() {
		t.Fatal("enter did not open the profile")
	}
	v = m.View()
	for _, s := range []string{"Mei", "Lv 4", "algorithms", "This week", "Activity", "esc back"} {
		if !strings.Contains(v, s) {
			t.Errorf("profile lacks %q:\n%s", s, v)
		}
	}
	if strings.Contains(strings.ToLower(v), "goal") {
		t.Errorf("profile mentions a goal:\n%s", v)
	}
	// Next person, then p for yourself, then esc back to the board.
	m, cmd = m.Update(key("right"))
	m = run(m, cmd)
	if m.selected != "id-Alex" || !strings.Contains(m.View(), "Alex (you)") {
		t.Errorf("right: selected %q, want Alex:\n%s", m.selected, m.View())
	}
	m, _ = m.Update(key("esc"))
	if m.ProfileOpen() || !strings.Contains(m.View(), "All time") {
		t.Errorf("esc did not return to the board:\n%s", m.View())
	}
	m, cmd = m.Update(key("p"))
	m = run(m, cmd)
	if !m.ProfileOpen() || m.selected != "id-Alex" {
		t.Errorf("p should open your own profile")
	}
}

func TestProfileThatFailsToLoadOffersRetry(t *testing.T) {
	f := everyone()
	delete(f.profiles, "id-Mei")
	m := loaded(f)
	m, _ = m.Update(key("up"))
	m, cmd := m.Update(key("enter"))
	m = run(m, cmd)
	if v := m.View(); !strings.Contains(v, "Could not load this profile") || !strings.Contains(v, "try again") {
		t.Errorf("failed profile:\n%s", v)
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

func TestBoardsKeepTheirPlacesAndLeavingClosesTheProfile(t *testing.T) {
	m := loaded(everyone())
	v := m.View()
	if strings.Index(v, "This week") > strings.Index(v, "All time") {
		t.Fatalf("this week should be left:\n%s", v)
	}
	m, _ = m.Update(key("right"))
	v = m.View()
	if strings.Index(v, "This week") > strings.Index(v, "All time") || !strings.Contains(v, "▾ All time") {
		t.Errorf("after right: this week still left, all time in focus:\n%s", v)
	}
	m, cmd := m.Update(key("enter"))
	m = run(m, cmd)
	m.SetActive(false)
	m.SetActive(true)
	if m.ProfileOpen() {
		t.Error("coming back to the tab should show the board")
	}
}

func TestSavingASessionRereadsYourProfile(t *testing.T) {
	f := everyone()
	m := loaded(f)
	m, cmd := m.Update(key("p"))
	m = run(m, cmd)
	before := len(f.opened)
	m = run(m, m.SessionChanged())
	if len(f.opened) != before+1 || f.opened[len(f.opened)-1] != "id-Alex" {
		t.Errorf("your open profile was not read again: %v", f.opened)
	}
	m, _ = m.Update(key("esc"))
	m.SessionChanged()
	if !m.stale("id-Alex") {
		t.Error("after a save your profile should count as stale")
	}
}

func TestNarrowBoardKeepsYourRow(t *testing.T) {
	f := everyone()
	for i := 0; i < 12; i++ {
		mb := member(fmt.Sprintf("P%02d", i), "2026-12-16", map[string]float64{"2026-12-16": float64(20 - i)})
		f.members = append(f.members, mb)
	}
	f.members[0].Days = nil // Alex: last on this week's board
	m := loaded(f)
	m.width, m.height = 42, 14
	m.selected = "id-P00"
	if v := m.View(); !strings.Contains(v, "Alex") {
		t.Errorf("your row is not in view:\n%s", v)
	}
}
