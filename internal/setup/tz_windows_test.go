package setup

import (
	"testing"
	"time"
)

func TestZoneNamesLoadOnWindows(t *testing.T) {
	for _, tz := range []string{"Europe/Amsterdam", "America/New_York", "Asia/Tokyo"} {
		if _, err := time.LoadLocation(tz); err != nil {
			t.Errorf("LoadLocation(%q): %v", tz, err)
		}
	}
}

func TestEveryWindowsZoneMapsToALoadableZone(t *testing.T) {
	for id, tz := range windowsZones {
		if got := zoneFromWindowsID(id); got != tz {
			t.Errorf("zoneFromWindowsID(%q) = %q, want %q", id, got, tz)
		}
	}
	if got := zoneFromWindowsID("Not A Zone"); got != "" {
		t.Errorf("unknown ID gave %q", got)
	}
}

func TestDetectTimezoneReadsTheRegistry(t *testing.T) {
	t.Setenv("TZ", "")
	id := windowsTimezoneID()
	if id == "" {
		t.Fatal("no TimeZoneKeyName in the registry")
	}
	got := DetectTimezone()
	t.Logf("Windows zone %q -> %q", id, got)
	if got == "" {
		t.Errorf("DetectTimezone() is empty for Windows zone %q", id)
	}
}
