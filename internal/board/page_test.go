package board

import (
	"context"
	"encoding/json"
	"fmt"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/api"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/common"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/testhome"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// crowd is n people with hours this week, the person at position mine (1 to
// n) being you, plus you without hours when mine is 0. Person p has n-p+1
// minutes. Names are 24 wide, wide characters or shared, here and there.
func crowd(n, mine int) []api.BoardMember {
	var ms []api.BoardMember
	for p := 1; p <= n; p++ {
		name := fmt.Sprintf("P%04d", p)
		switch p % 5 {
		case 0:
			name = fmt.Sprintf("%s-abcdefghijklmnopqrs", name) // 24
		case 2:
			name = "李明李明李明" + name
		case 3:
			name = "Sam" // shared
		}
		m := member(name, "2026-12-16", map[string]float64{"2026-12-16": float64(n-p+1) / 60})
		m.UserID, m.IsMe = fmt.Sprintf("u%04d", p), p == mine
		ms = append(ms, m)
	}
	if mine == 0 {
		m := member("Zed", "2026-12-16", nil)
		m.IsMe = true
		ms = append(ms, m)
	}
	return ms
}

// server answers as Supabase does: with board_page when hasPage, and as a
// database without the function otherwise. It counts the calls by name.
func server(t *testing.T, members []api.BoardMember, hasPage bool) (*api.Client, map[string]int) {
	t.Helper()
	calls := map[string]int{}
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(r.URL.Path, "/rest/v1/rpc/")
		calls[name]++
		var v any = members
		if name == "board_page" {
			if !hasPage {
				w.WriteHeader(http.StatusNotFound)
				v = map[string]any{"code": "PGRST202", "message": "Could not find the function public.board_page(period) in the schema cache"}
			} else {
				var args struct{ Period string }
				_ = json.NewDecoder(r.Body).Decode(&args)
				p := Week
				if args.Period == "all" {
					p = AllTime
				}
				pg := pageOf(members, p, now)
				for i := range pg.Rows {
					pg.Rows[i].Handle = "web-" + pg.Rows[i].UserID
				}
				v = pg
			}
		}
		_ = json.NewEncoder(w).Encode(v)
	}))
	t.Cleanup(ts.Close)
	testhome.New(t)
	t.Setenv(api.EnvSupabaseURL, ts.URL)
	t.Setenv(api.EnvSupabaseAnonKey, "made-up-key")
	return api.NewClientWithToken("made-up"), calls
}

// board is the tab after its first read, at a terminal size (the app gives it
// 6 less each way).
func board(t *testing.T, c Client, width, height int) Model {
	t.Helper()
	m := New(c)
	m.width, m.height = width-6, height-6
	m.SetChoice(common.Listed)
	m, _ = m.Update(m.load()())
	return m
}

// screen is the view without colours, checked to fit the tab.
func screen(t *testing.T, m Model) string {
	t.Helper()
	v := ansi.Strip(m.View())
	lines := strings.Split(v, "\n")
	if len(lines) > m.height {
		t.Errorf("%d lines in %d:\n%s", len(lines), m.height, v)
	}
	for _, l := range lines {
		if lipgloss.Width(l) > m.width {
			t.Errorf("a line is %d wide in %d:\n%s", lipgloss.Width(l), m.width, v)
		}
	}
	return v
}

// hoursColumns are the columns the rows' hours end in.
func hoursColumns(v string) map[int]bool {
	ends := map[int]bool{}
	for _, l := range strings.Split(v, "\n") {
		if rankCell.MatchString(l) {
			if i := strings.LastIndexAny(l, "━╸─"); i >= 0 {
				rest := []rune(l[i:])[1:]
				hours := strings.Fields(string(rest))[0]
				end := i + strings.Index(l[i:], hours) + len(hours)
				ends[lipgloss.Width(l[:end])] = true
			}
		}
	}
	return ends
}

// Before board_page is on the database the board works from everyone_board,
// and shows no error.
func TestWithoutBoardPageTheBoardWorksFromEveryoneBoard(t *testing.T) {
	c, calls := server(t, crowd(300, 41), false)
	if _, err := c.BoardPage("week"); err != api.ErrNoBoardPage {
		t.Fatalf("BoardPage on a database without it: %v", err)
	}
	m := board(t, c, 158, 47)
	v := screen(t, m)
	for _, s := range []string{"you are 41st of 300 this week", "ahead of 86%", "P0001", "P0010-", "P0041 (you)", "1 min to #40", "┄┄┄"} {
		if !strings.Contains(v, s) {
			t.Errorf("fallback board lacks %q:\n%s", s, v)
		}
	}
	for _, s := range []string{"Could not", "P0011", "P0037", "P0045-"} {
		if strings.Contains(v, s) {
			t.Errorf("fallback board shows %q:\n%s", s, v)
		}
	}
	m, _ = m.Update(key("right")) // both came with the one read
	if v := screen(t, m); !strings.Contains(v, "you are 41st of 300 all time") {
		t.Errorf("all time:\n%s", v)
	}
	if calls["everyone_board"] != 1 {
		t.Errorf("calls %v", calls)
	}
}

// A server that has board_page is asked for the one leaderboard, and never
// for everyone's rows.
func TestBoardReadsBoardPage(t *testing.T) {
	c, calls := server(t, crowd(300, 41), true)
	m := board(t, c, 158, 47)
	m, cmd := m.Update(key("right"))
	if v := screen(t, m); !strings.Contains(v, "Loading board...") {
		t.Errorf("all time is not read yet:\n%s", v)
	}
	m = run(m, cmd)
	if v := screen(t, m); !strings.Contains(v, "you are 41st of 300 all time") {
		t.Errorf("all time:\n%s", v)
	}
	if calls["board_page"] != 2 || calls["everyone_board"] != 0 {
		t.Errorf("calls %v, want board_page twice", calls)
	}
}

// Other failures are errors, not a reason to read everyone's rows.
func TestBoardPageErrorIsShown(t *testing.T) {
	for _, status := range []int{404, 429, 500} {
		ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !strings.HasSuffix(r.URL.Path, "board_page") {
				t.Errorf("%d: read %s", status, r.URL.Path)
			}
			w.WriteHeader(status)
			fmt.Fprint(w, `{"message":"made-up failure"}`)
		}))
		testhome.New(t)
		t.Setenv(api.EnvSupabaseURL, ts.URL)
		t.Setenv(api.EnvSupabaseAnonKey, "made-up-key")
		m := board(t, api.NewClientWithToken("made-up"), 80, 24)
		if v := screen(t, m); !strings.Contains(v, "Could not load the board: made-up failure") {
			t.Errorf("%d:\n%s", status, v)
		}
		ts.Close()
	}
}

// C22: every size of board, at both terminal sizes, from a server with and
// without board_page. Your row is in view as the board opens, every line
// fits, and the hours stand in one column.
func TestC22Screens(t *testing.T) {
	for _, n := range []int{1, 5, 30, 31, 300, 3000} {
		places := []int{0, 1, n}
		for _, p := range []int{8, 12, 14, 15, 1711} {
			if p < n {
				places = append(places, p)
			}
		}
		for _, mine := range places {
			for _, hasPage := range []bool{false, true} {
				c, _ := server(t, crowd(n, mine), hasPage)
				for _, size := range [][2]int{{80, 24}, {158, 47}} {
					at := fmt.Sprintf("%d people, you %d, %dx%d, board_page %v", n, mine, size[0], size[1], hasPage)
					m := board(t, c, size[0], size[1])
					v := screen(t, m)
					you := "(you)"
					if !strings.Contains(v, you) && mine > 0 {
						// A name too long to keep "(you)": your row is selected.
						you = "▸"
					}
					if !strings.Contains(v, you) {
						t.Errorf("%s: your row is not in view:\n%s", at, v)
					}
					if ends := hoursColumns(v); len(ends) != 1 {
						t.Errorf("%s: hours end in columns %v:\n%s", at, ends, v)
					}
					if mine == 0 && !strings.Contains(v, "log a session to join") {
						t.Errorf("%s: no invitation:\n%s", at, v)
					}
					// Every row can be reached, and yours stays.
					for range m.rows() {
						m, _ = m.Update(key("down"))
						if w := screen(t, m); !strings.Contains(w, "(you)") && !strings.Contains(w, "Zed") && !strings.Contains(w, fmt.Sprintf("%d. ", mine)) {
							t.Fatalf("%s: your row left the view:\n%s", at, w)
						}
					}
					if t.Failed() {
						return
					}
				}
			}
		}
	}
}

func TestHeadlinesAndNotes(t *testing.T) {
	for _, c := range []struct {
		n, mine int
		want    []string
		not     []string
	}{
		{1, 1, []string{"Public board  ·  this week", "You are the first one this week."}, []string{"person"}},
		{1, 0, []string{"1 person this week", "log a session to join", "–"}, []string{"first one"}},
		{0, 0, []string{"Public board  ·  this week", "log a session to join"}, []string{"0 people"}},
		{5, 3, []string{"5 people this week", "1 min to #2"}, []string{"you are", "┄"}},
		{5, 1, []string{"5 people this week"}, []string{" to "}},
		{45, 12, []string{"you are 12th of 45 this week", "1 min to #11"}, []string{"ahead of"}},
		{300, 0, []string{"300 people this week", "┄", "log a session to join"}, []string{"you are", "ahead of"}},
		{3000, 699, []string{"you are 699th of 3,000 this week", "ahead of 76%", "699."}, nil},
		{3000, 1711, []string{"you are 1,711th of 3,000 this week", "1711."}, []string{"ahead of"}},
	} {
		m := board(t, &fakeClient{members: crowd(c.n, c.mine)}, 90, 30)
		v := screen(t, m)
		for _, s := range c.want {
			if !strings.Contains(v, s) {
				t.Errorf("%d people, you %d: lacks %q:\n%s", c.n, c.mine, s, v)
			}
		}
		for _, s := range c.not {
			if strings.Contains(v, s) {
				t.Errorf("%d people, you %d: shows %q:\n%s", c.n, c.mine, s, v)
			}
		}
	}
	for n, want := range map[int]string{1: "1st", 2: "2nd", 3: "3rd", 4: "4th", 11: "11th", 12: "12th", 13: "13th", 21: "21st", 112: "112th", 1001: "1,001st"} {
		if got := ordinal(n); got != want {
			t.Errorf("ordinal(%d) = %q, want %q", n, got, want)
		}
	}
	if got := formatGap(186); got != "3h 06m" {
		t.Errorf("formatGap(186) = %q", got)
	}
}

// Hidden people are not on the board, so its headline does not say "Everyone";
// what it says fits at every width.
func TestHeadlineDoesNotClaimEveryone(t *testing.T) {
	for _, n := range []int{1, 5, 3000} {
		for width := 32; width <= 130; width++ {
			v := screen(t, board(t, &fakeClient{members: crowd(n, 1)}, width, 30))
			if !strings.Contains(v, "Public board") || strings.Contains(v, "Everyone") {
				t.Fatalf("%d people, width %d:\n%s", n, width, v)
			}
		}
	}
}

// Everyone is on the board: who has no hours stands below the ranked ones, by
// name and without a rank. Above 30 people a line counts those without a row.
func TestEveryoneIsListed(t *testing.T) {
	with := func(ranked, idle int) []api.BoardMember {
		ms := crowd(ranked, 1)
		for i := idle; i > 0; i-- { // the last name first
			m := member(fmt.Sprintf("Idle%02d", i), "2026-12-16", nil)
			ms = append(ms, m)
		}
		return ms
	}
	v := screen(t, board(t, &fakeClient{members: with(2, 28)}, 100, 60))
	last := -1
	for i := 1; i <= 28; i++ {
		at := strings.Index(v, fmt.Sprintf("–    Idle%02d", i))
		if at <= last {
			t.Fatalf("30 people: Idle%02d is not there, or not in order:\n%s", i, v)
		}
		last = at
	}
	if strings.Contains(v, "other") || strings.Contains(v, "┄") {
		t.Errorf("30 people: somebody is left out:\n%s", v)
	}

	v = screen(t, board(t, &fakeClient{members: with(2, 29)}, 100, 60))
	if !strings.Contains(v, "Idle08") || strings.Contains(v, "Idle09") || !strings.Contains(v, "and 21 others") {
		t.Errorf("31 people: want 10 of them and the other 21 counted:\n%s", v)
	}
	// Rows left out for want of room are counted too.
	v = screen(t, board(t, &fakeClient{members: crowd(300, 41)}, 80, 24))
	shown := 0
	for _, l := range strings.Split(v, "\n") {
		if rankCell.MatchString(l) {
			shown++
		}
	}
	if want := fmt.Sprintf("and %d others", 300-shown); shown >= 17 || !strings.Contains(v, want) {
		t.Errorf("%d rows, want fewer than 17 and %q:\n%s", shown, want, v)
	}
}

// A server that hangs is said in plain words, on a first load and on a refresh.
func TestHangingServerInPlainWords(t *testing.T) {
	c := &fakeClient{err: fmt.Errorf("executing request: %w", &url.Error{Op: "Post", URL: "http://made-up/rpc/board_page", Err: context.DeadlineExceeded})}
	v := screen(t, board(t, c, 80, 24))
	if !strings.Contains(v, "Could not load the board: the server does not answer") || strings.Contains(v, "http") {
		t.Errorf("first load:\n%s", v)
	}
	m := board(t, &fakeClient{members: crowd(5, 3)}, 80, 24)
	m.client = c
	m, _ = m.Update(m.load()())
	if v := screen(t, m); !strings.Contains(v, "Could not refresh: the server does not answer") || !strings.Contains(v, "P0001") {
		t.Errorf("refresh:\n%s", v)
	}
}

func TestEqualNamesShowTheWebAddress(t *testing.T) {
	page := api.BoardPage{People: 3, Rows: []api.BoardRow{
		{UserID: "a", DisplayName: "Ann", Handle: "ann", Minutes: 30, Rank: 1, Position: 1},
		{UserID: "b", DisplayName: "ann", Handle: "ann-2\x1b", Minutes: 20, Rank: 2, Position: 2, IsMe: true},
		{UserID: "c", DisplayName: "Bob", Handle: "bob", Minutes: 10, Rank: 3, Position: 3},
	}}
	m := board(t, &fakeClient{pages: map[string]api.BoardPage{"week": page}}, 80, 24)
	v := screen(t, m)
	for _, s := range []string{"Ann /ann ", "ann /ann-2 (you)"} {
		if !strings.Contains(v, s) {
			t.Errorf("lacks %q:\n%s", s, v)
		}
	}
	if strings.Contains(v, "/bob") {
		t.Errorf("Bob's name is his alone:\n%s", v)
	}
	long := api.BoardRow{DisplayName: strings.Repeat("n", 24), Handle: strings.Repeat("n", 24) + "-2"}
	if got := fitName(long, 40); !strings.HasSuffix(got, "… /"+long.Handle) || lipgloss.Width(got) > 40 {
		t.Errorf("fitName = %q, want the address whole", got)
	}
}

// A read that no longer has the person whose profile is open leaves the
// profile; back on the board the highlight is yours.
func TestOpenProfileStaysWhenItsPersonLeavesTheRows(t *testing.T) {
	f := &fakeClient{members: crowd(300, 41)}
	m := board(t, f, 80, 24)
	m.selected = "u0040"
	m, _ = m.Update(key("enter"))
	f.members = crowd(300, 200)
	m, _ = m.Update(m.load()())
	if m.selected != "u0040" || !m.ProfileOpen() {
		t.Errorf("selected %q, open %v; want u0040 open", m.selected, m.ProfileOpen())
	}
	m, _ = m.Update(key("esc"))
	if m.selected != "u0200" {
		t.Errorf("selected %q, want you", m.selected)
	}
}

// The rule pageOf keeps, over many boards with many equal hours: what a plain
// count over everyone says.
func TestPageOfAgreesWithAPlainCount(t *testing.T) {
	rng := rand.New(rand.NewSource(20))
	for i := 0; i < 3000; i++ {
		n := 1 + rng.Intn(120)
		spread := 1 + rng.Intn(3*n) // small: many ties
		ms := make([]api.BoardMember, n)
		me := rng.Intn(n)
		minutes := map[string]int{}
		var all []int // the minutes of the ranked
		for k := range ms {
			min := rng.Intn(spread)
			ms[k] = member(fmt.Sprintf("p%03d", k), "2026-12-16", map[string]float64{"2026-12-16": float64(min) / 60})
			ms[k].IsMe = k == me
			minutes[ms[k].UserID] = min
			if min > 0 {
				all = append(all, min)
			}
		}
		page := pageOf(ms, Week, now)
		at := fmt.Sprintf("case %d: %d people, %d ranked, you %d min", i, n, len(all), minutes[ms[me].UserID])
		above := func(min int) (higher, lower, next int) {
			for _, o := range all {
				switch {
				case o > min:
					higher++
					if next == 0 || o < next {
						next = o
					}
				case o < min:
					lower++
				}
			}
			return
		}
		mine, minePos := minutes[ms[me].UserID], 0
		for _, r := range page.Rows {
			if r.IsMe {
				minePos = r.Position
			}
		}
		var positions []int
		meSeen := 0
		for _, r := range page.Rows {
			if r.IsMe {
				meSeen++
			}
			if r.Minutes != minutes[r.UserID] {
				t.Fatalf("%s: %s has %d minutes", at, r.UserID, r.Minutes)
			}
			positions = append(positions, r.Position)
			if r.Minutes == 0 {
				if r.Rank != 0 || r.Position <= len(all) {
					t.Fatalf("%s: without hours, but %+v", at, r)
				}
				continue
			}
			if higher, _, _ := above(r.Minutes); r.Rank != higher+1 {
				t.Fatalf("%s: %s is rank %d, want %d", at, r.UserID, r.Rank, higher+1)
			}
		}
		var want []int
		for p := 1; p <= n; p++ {
			if n <= 30 || p <= 10 || (p >= minePos-3 && p <= minePos+3) {
				want = append(want, p)
			}
		}
		if page.Listed != n || page.People != len(all) || meSeen != 1 || !slices.Equal(positions, want) {
			t.Fatalf("%s: people %d, you %d times at %d, positions %v, want %v", at, page.People, meSeen, minePos, positions, want)
		}
		toNext, ahead := 0, 0
		if mine > 0 {
			_, lower, next := above(mine)
			if next > 0 {
				toNext = next - mine
			}
			if len(all) >= 50 && 100*lower/(len(all)-1) >= 50 {
				ahead = 100 * lower / (len(all) - 1)
			}
		}
		if page.ToNextMinutes != toNext || page.AheadPercent != ahead {
			t.Fatalf("%s: to next %d, ahead %d; want %d, %d", at, page.ToNextMinutes, page.AheadPercent, toNext, ahead)
		}
	}
}
