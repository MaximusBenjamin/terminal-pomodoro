package api

import (
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// ErrDeleteUnknown means no answer says whether the account is still there.
var ErrDeleteUnknown = errors.New("tpom does not know whether your account was deleted. Try again.")

// ErrDeleteSignedOut means the sign-in ended before the server could be asked.
// That also happens to an account that was deleted, its reply lost.
var ErrDeleteSignedOut = errors.New("Your sign-in has ended, so tpom cannot tell whether your account was deleted. " +
	"Run tpom login: if it still lets you in, delete again.")

// DeleteAccount deletes the signed-in account and everything the server holds
// of it. Nothing on this computer is touched (see RemoveDeletedAccount). It may
// be tried again after ErrDeleteUnknown.
func (c *Client) DeleteAccount() error {
	reply, err := c.rpc("delete_my_account", map[string]interface{}{})
	var apiErr *APIError
	var netErr net.Error
	switch {
	case err == nil && len(reply) == 0: // the server's 204
		return nil
	case err == nil, errors.As(err, &apiErr) && apiErr.Status >= 500,
		errors.Is(err, errNoConnection), errors.As(err, &netErr), errors.Is(err, io.ErrUnexpectedEOF):
		return ErrDeleteUnknown
	case errors.Is(err, errSessionExpired):
		return ErrDeleteSignedOut
	}
	return rpcError(err)
}

// removePath is os.RemoveAll; tests make it fail.
var removePath = os.RemoveAll

// RemoveDeletedAccount removes from this computer what belongs to the account
// DeleteAccount has deleted. kept names what stays of the person's hours, and
// left what should have gone and could not.
//
// Offline hours that never moved are set aside first, and the sign-in goes
// next, so that stopping halfway leaves nothing a later account would take.
func (c *Client) RemoveDeletedAccount() (kept, left []string) {
	dir, err := DataDir()
	if err != nil {
		return nil, []string{err.Error()}
	}
	if err := setAsideOffline(dir); err != nil {
		left = append(left, filepath.Join(dir, offlineFile))
	}
	remove := func(path string) {
		if removePath(path) != nil {
			left = append(left, path)
		}
	}
	// Only this account's: another window may have signed in to another since.
	if path, lock, err := lockAuth(); err != nil {
		left = append(left, filepath.Join(dir, "auth.json"))
	} else {
		defer lock.Unlock()
		if auth, err := LoadAuth(); err == nil && userIDFromJWT(auth.AccessToken) == c.userID {
			remove(path)
		}
	}
	// The id is part of each name, so it must be one: see cachePath.
	if _, err := c.cachePath(); err == nil {
		entries, err := os.ReadDir(dir)
		if err != nil {
			left = append(left, dir)
		}
		for _, e := range entries {
			for _, kind := range []string{"pending_sessions_", "refused_sessions_", "overlaps_", "cache_"} {
				if strings.HasPrefix(e.Name(), kind+c.userID+".") {
					remove(filepath.Join(dir, e.Name()))
				}
			}
		}
		remove(filepath.Join(dir, "runs", c.userID))
	}

	// The exports are where Settings makes them, in the home folder.
	if home, err := os.UserHomeDir(); err == nil {
		kept = append(kept, named(home, "tpom-export-*")...)
	}
	for _, pattern := range []string{"offline-uploaded-*.json", "pomo.db", "offline-not-moved-*.json"} {
		kept = append(kept, named(dir, pattern)...)
	}
	return kept, left
}

// named is what in dir matches pattern: its path, or with several the pattern
// and their number.
func named(dir, pattern string) []string {
	entries, _ := os.ReadDir(dir)
	var found []string
	for _, e := range entries {
		if ok, _ := filepath.Match(pattern, e.Name()); ok {
			found = append(found, filepath.Join(dir, e.Name()))
		}
	}
	if len(found) > 1 {
		return []string{fmt.Sprintf("%s (%d)", filepath.Join(dir, pattern), len(found))}
	}
	return found
}

// setAsideOffline renames an offline file that is still there, whose hours so
// never moved to the account, so that they do not move to a later one.
func setAsideOffline(dir string) error {
	store := &offlineStore{path: filepath.Join(dir, offlineFile)}
	unlock, err := store.lock()
	if err != nil {
		return err
	}
	defer unlock()
	if _, err := os.Stat(store.path); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	base := filepath.Join(dir, "offline-not-moved-"+time.Now().Format("2006-01-02"))
	name := base + ".json"
	for n := 2; ; n++ {
		if _, err := os.Lstat(name); err != nil {
			break
		}
		name = fmt.Sprintf("%s-%d.json", base, n)
	}
	return renameFile(store.path, name)
}
