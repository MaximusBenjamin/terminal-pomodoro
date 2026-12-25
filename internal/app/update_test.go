package app

import (
	"strings"
	"testing"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/api"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/testhome"
	tea "github.com/charmbracelet/bubbletea"
)

// The update notice is a boxed line under the tab content: it shows when
// there is room and never makes the view taller than without it.
func TestUpdateBannerFits(t *testing.T) {
	testhome.New(t)
	c, err := api.NewOfflineClient()
	if err != nil {
		t.Fatal(err)
	}
	for _, sz := range [][2]int{{158, 47}, {60, 20}, {40, 14}} {
		m := New(c)
		nm, _ := m.Update(tea.WindowSizeMsg{Width: sz[0], Height: sz[1]})
		base := nm.(Model).View()
		nm, _ = nm.Update(UpdateMsg("tpom v9.9.9 available - run: tpom update"))
		out := nm.(Model).View()
		if !strings.Contains(out, "v9.9.9") {
			t.Errorf("%v: banner missing", sz)
		}
		if strings.Count(out, "\n") > strings.Count(base, "\n") {
			t.Errorf("%v: banner made the view taller (%d > %d lines)", sz, strings.Count(out, "\n")+1, strings.Count(base, "\n")+1)
		}
	}
}
