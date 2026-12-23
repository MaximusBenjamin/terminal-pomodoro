package api

import (
	"errors"
	"os"

	"golang.org/x/sys/windows"
)

// lockHandle locks the first byte of f with LockFileEx, which is all the lock
// holders have to agree on.
func lockHandle(f *os.File, wait bool) error {
	flags := uint32(windows.LOCKFILE_EXCLUSIVE_LOCK)
	if !wait {
		flags |= windows.LOCKFILE_FAIL_IMMEDIATELY
	}
	err := windows.LockFileEx(windows.Handle(f.Fd()), flags, 0, 1, 0, new(windows.Overlapped))
	switch {
	case errors.Is(err, windows.ERROR_LOCK_VIOLATION):
		return errLocked
	case errors.Is(err, windows.ERROR_INVALID_FUNCTION): // a file system without locks
		return errors.ErrUnsupported
	}
	return err
}

// renameBusy reports whether a rename failed because the file is open.
func renameBusy(err error) bool {
	return errors.Is(err, windows.ERROR_ACCESS_DENIED) || errors.Is(err, windows.ERROR_SHARING_VIOLATION)
}

// unlockHandle frees the lock now; Windows may be late to free it on close.
func unlockHandle(f *os.File) {
	_ = windows.UnlockFileEx(windows.Handle(f.Fd()), 0, 1, 0, new(windows.Overlapped))
}
