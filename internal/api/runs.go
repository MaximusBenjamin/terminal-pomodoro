package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// Every timer run is noted on this computer while it goes on, so that a run
// tpom was closed during is offered again. The note is
// runs/<user id or "offline">/<id>.json. The window that has the run holds
// <id>.lock, so a note whose lock is free has no owner any more. No clock is
// involved.

// RunNote is what a note holds. State is "running", "paused", "asking" (the
// save question) or "saving": then Sessions are the rows being saved.
type RunNote struct {
	Version        int          `json:"version"`
	PlannedMinutes int          `json:"planned_minutes"`
	Elapsed        int          `json:"elapsed"`
	State          string       `json:"state"`
	Parts          []RunPart    `json:"parts"`
	Sessions       []NewSession `json:"sessions"`
	UpdatedAt      time.Time    `json:"updated_at"`
}

// RunPart is the subject of a run from the counted second From, which began at
// Start.
type RunPart struct {
	HabitID int       `json:"habit_id"`
	From    int       `json:"from"`
	Start   time.Time `json:"start"`
}

// Run is a note this window has locked. Its methods do nothing on nil: a run
// whose note cannot be made goes on without one.
type Run struct {
	Note RunNote
	path string
	lock *fileLock
}

// runsDir is the folder of the notes, made if needed.
func (c *Client) runsDir() (string, error) {
	user := c.userID
	if c.local != nil {
		user = "offline"
	}
	if user == "" || strings.ContainsAny(user, `/\.`) {
		return "", errors.New("no signed-in user for the run notes")
	}
	dir, err := DataDir()
	if err != nil {
		return "", err
	}
	dir = filepath.Join(dir, "runs", user)
	return dir, os.MkdirAll(dir, 0700)
}

// NewRun locks a new note for a run started at start. Write makes the file.
func (c *Client) NewRun(start time.Time) *Run {
	dir, err := c.runsDir()
	if err != nil {
		return nil
	}
	path := filepath.Join(dir, fmt.Sprintf("%d-%04x.json", start.UnixNano(), rand.IntN(1<<16)))
	lock, err := tryLockFile(lockPath(path, ".lock"))
	if err != nil {
		return nil
	}
	return &Run{path: path, lock: lock}
}

// Write replaces the note, flushed to disk when sync.
func (r *Run) Write(sync bool) error {
	if r == nil {
		return nil
	}
	r.Note.Version, r.Note.UpdatedAt = 1, time.Now()
	data, err := json.Marshal(r.Note)
	if err != nil {
		return err
	}
	return writeFileAtomic(r.path, data, sync)
}

// Saving notes the rows about to be saved. From here on they are saved without
// asking, if tpom is closed before the note is removed.
func (r *Run) Saving(sessions []NewSession) {
	if r == nil {
		return
	}
	r.Note.State, r.Note.Sessions = "saving", sessions
	_ = r.Write(true) // saving goes on without it
}

// Remove deletes the note, then frees it: in that order, so that no other
// window finds it free. The lock file stays.
func (r *Run) Remove() {
	if r == nil {
		return
	}
	_ = os.Remove(r.path)
	r.lock.Unlock()
}

// Free lets go of the note without removing it: the next window to look gets it.
func (r *Run) Free() {
	if r != nil {
		r.lock.Unlock()
	}
}

// FreeRuns locks and returns the notes no window has, oldest first. A note
// that cannot be read is left as it is.
func (c *Client) FreeRuns() []*Run {
	dir, err := c.runsDir()
	if err != nil {
		return nil
	}
	entries, err := os.ReadDir(dir) // by name, and a name begins with the start
	if err != nil {
		return nil
	}
	var runs []*Run
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		path := filepath.Join(dir, e.Name())
		lock, err := tryLockFile(lockPath(path, ".lock"))
		if err != nil {
			continue // its window is open
		}
		r := &Run{path: path, lock: lock}
		// Read under the lock: its window may just have removed it.
		data, err := os.ReadFile(path)
		if err != nil || json.Unmarshal(data, &r.Note) != nil || r.Note.Version != 1 || len(r.Note.Parts) == 0 {
			lock.Unlock()
			continue
		}
		runs = append(runs, r)
	}
	return runs
}

// FinishSaving completes a save that tpom was closed during, and removes the
// note. A session already in the queue or the offline file is not added again,
// and the server is asked before one is posted. On failure the note stays, for
// the next start.
func (c *Client) FinishSaving(r *Run) {
	if err := c.keepAgain(r.Note.Sessions); err != nil {
		r.lock.Unlock()
		return
	}
	r.Remove()
}

// keepAgain is KeepSessions for sessions that may be kept or even sent
// already: those of the same subject, start second and length. None counts as
// new here, so SendPending looks before posting.
func (c *Client) keepAgain(sessions []NewSession) error {
	if c.local != nil {
		c.queue.addDirect(len(sessions))
		return c.local.keepSessions(sessions, true)
	}
	return withOutbox(c.userID, func(rows []map[string]interface{}) error {
		for _, s := range sessions {
			// One of another length there is another session: this one goes a
			// second later, as in keep.
			for {
				at := slotOf(s.row())
				if !slotTaken(rows, at) {
					rows = append(rows, s.row())
					break
				}
				if slices.ContainsFunc(rows, func(row map[string]interface{}) bool {
					return slotOf(row) == at && toInt(row["actual_seconds"]) == s.ActualSeconds
				}) {
					break
				}
				s.Start = s.Start.Add(time.Second)
			}
		}
		return writeOutbox(c.userID, rows)
	})
}

// LockRunning takes the lock that the one running timer of this computer
// holds. ok is false when another window has it. When there is no telling,
// the timer runs: unlock then does nothing.
func (c *Client) LockRunning() (unlock func(), ok bool) {
	dir, err := c.runsDir()
	if err == nil {
		var lock *fileLock
		lock, err = tryLockFile(filepath.Join(dir, "running.lock"))
		if err == nil {
			return lock.Unlock, true
		}
	}
	if errors.Is(err, errLocked) {
		return nil, false
	}
	return func() {}, true
}
