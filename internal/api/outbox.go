package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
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

// outboxMu serialises access to the outbox file within this process.
var outboxMu sync.Mutex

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
		return nil, fmt.Errorf("reading %s: %w", path, err)
	}
	return rows, nil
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
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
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
	outboxMu.Lock()
	defer outboxMu.Unlock()
	rows, rerr := readOutbox(c.userID)
	if rerr != nil {
		return fmt.Errorf("%v; and could not keep it offline: %w", err, rerr)
	}
	if werr := writeOutbox(c.userID, append(rows, body)); werr != nil {
		return fmt.Errorf("%v; and could not keep it offline: %w", err, werr)
	}
	return ErrQueued
}

// PendingSessions returns how many of this user's sessions wait in the outbox.
func (c *Client) PendingSessions() int {
	if c.local != nil {
		return 0
	}
	outboxMu.Lock()
	defer outboxMu.Unlock()
	rows, _ := readOutbox(c.userID)
	return len(rows)
}

// FlushPendingSessions sends the sessions kept in the outbox. A row the
// server refuses outright is dropped (it can never succeed); rows that still
// fail for a retryable reason stay. Before posting, it checks for an existing
// row with the same habit and start time, so a save whose reply was lost is
// not stored twice. Returns how many rows were saved.
func (c *Client) FlushPendingSessions() (int, error) {
	if c.local != nil {
		return 0, nil
	}
	outboxMu.Lock()
	defer outboxMu.Unlock()
	rows, err := readOutbox(c.userID)
	if err != nil || len(rows) == 0 {
		return 0, err
	}
	var keep []map[string]interface{}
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
			keep = append(keep, row)
			lastErr = err
		default:
			lastErr = err // refused for good: drop it
		}
	}
	if werr := writeOutbox(c.userID, keep); werr != nil {
		return saved, werr
	}
	return saved, lastErr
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
