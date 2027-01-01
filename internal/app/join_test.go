package app

import (
	"strings"
	"testing"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/common"
)

// The board does not ask for a finished timer while one runs.
func TestBoardDoesNotAskWhileTheTimerRuns(t *testing.T) {
	m, _ := signedInOn(t, true)
	const ask = "finish a timer & join"
	if v := viewOf(*m, common.BoardTab); !strings.Contains(v, ask) {
		t.Fatalf("idle:\n%s", v)
	}
	am := (*m).(Model)
	am.setTab(common.TimerTab)
	loaded, _ := am.Update(common.HabitsLoadedMsg{Habits: []common.Habit{{ID: 1, Name: "Maths"}}})
	next, _ := send(loaded, " ")
	t.Cleanup(func() { m := next.(Model); m.Close() })
	if !next.(Model).timer.IsRunning() {
		t.Fatal("the timer did not start")
	}
	if v := viewOf(next, common.BoardTab); strings.Contains(v, ask) {
		t.Errorf("running:\n%s", v)
	}
}
