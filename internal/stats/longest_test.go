package stats

import (
	"fmt"
	"math/rand"
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/api"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/common"
)

var (
	counting = common.Habit{ID: 1, Name: "maths", CountsForStreak: true}
	aside    = common.Habit{ID: 2, Name: "side project"}
)

// The longest streak starts at the first day that counts, as on the Board: the
// days before it use no leeway.
func TestLongestStreakStartsAtTheFirstCountingDay(t *testing.T) {
	// X counts, x is too short, s is on a subject that does not count, . is
	// nothing. The last mark is today, Friday 18 December, after whole weeks.
	for _, tt := range []struct {
		marks string
		want  int
	}{
		{"sXX.X.XX.XX...X.X..X...X.X.X..X", 5}, // the report's example
		{"sX.XX.......", 3},
		{"xX.XX.......", 3},
		{"sxs.x", 0},
	} {
		now := time.Date(2026, 12, 18, 17, 0, 0, 0, time.Local)
		var ss []api.SessionWithHabit
		for i, mark := range tt.marks {
			h, mins := counting, 60
			switch mark {
			case '.':
				continue
			case 'x':
				mins = 10
			case 's':
				h = aside
			}
			ss = append(ss, studied(h, len(tt.marks)-1-i-2, mins))
		}
		m := buildMine(ss, []common.Habit{counting, aside}, "Alex", 30, 1, now)
		if got := m.profile.BestStreak; got != tt.want {
			t.Errorf("%q: longest %d, want %d", tt.marks, got, tt.want)
		}
	}
}

// serverStreak is best_streak of profile_streaks in
// supabase/migrations/20261218000000_profiles.sql, over seconds per day on
// subjects that count.
func serverStreak(secs map[time.Time]int, today time.Time, minMinutes, leeway int) int {
	counted := map[time.Time]bool{}
	var first time.Time
	for d, s := range secs {
		if s >= max(1, minMinutes*60) {
			counted[d] = true
			if first.IsZero() || d.Before(first) {
				first = d
			}
		}
	}
	week := func(d time.Time) string {
		y, w := d.ISOWeek()
		return fmt.Sprint(y, "-", w)
	}
	current := 0
	if counted[today] {
		current = 1
	}
	used := map[string]int{}
	for i := 1; i <= 366; i++ {
		d := today.AddDate(0, 0, -i)
		if counted[d] {
			current++
			continue
		}
		if used[week(d)] >= leeway {
			break
		}
		used[week(d)]++
	}
	best, run := 0, 0
	if !first.IsZero() {
		used = map[string]int{}
		for d := first; !d.After(today); d = d.AddDate(0, 0, 1) {
			if counted[d] {
				run++
				best = max(best, run)
			} else if d.Before(today) {
				if used[week(d)] < leeway {
					used[week(d)]++
				} else {
					run, used = 0, map[string]int{}
				}
			}
		}
	}
	return max(best, current)
}

func TestLongestStreakAsTheServerGenerated(t *testing.T) {
	seed, err := strconv.ParseInt(os.Getenv("TPOM_TEST_SEED"), 10, 64)
	if err != nil {
		seed = time.Now().UnixNano()
	}
	t.Logf("seed %d", seed)
	r := rand.New(rand.NewSource(seed))
	today := time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC)
	differ := 0
	for n := range 20000 {
		leeway, minimum := r.Intn(4), 30*r.Intn(2)
		often := r.Float64()
		var ss []api.SessionWithHabit
		secs := map[time.Time]int{}
		for ago := range r.Intn(101) {
			if r.Float64() > often {
				continue
			}
			h, mins := counting, []int{10, 20, 45}[r.Intn(3)]
			if r.Intn(5) == 0 {
				h = aside
			}
			for range 1 + r.Intn(2) {
				ss = append(ss, studied(h, ago, mins))
				if h.CountsForStreak {
					secs[today.AddDate(0, 0, -ago)] += mins * 60
				}
			}
		}
		got := buildMine(ss, []common.Habit{counting, aside}, "Alex", minimum, leeway, statsNow).profile.BestStreak
		if want := serverStreak(secs, today, minimum, leeway); got != want {
			if differ++; differ <= 3 {
				t.Errorf("history %d, leeway %d, minimum %d: longest %d, the server says %d", n, leeway, minimum, got, want)
			}
		}
	}
	if differ > 0 {
		t.Errorf("%d of 20000 differ from the server", differ)
	}
}
