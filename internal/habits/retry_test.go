package habits

import (
	"math/rand"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/api"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/common"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/testhome"
)

// B37: recovery by itself, whatever order the answers and the 5-second ticks
// come in while the connection comes and goes: there is never more than one
// tick under way, there is one while the last read failed, and once the server
// stays up the list arrives, the app is told, and the ticking stops.
func TestB37RetriesNeverStopAndNeverDouble(t *testing.T) {
	was := retryEvery
	retryEvery = time.Millisecond
	t.Cleanup(func() { retryEvery = was })
	var answer atomic.Int32 // 0 the list, else this status
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if code := int(answer.Load()); code != 0 {
			w.WriteHeader(code)
			return
		}
		w.Write([]byte(`[{"id":1,"name":"Maths","color":"#ff0000"}]`))
	}))
	t.Cleanup(srv.Close)
	testhome.New(t)
	t.Setenv(api.EnvSupabaseURL, srv.URL)
	t.Setenv(api.EnvSupabaseAnonKey, "test-key")

	for seed := range 300 {
		rng := rand.New(rand.NewSource(int64(seed)))
		m := New(api.NewClientWithToken("test"))
		var queue []tea.Msg
		failures, told := 0, 0
		var run func(tea.Cmd)
		run = func(cmd tea.Cmd) {
			if cmd == nil {
				return
			}
			switch msg := cmd().(type) {
			case tea.BatchMsg:
				for _, c := range msg {
					run(c)
				}
			case common.BackOnlineMsg:
				told++
			default:
				queue = append(queue, msg)
			}
		}
		deliver := func(i int) {
			msg := queue[i]
			queue = append(queue[:i], queue[i+1:]...)
			if loaded, ok := msg.(common.HabitsLoadedMsg); ok && loaded.Err != nil {
				failures++
			}
			var cmd tea.Cmd
			m, cmd = m.Update(msg)
			run(cmd)
		}
		ticks := func() (n int) {
			for _, msg := range queue {
				if _, ok := msg.(retryMsg); ok {
					n++
				}
			}
			return n
		}
		check := func(step int) {
			t.Helper()
			if n := ticks(); n > 1 || m.problem != "" && n != 1 {
				t.Fatalf("seed %d step %d: %d ticks under way, problem %q", seed, step, n, m.problem)
			}
		}
		answer.Store([]int32{0, 500, 503}[rng.Intn(3)])
		run(m.Init())
		for step := range 60 {
			switch r := rng.Intn(10); {
			case r == 0:
				answer.Store([]int32{0, 500, 503}[rng.Intn(3)])
			case r == 1:
				var cmd tea.Cmd
				m, cmd = m.Update(savedMsg{})
				run(cmd)
			case len(queue) > 0:
				deliver(rng.Intn(len(queue)))
			}
			check(step)
		}
		answer.Store(0)
		var cmd tea.Cmd
		m, cmd = m.Update(savedMsg{})
		run(cmd)
		for step := 0; len(queue) > 0; step++ {
			if step > 500 {
				t.Fatalf("seed %d: still busy: %v", seed, queue)
			}
			deliver(0)
			check(step)
		}
		if m.problem != "" || len(m.habits) != 1 || m.reading {
			t.Fatalf("seed %d: problem %q, %d subjects, reading %v", seed, m.problem, len(m.habits), m.reading)
		}
		if failures > 0 && told == 0 {
			t.Fatalf("seed %d: the app was never told it is back", seed)
		}
	}
}
