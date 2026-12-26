package timer

import (
	"fmt"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/api"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/common"
	tea "github.com/charmbracelet/bubbletea"
)

// The timer's side of the notes on this computer (api/runs.go).

// elsewhere refuses a second running timer.
const elsewhere = "A timer is already running in another tpom window."

// takeRunning takes the lock of the one running timer of this computer, or
// says why this one does not start.
func (m *Model) takeRunning() bool {
	unlock, ok := m.client.LockRunning()
	if !ok {
		m.lastErr = elsewhere
		return false
	}
	m.unlock = unlock
	return true
}

// mayPublish reports whether the live status is this window's to write: no
// timer runs in another one, whose status it then is.
func (m Model) mayPublish() bool {
	if m.unlock != nil {
		return true
	}
	unlock, ok := m.client.LockRunning()
	if ok {
		unlock()
	}
	return ok
}

// publish queues a write of the live status, if that is this window's to do.
func (m Model) publish(write func() error) tea.Cmd {
	if !m.mayPublish() {
		return nil
	}
	return m.live.add(write)
}

// LeaveLive is what is left to do with the live status as tpom quits: taking
// down a run in progress, after the writes that still wait. nil when there is
// nothing to do.
func (m Model) LeaveLive() func() error {
	if m.MayClearLive() {
		m.live.add(m.client.ClearLiveState)
	}
	if m.live.idle() {
		return nil
	}
	return func() error {
		m.live.drain()
		return nil
	}
}

// MayClearLive reports whether a run is in progress whose live status is this
// window's to clear as tpom quits.
func (m Model) MayClearLive() bool { return m.IsActive() && m.mayPublish() }

// note brings the run's note and the running lock in line with the timer,
// which was before. The note is written when the state or subject changes and
// every 10 counted seconds; only the latter is not flushed to disk.
func (m *Model) note(before Model) {
	if !m.IsRunning() && m.unlock != nil {
		m.unlock()
		m.unlock = nil
	}
	if m.state == Idle {
		m.Forget()
		m.offer()
		return
	}
	if before.state == Idle {
		m.run = m.client.NewRun(m.startedAt)
	}
	// A shorter count is time dropped after an unanswered question.
	changed := m.state != before.state || m.habit.ID != before.habit.ID || m.elapsed < before.elapsed
	if m.run == nil || !changed && (m.elapsed == before.elapsed || m.elapsed%10 != 0) {
		return
	}
	parts := []api.RunPart{}
	for _, p := range m.runParts() {
		parts = append(parts, api.RunPart{HabitID: p.habit.ID, From: p.from, Start: p.start})
	}
	state := "running"
	switch m.state {
	case Paused:
		state = "paused"
	case Confirming:
		state = "asking"
	}
	m.run.Note = api.RunNote{
		PlannedMinutes: m.plannedMinutes,
		Elapsed:        m.elapsed,
		State:          state,
		Parts:          parts,
	}
	_ = m.run.Write(changed) // the timer goes on without it
}

// Saving notes the sessions about to be saved, and Forget removes the run's
// note: it is not offered again.
func (m *Model) Saving(sessions []api.NewSession) { m.run.Saving(sessions) }

func (m *Model) Forget() {
	m.run.Remove()
	m.run = nil
}

// Close lets go of the locks this window holds: that of the running timer and
// those of its notes, which stay. The model is not used after it.
func (m *Model) Close() {
	if m.unlock != nil {
		m.unlock()
		m.unlock = nil
	}
	for _, r := range append(m.waiting, m.run) {
		r.Free()
	}
	m.run, m.waiting = nil, nil
}

// Recover takes the runs tpom was closed during, before the first screen: a
// save that was cut off is finished, a run of a minute or more is offered at
// the save question, and a shorter one is dropped.
func (m *Model) Recover() {
	runs := m.client.FreeRuns()
	for _, r := range runs {
		switch {
		case r.Note.State == "saving":
			m.client.FinishSaving(r)
		case r.Note.Elapsed < 60:
			r.Remove()
		default:
			m.waiting = append(m.waiting, r)
		}
	}
	m.recovered = len(runs) > 0
	for _, r := range runs {
		if r.Note.UpdatedAt.After(m.lastNoted) {
			m.lastNoted = r.Note.UpdatedAt
		}
	}
	m.offer()
}

// offer puts the oldest run still waiting at the save question.
func (m *Model) offer() {
	if len(m.waiting) == 0 {
		return
	}
	m.run, m.waiting = m.waiting[0], m.waiting[1:]
	n := m.run.Note
	// The timer takes the subject of the last part. One that is not listed
	// (archived, or the list not loaded) goes again after the question.
	m.parts = nil
	for _, p := range n.Parts {
		m.habit, m.habitIdx, m.habitGone = common.Habit{ID: p.HabitID}, -1, true
		m.setHabitByID(p.HabitID)
		m.parts = append(m.parts, part{m.habit, p.From, p.Start})
	}
	m.plannedMinutes = clampPlan(n.PlannedMinutes)
	m.elapsed, m.startedAt = n.Elapsed, n.Parts[0].Start
	m.state, m.remote = Confirming, nil
	until := n.UpdatedAt.Local().Format("15:04")
	if day := common.OtherDay(n.UpdatedAt, timeNow()); day != "" {
		until += " on " + day
	}
	m.lastErr = fmt.Sprintf("tpom was closed during this session (until %s). Save it?", until)
}
