package store

import "testing"

func TestDumpAddress(t *testing.T) {
	for path, want := range map[string]string{
		"/Users/me/.pomo/pomo.db":   "file:///Users/me/.pomo/pomo.db?mode=ro",
		"C:/Users/me/.pomo/pomo.db": "file:///C:/Users/me/.pomo/pomo.db?mode=ro",
	} {
		if got := address(path); got != want {
			t.Errorf("address(%q) = %q, want %q", path, got, want)
		}
	}
}
