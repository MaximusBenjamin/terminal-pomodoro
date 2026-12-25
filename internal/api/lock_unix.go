//go:build unix

package api

import (
	"errors"
	"os"
	"syscall"
)

// lockHandle locks the whole of f with flock.
func lockHandle(f *os.File, wait bool) error {
	how := syscall.LOCK_EX
	if !wait {
		how |= syscall.LOCK_NB
	}
	for {
		switch err := syscall.Flock(int(f.Fd()), how); err {
		case syscall.EINTR:
			continue
		case syscall.EWOULDBLOCK:
			return errLocked
		case syscall.ENOLCK: // a network file system without a lock service
			return errors.ErrUnsupported
		default:
			return err
		}
	}
}

// renameBusy is never true here: a file in use can be replaced.
func renameBusy(error) bool { return false }

// unlockHandle has nothing to do: closing the file frees a flock.
func unlockHandle(*os.File) {}
