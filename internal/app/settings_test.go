package app

import (
	"reflect"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/api"
)

// A leeway that could not be saved goes back, in Stats too, also when another
// tab is open by then.
func TestRefusedLeewayGoesBackInStats(t *testing.T) {
	s := newAccount(t)
	a, err := api.NewClient()
	if err != nil {
		t.Fatal(err)
	}
	var m tea.Model = sized(New(a), 80, 24)
	m = keys(m, "h") // Settings
	m, cmd := send(m, "+")
	m = keys(m, "h") // Log
	s.set("error")
	// The write and the stats reload that came with the key.
	for _, c := range cmd().(tea.BatchMsg) {
		m, _ = m.Update(c())
	}
	am := m.(Model)
	stats := reflect.ValueOf(am.stats).FieldByName("leeway").Int()
	if am.settings.Leeway() != 0 || stats != 0 {
		t.Errorf("Settings shows %d, Stats uses %d", am.settings.Leeway(), stats)
	}
}
