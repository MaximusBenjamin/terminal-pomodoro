package log

import (
	"testing"
	"time"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/api"
)

func TestB6UnderAMinuteIsInSeconds(t *testing.T) {
	start := time.Date(2026, 12, 8, 14, 5, 37, 0, time.Local)
	orig := api.SessionWithHabit{ID: 9, HabitID: 2, HabitName: "mathematics", StartTime: start, ActualSecs: 42}

	text := editPrefill(orig)
	if want := "42s mathematics 14:05 2026-12-08"; text != want {
		t.Fatalf("the text to edit is %q, want %q", text, want)
	}
	parsed, err := ParseSessionInput(text, testHabits)
	if err != nil {
		t.Fatalf("prefill %q does not parse: %v", text, err)
	}
	gotStart, actual, overtime := applyEdit(orig, parsed)
	if !gotStart.Equal(start) || actual != 42 || overtime != 0 {
		t.Fatalf("unchanged edit of %q gave start %v, %ds, overtime %ds", text, gotStart, actual, overtime)
	}
}

func TestEditKeepsDateTimeAndOvertime(t *testing.T) {
	start := time.Date(2026, 12, 8, 14, 5, 37, 0, time.Local)
	orig := api.SessionWithHabit{ID: 9, HabitID: 2, HabitName: "mathematics",
		StartTime: start, ActualSecs: 30*60 + 12, Overtime: 5*60 + 12}

	text := editPrefill(orig)
	parsed, err := ParseSessionInput(text, testHabits)
	if err != nil {
		t.Fatalf("prefill %q does not parse: %v", text, err)
	}
	gotStart, actual, overtime := applyEdit(orig, parsed)
	if !gotStart.Equal(start) || actual != orig.ActualSecs || overtime != orig.Overtime {
		t.Fatalf("unchanged edit of %q gave start %v, %ds, overtime %ds; want %v, %ds, %ds",
			text, gotStart, actual, overtime, start, orig.ActualSecs, orig.Overtime)
	}

	// Shorten by 10 minutes: overtime shrinks by the same amount, not to zero.
	parsed.DurationSecs = 20 * 60
	_, actual, overtime = applyEdit(orig, parsed)
	if actual != 20*60 || overtime != 0 {
		t.Fatalf("shortened: actual %d overtime %d, want 1200 and 0", actual, overtime)
	}
	parsed.DurationSecs = 40 * 60
	_, actual, overtime = applyEdit(orig, parsed)
	if actual != 40*60 || overtime != 5*60+12+(40*60-orig.ActualSecs) {
		t.Fatalf("lengthened: actual %d overtime %d", actual, overtime)
	}
}
