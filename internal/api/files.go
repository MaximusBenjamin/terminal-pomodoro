package api

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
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
	return os.Rename(f.Name(), path)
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
