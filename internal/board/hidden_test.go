package board

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/common"
)

const hiddenText = "Only you see this row"

// Hidden from the public board, your own row says so: beside it, or under the
// board when the gap to the next rank stands there or there is no room.
func TestHiddenRowSaysOnlyYouSeeIt(t *testing.T) {
	for name, c := range map[string]struct {
		n, mine, width int
		also           []string
		not            []string
		beside         bool
	}{
		"with a gap":          {5, 3, 90, []string{"<0.1h to #2"}, nil, false},
		"with a gap, narrow":  {5, 3, 34, []string{"<0.1h to #2"}, nil, false},
		"first of all":        {1, 1, 90, []string{"You are the first one this week."}, nil, true},
		"no hours yet":        {5, 0, 90, nil, []string{"finish a timer & join"}, true},
		"no hours, narrow":    {5, 0, 30, nil, []string{"finish a timer & join"}, false},
		"long board, a gap":   {45, 12, 90, []string{"<0.1h to #11"}, nil, false},
		"top of a long board": {45, 1, 90, nil, []string{" to #"}, true},
	} {
		m := board(t, &fakeClient{members: crowd(c.n, c.mine)}, c.width, 30)
		plain := func() string { return screen(t, m) }
		if strings.Contains(plain(), hiddenText) {
			t.Errorf("%s: says it before the settings are read:\n%s", name, plain())
		}
		m.SetChoice(common.Hidden)
		v := plain()
		if strings.Count(v, hiddenText) != 1 {
			t.Errorf("%s: lacks %q:\n%s", name, hiddenText, v)
		}
		for _, s := range c.also {
			if !strings.Contains(v, s) {
				t.Errorf("%s: lacks %q:\n%s", name, s, v)
			}
		}
		for _, s := range c.not {
			if strings.Contains(v, s) {
				t.Errorf("%s: shows %q:\n%s", name, s, v)
			}
		}
		for _, line := range strings.Split(v, "\n") {
			if strings.Contains(line, hiddenText) && strings.Contains(line, "(you)") != c.beside && c.width > 40 {
				t.Errorf("%s: beside your row %v, want %v:\n%s", name, !c.beside, c.beside, v)
			}
		}
		m.SetChoice(common.Listed)
		if strings.Contains(plain(), hiddenText) {
			t.Errorf("%s: listed and still says it:\n%s", name, plain())
		}
	}
}

// Not known whether you are on the board: the note says so where "Only you see
// this row" or how to join stood, and the table stays as it is.
func TestBoardNoteWhileNotKnown(t *testing.T) {
	sameNote := strings.NewReplacer(hiddenText, "NOTE", "finish a timer & join", "NOTE",
		"checking who sees you", "NOTE", "who sees you: unknown", "NOTE")
	for _, size := range [][2]int{{80, 24}, {60, 20}, {40, 20}} {
		for _, mine := range []int{0, 1, 3, 12} {
			for _, was := range []common.Choice{common.Hidden, common.Listed} {
				m := board(t, &fakeClient{members: crowd(45, mine)}, size[0], size[1])
				m.SetChoice(was)
				before := screen(t, m)
				note := was == common.Hidden || mine == 0
				for choice, text := range map[common.Choice]string{common.Checking: "checking who sees you", common.Unchecked: "who sees you: unknown"} {
					m.SetChoice(choice)
					got := screen(t, m)
					if strings.Contains(got, text) != note || strings.Contains(got, hiddenText) || strings.Contains(got, "finish a timer") ||
						sameNote.Replace(got) != sameNote.Replace(before) {
						t.Errorf("%v, place %d, was %v, now %v:\n%s\nwas:\n%s", size, mine, was, choice, got, before)
					}
				}
				if m.SetChoice(was); screen(t, m) != before {
					t.Errorf("%v, place %d: not back to:\n%s", size, mine, before)
				}
			}
		}
	}
	// Nothing read yet: whoever is not known to be on the board is not told how
	// to join it.
	m := New(&fakeClient{members: crowd(5, 0)})
	m.width, m.height = 74, 18
	m, _ = m.Update(m.load()())
	if v := m.View(); strings.Contains(v, "finish a timer") || !strings.Contains(v, "checking who sees you") {
		t.Errorf("before the settings are read:\n%s", v)
	}
}

func TestOfflineBoardSaysWhoIsOnIt(t *testing.T) {
	m := New(&fakeClient{offline: true})
	m.width, m.height = 80, 24
	v := strings.Join(strings.Fields(ansi.Strip(m.View())), " ")
	for _, s := range []string{"The public board", "People who chose to be on it,"} {
		if !strings.Contains(v, s) {
			t.Errorf("lacks %q:\n%s", s, m.View())
		}
	}
	if strings.Contains(v, "friends") || strings.Contains(v, "Everyone using tpom") {
		t.Errorf("old text:\n%s", m.View())
	}
}
