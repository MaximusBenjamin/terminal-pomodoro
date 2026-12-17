package setup

import (
	"syscall"
	"time"
	"unsafe"

	// Windows has no zoneinfo database of its own, so without this
	// time.LoadLocation fails for every zone name and the time zone question
	// could never be answered.
	_ "time/tzdata"
)

// systemTimezone maps the Windows time zone ID in the registry to its IANA
// zone.
func systemTimezone() string {
	return zoneFromWindowsID(windowsTimezoneID())
}

func zoneFromWindowsID(id string) string {
	tz := windowsZones[id]
	if tz == "" {
		return ""
	}
	if _, err := time.LoadLocation(tz); err != nil {
		return ""
	}
	return tz
}

// windowsTimezoneID reads TimeZoneKeyName ("W. Europe Standard Time"), the
// zone chosen in Windows' date and time settings.
func windowsTimezoneID() string {
	path, err := syscall.UTF16PtrFromString(`SYSTEM\CurrentControlSet\Control\TimeZoneInformation`)
	if err != nil {
		return ""
	}
	var key syscall.Handle
	if syscall.RegOpenKeyEx(syscall.HKEY_LOCAL_MACHINE, path, 0, syscall.KEY_READ, &key) != nil {
		return ""
	}
	defer syscall.RegCloseKey(key)
	name, err := syscall.UTF16PtrFromString("TimeZoneKeyName")
	if err != nil {
		return ""
	}
	var typ uint32
	buf := make([]uint16, 128)
	n := uint32(len(buf) * 2)
	if syscall.RegQueryValueEx(key, name, nil, &typ, (*byte)(unsafe.Pointer(&buf[0])), &n) != nil || typ != syscall.REG_SZ {
		return ""
	}
	return syscall.UTF16ToString(buf[:n/2])
}
