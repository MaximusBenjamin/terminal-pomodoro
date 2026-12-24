package timer

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/common"
)

// slowLive records the writes of the live status in the order they arrive,
// each after a wait of its own.
type slowLive struct {
	fakeClient
	wait func() // before a write arrives
	mu   sync.Mutex
	got  []string
}

func (s *slowLive) arrive(format string, args ...any) error {
	s.wait()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.got = append(s.got, fmt.Sprintf(format, args...))
	return nil
}

func (s *slowLive) StartLiveState(habit, planned int, _ time.Time) error {
	return s.arrive("start %d %d", habit, planned)
}
func (s *slowLive) PutLiveState(state string, habit, planned int, _ time.Time, base int) error {
	return s.arrive("%s %d %d at %d", state, habit, planned, base)
}
func (s *slowLive) PatchLiveState(state string, _ *time.Time, base int) error {
	return s.arrive("%s at %d", state, base)
}
func (s *slowLive) SwitchLiveHabit(habit int) error { return s.arrive("switch %d", habit) }
func (s *slowLive) HeartbeatLiveState() error       { return s.arrive("beat") }
func (s *slowLive) ClearLiveState() error           { return s.arrive("idle") }

// writes is what arrived, without the heartbeats: one is left out while
// another write waits.
func (s *slowLive) writes() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.DeleteFunc(slices.Clone(s.got), func(w string) bool { return w == "beat" })
}

// sideBySide runs a command as Bubble Tea does: on its own, a batch's too.
func sideBySide(cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	go func() {
		if batch, ok := cmd().(tea.BatchMsg); ok {
			for _, c := range batch {
				sideBySide(c)
			}
		}
	}()
}

// atOnce runs a command's writes before the next key. A tick that takes its
// second is left behind.
func atOnce(cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	done := make(chan tea.Msg, 1)
	go func() { done <- cmd() }()
	select {
	case msg := <-done:
		if batch, ok := msg.(tea.BatchMsg); ok {
			for _, c := range batch {
				atOnce(c)
			}
		}
	case <-time.After(50 * time.Millisecond):
	}
}

// play presses keys ("tick" is a counted second) and hands each command on.
func play(s *slowLive, keys []string, run func(tea.Cmd)) {
	var m Model
	m = Model{client: s, plannedMinutes: 5}
	m.SetHabits([]common.Habit{alpha, beta, gamma})
	for _, k := range keys {
		var msg tea.Msg = tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)}
		if k == "tick" {
			msg = TickMsg{gen: m.tickGen}
		}
		var cmd tea.Cmd
		m, cmd = m.Update(msg)
		run(cmd)
	}
}

// eachRow runs f for n rows, 100 at a time.
func eachRow(n int, f func(i int)) {
	var wg sync.WaitGroup
	limit := make(chan struct{}, 100)
	for i := range n {
		limit <- struct{}{}
		wg.Add(1)
		go func() {
			defer func() { <-limit; wg.Done() }()
			f(i)
		}()
	}
	wg.Wait()
}

// B35: however long each write takes, the writes arrive in the order of the
// keys.
func TestB35LiveStatusInTheOrderOfTheKeys(t *testing.T) {
	const seed = 35
	r := rand.New(rand.NewPCG(seed, 0))
	var rows [][]string
	for range 2000 {
		keys := []string{" "}
		for range 2 + r.IntN(10) {
			switch k := []string{" ", " ", "j", "k", "s", "r", "x", "y", "tick"}[r.IntN(9)]; k {
			case "tick":
				for range 1 + r.IntN(15) {
					keys = append(keys, k)
				}
			default:
				keys = append(keys, k)
			}
		}
		rows = append(rows, keys)
	}

	// What each row writes when every write arrives before the next key.
	want := make([][]string, len(rows))
	eachRow(len(rows), func(i int) {
		s := &slowLive{wait: func() {}}
		play(s, rows[i], atOnce)
		want[i] = s.writes()
	})

	got := make([]*slowLive, len(rows))
	eachRow(len(rows), func(i int) {
		s := &slowLive{wait: func() { time.Sleep(time.Duration(rand.IntN(2000)) * time.Microsecond) }}
		got[i] = s
		play(s, rows[i], sideBySide)
		for deadline := time.Now().Add(10 * time.Second); len(s.writes()) < len(want[i]) && time.Now().Before(deadline); {
			time.Sleep(time.Millisecond)
		}
	})
	wrong, first := 0, ""
	for i, s := range got {
		if w := s.writes(); !slices.Equal(w, want[i]) {
			wrong++
			if first == "" {
				first = fmt.Sprintf("keys %q\narrived %s\nwant    %s", strings.Join(rows[i], ","), strings.Join(w, "; "), strings.Join(want[i], "; "))
			}
		}
	}
	if wrong > 0 {
		t.Errorf("seed %d: %d of %d rows arrived out of order, first:\n%s", seed, wrong, len(rows), first)
	}
}

// B35: keys do not wait for a write, and a heartbeat is left out while another
// write waits.
func TestB35KeysNeverWait(t *testing.T) {
	gate := make(chan struct{})
	s := &slowLive{wait: func() { <-gate }}
	m := Model{client: s, plannedMinutes: 25, habit: common.Habit{ID: 1}}
	began := time.Now()
	var cmd tea.Cmd
	for _, msg := range []tea.Msg{" ", "tick", 35, " ", " "} {
		switch v := msg.(type) {
		case string:
			if v != "tick" {
				m, cmd = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(v)})
				sideBySide(cmd)
				continue
			}
		case int:
			for range v {
				m, cmd = m.Update(TickMsg{gen: m.tickGen})
				sideBySide(cmd)
			}
		}
	}
	if took := time.Since(began); took > time.Second {
		t.Fatalf("keys waited %v", took)
	}
	close(gate)
	time.Sleep(200 * time.Millisecond)
	s.mu.Lock()
	defer s.mu.Unlock()
	beats := 0
	for _, w := range s.got {
		if w == "beat" {
			beats++
		}
	}
	if beats > 1 {
		t.Errorf("%d heartbeats piled up: %v", beats, s.got)
	}
}
