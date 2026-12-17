package timer

import "testing"

// GetLastInputInfo only has a meaning in a desktop session; over SSH it may
// fail, so this only checks that a reading, when there is one, is sane.
func TestSystemIdleOnWindows(t *testing.T) {
	d, ok := systemIdle()
	t.Logf("idle %v ok=%v", d, ok)
	if ok && d < 0 {
		t.Errorf("negative idle time %v", d)
	}
}
