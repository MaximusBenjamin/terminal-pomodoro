package common

import (
	"strings"
	"testing"
	"time"
)

// amsterdam makes it the computer's zone for one test.
func amsterdam(t *testing.T) {
	zone, err := time.LoadLocation("Europe/Amsterdam")
	if err != nil {
		t.Fatal(err)
	}
	was := time.Local
	time.Local = zone
	t.Cleanup(func() { time.Local = was })
}

// The overlap message says which day on the nights the clock changes, too.
func TestOverlapDayOnClockChangeNights(t *testing.T) {
	amsterdam(t)
	for _, tt := range []struct {
		start time.Time
		date  string // said after the session's times; "" for today
	}{
		{time.Date(2026, 3, 29, 4, 30, 0, 0, time.Local), ""},
		{time.Date(2026, 10, 25, 2, 10, 0, 0, time.UTC), "24 October"}, // 03:10, winter time
	} {
		now := time.Date(2026, tt.start.Month(), tt.start.Local().Day(), 12, 0, 0, 0, time.Local)
		text := Overlap{Name: "maths", Start: tt.start, Seconds: 600, Others: []Taken{{Name: "art", Start: tt.start, Seconds: 600}}}.textAt(now)
		head, _, _ := strings.Cut(text, " was not saved")
		if got := strings.Contains(head, "("); got != (tt.date != "") || !strings.Contains(head, tt.date) {
			t.Errorf("%q, want the date %q", head, tt.date)
		}
	}
}
