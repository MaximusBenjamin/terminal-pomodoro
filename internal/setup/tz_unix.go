//go:build !windows

package setup

import "os"

// systemTimezone reads the zone from the /etc/localtime link.
func systemTimezone() string {
	target, err := os.Readlink("/etc/localtime")
	if err != nil {
		return ""
	}
	return zoneFromPath(target)
}
