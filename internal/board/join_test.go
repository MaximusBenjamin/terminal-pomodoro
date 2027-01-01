package board

import (
	"strings"
	"testing"
	"time"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/common"
)

// Before a first session the board says that finishing a timer puts you on it,
// and says nothing of the kind while a timer runs, here or elsewhere.
func TestHowToJoin(t *testing.T) {
	const ask = "finish a timer & join"
	for _, width := range []int{90, 34} {
		m := board(t, &fakeClient{members: crowd(5, 0)}, width, 30)
		m.SetChoice(common.Listed)
		if v := screen(t, m); !strings.Contains(v, ask) || strings.Contains(v, "log a session") {
			t.Errorf("width %d, no timer:\n%s", width, v)
		}
		m.SetTiming(true)
		if v := screen(t, m); strings.Contains(v, ask) {
			t.Errorf("width %d, a timer runs:\n%s", width, v)
		}
		m.SetChoice(common.Hidden)
		if v := screen(t, m); !strings.Contains(v, onlyYou) {
			t.Errorf("width %d, hidden and a timer runs:\n%s", width, v)
		}
		m.SetChoice(common.Listed)
		m.SetTiming(false)
		for _, pg := range m.pages {
			for i := range pg.Rows {
				if pg.Rows[i].IsMe {
					since := time.Now()
					pg.Rows[i].StudyingSince = &since
				}
			}
		}
		if v := screen(t, m); strings.Contains(v, ask) {
			t.Errorf("width %d, a timer runs on another device:\n%s", width, v)
		}
	}
}
