package board

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

// settle hands m the answer to cmd and to whatever that asks for in turn.
func settle(m Model, cmd tea.Cmd) Model {
	if cmd == nil {
		return m
	}
	switch msg := runQuick(cmd).(type) {
	case nil:
	case tea.BatchMsg:
		for _, c := range msg {
			m = settle(m, c)
		}
	default:
		m, cmd = m.Update(msg)
		return settle(m, cmd)
	}
	return m
}

// The line below the board agrees with your row as soon as that changes: after
// a session saved here, and after a read that finds one from another device.
func TestPreviewFollowsYourRow(t *testing.T) {
	for name, reread := range map[string]func(Model) tea.Cmd{
		"saved here":  Model.SessionChanged,
		"read again":  Model.Refresh,
		"by the poll": Model.load,
	} {
		f := everyone()
		f.members[0].Days = map[string]float64{}
		p := f.profiles["id-Alex"]
		p.TotalHours = 0
		f.profiles["id-Alex"] = p
		m := loaded(f)
		m = settle(m, m.loadProfile("id-Alex"))
		if v := m.View(); !strings.Contains(v, " 0h total") {
			t.Fatalf("%s: no preview:\n%s", name, v)
		}

		f.members[0].Days = map[string]float64{"2026-12-16": 5.0 / 60}
		p.TotalHours = 5.0 / 60
		f.profiles["id-Alex"] = p
		m = settle(m, reread(m))
		if v := m.View(); !strings.Contains(v, "0.1h total") || strings.Contains(v, " 0h total") {
			t.Errorf("%s:\n%s", name, v)
		}
		asked := len(f.opened)
		if settle(m, reread(m)); len(f.opened) != asked && name != "saved here" {
			t.Errorf("%s: an unchanged row read the profile again", name)
		}
	}
}
