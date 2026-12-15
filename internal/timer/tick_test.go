package timer

import "testing"

// A quick pause and resume leaves the previous tick in flight. It must be
// dropped, or two tick chains run and every second is counted twice.
func TestQuickPauseResumeKeepsOneTickChain(t *testing.T) {
	m, _ := started(25)
	staleTick := TickMsg{gen: m.tickGen}

	m = press(m, " ") // pause
	m = press(m, " ") // resume within the same second

	m, _ = m.Update(staleTick)
	if m.elapsed != 0 {
		t.Fatalf("stale tick counted: elapsed = %d, want 0", m.elapsed)
	}
	m, _ = m.Update(TickMsg{gen: m.tickGen})
	if m.elapsed != 1 {
		t.Fatalf("elapsed = %d, want 1", m.elapsed)
	}
}
