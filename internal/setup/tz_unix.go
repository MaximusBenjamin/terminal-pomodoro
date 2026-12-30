//go:build !windows

package setup

// systemTimezone reads the zone the system is set to.
func systemTimezone() string { return zoneFromFiles("/etc/localtime", "/etc/timezone") }
