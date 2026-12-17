//go:build !darwin && !windows

package timer

import "time"

// systemIdle is only implemented on macOS and Windows; elsewhere the idle
// trigger is off.
func systemIdle() (time.Duration, bool) { return 0, false }
