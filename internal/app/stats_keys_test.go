package app

import (
	"regexp"
	"strings"
	"testing"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/common"
	tea "github.com/charmbracelet/bubbletea"
)

// A g that was pressed before leaving Stats does not make a gg with one after.
func TestALoneGIsForgottenWhenStatsIsLeft(t *testing.T) {
	idle, _ := withTwoHours(t)
	a := sized(idle, 80, 24).(Model)
	a.activeTab = common.StatsTab
	m := loadStats(a)
	m = keys(m, "G", "g", "h")
	// Coming back, the tab is told to read again.
	m, cmd := send(m, "l")
	m, _ = m.Update(cmd())
	before := words(onScreen(m, 24))
	if after := words(onScreen(keys(m, "g"), 24)); after != before {
		t.Errorf("one g after coming back moved:\n%s", after)
	}
}

func TestTheQuitQuestionLeavesTheHeatmapInView(t *testing.T) {
	idle, _ := withTwoHours(t)
	running, wait := ticks(t, idle)
	a := wait(running, 60).(Model)
	a.activeTab = common.StatsTab
	var m tea.Model = loadStats(a)
	screen := onScreen(keys(m, "q"), 24)
	day := func(letter string) bool {
		return regexp.MustCompile(`│ +` + letter + `[ ·░▒▓■]*│`).MatchString(screen)
	}
	if !strings.Contains(screen, "Quit with a session") || !day("M") || !day("S") {
		t.Errorf("the week's last day is out of view:\n%s", screen)
	}
}
