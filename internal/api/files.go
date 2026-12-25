package api

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Several tpom windows share the files in the data folder. A file is replaced
// in one step (writeFileAtomic), and reading, changing and writing it back
// happens under its lock (lock.go), so no window erases another's work.

// writeFileAtomic replaces path with data in one step: a temporary file with a
// name of its own in the same folder, readable by this user only, flushed to
// disk when sync, then renamed over path. A program that dies halfway leaves
// path as it was.
func writeFileAtomic(path string, data []byte, sync bool) (err error) {
	f, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".tmp-*") // mode 0600
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			_ = f.Close()
			_ = os.Remove(f.Name())
		}
	}()
	if _, err = f.Write(data); err != nil {
		return err
	}
	if sync {
		if err = f.Sync(); err != nil {
			return err
		}
	}
	if err = f.Close(); err != nil {
		return err
	}
	return renameFile(f.Name(), path)
}

// How long renameFile goes on trying to replace a file that is in use.
const (
	renameRetryEvery = 10 * time.Millisecond
	renameRetryFor   = 2 * time.Second
)

// renameFile is os.Rename for files that other windows use. Windows refuses to
// replace or move a file while anyone has it open, even only to read it, so
// there it tries again until the other window is done (renameBusy).
func renameFile(from, to string) error {
	return retryRename(os.Rename, renameBusy, from, to)
}

// retryRename calls rename until it works, fails for a reason other than busy,
// or renameRetryFor has passed. It returns the last error.
func retryRename(rename func(from, to string) error, busy func(error) bool, from, to string) error {
	deadline := time.Now().Add(renameRetryFor)
	for {
		err := rename(from, to)
		if err == nil || !busy(err) || !time.Now().Before(deadline) {
			return err
		}
		time.Sleep(renameRetryEvery)
	}
}

// lockPath is the lock file of the data file path: its name with ".lock" (or
// suffix) in place of ".json".
func lockPath(path, suffix string) string {
	return strings.TrimSuffix(path, ".json") + suffix
}

// DamagedFileError means a data file is there but cannot be understood.
type DamagedFileError struct {
	Path string
	Err  error
}

func (e *DamagedFileError) Error() string { return fmt.Sprintf("reading %s: %v", e.Path, e.Err) }

func (e *DamagedFileError) Unwrap() error { return e.Err }
