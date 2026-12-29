package board

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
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
		"with a gap":          {5, 3, 90, []string{"1 min to #2"}, nil, false},
		"with a gap, narrow":  {5, 3, 34, []string{"1 min to #2"}, nil, false},
		"first of all":        {1, 1, 90, []string{"You are the first one this week."}, nil, true},
		"no hours yet":        {5, 0, 90, nil, []string{"log a session to join"}, true},
		"no hours, narrow":    {5, 0, 30, nil, []string{"log a session to join"}, false},
		"long board, a gap":   {45, 12, 90, []string{"1 min to #11"}, nil, false},
		"top of a long board": {45, 1, 90, nil, []string{" to #"}, true},
	} {
		m := board(t, &fakeClient{members: crowd(c.n, c.mine)}, c.width, 30)
		plain := func() string { return screen(t, m) }
		if strings.Contains(plain(), hiddenText) {
			t.Errorf("%s: says it before the settings are read:\n%s", name, plain())
		}
		m.SetHidden(true)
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
		m.SetHidden(false)
		if strings.Contains(plain(), hiddenText) {
			t.Errorf("%s: listed and still says it:\n%s", name, plain())
		}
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
