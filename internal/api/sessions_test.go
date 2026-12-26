package api

import (
	"testing"
	"time"
)

// The server sends at most 1,000 rows a request; the Stats tab counts all.
func TestStatsReadEverySession(t *testing.T) {
	c, s, _ := exportClient(t) // 2,600 sessions
	all, err := c.AllSessionsWithHabits()
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 2600 {
		t.Fatalf("%d sessions, want 2600", len(all))
	}
	want := 0
	for i, row := range s.tables["sessions"] {
		want += row["actual_seconds"].(int)
		if got := all[len(all)-1-i]; !got.StartTime.Equal(row["start_time"].(time.Time)) {
			t.Fatalf("not newest first: session %d from the end starts at %v", i, got.StartTime)
		}
	}
	if hours, err := c.AllTimeHours(); err != nil || int(hours*3600+0.5) != want {
		t.Errorf("%v hours (%v), want %v", hours, err, float64(want)/3600)
	}
}
