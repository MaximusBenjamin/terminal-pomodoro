package board

import (
	"errors"
	"fmt"
	"math/rand"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/api"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/common"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// fakeClient is a server without board_page, unless pages is set.
type fakeClient struct {
	pages    map[string]api.BoardPage
	members  []api.BoardMember
	profiles map[string]api.UserProfile
	err      error
	offline  bool
	reads    int
	opened   []string
}

func (f *fakeClient) Offline() bool { return f.offline }
func (f *fakeClient) BoardPage(period string) (api.BoardPage, error) {
	if f.pages == nil {
		return api.BoardPage{}, api.ErrNoBoardPage
	}
	pg := f.pages[period]
	pg.Rows = slices.Clone(pg.Rows)
	return pg, f.err
}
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
	m.SetChoice(common.Listed)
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
				Days:          map[string]float64{"2026-12-08": 37, "2026-12-15": 3},
				CurrentStreak: 4, Subjects: []api.ProfileSubject{{Name: "algorithms", Hours: 30, MonthHours: 9}}},
			"id-Alex": {UserID: "id-Alex", DisplayName: "Alex", IsMe: true, TodayKey: "2026-12-16", TotalHours: 300},
		},
	}
}

func TestBoardShowsThisWeekAndWhoIsStudying(t *testing.T) {
	m := loaded(everyone())
	v := m.View()
	for _, s := range []string{"Public board", "2 people this week", "Mei", "Alex (you)",
		"studying now", "Mei 1h 20m", "enter profile", "←/→ all time"} {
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

func TestBoardSwitchesBetweenLeaderboards(t *testing.T) {
	m := loaded(everyone())
	m.width = 42
	// This week: Mei (3h and 1h20m running) ranks above Alex (2h).
	v := m.View()
	if !strings.Contains(v, "people this week") || strings.Index(v, "Mei") > strings.Index(v, "Alex") {
		t.Errorf("week: Mei should rank first:\n%s", v)
	}
	m, cmd := m.Update(key("right"))
	m = run(m, cmd)
	v = m.View()
	if !strings.Contains(v, "people all time") || strings.Index(v, "Alex") > strings.Index(v, "Mei") {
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
	v = ansi.Strip(m.View())
	for _, s := range []string{"Mei", "Today", "All time", "Subjects", "This week", "j/k move", "esc back", "[ ] person", "p you"} {
		if !strings.Contains(v, s) {
			t.Errorf("profile lacks %q:\n%s", s, v)
		}
	}
	if strings.Contains(strings.ToLower(v), "goal") {
		t.Errorf("profile mentions a goal:\n%s", v)
	}
	// Next person, then p for yourself, then esc back to the board.
	m, cmd = m.Update(key("]"))
	m = run(m, cmd)
	if m.selected != "id-Alex" || !strings.Contains(m.View(), "Alex (you)") {
		t.Errorf("]: selected %q, want Alex:\n%s", m.selected, m.View())
	}
	m, _ = m.Update(key("esc"))
	if m.ProfileOpen() || !strings.Contains(m.View(), "enter profile") {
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

func TestLeavingTheTabClosesTheProfile(t *testing.T) {
	m := loaded(everyone())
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

// ranked is a board of n people with ranks 1 to n: each has a minute more
// than the one below. The first is studying, the middle one is you.
func ranked(n int) *fakeClient {
	f := &fakeClient{}
	for i := 0; i < n; i++ {
		mb := member(fmt.Sprintf("P%04d", i+1), "2026-12-16", map[string]float64{"2026-12-16": float64(n-i) / 60})
		mb.IsMe = i == n/2
		if i == 0 {
			mb.StudyingSince = tp(now.Add(-80 * time.Minute))
		}
		f.members = append(f.members, mb)
	}
	return f
}

// b16Sizes are terminal sizes; the app gives the board 6 less each way.
var b16Sizes = [][2]int{{80, 24}, {90, 30}, {100, 30}, {158, 47}, {48, 20}}

// b16Screens draws the board at a terminal size with the selection at the
// top, in the middle and at the bottom of the rows, on both leaderboards.
func b16Screens(n int, size [2]int) []string {
	m := loaded(ranked(n))
	m.width, m.height = size[0]-6, size[1]-6
	var out []string
	for _, p := range []Period{Week, AllTime} {
		m.period = p
		rows := m.rows()
		for _, i := range []int{0, len(rows) / 2, len(rows) - 1} {
			m.selected = rows[i].UserID
			out = append(out, ansi.Strip(m.View()))
		}
	}
	return out
}

var rankCell = regexp.MustCompile(`(\d+)\. [▸ ][● ] `)

// Every row shows its hours, in one column, at any rank.
func TestB16RanksLeaveHoursReadable(t *testing.T) {
	for _, n := range []int{9, 99, 100, 300, 9999} {
		for _, size := range b16Sizes {
			byRank := BuildRows(ranked(n).members, Week, now)
			for _, screen := range b16Screens(n, size) {
				at := fmt.Sprintf("%d people at %dx%d", n, size[0], size[1])
				ends := map[int]bool{}
				for _, line := range strings.Split(screen, "\n") {
					c := rankCell.FindStringSubmatchIndex(line)
					if c == nil {
						continue
					}
					rank, _ := strconv.Atoi(line[c[2]:c[3]])
					r := byRank[rank-1]
					hours := regexp.MustCompile(`\s` + regexp.QuoteMeta(FormatHours(r.Week)) + `(\s|$)`)
					loc := hours.FindStringIndex(line[c[1]:])
					if !strings.HasPrefix(line[c[1]:], r.Name) || loc == nil {
						t.Fatalf("%s: a row lacks its hours: %q", at, line)
					}
					ends[lipgloss.Width(strings.TrimRight(line[:c[1]+loc[1]], " "))] = true
				}
				if len(ends) != 1 {
					t.Fatalf("%s: hours do not end in one column: %v\n%s", at, ends, screen)
				}
			}
		}
	}
}

// The rule over many boards: a table no narrower than its smallest layout
// never gets wider than its room or taller than its lines, every line of it
// is equally wide, and you and the selected person are in it.
func TestB16TablesFitTheirRoom(t *testing.T) {
	rng := rand.New(rand.NewSource(16))
	for i := 0; i < 2000; i++ {
		n := 1 + rng.Intn(400)
		if i%100 == 0 {
			n = 9000 + rng.Intn(1000) // up to rank 9999
		}
		w, maxLines := 34+rng.Intn(180), 4+rng.Intn(40)
		page := pageOf(ranked(n).members, Week, now)
		sel := page.Rows[rng.Intn(len(page.Rows))]
		lines := strings.Split(ansi.Strip(table(page, sel.UserID, w, maxLines)), "\n")
		// The first one's note and a narrow window's note come on top.
		if len(lines) > maxLines+1 {
			t.Fatalf("case %d: %d people, %d lines for %d:\n%s", i, n, len(lines), maxLines, strings.Join(lines, "\n"))
		}
		seen := map[int]bool{}
		for _, line := range lines {
			if got := lipgloss.Width(line); got > w || got != lipgloss.Width(lines[0]) {
				t.Fatalf("case %d: %d people, width %d: line of %d:\n%s", i, n, w, got, strings.Join(lines, "\n"))
			}
			if c := rankCell.FindStringSubmatch(line); c != nil {
				rank, _ := strconv.Atoi(c[1])
				seen[rank] = true
			}
		}
		mine := n/2 + 1
		if !seen[mine] || !seen[sel.Rank] {
			t.Fatalf("case %d: %d people, %d lines: rank %d (yours) or %d (selected) is not in view:\n%s",
				i, n, maxLines, mine, sel.Rank, strings.Join(lines, "\n"))
		}
	}
}

func opened(t *testing.T, f *fakeClient) Model {
	t.Helper()
	m := loaded(f)
	m, _ = m.Update(key("up"))
	m, cmd := m.Update(key("enter"))
	m = run(m, cmd)
	if m.selected != "id-Mei" || !m.ProfileOpen() {
		t.Fatalf("Mei is not open:\n%s", m.View())
	}
	return m
}

func TestAProfileHasTheKeysOfStats(t *testing.T) {
	m := opened(t, everyone())
	for _, step := range [][2]string{{"left", "Week of 7 Dec"}, {"0", "This week"}, {"2", "all time"}, {"1", "All time"}} {
		m, _ = m.Update(key(step[0]))
		if v := ansi.Strip(m.View()); m.selected != "id-Mei" || !strings.Contains(v, step[1]) {
			t.Errorf("after %s (%s) no %q:\n%s", step[0], m.selected, step[1], v)
		}
	}
	m, cmd := m.Update(key("p"))
	m = run(m, cmd)
	if v := ansi.Strip(m.View()); !strings.Contains(v, "Alex (you)") || strings.Contains(v, "p you") || !strings.Contains(v, "[ ] person") {
		t.Errorf("your own profile:\n%s", v)
	}
}

// Somebody who chose not to be seen is not shown from memory either.
func TestAPersonWhoLeavesIsNoLongerShown(t *testing.T) {
	f := everyone()
	m := opened(t, f)
	delete(f.profiles, "id-Mei")
	m, cmd := m.Update(key("r"))
	m = run(m, cmd)
	if v := ansi.Strip(m.View()); !strings.Contains(v, "no longer on the board") || strings.Contains(v, "All time") {
		t.Errorf("after they left:\n%s", v)
	}
	m, _ = m.Update(key("esc"))
	if v := ansi.Strip(m.View()); m.ProfileOpen() || strings.Contains(v, "Lv 4") {
		t.Errorf("back on the board:\n%s", v)
	}
}
