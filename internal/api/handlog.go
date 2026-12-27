package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// A session typed by hand, or a change to one, is saved as typed or refused
// with the reason: nothing typed is cut. When no time was typed the place of it
// is only a guess, and the nearest free one is taken.

const (
	// lookWait is how long typing waits for the server's sessions.
	lookWait = 5 * time.Second
	// timerID marks the time of a timer run noted on this computer. The rules
	// do not look at ids.
	timerID = -1
	// noteLag: a running run is noted every 10 counted seconds.
	noteLag = 10

	notSaved   = "Nothing was saved."
	notChanged = "Nothing was changed."
)

// Refusal says why what was typed was not saved, in words for the person.
type Refusal string

func (r Refusal) Error() string { return string(r) }

// ErrTooLong refuses a session over 2 hours.
const ErrTooLong = Refusal("A session lasts 1 second to 2 hours. Enter longer study as separate sessions.")

// ErrNoRoom means no time was typed and no place of that length is free.
var ErrNoRoom = errors.New("there is no free time for a session that long")

// Taken is what occupies time from from to to: the sessions on the server, or
// known, the list the caller has, when it does not answer within 5 seconds;
// the queued rows; and the runs noted on this computer, of any window. In
// offline use: the offline file and the notes.
func (c *Client) Taken(from, to time.Time, known []Span) []Span {
	taken, _ := c.taken(from, to, known, time.Now().Add(lookWait))
	return taken
}

// taken is Taken, waiting for the server until deadline. answered is false when
// it did not answer by then.
func (c *Client) taken(from, to time.Time, known []Span, deadline time.Time) (taken []Span, answered bool) {
	if c.local != nil {
		_ = c.local.view(func(d *offlineData) error {
			taken = c.offlineTaken(d)
			return nil
		})
		return taken, true
	}
	reply := make(chan []Span, 1)
	go func() {
		stored, err := c.stored(NewSession{Start: from, ActualSeconds: int(to.Sub(from) / time.Second)})
		if err != nil {
			stored = nil
		}
		c.queue.failed(err) // a session that waits for this look says why
		reply <- stored
	}()
	select {
	case taken = <-reply:
		answered = taken != nil
	case <-time.After(time.Until(deadline)):
		c.queue.failed(nil) // no answer
	}
	if !answered {
		taken = slices.Clone(known)
	}
	_ = withOutbox(c.userID, func(rows []map[string]interface{}) error {
		for _, row := range rows {
			s := sessionOf(row)
			taken = append(taken, Span{HabitID: s.HabitID, Start: s.Start, Seconds: s.ActualSeconds})
		}
		return nil
	})
	return append(taken, c.noteSpans()...), answered
}

// offlineTaken is Taken in offline use, with every subject named. Call it from
// view or update.
func (c *Client) offlineTaken(d *offlineData) []Span {
	taken := append(d.spans(), c.noteSpans()...)
	for i := range taken {
		if h := d.habit(taken[i].HabitID); h != nil {
			taken[i].Name = h.Name
		}
	}
	return taken
}

// noteSpans is the time counted by the runs noted on this computer, part by
// part as it would be saved.
func (c *Client) noteSpans() []Span {
	dir, err := c.runsDir()
	if err != nil {
		return nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var spans []Span
	for _, e := range entries {
		var n RunNote
		if !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil || json.Unmarshal(data, &n) != nil || n.Version != 1 {
			continue
		}
		if n.State == "saving" {
			for _, s := range n.Sessions {
				spans = append(spans, Span{ID: timerID, HabitID: s.HabitID, Start: s.Start, Seconds: s.ActualSeconds})
			}
			continue
		}
		for i, p := range n.Parts {
			end := n.Elapsed
			if i+1 < len(n.Parts) {
				end = n.Parts[i+1].From
			} else if n.State == "running" {
				end += noteLag
			}
			if end > p.From {
				spans = append(spans, Span{ID: timerID, HabitID: p.HabitID, Start: p.Start, Seconds: end - p.From})
			}
		}
	}
	return spans
}

// placeWindow is where a session without a typed time may go, by the guess of
// it that ends at end: from 4:00, when its day begins, to 4:00 the next morning,
// never after now.
func placeWindow(end, now time.Time) (from, until time.Time) {
	day := EffectiveDate(end)
	from = time.Date(day.Year(), day.Month(), day.Day(), 4, 0, 0, 0, end.Location())
	until = from.AddDate(0, 0, 1)
	if until.After(now) {
		until = now
	}
	return from, until
}

// settle says where the typed session n starts, given the time others take.
// With placed, no time was typed: n is only a guess, and the free place nearest
// to it is taken, or ErrNoRoom. A typed time is kept, unless it overlaps:
// clash is then the first it overlaps.
func settle(n NewSession, placed bool, others []Span, now time.Time) (start time.Time, clash *Span, err error) {
	want := Span{Start: n.Start, Seconds: n.ActualSeconds}
	if placed {
		end := want.End().Truncate(time.Second)
		from, until := placeWindow(end, now)
		start, ok := FreeSpot(n.ActualSeconds, end, from, until, others)
		if !ok {
			return start, nil, ErrNoRoom
		}
		return start, nil, nil
	}
	for _, o := range others {
		if Overlaps(want, o) && (clash == nil || o.Start.Before(clash.Start)) {
			clash = &o
		}
	}
	return n.Start, clash, nil
}

// lookRange is the time settle has to know about for n.
func lookRange(n NewSession, placed bool, now time.Time) (from, to time.Time) {
	from, to = n.Start, n.Start.Add(time.Duration(n.ActualSeconds)*time.Second)
	if placed {
		dayFrom, until := placeWindow(to, now)
		if dayFrom.Before(from) {
			from = dayFrom
		}
		if until.After(to) {
			to = until
		}
	}
	return from, to
}

// overlapRefusal names the session or timer run that has the time typed.
func overlapRefusal(o Span, now time.Time, nothing string) Refusal {
	at := o.Start.Local()
	if o.ID == timerID {
		return Refusal(fmt.Sprintf("That overlaps the timer, which has been on %s since %s. %s", o.Name, at.Format("15:04"), nothing))
	}
	// A day begins at 4 AM.
	day, today := EffectiveDate(at), EffectiveDate(now.Local())
	said := "on " + day.Format("2 January")
	switch {
	case day.Equal(today):
		said = "today"
	case day.Equal(today.AddDate(0, 0, -1)):
		said = "yesterday"
	}
	return Refusal(fmt.Sprintf("That overlaps %s %s-%s %s. %s", o.Name, at.Format("15:04"), o.End().Local().Format("15:04"), said, nothing))
}

// subjectName is the name of a span's subject, also for a queued row or a noted
// run, which hold only its number.
func (c *Client) subjectName(s Span, known []Span) string {
	if s.Name != "" {
		return s.Name
	}
	for _, h := range c.CachedHabits() {
		if h.ID == s.HabitID {
			return h.Name
		}
	}
	for _, k := range known {
		if k.HabitID == s.HabitID && k.Name != "" {
			return k.Name
		}
	}
	h, _ := c.GetHabit(s.HabitID) // archived, and not in the caller's list
	return h.Name
}

// LogSession saves n, typed by hand at now. placed says no time was typed (see
// settle); known are the sessions the caller has, for when the server does not
// answer. kept means it is only on this computer so far.
//
// It holds the send lock from the look to the send, so that of two windows the
// second sees what the first saved.
func (c *Client) LogSession(n NewSession, placed bool, known []Span, now time.Time) (kept bool, err error) {
	if c.local != nil {
		return false, c.local.createSession(n.HabitID, n.ActualSeconds/60, n.ActualSeconds, 0, true, n.Start,
			func(d *offlineData) (time.Time, error) {
				start, clash, err := settle(n, placed, c.offlineTaken(d), now)
				if clash != nil {
					err = overlapRefusal(*clash, now, notSaved)
				}
				return start, err
			})
	}
	// An upload that hangs must not keep what was typed off this computer.
	deadline := time.Now().Add(lookWait)
	unlock, lockErr := c.lockSendingBy(deadline)
	if lockErr == nil {
		defer unlock()
	}
	from, to := lookRange(n, placed, now)
	others, answered := c.taken(from, to, known, deadline)
	start, clash, err := settle(n, placed, others, now)
	if err != nil {
		return false, err
	}
	if clash != nil {
		clash.Name = c.subjectName(*clash, known)
		return false, overlapRefusal(*clash, now, notSaved)
	}
	n.Start = start
	rows, err := c.keep([]NewSession{n})
	if err != nil || rows == nil {
		return false, err
	}
	if lockErr != nil || !answered {
		return true, nil // the next round sends it
	}
	return c.sendKept(rows[0])
}

// lockSendingBy is lockSending, waiting no longer than to deadline.
func (c *Client) lockSendingBy(deadline time.Time) (unlock func(), err error) {
	for {
		unlock, err = c.lockSending(false)
		if !errors.Is(err, errLocked) || !time.Now().Before(deadline) {
			return unlock, err
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// EditSession changes the session old to n, typed at now. A change that stays
// inside old's time takes none that was not its own. Any other is checked, or
// placed, like a new session, leaving old itself out.
func (c *Client) EditSession(old SessionWithHabit, n NewSession, placed bool, known []Span, now time.Time) error {
	save := func(start time.Time) error {
		return c.UpdateSession(old.ID, n.HabitID, start, n.ActualSeconds, n.OvertimeSeconds)
	}
	// 1 second of room, because apps drop fractions.
	inside := !n.Start.Before(old.StartTime.Add(-time.Second)) &&
		!n.Start.Add(time.Duration(n.ActualSeconds)*time.Second).After(old.StartTime.Add(time.Duration(old.ActualSecs+1)*time.Second))
	if !placed && inside {
		return save(n.Start)
	}
	// A queued row has no id: old's own copy waiting there is known by what it holds.
	others := func(taken []Span) []Span {
		return slices.DeleteFunc(taken, func(s Span) bool {
			return s.ID == old.ID || s.ID == 0 && s.HabitID == old.HabitID &&
				s.Start.Unix() == old.StartTime.Unix() && s.Seconds == old.ActualSecs
		})
	}
	if c.local != nil {
		return c.local.updateSession(old.ID, n.HabitID, n.Start, n.ActualSeconds, n.OvertimeSeconds,
			func(d *offlineData) (time.Time, error) {
				start, clash, err := settle(n, placed, others(c.offlineTaken(d)), now)
				if clash != nil {
					err = overlapRefusal(*clash, now, notChanged)
				}
				return start, err
			})
	}
	from, to := lookRange(n, placed, now)
	start, clash, err := settle(n, placed, others(c.Taken(from, to, known)), now)
	if err != nil {
		return err
	}
	if clash != nil {
		clash.Name = c.subjectName(*clash, known)
		return overlapRefusal(*clash, now, notChanged)
	}
	return save(start)
}

// refusedChange puts the database's refusal of a change in the words used here.
// Any other error stays as it is.
func (c *Client) refusedChange(err error) error {
	var apiErr *APIError
	var body struct{ Hint, Details string }
	if !errors.As(err, &apiErr) || apiErr.Status != 429 || json.Unmarshal([]byte(apiErr.Body), &body) != nil {
		return err
	}
	switch body.Hint {
	case "tpom_too_long":
		return ErrTooLong
	case "tpom_overlap":
		var other apiSession
		if json.Unmarshal([]byte(body.Details), &other) != nil {
			return err
		}
		// The details hold no subject.
		name := "another session"
		var found []apiSession
		data, getErr := c.doRequest("GET", fmt.Sprintf("/rest/v1/sessions?id=eq.%d&select=habits(name)", other.ID), nil, nil)
		if getErr == nil && json.Unmarshal(data, &found) == nil && len(found) == 1 && found[0].Habit != nil {
			name = found[0].Habit.Name
		}
		return overlapRefusal(Span{ID: other.ID, Name: name, Start: other.StartTime, Seconds: other.ActualSeconds}, time.Now(), notChanged)
	}
	return err
}
