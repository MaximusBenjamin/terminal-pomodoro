package app

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"
	"unsafe"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/api"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/common"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/testhome"
)

// Case B41, very small windows. Like scroll_test.go these drive the whole app
// through what it already offered, so they run on the old code too.

var smallSizes = [][2]int{{80, 10}, {40, 12}, {30, 24}, {20, 6}, {5, 3}}

const updateLine = UpdateMsg("tpom v9.9.9 available - run: tpom update")

// sized is m in a window of this size.
func sized(m tea.Model, width, height int) tea.Model {
	m, _ = m.Update(tea.WindowSizeMsg{Width: width, Height: height})
	return m
}

// fits says what is wrong with the view of a window of this size, if anything.
func fits(view string, width, height int) string {
	lines := strings.Split(ansi.Strip(view), "\n")
	if len(lines) > height {
		return fmt.Sprintf("%d lines", len(lines))
	}
	for _, l := range lines {
		if w := ansi.StringWidth(l); w > width {
			return fmt.Sprintf("%d columns", w)
		}
	}
	if width >= 20 && height >= 6 && !strings.HasPrefix(lines[0], "╭") {
		return "no top border"
	}
	return ""
}

// studying is an offline account with 14 subjects, sessions on each and a few
// todos, everything read.
func studying(t *testing.T) Model {
	t.Helper()
	testhome.New(t)
	c, err := api.NewOfflineClient()
	if err != nil {
		t.Fatal(err)
	}
	var sessions []api.NewSession
	for i := 0; i < 14; i++ {
		id, err := c.AddHabit(fmt.Sprintf("subj-%02d", i), "#ff9e64")
		if err != nil {
			t.Fatal(err)
		}
		sessions = append(sessions, api.NewSession{HabitID: id, ActualSeconds: 600 + 60*i,
			Start: time.Now().Add(-time.Duration(i+1) * 25 * time.Minute)})
	}
	if err := c.KeepSessions(sessions); err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{"read chapter 4", longTodo(1)} {
		if _, err := c.AddTodo(text); err != nil {
			t.Fatal(err)
		}
	}
	habits, err := c.ListHabits()
	if err != nil {
		t.Fatal(err)
	}
	var m tea.Model = New(c)
	m, _ = m.Update(common.HabitsLoadedMsg{Habits: habits})
	for _, msg := range []tea.Msg{common.TodoRefreshMsg{}, common.LogRefreshMsg{}} {
		next, cmd := m.Update(msg)
		m, _ = next.Update(cmd())
	}
	m, _ = m.Update(m.(Model).stats.Init()())
	return m.(Model)
}

// boardOf is an account whose only board member has 10 sessions, the profile
// open at this size.
func boardOf(t *testing.T, width, height int) tea.Model {
	t.Helper()
	day := time.Now().Format("2006-01-02")
	var subjects, recent []map[string]any
	for i := 0; i < 10; i++ {
		subjects = append(subjects, map[string]any{"name": fmt.Sprintf("subj-%02d", i), "color": "#ff9e64", "hours": 20 - i, "week_hours": 1})
		recent = append(recent, map[string]any{"subject": fmt.Sprintf("rec-%02d", i), "color": "#ff9e64", "start": day + "T09:00", "day": day, "seconds": 600})
	}
	member := map[string]any{"user_id": "u1", "display_name": "Mei", "is_me": true, "joined_at": "2026-01-01T00:00:00Z",
		"timezone": "UTC", "today_key": day, "total_hours": 100, "days": map[string]any{day: 1.5}, "streak_days": map[string]any{}}
	profile := map[string]any{"user_id": "u1", "display_name": "Mei", "today_key": day, "joined_at": "2026-01-01T00:00:00Z",
		"total_hours": 100, "session_count": 10, "days_studied": 9, "days": map[string]any{day: 1.5},
		"by_hour": make([]float64, 24), "subjects": subjects, "recent": recent}
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var v any = []any{}
		if strings.Contains(r.URL.Path, "board_page") { // a server without it
			w.WriteHeader(http.StatusNotFound)
			v = map[string]any{"code": "PGRST202"}
		} else if strings.Contains(r.URL.Path, "everyone_board") {
			v = []any{member}
		} else if strings.Contains(r.URL.Path, "profile") {
			v = profile
		}
		_ = json.NewEncoder(w).Encode(v)
	}))
	t.Cleanup(ts.Close)
	testhome.New(t)
	t.Setenv(api.EnvSupabaseURL, ts.URL)
	t.Setenv(api.EnvSupabaseAnonKey, "made-up-key")
	a := New(api.NewClientWithToken("test"))
	a.StartOn(common.BoardTab)
	m := sized(a, width, height)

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
	run(m.(Model).board.Refresh())
	m, cmd := send(m, "enter")
	run(cmd)
	return m
}

var messagesAndNone = map[string]func(tea.Model) tea.Model{
	"nothing":       func(m tea.Model) tea.Model { return m },
	"update line":   messagesBelow["update line"],
	"notice":        messagesBelow["notice"],
	"quit question": messagesBelow["quit question"],
}

func TestB41EveryTabFitsTheWindow(t *testing.T) {
	check := func(t *testing.T, name string, m tea.Model) {
		for _, size := range append(smallSizes, [2]int{1, 1}, [2]int{8, 8}, [2]int{80, 8}) {
			at := sized(m, size[0], size[1])
			for message, below := range messagesAndNone {
				if wrong := fits(below(at).View(), size[0], size[1]); wrong != "" {
					t.Errorf("%s %dx%d, %s: %s\n%s", name, size[0], size[1], message, wrong, ansi.Strip(below(at).View()))
					return
				}
			}
		}
	}
	t.Run("offline", func(t *testing.T) {
		m := studying(t)
		for tab := common.TimerTab; tab <= common.SettingsTab; tab++ {
			m.StartOn(tab)
			check(t, fmt.Sprintf("tab %d", tab), m)
		}
	})
	t.Run("settings with an export", func(t *testing.T) {
		m := studying(t)
		m.StartOn(common.SettingsTab)
		exporting, cmd := send(sized(m, 80, 24), "e")
		check(t, "exporting", exporting)
		done, _ := exporting.Update(cmd())
		if screen := words(onScreen(sized(done, 80, 40), 40)); !strings.Contains(screen, "[e] export") || !strings.Contains(screen, "Your data is in") {
			t.Fatalf("no export on the screen:\n%s", screen)
		}
		check(t, "exported", done)
	})
	t.Run("board and profile", func(t *testing.T) {
		m := boardOf(t, 80, 24)
		check(t, "profile", m)
		check(t, "board", keys(m, "esc"))
	})
}

// ticks starts the timer and returns how to let it count: one tick of its own,
// given again and again.
func ticks(t *testing.T, m tea.Model) (tea.Model, func(tea.Model, int) tea.Model) {
	t.Helper()
	m, cmd := send(sized(m, 80, 24), " ")
	var tick tea.Msg
	for _, c := range cmd().(tea.BatchMsg) {
		if c == nil {
			continue
		}
		if msg := c(); msg != nil && strings.HasSuffix(fmt.Sprintf("%T", msg), "TickMsg") {
			tick = msg
		}
	}
	// Every copy of m has the same run, so this lets go of theirs too.
	t.Cleanup(func() { a := m.(Model); a.Close() })
	if tick == nil {
		t.Fatal("no tick")
	}
	return m, func(m tea.Model, n int) tea.Model {
		for i := 0; i < n; i++ {
			m, _ = m.Update(tick)
		}
		return m
	}
}

// bigRow is the top row of the time in big digits.
func bigRow(text string) string {
	rows := map[rune]string{'0': "█▀█", '1': " ▀█", '2': "▀▀█", '3': "▀▀█", '4': "█ █", '5': "█▀▀",
		'6': "█▀▀", '7': "▀▀█", '8': "█▀█", '9': "█▀█", ':': " "}
	var parts []string
	for _, r := range text {
		parts = append(parts, rows[r])
	}
	return strings.Join(parts, " ")
}

// asked is m with "Still studying?" open. Only the computer's idle time raises
// it, which a test cannot set, so this does what the timer then does.
func asked(m tea.Model) tea.Model {
	a := m.(Model)
	open := reflect.ValueOf(&a.timer).Elem().FieldByName("asking")
	reflect.NewAt(open.Type(), unsafe.Pointer(open.UnsafeAddr())).Elem().SetBool(true)
	return a
}

// timerStates is the timer in each state, with what the screen has to say.
func timerStates(t *testing.T) map[string]struct {
	m    tea.Model
	want []string
} {
	t.Helper()
	idle := tea.Model(studying(t))
	running, wait := ticks(t, idle)
	running = wait(running, 775)
	over := wait(running, 800) // 25 minutes planned, 26:15 counted
	asking := asked(wait(running, 30*60-775))
	missed := wait(asking, 10*60)
	stopped := keys(running, "s")
	type state = struct {
		m    tea.Model
		want []string
	}
	return map[string]state{
		"idle":     {idle, []string{"25:00", "idle", "space"}},
		"running":  {running, []string{"12:05", "running", "space"}},
		"paused":   {keys(running, " "), []string{"12:05", "paused", "space"}},
		"overtime": {over, []string{"26:15", "overtime", "space"}},
		"asking":   {asking, []string{"30:00", "overtime", "Still studying?", "y still studying"}},
		"missed":   {missed, []string{"40:00", "no answer", "Were you still studying?", "y count it"}},
		"stopped":  {stopped, []string{"12:55", "save this session?", "y save"}},
	}
}

func TestB41TimerShowsTimeSubjectState(t *testing.T) {
	for name, s := range timerStates(t) {
		for _, size := range [][2]int{{40, 10}, {40, 12}, {30, 24}, {80, 10}, {80, 24}} {
			screen := onScreen(sized(s.m, size[0], size[1]), size[1])
			said := words(screen)
			// On a narrow line the subject is cut short to keep time and state.
			for i, want := range append(s.want, "sub") {
				if i == 0 { // the time, as text or in big digits
					if strings.Contains(said, want) || strings.Contains(screen, bigRow(want)) {
						continue
					}
				}
				if !strings.Contains(said, want) {
					t.Errorf("%s %dx%d: %q is not on screen:\n%s", name, size[0], size[1], want, screen)
					break
				}
			}
			if wrong := fits(sized(s.m, size[0], size[1]).View(), size[0], size[1]); wrong != "" {
				t.Errorf("%s %dx%d: %s\n%s", name, size[0], size[1], wrong, screen)
			}
		}
	}
}

// The order of what goes: blank lines, the progress bar, the big digits.
func TestB41TimerDropsInOrder(t *testing.T) {
	m, wait := ticks(t, studying(t))
	m = wait(m, 775)
	for _, c := range []struct {
		height            int
		blanks, bar, digs bool
	}{{24, true, true, true}, {15, false, true, true}, {12, false, false, true}, {11, false, false, false}} {
		screen := onScreen(sized(m, 80, c.height), c.height)
		if got := strings.Contains(screen, bigRow("12:05")); got != c.digs {
			t.Errorf("80x%d: big digits %v:\n%s", c.height, got, screen)
		}
		if got := strings.Contains(screen, "░"); got != c.bar {
			t.Errorf("80x%d: progress bar %v:\n%s", c.height, got, screen)
		}
		// A blank line stands between the state and the keys until they go.
		lines := strings.Split(screen, "\n")
		for i, l := range lines {
			if strings.Contains(l, "space start/pause") && c.digs && (strings.Trim(lines[i-1], " │") == "") != c.blanks {
				t.Errorf("80x%d: blank lines %v:\n%s", c.height, !c.blanks, screen)
			}
		}
		if !c.digs && !strings.Contains(screen, "12:05 · subj-00 · running") {
			t.Errorf("80x%d: no one-line form:\n%s", c.height, screen)
		}
	}
	screen := onScreen(sized(m, 30, 11), 11)
	if !strings.Contains(screen, "space start/pause") || !strings.Contains(screen, "…") {
		t.Errorf("keys are not on one line cut off with …:\n%s", screen)
	}
}

func TestB41TabBarTakesOneLine(t *testing.T) {
	names := []string{"Timer", "Todo", "Stats", "Board", "Habits", "Log", "Settings"}
	// check looks at the lines of the tabs and of the separator under them.
	check := func(t *testing.T, m tea.Model, width, height int) {
		a := m.(Model)
		lines := strings.Split(ansi.Strip(a.View()), "\n")
		if len(lines) < 4 || !strings.Contains(lines[2], names[a.Tab()]) || !strings.Contains(lines[3], "───") {
			t.Errorf("%dx%d on %s: the tab bar is not one line:\n%s", width, height, names[a.Tab()], strings.Join(lines, "\n"))
		}
		narrow := width-6 < 42 // the tightest form of the seven tabs
		if len(lines) > 2 && strings.Contains(lines[2], "‹ "+names[a.Tab()]+" ›") != narrow && !strings.Contains(lines[2], "Still") {
			t.Errorf("%dx%d on %s: %q", width, height, names[a.Tab()], lines[2])
		}
	}
	m := studying(t)
	asking, wait := ticks(t, m)
	asking = asked(wait(asking, 15*60))
	for tab := common.TimerTab; tab <= common.SettingsTab; tab++ {
		for _, width := range []int{20, 30, 40, 46, 47, 55, 65, 74, 80, 100, 158} {
			m.StartOn(tab)
			check(t, sized(m, width, 24), width, 24)
			a := asking.(Model)
			a.StartOn(tab)
			check(t, sized(a, width, 24), width, 24)
			if tab != common.TimerTab && width >= 80 && !strings.Contains(sized(a, width, 24).View(), "Still studying? See Timer") {
				t.Errorf("%d wide on %s: the question is not mentioned", width, names[tab])
			}
		}
	}
}

// B41 (a): with the update line showing, Stats and a profile scroll to the
// last session.
func TestB41StatsScrollsToTheEndUnderTheUpdateLine(t *testing.T) {
	m := studying(t)
	m.StartOn(common.StatsTab)
	stored, err := m.client.AllSessionsWithHabits() // newest first
	if err != nil {
		t.Fatal(err)
	}
	for _, size := range [][2]int{{80, 24}, {100, 30}} {
		at := keys(sized(m, size[0], size[1]), "a")
		at, _ = at.Update(updateLine)
		for i := 0; i < 80; i++ {
			at = keys(at, "j")
		}
		screen := onScreen(at, size[1])
		// The sixth of the latest sessions, the last one listed.
		last := stored[5].StartTime.Format("15:04")
		if strings.Contains(screen, "more below") || !strings.Contains(screen, last) || !strings.Contains(screen, "subj-05") ||
			!strings.Contains(screen, "↑/↓ scroll") {
			t.Errorf("%dx%d: not at the end:\n%s", size[0], size[1], screen)
		}
		if wrong := fits(at.View(), size[0], size[1]); wrong != "" {
			t.Errorf("%dx%d: %s", size[0], size[1], wrong)
		}
	}
}

func TestB41ProfileScrollsToTheEndUnderTheUpdateLine(t *testing.T) {
	for _, size := range [][2]int{{80, 24}, {100, 30}} {
		m := boardOf(t, size[0], size[1])
		end := onScreen(keys(m, "G"), size[1])
		last := ""
		for i := 0; i < 10; i++ { // the last one a window without messages shows
			if name := fmt.Sprintf("rec-%02d", i); strings.Contains(end, name) {
				last = name
			}
		}
		if last == "" {
			t.Fatalf("%dx%d: no sessions:\n%s", size[0], size[1], end)
		}
		at, _ := m.Update(updateLine)
		for i := 0; i < 80; i++ {
			at = keys(at, "j")
		}
		for _, how := range []tea.Model{at, keys(at, "g", "G")} {
			screen := onScreen(how, size[1])
			if strings.Contains(screen, "more below") || !strings.Contains(screen, last) {
				t.Errorf("%dx%d: %s is out of reach:\n%s", size[0], size[1], last, screen)
			}
		}
	}
}

// B41 (b): long todos, a question, a warning and messages: never taller than
// the window while the text itself fits.
func TestB41LongTodosNeverMakeTheFrameTooTall(t *testing.T) {
	for _, length := range []int{100, 200} {
		text := func(i int) string { return longTodo(i)[:length] }
		for _, n := range []int{1, 2, 3, 4, 5, 8, 12, 20} {
			m := opened(t, listServer(t, n, text))
			m.StartOn(common.TodoTab)
			at := sized(m, 80, 24)
			for _, c := range listCases(common.TodoTab, n) {
				shown := c.inMode(t, at)
				for message, below := range messagesBelow {
					if wrong := fits(below(shown).View(), 80, 24); wrong != "" {
						t.Errorf("%d todos of %d, %s, %s: %s\n%s", n, length, c.name, message, wrong, ansi.Strip(below(shown).View()))
						return
					}
				}
			}
		}
	}
}

// logged is the Log of a made-up account with 30 sessions, over several days,
// on a subject of this name.
func logged(t *testing.T, name string) Model {
	t.Helper()
	var sessions []map[string]any
	for i := 0; i < 30; i++ {
		sessions = append(sessions, map[string]any{"id": i + 1, "habit_id": 1, "actual_seconds": 1500,
			"start_time": time.Now().Add(-time.Duration(i+1) * 13 * time.Hour).Format(time.RFC3339),
			"habits":     map[string]any{"name": name, "color": "#ff9e64"}})
	}
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rows := []map[string]any{}
		if r.URL.Path == "/rest/v1/sessions" {
			rows = sessions
		}
		_ = json.NewEncoder(w).Encode(rows)
	}))
	t.Cleanup(ts.Close)
	testhome.New(t)
	t.Setenv(api.EnvSupabaseURL, ts.URL)
	t.Setenv(api.EnvSupabaseAnonKey, "made-up-key")
	m := New(api.NewClientWithToken("test"))
	m.StartOn(common.LogTab)
	next, cmd := sized(m, 80, 24).Update(common.LogRefreshMsg{})
	next, _ = next.Update(cmd())
	return next.(Model)
}

// T5: at any size from 40x14 the selected session is on screen, and so are the
// field or question with its keys. From 12 lines it still draws.
func TestLogFitsNarrowWindows(t *testing.T) {
	step := 6
	if os.Getenv("TPOM_ALL_SIZES") != "" {
		step = 1
	}
	var widths []int
	for w := 40; w <= 100; w += step {
		widths = append(widths, w)
	}
	widths = append(widths, 49)
	modes := []struct {
		key  string
		want []string
	}{
		{"", []string{"[a] add", "navigate"}},
		{"a", []string{"Add: >", "[enter] save", "[esc] cancel"}},
		{"e", []string{"Edit: >", "[enter] save", "[esc] cancel"}},
		{"d", []string{`Delete "`, "[y] delete", "[x] cancel"}},
	}
	for _, name := range []string{"maths", strings.Repeat("n", 36), strings.Repeat("long ", 11) + "names", "数学と物理学の長い名前"} {
		m := logged(t, name)
		var at tea.Model = m
		moved := 0
		for _, cursor := range []int{0, 15, 29} {
			for ; moved < cursor; moved++ {
				at = keys(at, "j")
			}
			for _, mode := range modes {
				shown := at
				if mode.key != "" {
					shown = keys(at, mode.key)
				}
				bad := 0
				for _, width := range widths {
					for height := 12; height <= 40; height++ {
						now := sized(shown, width, height)
						view := now.View()
						screen := onScreen(now, height)
						if wrong := fits(view, width, height); height >= 14 && wrong != "" {
							t.Errorf("%q %dx%d, cursor %d, %q: %s\n%s", name, width, height, cursor, mode.key, wrong, screen)
							bad++
						}
						for _, want := range append([]string{"▸ "}, mode.want...) {
							if height >= 14 && !strings.Contains(words(screen)+" ", want) {
								t.Errorf("%q %dx%d, cursor %d, %q: %q is not on screen:\n%s", name, width, height, cursor, mode.key, want, screen)
								bad++
								break
							}
						}
						if bad > 0 {
							break
						}
					}
					if bad > 0 {
						break
					}
				}
			}
		}
	}
}
