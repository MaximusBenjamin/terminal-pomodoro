package common

import (
	"fmt"
	"time"
)

// HabitSelectedMsg is sent when the user selects a habit.
type HabitSelectedMsg struct {
	ID    int
	Name  string
	Color string
}

// StatsRefreshMsg triggers a stats data reload.
type StatsRefreshMsg struct{}

// PendingMsg reports on the sessions kept on this computer after a try at
// sending them.
type PendingMsg struct {
	Sent     int       // saved just now
	Left     int       // still waiting
	Refused  []Refused // refused by the server just now
	SetAside []string  // damaged files set aside since the last report
	Saved    bool      // the answer to a session just saved on the timer
}

// Refused is a session the server would not take. It stays on this computer
// and is tried again at the next start.
type Refused struct {
	Start   time.Time
	Seconds int
	Reason  string
}

// Text says so to the person.
func (r Refused) Text() string {
	length := fmt.Sprintf("%ds", r.Seconds)
	switch {
	case r.Seconds >= 3600:
		length = fmt.Sprintf("%dh %dm", r.Seconds/3600, r.Seconds/60%60)
	case r.Seconds >= 60:
		length = fmt.Sprintf("%dm", r.Seconds/60)
	}
	return fmt.Sprintf("The server refused a session (%s, %s): %s. It is kept on this computer and tried again at the next start.",
		r.Start.Local().Format("15:04"), length, r.Reason)
}

// Habit represents a study habit.
type Habit struct {
	ID              int
	Name            string
	Color           string
	Archived        bool
	CountsForStreak bool
}

// HabitsLoadedMsg is the subject list, read from the server by the Habits tab
// for every tab that shows subjects. On Err they keep the list they have.
type HabitsLoadedMsg struct {
	Habits []Habit
	Err    error
}

// NoConnection is said when something could not be read from the server.
const NoConnection = "No connection. Trying again…"

// BackOnlineMsg says that the subjects could be read again after a failure: the
// app then sends what waits and reads the rest again.
type BackOnlineMsg struct{}

// LogRefreshMsg triggers a log data reload.
type LogRefreshMsg struct{}

// Todo represents a single daily-todo item.
type Todo struct {
	ID            int
	Text          string
	Completed     bool
	EffectiveDate time.Time  // date-only (00:00:00 in local TZ); the day this todo belongs to
	CreatedAt     time.Time
	CompletedAt   *time.Time // nil when not completed
}

// TodoRefreshMsg triggers a todo data reload for the currently-viewed date.
type TodoRefreshMsg struct{}

// LiveState is the cross-device "currently running timer" row (anchor model).
// Consumers derive the live clock from StartedAt + ElapsedBaseSeconds + wall
// time, so the row is only written on state transitions. See the add_live_state
// migration for the full contract.
type LiveState struct {
	State              string    // idle | running | paused | overtime
	HabitID            int       // 0 when null
	PlannedMinutes     int
	StartedAt          time.Time // zero when null (idle/paused)
	ElapsedBaseSeconds int
	Source             string // terminal | ios
	Active             bool
	UpdatedAt          time.Time
}

// staleAfter is the window past which a running/overtime row that hasn't been
// heartbeated is treated as inactive (a crashed/disconnected client). Kept in
// sync with the iOS and web consumers (150s).
const staleAfter = 150 * time.Second

// IsStale reports whether a running/overtime row has gone past the heartbeat
// window and should be treated as inactive. Paused rows are intentionally
// frozen and never go stale.
func (l LiveState) IsStale() bool {
	if l.State != "running" && l.State != "overtime" {
		return false
	}
	if l.UpdatedAt.IsZero() {
		return false
	}
	return time.Since(l.UpdatedAt) > staleAfter
}

// IsActiveRun reports whether the row represents a live run worth displaying
// (active, not idle, and not stale).
func (l LiveState) IsActiveRun() bool {
	return l.Active && l.State != "idle" && !l.IsStale()
}

// LiveElapsed derives elapsed seconds at instant now from the anchor.
func (l LiveState) LiveElapsed(now time.Time) int {
	switch l.State {
	case "running", "overtime":
		if l.StartedAt.IsZero() {
			return l.ElapsedBaseSeconds
		}
		d := int(now.Sub(l.StartedAt).Seconds())
		if d < 0 {
			d = 0
		}
		return l.ElapsedBaseSeconds + d
	default: // paused / idle
		return l.ElapsedBaseSeconds
	}
}

// Tab identifiers
type Tab int

const (
	TimerTab Tab = iota
	TodoTab
	StatsTab
	BoardTab
	HabitsTab
	LogTab
	SettingsTab
)

// SignInRequestMsg asks the app to open sign-in (tpom is used offline).
type SignInRequestMsg struct{}

// EditProfileRequestMsg asks the app to show the name, goal and time zone
// questions again.
type EditProfileRequestMsg struct{}

// SignOutRequestMsg asks the app to sign out and show the first screen.
type SignOutRequestMsg struct{}
