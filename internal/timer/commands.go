package timer

import (
	"sync"
	"time"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/common"
	tea "github.com/charmbracelet/bubbletea"
)

// TickMsg is sent every second while the timer is running.
type TickMsg struct {
	Time time.Time
	gen  int // tick chain this tick belongs to (see Model.tickGen)
}

// tickCmd returns a command that ticks once after d, for tick chain gen. d is a
// second, or what is left of one after a pause.
func tickCmd(d time.Duration, gen int) tea.Cmd {
	return tea.Tick(d, func(t time.Time) tea.Msg {
		return TickMsg{Time: t, gen: gen}
	})
}

// remotePollEvery is how many remote ticks pass between live_state reads. The
// ticker fires every second (so the displayed remote clock advances smoothly),
// but we only hit the network every few seconds to discover a run started on
// another device and catch its transitions (pause/resume/stop).
const remotePollEvery = 3

// remoteTickMsg drives the cross-device remote-run display: it re-renders the
// derived clock each second and triggers a periodic live_state read.
type remoteTickMsg struct{}

// remoteLiveMsg carries the result of a live_state read. ok is false on a fetch
// error so the consumer keeps the currently-displayed value instead of flashing.
type remoteLiveMsg struct {
	ls *common.LiveState
	ok bool
}

// remoteTickCmd ticks every second to advance/refresh the remote-run display.
func remoteTickCmd() tea.Cmd {
	return tea.Tick(time.Second, func(time.Time) tea.Msg {
		return remoteTickMsg{}
	})
}

// fetchRemoteLiveCmd reads the live_state row off the render path (best-effort).
func fetchRemoteLiveCmd(c sessionClient) tea.Cmd {
	return func() tea.Msg {
		ls, err := c.GetLiveState()
		if err != nil {
			return remoteLiveMsg{ok: false}
		}
		return remoteLiveMsg{ls: ls, ok: true}
	}
}

// heartbeatInterval is how often (in ticks/seconds) a running timer bumps
// live_state.updated_at so a crashed client can be detected as stale by other
// devices. Kept well under the 150s stale window (see common.staleAfter) with a
// wide margin: consumers compare updated_at against their own wall clock, so a
// frequent bump keeps a live run from being mistaken for stale even under modest
// clock skew between devices. Cheap — one tiny PATCH every 10s while running.
const heartbeatInterval = 10

// liveQueue holds the writes of the live status, which are sent one at a time
// in the order they were made. A write is best-effort: a failure must never
// disrupt the local timer, so its result is discarded.
type liveQueue struct {
	send    sync.Mutex // held while writes are sent
	mu      sync.Mutex // guards waiting
	waiting []func() error
}

// add queues a write and returns the command that sends what waits. Bubble Tea
// runs commands on their own, so the keys never wait for it.
func (q *liveQueue) add(write func() error) tea.Cmd {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.waiting = append(q.waiting, write)
	return func() tea.Msg {
		q.drain()
		return nil
	}
}

// drain sends the waiting writes, from the front.
func (q *liveQueue) drain() {
	q.send.Lock()
	defer q.send.Unlock()
	for {
		q.mu.Lock()
		if len(q.waiting) == 0 {
			q.mu.Unlock()
			return
		}
		write := q.waiting[0]
		q.waiting = q.waiting[1:]
		q.mu.Unlock()
		_ = write()
	}
}

// empty reports whether no write waits to be sent.
func (q *liveQueue) empty() bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	return len(q.waiting) == 0
}

// idle reports whether nothing waits and nothing is being sent.
func (q *liveQueue) idle() bool {
	if q == nil {
		return true
	}
	if !q.send.TryLock() {
		return false
	}
	defer q.send.Unlock()
	return q.empty()
}
