package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/common"
)

// What tpom needs to open without asking the server is remembered in
// cache_<user>.json: the subjects of the last read, and that setup is done. A
// file that is damaged or missing counts as empty.

type remembered struct {
	Version   int        `json:"version"`
	Habits    []apiHabit `json:"habits"`
	SetupDone bool       `json:"setup_done"`
}

// cacheMu does within this process what the file lock does between windows.
var cacheMu sync.Mutex

func (c *Client) cachePath() (string, error) {
	if c.userID == "" || strings.ContainsAny(c.userID, `/\.`) {
		return "", errors.New("no signed-in user for the cache")
	}
	dir, err := DataDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "cache_"+c.userID+".json"), nil
}

func readCache(path string) remembered {
	var r remembered
	data, err := os.ReadFile(path)
	if err != nil || json.Unmarshal(data, &r) != nil || r.Version != 1 {
		return remembered{}
	}
	return r
}

// remember changes the cache with fn. It is only ever a help at the next start,
// so a failure to write it is not reported.
func (c *Client) remember(fn func(*remembered)) {
	path, err := c.cachePath()
	if err != nil {
		return
	}
	cacheMu.Lock()
	defer cacheMu.Unlock()
	lock, err := lockFile(lockPath(path, ".lock"))
	if err != nil {
		return
	}
	defer lock.Unlock()
	r := readCache(path)
	fn(&r)
	r.Version = 1
	if data, err := json.Marshal(r); err == nil {
		_ = writeFileAtomic(path, data, false)
	}
}

// CachedHabits is the subject list without asking the server: what was last
// read from it, or in offline use what the offline file holds.
func (c *Client) CachedHabits() []common.Habit {
	if c.local != nil {
		habits, _ := c.local.listHabits()
		return habits
	}
	path, err := c.cachePath()
	if err != nil {
		return nil
	}
	var habits []common.Habit
	for _, h := range readCache(path).Habits {
		habits = append(habits, h.toCommon())
	}
	return habits
}

// SetupDone reports whether the server has said before that this account is
// set up.
func (c *Client) SetupDone() bool {
	path, err := c.cachePath()
	return err == nil && readCache(path).SetupDone
}

// LoadProblem is what to say on screen after a read failed with err: that there
// is no connection, or what the server answered. "" for nil.
func LoadProblem(err error) string {
	if err == nil {
		return ""
	}
	var apiErr *APIError
	if errors.As(err, &apiErr) {
		reason := Reason(apiErr)
		if reason == apiErr.Error() { // no message in the reply, maybe a whole page
			reason = fmt.Sprintf("server error %d", apiErr.Status)
		}
		return "Could not load: " + reason
	}
	if unreachable(err) {
		return common.NoConnection
	}
	return "Could not load: " + err.Error()
}

// unreachable reports whether nothing came back, or a reply was cut off.
func unreachable(err error) bool {
	var netErr net.Error
	return errors.Is(err, errNoConnection) || errors.As(err, &netErr) || errors.Is(err, io.ErrUnexpectedEOF)
}
