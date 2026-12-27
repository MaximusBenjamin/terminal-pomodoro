package log

import (
	"strings"
	"testing"
)

func TestEditOfASessionDeletedElsewhere(t *testing.T) {
	a, c := newFakeAccount(t)
	maths := a.habit("maths", false)
	kept := a.session(maths, 600, daysAgo(2, 9, 0))
	gone := a.session(maths, 600, daysAgo(1, 9, 0))
	m := press(open(c), "e", "backspace")
	m.input.SetValue("5m maths 09:00 yesterday")
	a.remove(gone)
	m = press(m, "enter")
	s := screen(m)
	if m.IsEditing() || !strings.Contains(s, "⚠ That session was deleted elsewhere. Nothing was changed.") {
		t.Errorf("no message:\n%s", s)
	}
	if got := a.ids(); len(got) != 1 || got[0] != kept || len(m.sessions) != 1 || m.sessions[0].ID != kept {
		t.Errorf("server %v, list %v:\n%s", got, m.sessions, s)
	}

	// The normal change still works.
	m = press(m, "e")
	m.input.SetValue("5m maths 09:00 " + daysAgo(2, 9, 0).Format("2006-01-02"))
	m = press(m, "enter")
	if m.IsEditing() || a.row(kept).Actual != 300 || strings.Contains(screen(m), "⚠") {
		t.Errorf("a change of a session that is there:\n%s", screen(m))
	}
}
