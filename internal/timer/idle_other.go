//go:build !darwin

package timer

import "time"

// systemIdle is only implemented on macOS; elsewhere the idle trigger is off.
func systemIdle() (time.Duration, bool) { return 0, false }
