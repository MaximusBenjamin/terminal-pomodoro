package app

import (
	"math"
	"math/rand"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/api"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/common"
)

// TestWriteDemoAccount writes a made-up offline account to look at Stats with:
//
//	TPOM_SUPABASE_URL=http://127.0.0.1:1 TPOM_SUPABASE_ANON_KEY=made-up \
//	TPOM_DEMO=year TPOM_DEMO_HOME=$(mktemp -d) go test -count=1 -run TestWriteDemoAccount ./internal/app
//
// TPOM_DEMO is year, long, badweek, threedays, new, many, short or gaps.
func TestWriteDemoAccount(t *testing.T) {
	state, home := os.Getenv("TPOM_DEMO"), os.Getenv("TPOM_DEMO_HOME")
	if state == "" || home == "" {
		t.Skip("TPOM_DEMO and TPOM_DEMO_HOME are not set")
	}
	if files, err := os.ReadDir(home); err != nil || len(files) > 0 {
		t.Fatalf("TPOM_DEMO_HOME is not an empty folder: %v", err)
	}
	if os.Getenv(api.EnvSupabaseURL) != "http://127.0.0.1:1" {
		t.Fatalf("%s must be http://127.0.0.1:1", api.EnvSupabaseURL)
	}
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	c, err := api.NewOfflineClient()
	if err != nil {
		t.Fatal(err)
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}

	names := []string{"Statistics", "Machine learning", "Microeconomics and game theory", "Programming", "German", "Linear algebra"}
	if state == "many" {
		names = append(names, "数学", "हिन्दी", "Reading", "Chess", "Piano", "Thesis", "Dutch", "Running notes")
	}
	ids := make([]int, len(names))
	for i, name := range names {
		colour := common.SubjectColors[i%len(common.SubjectColors)]
		if state == "many" && i == 9 {
			colour = common.SubjectColors[0]
		}
		if state == "gaps" {
			if i > 3 {
				break
			}
			name = []string{"mathematics", "japanese", "programming", "finance"}[i]
		}
		ids[i], err = c.AddHabit(name, colour)
		must(err)
	}

	now := time.Now()
	today := api.EffectiveDate(now)
	r := rand.New(rand.NewSource(7))
	var sessions []api.NewSession
	// lay puts sessions of these lengths on the day ago days back, from 9:00,
	// or so much earlier as today needs to have them in the past.
	lay := func(ago int, lengths []int, subjects []int) {
		day := today.AddDate(0, 0, -ago)
		at := func(h int) time.Time { return time.Date(day.Year(), day.Month(), day.Day(), h, 0, 0, 0, time.Local) }
		gap, all := 5*time.Minute, time.Duration(0)
		for _, n := range lengths {
			all += time.Duration(n)*time.Second + gap
		}
		start := at(9)
		if last := now.Add(-all - time.Minute); ago == 0 && last.Before(start) {
			if start = at(4); last.After(start) {
				start = last
			} else {
				gap = time.Second
			}
		}
		for i, n := range lengths {
			end := start.Add(time.Duration(n) * time.Second)
			if end.After(now) {
				return
			}
			sessions = append(sessions, api.NewSession{HabitID: ids[subjects[i]], ActualSeconds: n, Start: start, Completed: true})
			start = end.Add(gap)
		}
	}
	// hours lays a day of so many hours in sessions under two hours.
	hours := func(ago int, h float64, pick func() int) {
		var lengths, subjects []int
		for left := int(math.Round(h * 60)); left > 0; {
			m := min(left, 25+5*r.Intn(15))
			if left-m < 15 {
				m = left
			}
			lengths, subjects, left = append(lengths, m*60), append(subjects, pick()), left-m
		}
		lay(ago, lengths, subjects)
	}
	// year is a year and more, with busy and quiet months and a week off.
	year := func(fixed map[int]float64) {
		fixed[192] = 11.2
		for ago := 475; ago >= 0; ago-- {
			yd := float64(353 - ago)
			target := 2.5 + 2.4*math.Exp(-math.Pow((yd-155)/28, 2)) + 1.6*math.Exp(-math.Pow((yd-320)/30, 2)) - 1.3*math.Exp(-math.Pow((yd-215)/26, 2))
			target *= .4 + 1.2*r.Float64()
			if wd := today.AddDate(0, 0, -ago).Weekday(); wd == time.Saturday || wd == time.Sunday {
				target *= .6
			}
			if r.Float64() < .15 || yd > 212 && yd < 222 {
				target = 0
			}
			if h, ok := fixed[ago]; ok {
				target = h
			}
			month := max(0, yd/30.5)
			weights := []float64{5, 1 + month*.55, 3.4 - math.Abs(month-6)*.35, 2, 1.1 - month*.06, 2.5}
			if month > 11.2 {
				weights[4] = 0
			}
			if month > 5.5 {
				weights[5] = 0
			}
			all := 0.0
			for _, w := range weights {
				all += max(0, w)
			}
			hours(ago, target, func() int {
				at := r.Float64() * all
				for i, w := range weights {
					if at -= max(0, w); at < 0 {
						return i
					}
				}
				return 0
			})
		}
	}

	switch state {
	case "new":
	case "threedays":
		lay(2, []int{66 * 60}, []int{1})
		lay(1, []int{45 * 60, 54 * 60}, []int{1, 0})
		lay(0, []int{90 * 60, 42 * 60}, []int{1, 3})
	case "year":
		year(map[int]float64{5: 3.2, 4: 4.6, 3: 0, 2: 2.3, 1: 3.5, 0: 2.6})
	case "badweek":
		fixed := map[int]float64{}
		monday := (int(today.Weekday()) + 6) % 7 // days back
		for ago := range monday + 1 {
			fixed[ago] = 0
		}
		fixed[monday] = .75
		year(fixed)
	case "long":
		fixed := map[int]float64{0: 10.7}
		for i := 1; i < 112; i++ {
			fixed[i] = 1 + float64(i*7%9)/3
		}
		year(fixed)
	case "many":
		for ago := 100; ago >= 0; ago-- {
			hours(ago, 1+4*r.Float64(), func() int { return r.Intn(len(names)) })
		}
	case "short":
		for ago := 99; ago >= 0; ago-- {
			var lengths, subjects []int
			for range 30 {
				lengths, subjects = append(lengths, 20+r.Intn(281)), append(subjects, r.Intn(len(names)))
			}
			lay(ago, lengths, subjects)
		}
	case "gaps":
		// Months of nothing, a heavy summer, and two subjects this week.
		monday := (int(today.Weekday()) + 6) % 7 // days back
		for ago := 270; ago > monday; ago-- {
			h := 0.0
			switch {
			case ago > 255, ago > 205 && ago < 235:
				h = 1
			case ago > 115 && ago < 205:
				h = 1.5 + 2.5*r.Float64()
			case ago > 6 && ago < 28:
				h = 1.2
			}
			if r.Float64() > .25 {
				hours(ago, h, func() int { return []int{0, 0, 0, 1, 2}[r.Intn(5)] })
			}
		}
		for ago := monday; ago >= 0; ago-- {
			minutes := []int{132, 132, 47, 25, 40, 0, 0}[monday-ago]
			if ago == 0 {
				minutes = 25
			}
			if minutes > 100 {
				lay(ago, []int{(minutes - 38) * 60, 38 * 60}, []int{0, 1})
			} else if minutes > 0 {
				lay(ago, []int{minutes * 60}, []int{0})
			}
		}
	default:
		t.Fatalf("no state %q", state)
	}
	must(c.KeepSessions(sessions))

	switch state {
	case "year", "long", "badweek":
		must(c.ArchiveHabit(ids[5]))
	case "many":
		must(c.ArchiveHabit(ids[5]))
		must(c.ArchiveHabit(ids[12]))
		must(c.SetHabitCountsForStreak(ids[4], false))
	}
	stored, err := c.AllSessionsWithHabits()
	must(err)
	if len(stored) != len(sessions) || slices.ContainsFunc(stored, func(s api.SessionWithHabit) bool { return s.EndTime.After(now) }) {
		t.Fatalf("%d sessions stored of %d", len(stored), len(sessions))
	}
	t.Logf("%s: %d sessions in %s", state, len(stored), home)
}
