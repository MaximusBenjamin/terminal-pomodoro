package common_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/api"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/common"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/habits"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/testhome"
	tea "github.com/charmbracelet/bubbletea"
)

// The six colours tpom had before there were twelve.
var firstSix = []string{"#ff9e64", "#bb9af7", "#9ece6a", "#e0af68", "#7dcfff", "#f7768e"}

// tab is the Habits tab on an offline file in an empty home folder.
type tab struct {
	t *testing.T
	c *api.Client
	m habits.Model
}

func newTab(t *testing.T) *tab {
	t.Helper()
	testhome.New(t)
	t.Setenv(api.EnvSupabaseURL, "http://127.0.0.1:1")
	t.Setenv(api.EnvSupabaseAnonKey, "made-up-key")
	c, err := api.NewOfflineClient()
	if err != nil {
		t.Fatal(err)
	}
	return &tab{t: t, c: c, m: habits.New(c)}
}

// press sends a key and returns its command without running it.
func (a *tab) press(key string) tea.Cmd {
	msg := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(key)}
	if key == "enter" {
		msg = tea.KeyMsg{Type: tea.KeyEnter}
	}
	var cmd tea.Cmd
	a.m, cmd = a.m.Update(msg)
	return cmd
}

// finish runs a command and everything that follows from it.
func (a *tab) finish(cmd tea.Cmd) {
	for cmd != nil {
		a.m, cmd = a.m.Update(cmd())
	}
}

// typeName opens the field, types a name and presses enter.
func (a *tab) typeName(name string) tea.Cmd {
	a.press("a")
	a.press(name)
	return a.press("enter")
}

// add adds subjects s<from>..s<to>, one after the other. The names sort in
// the order they were added in.
func (a *tab) add(from, to int) {
	for i := from; i <= to; i++ {
		a.finish(a.typeName(fmt.Sprintf("s%02d", i)))
	}
}

// archive archives the subject on line i of the list.
func (a *tab) archive(i int) {
	for range a.m.Habits() { // back to the top
		a.press("k")
	}
	for range len(a.m.Habits()) + i {
		a.press("j")
	}
	a.press("d")
	a.finish(a.press("y"))
}

// colours of the active subjects, by name.
func (a *tab) colours() []string {
	a.t.Helper()
	hs, err := a.c.ListHabits()
	if err != nil {
		a.t.Fatal(err)
	}
	out := make([]string, len(hs))
	for i, h := range hs {
		out[i] = h.Color
	}
	return out
}

func wantAllDifferent(t *testing.T, colours []string) {
	t.Helper()
	seen := map[string]int{}
	for i, c := range colours {
		if j, ok := seen[strings.ToLower(c)]; ok {
			t.Errorf("subjects %d and %d are both %s: %v", j+1, i+1, c, colours)
		}
		seen[strings.ToLower(c)] = i
	}
}

func TestB10TwelveSubjectsInTheTabGetTwelveColours(t *testing.T) {
	a := newTab(t)
	a.add(1, 12)
	got := a.colours()
	if len(got) != 12 {
		t.Fatalf("%d subjects: %v", len(got), got)
	}
	wantAllDifferent(t, got)
	if strings.Join(got[:6], " ") != strings.Join(firstSix, " ") {
		t.Errorf("first six = %v, want %v", got[:6], firstSix)
	}

	// The thirteenth takes one of the least used.
	used := map[string]int{}
	for _, c := range got {
		used[c]++
	}
	a.add(13, 13)
	c := a.colours()[12]
	for other, n := range used {
		if n < used[c] {
			t.Errorf("13th is %s, used %d times; %s only %d", c, used[c], other, n)
		}
	}
}

func TestB10NoEqualColoursAfterArchivingTwo(t *testing.T) {
	a := newTab(t)
	a.add(1, 6)
	a.archive(3)
	a.archive(1)
	if n := len(a.colours()); n != 4 {
		t.Fatalf("%d active subjects after archiving two of six", n)
	}
	a.add(7, 7)
	wantAllDifferent(t, a.colours())
	a.add(8, 8)
	wantAllDifferent(t, a.colours())
}

func TestB10AddsNotYetInTheListCount(t *testing.T) {
	a := newTab(t)
	var waiting []tea.Cmd
	for i := 1; i <= 12; i++ {
		waiting = append(waiting, a.typeName(fmt.Sprintf("s%02d", i)))
	}
	for _, cmd := range waiting {
		a.finish(cmd)
	}
	wantAllDifferent(t, a.colours())
}

// --- unit tests of the palette ---

func TestB10Palette(t *testing.T) {
	want := append(append([]string{}, firstSix...), "#5b6ee1", "#8c9440", "#d7ff5f", "#41a6b5", "#c2447e", "#ad5fff")
	if strings.Join(common.SubjectColors, " ") != strings.Join(want, " ") {
		t.Errorf("palette = %v", common.SubjectColors)
	}
}

func TestB10NextColor(t *testing.T) {
	p := common.SubjectColors
	twice := append(append([]string{}, p...), p...)
	for name, tc := range map[string]struct {
		used []string
		want string
	}{
		"nothing used":            {nil, p[0]},
		"first free, not nth":     {[]string{p[0], p[2], p[3]}, p[1]},
		"case is ignored":         {[]string{strings.ToUpper(p[0])}, p[1]},
		"other colours ignored":   {[]string{"#000000", "", p[0]}, p[1]},
		"all used once":           {p, p[0]},
		"all used, some twice":    {append(append([]string{}, p...), p[0], p[1]), p[2]},
		"the least used":          {append(append([]string{}, twice[:15]...), twice[16:]...), p[3]},
		"earliest of equal least": {twice, p[0]},
	} {
		if got := common.NextColor(tc.used); got != tc.want {
			t.Errorf("%s: NextColor(%v) = %s, want %s", name, tc.used, got, tc.want)
		}
	}
}
