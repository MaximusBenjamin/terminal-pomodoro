package api

import (
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"time"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/common"
)

// A session from the timer is never refused and no time is counted twice: when
// sessions saved before have some of its time, what is still free is saved and
// a message says so. The messages are kept in overlaps_<user id or
// "offline">.json until they were seen. The file is changed only under the lock
// of the queue (offline use: of the offline file).

// rulesHeader has the database check the rules for sessions too, against a
// session that another computer or phone saved since this one looked.
var rulesHeader = map[string]string{"X-Tpom-Rules": "1"}

// overlapRefused reports whether the database refused a post for that.
func overlapRefused(err error) bool {
	var apiErr *APIError
	var body struct{ Hint string }
	return errors.As(err, &apiErr) && apiErr.Status == 429 &&
		json.Unmarshal([]byte(apiErr.Body), &body) == nil && body.Hint == "tpom_overlap"
}

// stored is the sessions on the server that may share time with n: from 16
// hours before it starts, as older ones may be that long, to its end.
func (c *Client) stored(n NewSession) ([]Span, error) {
	q := url.Values{"select": {"id,habit_id,start_time,actual_seconds,habits(name)"}}
	q.Add("start_time", "gte."+n.Start.Add(-16*time.Hour).UTC().Format(time.RFC3339))
	q.Add("start_time", "lte."+n.Start.Add(time.Duration(n.ActualSeconds)*time.Second).UTC().Format(time.RFC3339))
	data, err := c.doRequest("GET", "/rest/v1/sessions?"+q.Encode(), nil, nil)
	if err != nil {
		return nil, err
	}
	var sessions []apiSession
	if err := json.Unmarshal(data, &sessions); err != nil {
		return nil, err
	}
	return spans(sessions), nil
}

func spans(sessions []apiSession) []Span {
	out := make([]Span, len(sessions))
	for i, s := range sessions {
		out[i] = Span{ID: s.ID, HabitID: s.HabitID, Start: s.StartTime, Seconds: s.ActualSeconds}
		if s.Habit != nil {
			out[i].Name = s.Habit.Name
		}
	}
	return out
}

// hasSpan reports whether a session of this subject, start second and length is
// among them: then it is saved already.
func hasSpan(others []Span, n NewSession) bool {
	return slices.ContainsFunc(others, func(o Span) bool {
		return o.HabitID == n.HabitID && o.Start.Unix() == n.Start.Unix() && o.Seconds == n.ActualSeconds
	})
}

// noteID tells the message about a session from others.
func noteID(habit string, start int64) string { return habit + "@" + strconv.FormatInt(start, 10) }

// freeParts is what of n no session in others has, and the message about the
// rest, without the name of n's subject. note is nil when n is free as it is.
func freeParts(n NewSession, others []Span) (parts []NewSession, note *common.Overlap) {
	pieces, clashes := Cut(Span{HabitID: n.HabitID, Start: n.Start, Seconds: n.ActualSeconds}, others)
	if clashes == nil {
		return []NewSession{n}, nil
	}
	note = &common.Overlap{ID: noteID(strconv.Itoa(n.HabitID), n.Start.Unix()), Start: n.Start, Seconds: n.ActualSeconds}
	for _, p := range pieces {
		note.Saved += p.Seconds
	}
	for _, o := range clashes {
		note.Others = append(note.Others, common.Taken{Name: o.Name, Start: o.Start, Seconds: o.Seconds})
	}
	return Pieces(n, pieces), note
}

// cutRow replaces the queued row with the pieces it has to be sent as: one over
// 2 hours (from an older version) in pieces of 2 hours, and one that overlaps
// the sessions in others as what is free of it, the message about that written
// first. The pieces are marked, so that every try looks for them first. cut is
// false when the row stays as it is.
func (c *Client) cutRow(row map[string]interface{}, n NewSession, others []Span) (pieces []map[string]interface{}, cut bool, err error) {
	var parts []NewSession
	var note *common.Overlap
	if n.ActualSeconds > longestSpan {
		parts = Pieces(n, CutLong(Span{Start: n.Start, Seconds: n.ActualSeconds}))
	} else if parts, note = freeParts(n, others); note == nil {
		return nil, false, nil
	} else {
		habit, err := c.GetHabit(n.HabitID)
		if err != nil {
			return nil, false, err
		}
		note.Name = habit.Name
	}
	for _, p := range parts {
		pieces = append(pieces, marked(p.row()))
	}
	path, err := c.notesPath()
	if err != nil {
		return nil, false, err
	}
	err = withOutbox(c.userID, func(rows []map[string]interface{}) error {
		if note != nil {
			if err := addNotes(path, *note); err != nil {
				return err
			}
		}
		if i := rowIndex(rows, rowKey(row)); i >= 0 {
			return writeOutbox(c.userID, slices.Replace(rows, i, i+1, pieces...))
		}
		return nil
	})
	return pieces, true, err
}

// --- the messages ---

func (c *Client) notesPath() (string, error) {
	if c.local != nil {
		return c.local.notesPath(), nil
	}
	path, err := outboxPath(c.userID)
	if err != nil {
		return "", err
	}
	return filepath.Join(filepath.Dir(path), "overlaps_"+c.userID+".json"), nil
}

func (s *offlineStore) notesPath() string {
	return filepath.Join(filepath.Dir(s.path), "overlaps_offline.json")
}

// readNotes is the messages in the file; one that cannot be read has none.
func readNotes(path string) []common.Overlap {
	var notes []common.Overlap
	data, err := os.ReadFile(path)
	if err != nil || json.Unmarshal(data, &notes) != nil {
		return nil
	}
	return notes
}

func writeNotes(path string, notes []common.Overlap) error {
	if len(notes) == 0 {
		err := os.Remove(path)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	data, err := json.MarshalIndent(notes, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(path, data, true)
}

// ownSeconds is how much of the message's session is stored already under its
// own subject.
func ownSeconds(o common.Overlap) int {
	total, from := 0, o.Start.Unix()
	for _, other := range o.Others {
		at := other.Start.Unix()
		if other.Name == o.Name && at >= from && at+int64(other.Seconds) <= from+int64(o.Seconds)+1 {
			total += other.Seconds
		}
	}
	return total
}

// addNotes writes each message once. Another of the same id and length is that
// session tried again, and takes its place, unless it saved nothing only because
// the pieces the first one tells of are stored by now. A shorter one is a piece
// of it that was cut again: what that lost is added, unless a session of this
// subject is stored at this very second, as then it is another window's, started
// with it.
func addNotes(path string, add ...common.Overlap) error {
	notes := readNotes(path)
	for _, n := range add {
		i := slices.IndexFunc(notes, func(o common.Overlap) bool { return o.ID == n.ID })
		switch {
		case i < 0:
			notes = append(notes, n)
		case n.Seconds > notes[i].Seconds || n.Seconds == notes[i].Seconds && (n.Saved > 0 || ownSeconds(n) < notes[i].Saved):
			notes[i] = n
		case n.Seconds < notes[i].Seconds && !slices.ContainsFunc(n.Others, func(o common.Taken) bool {
			return o.Name == n.Name && o.Start.Unix() == n.Start.Unix()
		}):
			// Of what the piece lost, the part that sessions already named took
			// is counted: this may be the same cut again.
			known := notes[i].Others
			var named []Span
			for _, t := range n.Others {
				if slices.ContainsFunc(known, func(o common.Taken) bool { return o.Start.Equal(t.Start) && o.Seconds == t.Seconds }) {
					named = append(named, Span{Start: t.Start, Seconds: t.Seconds})
				} else {
					notes[i].Others = append(notes[i].Others, t)
				}
			}
			counted := n.Seconds
			if free, clashes := Cut(Span{Start: n.Start, Seconds: n.Seconds}, named); clashes != nil {
				counted = 0
				for _, p := range free {
					counted += p.Seconds
				}
			}
			notes[i].Saved = max(0, notes[i].Saved-(counted-n.Saved))
		}
	}
	return writeNotes(path, notes)
}

// OverlapNotes is the messages not yet seen.
func (c *Client) OverlapNotes() []common.Overlap {
	path, err := c.notesPath()
	if err != nil {
		return nil
	}
	return readNotes(path)
}

// OverlapNote is the message about s, a session KeepSessions kept, or nil.
func (c *Client) OverlapNote(s NewSession) *common.Overlap {
	at := c.queue.now(slotOf(s.row()))
	for _, n := range c.OverlapNotes() {
		if n.ID == noteID(at.habit, at.start) {
			return &n
		}
	}
	return nil
}

// DropOverlapNotes removes the messages that were seen.
func (c *Client) DropOverlapNotes(ids ...string) {
	path, err := c.notesPath()
	if err != nil {
		return
	}
	drop := func() error {
		return writeNotes(path, slices.DeleteFunc(readNotes(path), func(n common.Overlap) bool { return slices.Contains(ids, n.ID) }))
	}
	// A file that cannot be written shows its messages again.
	if c.local == nil {
		_ = withOutbox(c.userID, func([]map[string]interface{}) error { return drop() })
	} else if unlock, err := c.local.lock(); err == nil {
		defer unlock()
		_ = drop()
	}
}
