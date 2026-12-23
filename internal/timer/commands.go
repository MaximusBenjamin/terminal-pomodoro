package timer

import (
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

// writeLiveStateCmd runs a best-effort live_state write off the render/tick path.
// Bubble Tea runs commands in their own goroutine, so this never blocks the UI.
// The result is intentionally discarded: live sync is best-effort and a failure
// must never disrupt the local timer.
func writeLiveStateCmd(fn func() error) tea.Cmd {
	return func() tea.Msg {
		_ = fn()
		return nil
	}
}
