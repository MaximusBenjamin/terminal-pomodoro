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
	groups  []api.Group
	boards  map[string][]api.BoardMember
	joinErr error
	byCode  map[string]api.Group
	offline bool
	left    []string
}

func (f *fakeClient) Offline() bool { return f.offline }
func (f *fakeClient) LeaveGroup(id string) error {
	f.left = append(f.left, id)
	var keep []api.Group
	for _, g := range f.groups {
		if g.ID != id {
			keep = append(keep, g)
		}
	}
	f.groups = keep
	return nil
}
func (f *fakeClient) SetMySharing(id string, fields map[string]bool) error {
	for i := range f.groups {
		if f.groups[i].ID == id {
			f.groups[i].ShareLive = fields["share_live"]
		}
	}
	return nil
}

func (f *fakeClient) MyGroups() ([]api.Group, error) { return f.groups, nil }
func (f *fakeClient) GroupBoard(id string) ([]api.BoardMember, error) {
	return f.boards[id], nil
}
func (f *fakeClient) CreateGroup(name string) (api.Group, error) {
	g := api.Group{ID: "new", Name: name, JoinCode: "aaaabbbbcccc", Members: 1, IsCreator: true}
	f.groups = append(f.groups, g)
	return g, nil
}
func (f *fakeClient) JoinGroup(code string) error {
	if f.joinErr != nil {
		return f.joinErr
	}
	g, ok := f.byCode[code]
	if !ok {
		return errors.New("unknown code")
	}
	for _, x := range f.groups {
		if x.ID == g.ID {
			return nil
		}
	}
	f.groups = append(f.groups, g)
	return nil
}

// run applies msg and then every message its commands produce, except the
// clocks, which would never end.
func run(m Model, msg tea.Msg) Model {
	queue := []tea.Msg{msg}
	for len(queue) > 0 {
		var cmd tea.Cmd
		m, cmd = m.Update(queue[0])
		queue = append(queue[1:], drain(cmd)...)
	}
	return m
}

func drain(cmd tea.Cmd) []tea.Msg {
	if cmd == nil {
		return nil
	}
	// Timers (the clocks, the cursor blink) wait; the fake client answers at
	// once. Drop whatever does not answer quickly.
	done := make(chan tea.Msg, 1)
	go func() { done <- cmd() }()
	var got tea.Msg
	select {
	case got = <-done:
	case <-time.After(50 * time.Millisecond):
		return nil
	}
	switch msg := got.(type) {
	case tea.BatchMsg:
		var out []tea.Msg
		for _, c := range msg {
			out = append(out, drain(c)...)
		}
		return out
	case pollMsg, clockMsg, nil:
		return nil
	default:
		return []tea.Msg{msg}
	}
}

func key(s string) tea.KeyMsg {
	switch s {
	case "enter":
		return tea.KeyMsg{Type: tea.KeyEnter}
	case "esc":
		return tea.KeyMsg{Type: tea.KeyEsc}
	case "right":
		return tea.KeyMsg{Type: tea.KeyRight}
	}
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)}
}

func typeText(m Model, s string) Model {
	for _, r := range s {
		m = run(m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
	}
	return m
}

func newModel(f *fakeClient) Model {
	m := New(f)
	m.width, m.height = 100, 30
	m.now = func() time.Time { return now }
	return run(m, groupsLoadedMsgFrom(f))
}

func groupsLoadedMsgFrom(f *fakeClient) tea.Msg {
	gs, _ := f.MyGroups()
	return groupsLoadedMsg{groups: gs}
}

func crew() *fakeClient {
	return &fakeClient{
		groups: []api.Group{{ID: "g1", Name: "Study Crew", JoinCode: "a1b2c3d4e5f6", Members: 2}},
		boards: map[string][]api.BoardMember{"g1": {
			{DisplayName: "Alex", IsMe: true, TodayKey: "2026-12-16", Days: map[string]float64{"2026-12-16": 2}},
			{DisplayName: "Mei", TodayKey: "2026-12-16", Days: map[string]float64{"2026-12-15": 3},
				StudyingSince: tp(now.Add(-80 * time.Minute))},
		}},
		byCode: map[string]api.Group{"x": {ID: "g2", Name: "Lab", JoinCode: "b2c3d4e5f6a1", Members: 3}},
	}
}

func TestEmptyStateSaysHowToStart(t *testing.T) {
	m := newModel(&fakeClient{})
	v := m.View()
	for _, s := range []string{"Study with friends", "create a group", "join with a code"} {
		if !strings.Contains(v, s) {
			t.Errorf("empty board lacks %q:\n%s", s, v)
		}
	}
}

func TestBoardShowsRankingAndWhoIsStudying(t *testing.T) {
	m := newModel(crew())
	v := m.View()
	for _, s := range []string{"Study Crew", "Mei", "Alex (you)", "studying 1h 20m", "a1b2-c3d4-e5f6"} {
		if !strings.Contains(v, s) {
			t.Errorf("board lacks %q:\n%s", s, v)
		}
	}
	// This week: Mei (3h and 1h20m running) ranks above Alex (2h); today
	// it is the other way.
	if strings.Index(v, "Mei") > strings.Index(v, "Alex (you)") {
		t.Errorf("week: Mei should rank first:\n%s", v)
	}
	m = run(m, key("right"))
	if v := m.View(); strings.Index(v, "Alex (you)") > strings.Index(v, "Mei") {
		t.Errorf("today: Alex should rank first:\n%s", v)
	}
}

func TestCreateGroupSelectsIt(t *testing.T) {
	f := crew()
	m := newModel(f)
	m = run(m, key("c"))
	if !m.IsTyping() {
		t.Fatal("c should open the name field")
	}
	m = typeText(m, "hlq night")
	m = run(m, key("enter"))
	if m.IsTyping() || m.selectedID() != "new" {
		t.Fatalf("after create: typing=%v selected=%q", m.IsTyping(), m.selectedID())
	}
	if !strings.Contains(m.View(), "Created hlq night") {
		t.Errorf("no confirmation:\n%s", m.View())
	}
}

func TestJoinSelectsTheNewGroupAndReportsErrors(t *testing.T) {
	f := crew()
	m := newModel(f)
	m = run(m, key("j"))
	m = typeText(m, "nope")
	m = run(m, key("enter"))
	if !strings.Contains(m.View(), `Could not join with "nope": no group has this code`) || m.selectedID() != "g1" {
		t.Errorf("bad code: selected %q\n%s", m.selectedID(), m.View())
	}
	if !m.IsTyping() || m.input.Value() != "nope" {
		t.Errorf("a bad code should stay in the field to fix: typing %v, %q", m.IsTyping(), m.input.Value())
	}
	m = run(m, key("esc"))
	m = run(m, key("j"))
	m = typeText(m, "x")
	m = run(m, key("enter"))
	if m.selectedID() != "g2" || !strings.Contains(m.View(), "Joined Lab.") {
		t.Errorf("join: selected %q\n%s", m.selectedID(), m.View())
	}
}

func TestEscapeCancelsTyping(t *testing.T) {
	m := newModel(crew())
	m = run(m, key("c"))
	m = typeText(m, "abc")
	m = run(m, key("esc"))
	if m.IsTyping() || len(m.groups) != 1 {
		t.Errorf("esc: typing=%v groups=%d", m.IsTyping(), len(m.groups))
	}
}

func TestAnswerForAnotherGroupIsIgnored(t *testing.T) {
	m := newModel(crew())
	m = run(m, boardLoadedMsg{groupID: "other", members: nil})
	if m.boardFor != "g1" || len(m.members) != 2 {
		t.Errorf("stale answer replaced the board: for=%q members=%d", m.boardFor, len(m.members))
	}
}

func TestLoadErrorKeepsTheLastBoard(t *testing.T) {
	m := newModel(crew())
	m = run(m, boardLoadedMsg{groupID: "g1", err: errors.New("offline")})
	v := m.View()
	if !strings.Contains(v, "Mei") || !strings.Contains(v, "Could not refresh: offline") {
		t.Errorf("want the last board and the error:\n%s", v)
	}
}

func TestNoticeFades(t *testing.T) {
	m := newModel(crew())
	m = run(m, noticeMsg{text: "Could not join: unknown code"})
	m.now = func() time.Time { return now.Add(noticeFor + time.Second) }
	m, _ = m.Update(clockMsg{})
	if m.notice != "" {
		t.Errorf("notice still shown: %q", m.notice)
	}
}

func TestLeaveAsksFirst(t *testing.T) {
	f := crew()
	f.groups = append(f.groups, api.Group{ID: "g2", Name: "Lab", JoinCode: "b2c3d4e5f6a1", Members: 3})
	m := newModel(f)
	m = run(m, key("x"))
	if !m.IsTyping() || !strings.Contains(m.View(), "Leave Study Crew?") {
		t.Fatalf("x should ask:\n%s", m.View())
	}
	m = run(m, key("n"))
	if m.IsTyping() || len(f.left) != 0 {
		t.Fatalf("n should keep the group: left %v", f.left)
	}
	m = run(m, key("x"))
	m = run(m, key("y"))
	if len(f.left) != 1 || f.left[0] != "g1" || m.selectedID() != "g2" {
		t.Fatalf("left %v, selected %q", f.left, m.selectedID())
	}
	if !strings.Contains(m.View(), "You left Study Crew. To rejoin, use code a1b2-c3d4-e5f6") {
		t.Errorf("no confirmation:\n%s", m.View())
	}
}

func TestSharingIsShownAndToggles(t *testing.T) {
	f := crew()
	f.groups[0].ShareLive = true
	m := newModel(f)
	if !strings.Contains(m.View(), "sees your hours per day, your streak, and when you are") {
		t.Fatalf("sharing not explained:\n%s", m.View())
	}
	m = run(m, key("s"))
	if f.groups[0].ShareLive || !strings.Contains(m.View(), "not when you are studying now") ||
		!strings.Contains(m.View(), "no longer sees when you are studying") {
		t.Errorf("after s:\n%s", m.View())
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

func TestJoiningAGroupYouAreInSelectsIt(t *testing.T) {
	f := crew()
	f.groups = append(f.groups, api.Group{ID: "g2", Name: "Lab", JoinCode: "b2c3d4e5f6a1", Members: 3})
	f.byCode = map[string]api.Group{"B2C3 D4E5 F6A1": f.groups[1]}
	m := newModel(f)
	m = run(m, key("j"))
	m = typeText(m, "B2C3 D4E5 F6A1")
	m = run(m, key("enter"))
	if m.selectedID() != "g2" || !strings.Contains(m.View(), "You are already in Lab.") {
		t.Errorf("selected %q:\n%s", m.selectedID(), m.View())
	}
}
