package app

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/api"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/common"
)

// These tests drive the whole app against a made-up account with many
// subjects and todos, using only what the app already offered before the
// lists scrolled: they run on the old code too.

// listServer reads n subjects and n todos and refuses every change, so that a
// warning can be brought on screen at any moment.
func listServer(t *testing.T, n int, todoText func(int) string) *api.Client {
	t.Helper()
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		rows := []map[string]interface{}{}
		for i := 0; i < n; i++ {
			switch r.URL.Path {
			case "/rest/v1/habits":
				rows = append(rows, map[string]interface{}{"id": i + 1, "name": fmt.Sprintf("item-%03d", i), "color": "#ff9e64"})
			case "/rest/v1/todos":
				rows = append(rows, map[string]interface{}{"id": i + 1, "text": todoText(i),
					"effective_date": api.EffectiveDate(time.Now().Local()).Format("2006-01-02"), "created_at": time.Now().Format(time.RFC3339)})
			}
		}
		_ = json.NewEncoder(w).Encode(rows)
	}))
	t.Cleanup(ts.Close)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv(api.EnvSupabaseURL, ts.URL)
	t.Setenv(api.EnvSupabaseAnonKey, "made-up-key")
	return api.NewClientWithToken("test")
}

// opened is New with the subjects and todos read, as after Init.
func opened(t *testing.T, c *api.Client) Model {
	t.Helper()
	habits, err := c.ListHabits()
	if err != nil {
		t.Fatal(err)
	}
	var m tea.Model = New(c)
	m, _ = m.Update(common.HabitsLoadedMsg{Habits: habits})
	m, cmd := m.Update(common.TodoRefreshMsg{})
	m, _ = m.Update(cmd())
	return m.(Model)
}

func shortTodo(i int) string { return fmt.Sprintf("item-%03d", i) }

// longTodo is 200 characters.
func longTodo(i int) string {
	return (shortTodo(i) + strings.Repeat(" word", 40))[:200]
}

// send hands the app one key and returns the command it gave.
func send(m tea.Model, key string) (tea.Model, tea.Cmd) {
	msg := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(key)}
	switch key {
	case "enter":
		msg = tea.KeyMsg{Type: tea.KeyEnter}
	case "ctrl+c":
		msg = tea.KeyMsg{Type: tea.KeyCtrlC}
	case " ":
		msg = tea.KeyMsg{Type: tea.KeySpace, Runes: []rune(" ")}
	}
	return m.Update(msg)
}

func keys(m tea.Model, ks ...string) tea.Model {
	for _, k := range ks {
		m, _ = send(m, k)
	}
	return m
}

// onScreen is what a terminal of this height shows of the view: when it is
// too tall, the top lines are lost.
func onScreen(m tea.Model, height int) string {
	lines := strings.Split(ansi.Strip(m.View()), "\n")
	return strings.Join(lines[max(0, len(lines)-height):], "\n")
}

// words drops the frame and joins wrapped lines, so that a text is found
// however it was wrapped.
func words(screen string) string {
	return strings.Join(strings.Fields(strings.NewReplacer("│", " ").Replace(screen)), " ")
}

type listCase struct {
	name string
	// keys puts a warning (the answer to fail, held back) and a mode on screen.
	fail []string
	mode []string
	want []string
}

func listCases(tab common.Tab, n int) []listCase {
	save := []string{"[enter] save", "[esc] cancel"}
	if tab == common.HabitsTab {
		fail := []string{"a", "z", "enter"}
		out := []listCase{{"adding", fail, []string{"a"}, []string{"New: >", "⚠ Failed to add habit", "[esc] back"}}}
		if n > 0 {
			out = append(out, listCase{"asking", fail, []string{"d"}, []string{"Archive \"item-", "[y] archive", "[x] cancel", "⚠ Failed to add habit"}})
		}
		return out
	}
	if n == 0 {
		return []listCase{{"adding", []string{"a", "z", "enter"}, []string{"a"}, append([]string{"New: >", "⚠ Failed to add"}, save...)}}
	}
	fail := []string{" "}
	return []listCase{
		{"adding", fail, []string{"a"}, append([]string{"New: >", "⚠ Failed to toggle"}, save...)},
		{"editing", fail, []string{"e"}, append([]string{"Edit: >", "⚠ Failed to toggle"}, save...)},
		{"asking", fail, []string{"d"}, []string{"Delete \"item-", "[y] delete", "[x] cancel", "⚠ Failed to toggle"}},
	}
}

// inMode opens the mode with the warning showing.
func (c listCase) inMode(t *testing.T, m tea.Model) tea.Model {
	t.Helper()
	m = keys(m, c.fail[:len(c.fail)-1]...)
	m, cmd := send(m, c.fail[len(c.fail)-1])
	m = keys(m, c.mode...)
	m, _ = m.Update(cmd())
	return m
}

var listCounts = []int{0, 1, 12, 13, 14, 15, 16, 17, 30, 100}

var listTabs = map[string]common.Tab{"habits": common.HabitsTab, "todo": common.TodoTab}

// checkLists is cases B39 and B40: below is what puts messages under the tab.
func checkLists(t *testing.T, sizes [][2]int, long bool, below func(tea.Model) tea.Model) {
	for name, tab := range listTabs {
		text := shortTodo
		if long {
			if tab != common.TodoTab {
				continue
			}
			text = longTodo
		}
		for _, n := range listCounts {
			m := opened(t, listServer(t, n, text))
			m.StartOn(tab)
			for _, size := range sizes {
				for _, cursor := range []int{0, n / 2, n - 1} {
					if cursor < 0 || cursor >= max(1, n) {
						continue
					}
					// A 40x12 window holds what is under the list and one "more"
					// line, not two: the middle of a long list does not fit.
					if size[1] == 12 && n > 1 && cursor == n/2 {
						continue
					}
					var at tea.Model = m
					at, _ = at.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
					for i := 0; i < cursor; i++ {
						at = keys(at, "j")
					}
					for _, c := range listCases(tab, n) {
						shown := c.inMode(t, at)
						if below != nil {
							shown = below(shown)
						}
						screen := onScreen(shown, size[1])
						want := c.want
						if n > 0 {
							item := fmt.Sprintf("item-%03d", cursor)
							if tab == common.TodoTab {
								item = "[ ] " + item
							}
							want = append([]string{"▸ " + item}, want...)
						}
						for _, w := range want {
							if !strings.Contains(words(screen), w) {
								t.Errorf("%s %dx%d, %d items, cursor %d, %s: %q is not on screen:\n%s", name, size[0], size[1], n, cursor, c.name, w, screen)
								return
							}
						}
					}
				}
			}
		}
	}
}

func TestB39ListsKeepTheBottomOnScreen(t *testing.T) {
	checkLists(t, [][2]int{{80, 24}, {158, 47}, {40, 12}}, false, nil)
}

func TestB39LongTodos(t *testing.T) {
	checkLists(t, [][2]int{{80, 24}, {158, 47}}, true, nil)
}

// B39: in a small window much does not fit. It must still draw, no wider
// than the window.
func TestB39SmallWindows(t *testing.T) {
	for name, tab := range listTabs {
		for _, text := range []func(int) string{shortTodo, longTodo} {
			for _, n := range []int{0, 1, 17} {
				m := opened(t, listServer(t, n, text))
				m.StartOn(tab)
				for _, size := range [][2]int{{40, 12}, {20, 6}, {5, 3}} {
					var at tea.Model = m
					at, _ = at.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
					for i := 0; i < n/2; i++ {
						at = keys(at, "j")
					}
					for _, c := range listCases(tab, n) {
						shown := c.inMode(t, at)
						for message, below := range messagesBelow {
							for _, line := range strings.Split(below(shown).View(), "\n") {
								if size[0] == 40 && ansi.StringWidth(line) > size[0] {
									t.Errorf("%s %d items, %s, %s: %d columns in %d", name, n, c.name, message, ansi.StringWidth(line), size[0])
								}
							}
						}
					}
				}
			}
		}
	}
}

// B39: the text field is narrow enough to stay on one line, also after the
// window shrinks.
func TestB39FieldFitsTheWindow(t *testing.T) {
	for name, tab := range listTabs {
		m := opened(t, listServer(t, 0, shortTodo))
		m.StartOn(tab)
		var at tea.Model = m
		at, _ = at.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
		at = keys(at, "a")
		for i := 0; i < 39; i++ {
			at = keys(at, "x")
		}
		at = keys(at, "Z")
		at, _ = at.Update(tea.WindowSizeMsg{Width: 40, Height: 12})
		field := 0
		screen := onScreen(at, 12)
		for _, line := range strings.Split(screen, "\n") {
			if strings.Contains(line, "xx") {
				field++
			}
		}
		if field != 1 || !strings.Contains(screen, "xZ") {
			t.Errorf("%s: the field takes %d lines:\n%s", name, field, screen)
		}
	}
}

// B40: a tab that still fits above a message does not move, also when blank
// lines at its end are cut off.
func TestB40TabThatFitsStaysPut(t *testing.T) {
	m := opened(t, listServer(t, 3, shortTodo))
	var at tea.Model = m
	at, _ = at.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	for _, tab := range []common.Tab{common.TimerTab, common.TodoTab, common.HabitsTab, common.LogTab} {
		a := at.(Model)
		a.StartOn(tab)
		before := strings.Split(onScreen(a, 24), "\n")
		after := strings.Split(onScreen(messagesBelow["update line"](a), 24), "\n")
		for i := range before {
			if i > 0 && strings.Contains(after[i], "╭") { // the message's box
				break
			}
			if before[i] != after[i] {
				t.Errorf("tab %d, line %d: %q became %q", tab, i, before[i], after[i])
			}
		}
	}
}

// The messages that can stand under a tab. The quit question needs a run.
var messagesBelow = map[string]func(tea.Model) tea.Model{
	"update line": func(m tea.Model) tea.Model {
		m, _ = m.Update(UpdateMsg("tpom v9.9.9 available - run: tpom update"))
		return m
	},
	"notice": func(m tea.Model) tea.Model {
		a := m.(Model)
		a.SetNotice("Signed in as made-up")
		return a
	},
	"quit question": func(m tea.Model) tea.Model {
		a := m.(Model)
		a.quitConfirm = true
		return a
	},
}

func TestB40ListsWithAMessageBelow(t *testing.T) {
	for name, below := range messagesBelow {
		t.Run(name, func(t *testing.T) {
			checkLists(t, [][2]int{{80, 24}, {158, 47}}, false, below)
			checkLists(t, [][2]int{{80, 24}, {158, 47}}, true, below)
		})
	}
}

func TestB40LogWithAMessageBelow(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", t.TempDir())
	c, err := api.NewOfflineClient()
	if err != nil {
		t.Fatal(err)
	}
	id, err := c.AddHabit("maths", "#ff9e64")
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now().Add(-100 * time.Hour)
	var sessions []api.NewSession
	for i := 0; i < 60; i++ {
		sessions = append(sessions, api.NewSession{HabitID: id, ActualSeconds: 600, Start: start.Add(time.Duration(i) * time.Hour)})
	}
	if err := c.KeepSessions(sessions); err != nil {
		t.Fatal(err)
	}
	m := New(c)
	m.StartOn(common.LogTab)
	for _, size := range [][2]int{{80, 24}, {158, 47}} {
		var at tea.Model = m
		at, _ = at.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		at, cmd := at.Update(common.LogRefreshMsg{})
		at, _ = at.Update(cmd())
		// Text that is refused brings the warning.
		at = keys(at, "a", "z", "enter")
		for name, below := range messagesBelow {
			screen := onScreen(below(at), size[1])
			for _, w := range []string{"▸ ", "Add: >", "⚠", "[enter] save", "[esc] cancel"} {
				if !strings.Contains(words(screen)+" ", w) {
					t.Errorf("%s %dx%d: %q is not on screen:\n%s", name, size[0], size[1], w, screen)
				}
			}
		}
	}
}
