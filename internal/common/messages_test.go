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

// A refused session is named with its study day when that is not today.
func TestRefusedNamesTheDay(t *testing.T) {
	today := StudyDay(time.Now())
	for _, ago := range []struct{ years, days int }{{0, 0}, {0, 1}, {0, 9}, {1, 0}} {
		day := today.AddDate(-ago.years, 0, -ago.days)
		start := time.Date(day.Year(), day.Month(), day.Day(), 10, 18, 0, 0, time.Local)
		said := "10:18"
		if day.Year() != today.Year() {
			said = day.Format("2 January 2006 ") + said
		} else if !day.Equal(today) {
			said = day.Format("2 January ") + said
		}
		want := "The server refused a session (" + said + ", 0.4h): no. "
		if got := (Refused{Start: start, Seconds: 1500, Reason: "no"}).Text(); !strings.HasPrefix(got, want) {
			t.Errorf("%q, want %q", got, want)
		}
	}
}
