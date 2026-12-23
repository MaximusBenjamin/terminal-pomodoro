package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"time"
)

// APIError is a non-2xx reply from Supabase. A 4xx means the server refused
// the request (bad data, a broken rule); retrying it will not help.
type APIError struct {
	Status int
	Body   string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("API error %d: %s", e.Status, e.Body)
}

// ErrQueued means a timer session could not be saved now (offline, server
// error) and was kept in the local outbox instead. It is sent again by
// FlushPendingSessions; the hours are not lost.
var ErrQueued = errors.New("session kept offline, will retry")

// outboxMu and sendMu do within this process what the file locks of the outbox
// do between windows, for a file system that cannot lock. outboxMu guards a
// read-change-write of the file and is never held during a network call; sendMu
// is held for a whole upload.
var outboxMu, sendMu sync.Mutex

// outboxPath is one file per account (the JWT subject), so sessions kept
// offline are only ever sent as the user who recorded them, even if someone
// else logs in on this computer in between.
func outboxPath(userID string) (string, error) {
	if userID == "" || strings.ContainsAny(userID, `/\.`) {
		return "", errors.New("no signed-in user for the offline outbox")
	}
	if outboxDirOverride != "" {
		return filepath.Join(outboxDirOverride, "pending_sessions_"+userID+".json"), nil
	}
	dir, err := DataDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "pending_sessions_"+userID+".json"), nil
}

// outboxDirOverride lets tests point the outbox at a temporary folder.
var outboxDirOverride string

// withOutbox runs fn on the queued rows while no other window changes them.
func withOutbox(userID string, fn func(rows []map[string]interface{}) error) error {
	path, err := outboxPath(userID)
	if err != nil {
		return err
	}
	outboxMu.Lock()
	defer outboxMu.Unlock()
	lock, err := lockFile(lockPath(path, ".lock"))
	if err != nil {
		return err
	}
	defer lock.Unlock()
	rows, err := readOutbox(userID)
	if err != nil {
		return err
	}
	return fn(rows)
}

// readOutbox reads the queued rows. A damaged file is set aside under another
// name, and the queue starts empty again, so that new sessions are still kept.
// Call it under the outbox lock (withOutbox).
func readOutbox(userID string) ([]map[string]interface{}, error) {
	path, err := outboxPath(userID)
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var rows []map[string]interface{}
	if err := json.Unmarshal(data, &rows); err != nil {
		return nil, setAsideDamaged(path)
	}
	return rows, nil
}

// setAsideDamaged renames path to <name>.damaged-<date-time>.json, never over
// an earlier one.
func setAsideDamaged(path string) error {
	base := lockPath(path, ".damaged-"+time.Now().Format("20060102-150405"))
	name := base + ".json"
	for n := 2; ; n++ {
		if _, err := os.Lstat(name); err != nil {
			break
		}
		name = fmt.Sprintf("%s-%d.json", base, n)
	}
	return renameFile(path, name)
}

func writeOutbox(userID string, rows []map[string]interface{}) error {
	path, err := outboxPath(userID)
	if err != nil {
		return err
	}
	if len(rows) == 0 {
		err := os.Remove(path)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	data, err := json.MarshalIndent(rows, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(path, data, true)
}

// isRetryable reports whether a failed save is worth keeping for later: a
// network failure or a 5xx. A 4xx (for example a database limit refusing the
// row) would fail the same way forever.
func isRetryable(err error) bool {
	var apiErr *APIError
	if errors.As(err, &apiErr) {
		return apiErr.Status >= 500 || apiErr.Status == 408 || apiErr.Status == 429
	}
	return true
}

// insertSession posts one session row. On a retryable failure it stores the
// row in the outbox and returns ErrQueued.
func (c *Client) insertSession(body map[string]interface{}) error {
	_, err := c.doRequest("POST", "/rest/v1/sessions", body, nil)
	if err == nil || !isRetryable(err) {
		return err
	}
	if kerr := withOutbox(c.userID, func(rows []map[string]interface{}) error {
		return writeOutbox(c.userID, append(rows, body))
	}); kerr != nil {
		return fmt.Errorf("%v; and could not keep it offline: %w", err, kerr)
	}
	return ErrQueued
}

// PendingSessions returns how many of this user's sessions wait in the outbox.
func (c *Client) PendingSessions() int {
	if c.local != nil {
		return 0
	}
	n := 0
	_ = withOutbox(c.userID, func(rows []map[string]interface{}) error {
		n = len(rows)
		return nil
	})
	return n
}

// FlushPendingSessions sends the sessions kept in the outbox. A row the
// server refuses outright is dropped (it can never succeed); rows that still
// fail for a retryable reason stay. Before posting, it checks for an existing
// row with the same habit and start time, so a save whose reply was lost is
// not stored twice. Returns how many rows were saved.
//
// Only one window uploads at a time; while another does, this does nothing.
// Sessions can be added meanwhile: each row that is done is taken out of the
// file as it is then, not as it was when the upload began.
func (c *Client) FlushPendingSessions() (int, error) {
	if c.local != nil {
		return 0, nil
	}
	path, err := outboxPath(c.userID)
	if err != nil {
		return 0, err
	}
	if !sendMu.TryLock() {
		return 0, nil
	}
	defer sendMu.Unlock()
	sending, err := tryLockFile(lockPath(path, ".send.lock"))
	if errors.Is(err, errLocked) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	defer sending.Unlock()

	var rows []map[string]interface{}
	if err := withOutbox(c.userID, func(queued []map[string]interface{}) error {
		rows = queued
		return nil
	}); err != nil {
		return 0, err
	}
	saved := 0
	var lastErr error
	for _, row := range rows {
		exists, err := c.sessionExists(row)
		if err == nil && !exists {
			_, err = c.doRequest("POST", "/rest/v1/sessions", row, nil)
		}
		switch {
		case err == nil:
			saved++
		case isRetryable(err):
			lastErr = err
			continue
		default:
			lastErr = err // refused for good: drop it
		}
		if err := removeFromOutbox(c.userID, row); err != nil {
			return saved, err
		}
	}
	return saved, lastErr
}

// removeFromOutbox takes the first row equal to row out of the queue.
func removeFromOutbox(userID string, row map[string]interface{}) error {
	return withOutbox(userID, func(rows []map[string]interface{}) error {
		for i := range rows {
			if reflect.DeepEqual(rows[i], row) {
				return writeOutbox(userID, append(rows[:i], rows[i+1:]...))
			}
		}
		return nil
	})
}

func (c *Client) sessionExists(row map[string]interface{}) (bool, error) {
	start, _ := row["start_time"].(string)
	habit := fmt.Sprint(row["habit_id"])
	path := "/rest/v1/sessions?select=id&limit=1&habit_id=eq." + url.QueryEscape(habit) +
		"&start_time=eq." + url.QueryEscape(start)
	data, err := c.doRequest("GET", path, nil, nil)
	if err != nil {
		return false, err
	}
	var found []struct{ ID int }
	if err := json.Unmarshal(data, &found); err != nil {
		return false, err
	}
	return len(found) > 0, nil
}
