package api

import (
	"errors"
	"fmt"
	"os"
)

// errLocked means another holder has the lock.
var errLocked = errors.New("the file is locked by another tpom window")

// fileLock is a lock on a file, shared by every process on this computer. The
// system frees it when its program dies, so it never goes stale. Lock files are
// separate from the data they guard and are never deleted: a window could
// otherwise lock a file that another has just removed.
type fileLock struct{ f *os.File }

// lockFile takes the lock on path, creating the file, and waits for it.
func lockFile(path string) (*fileLock, error) { return openLock(path, true) }

// tryLockFile is lockFile without the wait: errLocked when the lock is taken.
func tryLockFile(path string) (*fileLock, error) { return openLock(path, false) }

func openLock(path string, wait bool) (*fileLock, error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	// A file system that cannot lock is used without.
	if err := lockHandle(f, wait); err != nil && !errors.Is(err, errors.ErrUnsupported) {
		_ = f.Close()
		if errors.Is(err, errLocked) {
			return nil, errLocked
		}
		return nil, fmt.Errorf("locking %s: %w", path, err)
	}
	return &fileLock{f}, nil
}

// Unlock frees the lock.
func (l *fileLock) Unlock() {
	unlockHandle(l.f)
	_ = l.f.Close()
}
