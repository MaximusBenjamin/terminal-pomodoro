package common

import (
	"fmt"
	"strings"
	"time"
)

// PrivacyURL is the page that says what is stored and who can see it.
const PrivacyURL = "https://tpom.maxbakker.com/privacy"

// Contact is where someone who cannot sign in writes to.
const Contact = "mail@maxbakker.com"

// What follows a wrong password: in the app and after tpom login.
const (
	ForgotPasswordKey     = "Forgot your password? Press ctrl+f to get a code by mail."
	ForgotPasswordCommand = "Forgot your password? Run: tpom reset-password"
)

// NoMail is for when the server cannot mail the code for a new password.
const NoMail = "tpom cannot send mail right now, so no code was sent. Set a new password on a " +
	"computer still signed in (Settings, n), or write to " + Contact + " from your account's address."

// NewPasswordSet is what a changed password is answered with.
const NewPasswordSet = "New password set. Other computers have to sign in again."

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
	Session  string    // then its subject and time, for the timer to say
	Overlaps []Overlap // sessions cut, and not yet seen to be
	Reason   string    // why the last try failed; "" for no connection
}

// WaitingText says that n sessions kept on this computer are not sent yet, and
// why: reason is "" for no connection.
func WaitingText(n int, reason string) string {
	session, are := "session", "is"
	if n > 1 {
		session, are = fmt.Sprintf("%d sessions", n), "are"
	}
	if reason == "" {
		return "Offline: " + session + " kept on this computer, will save when back online"
	}
	if n <= 1 {
		session = "The session"
	}
	if !strings.HasSuffix(reason, ".") {
		return fmt.Sprintf("Not sent yet (%s). %s %s kept on this computer.", reason, session, are)
	}
	return fmt.Sprintf("Not sent yet (%s) %s %s kept on this computer.", reason, session, are)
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
	at := r.Start.Local().Format("15:04")
	if day := OtherDay(r.Start, time.Now()); day != "" {
		at = day + " " + at
	}
	return fmt.Sprintf("The server refused a session (%s, %s): %s. It is kept on this computer and tried again at the next start.",
		at, length(r.Seconds), r.Reason)
}

// length writes seconds as 45s, 59m or 1h 5m.
func length(seconds int) string {
	switch {
	case seconds >= 3600:
		return fmt.Sprintf("%dh %dm", seconds/3600, seconds/60%60)
	case seconds >= 60:
		return fmt.Sprintf("%dm", seconds/60)
	}
	return fmt.Sprintf("%ds", seconds)
}

// Overlap says that a session could not be saved whole, as sessions saved
// before have some of its time: Saved of its Seconds were still free. It is
// kept on this computer until it was seen.
type Overlap struct {
	ID      string    `json:"id"`
	Name    string    `json:"name"`
	Start   time.Time `json:"start"`
	Seconds int       `json:"seconds"`
	Saved   int       `json:"saved"`
	Others  []Taken   `json:"others"`
}

// Taken is a session that was saved before.
type Taken struct {
	Name    string    `json:"name"`
	Start   time.Time `json:"start"`
	Seconds int       `json:"seconds"`
}

// Text says so to the person, in the words of the phone (cutMessage in
// ios/tpom/Shared/Models.swift).
func (o Overlap) Text() string { return o.textAt(time.Now()) }

func (o Overlap) textAt(now time.Time) string {
	times := func(start time.Time, seconds int) string {
		return start.Local().Format("15:04") + "-" + start.Add(time.Duration(seconds)*time.Second).Local().Format("15:04")
	}
	day := func(t time.Time) string { return StudyDay(t.Local()).Format("2 January 2006") }

	session := o.Name + " " + times(o.Start, o.Seconds)
	if day(o.Start) != day(now) {
		session += StudyDay(o.Start.Local()).Format(" (2 January)")
	}
	var names []string
	for _, t := range o.Others[:min(2, len(o.Others))] {
		names = append(names, t.Name+" "+times(t.Start, t.Seconds))
	}
	if len(o.Others) > 2 {
		names = append(names, fmt.Sprintf("and %d more", len(o.Others)-2))
	}
	list, were, cover := strings.Join(names, ", "), "was", "covers"
	if len(o.Others) > 1 {
		were, cover = "were", "cover"
	}
	if len(o.Others) == 2 {
		list = strings.Join(names, " and ")
	}
	if o.Saved == 0 {
		return fmt.Sprintf("%s was not saved: %s %s saved before and %s that time. To change that, edit the Log.", session, list, were, cover)
	}
	return fmt.Sprintf("%s: %s saved. The other %s overlap %s, which %s saved before. To change that, edit the Log.",
		session, length(o.Saved), length(o.Seconds-o.Saved), list, were)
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
	Asked  time.Time // when the read began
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

// DeleteAccountMsg asks the app to delete the account: its email address was
// typed on the delete page.
type DeleteAccountMsg struct{}

// SignOutRequestMsg asks the app to sign out and show the first screen.
type SignOutRequestMsg struct{}

// Choice is whether you are on the public board, as far as tpom knows.
type Choice int

const (
	Checking  Choice = iota // not known yet: being read or saved
	Unchecked               // the last read failed
	Listed                  // on it
	Hidden                  // not on it
)
