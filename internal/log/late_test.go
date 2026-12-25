package log

import (
	"math/rand"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/api"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/common"
)

// B37: answers come in any order. When the load begun last worked, the failure
// of an older one never says there is no connection.
func TestB37LateFailuresAreOldNews(t *testing.T) {
	for seed := range 500 {
		rng := rand.New(rand.NewSource(int64(seed)))
		m := New(api.NewClientWithToken("test"))
		m, _ = m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
		began := time.Now()
		n := 2 + rng.Intn(5)
		var order []string
		for _, i := range rng.Perm(n) {
			at := began.Add(time.Duration(i) * time.Second)
			if i == n-1 || rng.Intn(2) == 0 {
				m, _ = m.Update(sessionsLoadedMsg{sessions: []api.SessionWithHabit{{HabitName: "read", StartTime: time.Now()}}, at: at})
				order = append(order, "ok"+string(rune('0'+i)))
			} else {
				m, _ = m.Update(sessionsLoadedMsg{err: common.NoConnection, sessionsFailed: true, habitsFailed: true, at: at})
				order = append(order, "failed"+string(rune('0'+i)))
			}
		}
		// A failure counts only until the newest one has answered.
		last := -1
		for j, step := range order {
			if step == "ok"+string(rune('0'+n-1)) {
				last = j
			}
		}
		if strings.Contains(m.View(), common.NoConnection) {
			t.Fatalf("seed %d, newest answered %d of %v:\n%s", seed, last+1, order, m.View())
		}
	}
}
