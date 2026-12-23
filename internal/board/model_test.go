package board

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"math/rand"
	"regexp"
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

// b16Sizes are terminal sizes; the app gives the board 6 less each way. The
// last one is narrow enough for a single table with the "studying" column.
var b16Sizes = [][2]int{{80, 24}, {90, 30}, {100, 30}, {158, 47}, {48, 20}}

// b16Screens draws the board at a terminal size with the selection at the
// top, in the middle and at the bottom, on both leaderboards.
func b16Screens(n int, size [2]int) []string {
	m := loaded(ranked(n))
	m.width, m.height = size[0]-6, size[1]-6
	var out []string
	for _, p := range []Period{Week, AllTime} {
		for _, i := range []int{0, n / 2, n - 1} {
			m.period, m.selected = p, m.members[i].UserID
			out = append(out, ansi.Strip(m.View()))
		}
	}
	return out
}

// Below 100 people the board is to the character what it was before the rank
// column could grow: these are hashes of the screens drawn by def7b71.
func TestB16BoardBelow100PeopleIsUnchanged(t *testing.T) {
	want := map[string]string{
		"9 people at 80x24":   "c2d46fed012e579b023a500411ab4a930fc5929e1c9fe7483e35f2876a3c8ac0",
		"9 people at 90x30":   "4b4ddf11d39439348bf561c852e4e9a2e67c02164148ea86ad86e4c5f8daca2d",
		"9 people at 100x30":  "24ee69e26f0f9491849f020554cbc7f8f36d4cb4874f80c37728dc616c31ce15",
		"9 people at 158x47":  "836dd5b2dfd521a770dc2d2ba18021a468fd293d255bda250a1b3e029ef3c7b5",
		"9 people at 48x20":   "d55c8cd909fabc3d527087904a1daa978306cfc406749294fb4b8d3272bb51dc",
		"99 people at 80x24":  "8bc961929855d4e345af3c73b7990c2ce6ae1e8679a910fcce332528898351c0",
		"99 people at 90x30":  "233f1bc37bedc76849216493ddf3eebf7c180647b1c096e90461aad63e31e022",
		"99 people at 100x30": "6d310600af245f1b1f6bb4a008386bd75dcdcce72bd707a44bd5d976e6376bb5",
		"99 people at 158x47": "adca078dc3936dd1ebd4fd97997992981102074b8d4784ab08c44aa273606812",
		"99 people at 48x20":  "88f83d9ed6433d4b99d489ff6e0f64ed27297361692f68882847eb7fd7d8bb2e",
	}
	for _, n := range []int{9, 99} {
		for _, size := range b16Sizes {
			name := fmt.Sprintf("%d people at %dx%d", n, size[0], size[1])
			screens := strings.Join(b16Screens(n, size), "\n\x00\n")
			if got := fmt.Sprintf("%x", sha256.Sum256([]byte(screens))); got != want[name] {
				t.Errorf("%q: %q, // changed; first screen:\n%s", name, got, b16Screens(n, size)[0])
			}
		}
	}
}

var rankCell = regexp.MustCompile(`(\d+)\. [▸ ][● ] `)

// Every row shows its whole hours, in one column a table, at any rank.
func TestB16RanksLeaveHoursReadable(t *testing.T) {
	for _, n := range []int{9, 99, 100, 300, 9999} {
		for _, size := range b16Sizes {
			rows := BuildRows(ranked(n).members, Week, now)
			tables := 2
			if size[0] < 60 {
				tables = 1
			}
			for _, screen := range b16Screens(n, size) {
				at := fmt.Sprintf("%d people at %dx%d", n, size[0], size[1])
				var ends [2]map[int]bool
				ends[0], ends[1] = map[int]bool{}, map[int]bool{}
				seen, bad := 0, ""
				for _, line := range strings.Split(screen, "\n") {
					cells := rankCell.FindAllStringSubmatchIndex(line, -1)
					if len(cells) == 0 {
						continue
					}
					if len(cells) != tables {
						bad = line
						break
					}
					for k, c := range cells {
						end := len(line)
						if k+1 < len(cells) {
							end = cells[k+1][0]
						}
						rank, _ := strconv.Atoi(line[c[2]:c[3]])
						r := rows[rank-1]
						hours := regexp.MustCompile(`\s` + regexp.QuoteMeta(FormatHours(r.Week)) + `(\s|$)`)
						loc := hours.FindStringIndex(line[c[1]:end])
						if !strings.HasPrefix(line[c[1]:end], r.Name) || loc == nil {
							bad = line
							continue
						}
						upTo := strings.TrimRight(line[:c[1]+loc[1]], " ")
						ends[k][lipgloss.Width(upTo)] = true
						seen++
					}
				}
				switch {
				case bad != "":
					t.Errorf("%s: a row lacks its hours: %q", at, bad)
				case seen == 0 || strings.Count(screen, "hours") != tables:
					t.Errorf("%s: %d rows, or a heading is cut:\n%s", at, seen, screen)
				case len(ends[0]) != 1 || (tables == 2 && len(ends[1]) != 1):
					t.Errorf("%s: hours do not end in one column: %v", at, ends)
				default:
					continue
				}
				break
			}
		}
	}
}

// The rule over many boards: a table no narrower than its smallest layout
// never gets wider than its room, and every line of it is equally wide.
func TestB16TablesFitTheirRoom(t *testing.T) {
	rng := rand.New(rand.NewSource(16))
	for i := 0; i < 2000; i++ {
		n := 1 + rng.Intn(400)
		if i%100 == 0 {
			n = 9000 + rng.Intn(1000) // up to rank 9999
		}
		w, maxLines, single := 34+rng.Intn(180), 4+rng.Intn(40), rng.Intn(2) == 0
		rows := BuildRows(ranked(n).members, Week, now)
		sel := rows[rng.Intn(n)].UserID
		table := ansi.Strip(renderTable(rows, Week, true, sel, w, maxLines, single))
		for _, line := range strings.Split(table, "\n") {
			got := lipgloss.Width(line)
			if got > w || got != lipgloss.Width(strings.Split(table, "\n")[0]) {
				t.Fatalf("case %d: %d people, width %d, single %v: line of %d:\n%s", i, n, w, single, got, table)
			}
			c := rankCell.FindStringSubmatch(line)
			if c == nil {
				continue
			}
			rank, _ := strconv.Atoi(c[1])
			if !strings.Contains(line+" ", " "+FormatHours(rows[rank-1].Week)+" ") {
				t.Fatalf("case %d: %d people, width %d: rank %d lacks its hours: %q", i, n, w, rank, line)
			}
		}
	}
}
