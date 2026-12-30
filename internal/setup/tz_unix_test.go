//go:build !windows

package setup

import (
	"os"
	"path/filepath"
	"testing"
)

func TestZoneFromFiles(t *testing.T) {
	for name, c := range map[string]struct {
		link, copied, written, want string
	}{
		"macOS":                      {link: "/var/db/timezone/zoneinfo/Europe/Amsterdam", want: "Europe/Amsterdam"},
		"Linux":                      {link: "../usr/share/zoneinfo/America/New_York", written: "Europe/London\n", want: "America/New_York"},
		"Linux with a copy":          {copied: "TZif", written: "Europe/London\n", want: "Europe/London"},
		"Linux without the file":     {written: " Asia/Tokyo \n", want: "Asia/Tokyo"},
		"a link to somewhere else":   {link: "/etc/somewhere", written: "Asia/Tokyo\n", want: "Asia/Tokyo"},
		"a copy and nothing written": {copied: "TZif"},
		"nothing":                    {},
		"an empty file":              {written: "\n"},
		"not a zone":                 {written: "Not/AZone\n"},
		"Local":                      {written: "Local\n"},
	} {
		dir := t.TempDir()
		localtime, timezone := filepath.Join(dir, "localtime"), filepath.Join(dir, "timezone")
		var err error
		if c.link != "" {
			err = os.Symlink(c.link, localtime)
		} else if c.copied != "" {
			err = os.WriteFile(localtime, []byte(c.copied), 0o600)
		}
		if err == nil && c.written != "" {
			err = os.WriteFile(timezone, []byte(c.written), 0o600)
		}
		if err != nil {
			t.Fatal(err)
		}
		if got := zoneFromFiles(localtime, timezone); got != c.want {
			t.Errorf("%s: got %q, want %q", name, got, c.want)
		}
	}
}
