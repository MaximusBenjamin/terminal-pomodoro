package api

import (
	"testing"
	"time"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/store"
)

// A day begins when the clock shows 4:00, also on the nights the clock changes,
// as in the database: every minute of 2026. In Havana and Santiago the clocks
// jump over midnight.
func TestStudyDayFollowsTheClock(t *testing.T) {
	for _, name := range []string{"Europe/Amsterdam", "America/New_York", "Australia/Lord_Howe", "Asia/Kolkata", "America/Havana", "America/Santiago"} {
		zone, err := time.LoadLocation(name)
		if err != nil {
			t.Fatal(err)
		}
		wrong := 0
		end := time.Date(2027, 1, 1, 0, 0, 0, 0, zone)
		for at := time.Date(2026, 1, 1, 0, 0, 0, 0, zone); at.Before(end); at = at.Add(time.Minute) {
			clock := at.Format("2006-01-02 15:04")
			want := clock[:10]
			if clock[11:13] < "04" {
				day, _ := time.Parse("2006-01-02", want)
				want = day.AddDate(0, 0, -1).Format("2006-01-02")
			}
			got, old := EffectiveDate(at).Format("2006-01-02"), store.EffectiveDate(at).Format("2006-01-02")
			if got != want || old != want {
				if wrong++; wrong == 1 {
					t.Errorf("%s %s: day %s (api), %s (store), want %s", name, clock, got, old, want)
				}
			}
		}
		if wrong > 0 {
			t.Errorf("%s: %d minutes wrong", name, wrong)
		}
	}
}
