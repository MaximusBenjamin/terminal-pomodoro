package stats

import (
	"testing"
	"time"
)

// Wednesday 16 Dec 2026, ISO week 51.
var wed = time.Date(2026, 12, 16, 0, 0, 0, 0, time.Local)

func days(hoursByOffset map[int]float64) map[string]int {
	out := map[string]int{}
	for off, h := range hoursByOffset {
		out[wed.AddDate(0, 0, -off).Format("2006-01-02")] = int(h * 3600)
	}
	return out
}

func TestStreakRule(t *testing.T) {
	tests := []struct {
		name       string
		daily      map[int]float64 // days before wed -> hours
		min, lw    int
		wantStreak int
		wantUsed   int
	}{
		{"no sessions, no leeway", nil, 0, 0, 0, 0},
		// Was 2 and 365 under the old rule: leeway days counted as study.
		{"no sessions, 1 leeway a week", nil, 0, 1, 0, 1},
		{"no sessions, 7 leeway a week", nil, 0, 7, 0, 2},
		{"studied the last three days", map[int]float64{1: 1, 2: 1, 3: 1}, 0, 0, 3, 0},
		{"today counts once studied", map[int]float64{0: 0.5, 1: 1}, 0, 0, 2, 0},
		{"unfinished today does not break", map[int]float64{1: 1, 2: 1}, 0, 0, 2, 0},
		{"one subject a day is enough", map[int]float64{1: 2, 2: 2, 3: 2, 4: 2}, 0, 0, 4, 0},
		{"a gap breaks without leeway", map[int]float64{1: 1, 3: 1}, 0, 0, 1, 0},
		{"a leeway day bridges but adds nothing", map[int]float64{1: 1, 3: 1}, 0, 1, 2, 1},
		{"below the minimum does not count", map[int]float64{1: 0.25, 2: 1}, 30, 0, 0, 0},
		{"minimum reached counts", map[int]float64{1: 0.5, 2: 1}, 30, 0, 2, 0},
		// Mon 14 and Tue 15 Dec are this week; Sun 13 Dec is last week.
		{"leeway is per ISO week", map[int]float64{1: 1, 3: 1, 5: 1}, 0, 1, 3, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := calculateStreakAt(days(tt.daily), tt.min, tt.lw, wed)
			if r.CurrentStreak != tt.wantStreak || r.LeewayUsedWeek != tt.wantUsed {
				t.Fatalf("streak %d used %d, want %d and %d", r.CurrentStreak, r.LeewayUsedWeek, tt.wantStreak, tt.wantUsed)
			}
		})
	}
}
