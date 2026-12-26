package log

import (
	"strings"
	"testing"
	"time"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/api"
)

// The autumn hour from 2 to 3 is on the clock twice. Changing only a session's
// length leaves its start in the pass it was in; another time moves it.
func TestEditInTheRepeatedHour(t *testing.T) {
	zone, err := time.LoadLocation("Europe/Amsterdam")
	if err != nil {
		t.Fatal(err)
	}
	was := time.Local
	time.Local = zone
	defer func() { time.Local = was }()

	now := time.Date(2026, 10, 26, 12, 0, 0, 0, zone)
	for pass, hourUTC := range []int{0, 1} { // 02:42 summer time, then winter time
		start := time.Date(2026, 10, 25, hourUTC, 42, 37, 0, time.UTC).In(zone)
		orig := api.SessionWithHabit{ID: 9, HabitID: 2, HabitName: "mathematics", StartTime: start, ActualSecs: 10 * 60}
		text := editPrefill(orig)
		for _, tt := range []struct {
			old, new string
			moved    bool
		}{
			{"10m", "5m", false},
			{"10m", "15m", false},
			{"02:42", "02:50", true},
		} {
			parsed, err := parseSession(strings.Replace(text, tt.old, tt.new, 1), testHabits, now)
			if err != nil {
				t.Fatalf("pass %d, %q: %v", pass+1, text, err)
			}
			got, _, _ := applyEdit(orig, parsed)
			if tt.moved && got.Format("15:04") != "02:50" || !tt.moved && !got.Equal(start) {
				t.Errorf("pass %d, %s to %s: starts %v, was %v", pass+1, tt.old, tt.new, got, start)
			}
		}
	}
}
