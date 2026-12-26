// Package profile renders one person's profile, game style: their level,
// hours, streak, a year of days as a heatmap, subjects, badges and their
// latest sessions. It is opened from the Board, and the Stats tab draws your
// own on the same grid. Nothing here shows a daily goal: profiles are about
// hours.
package profile

import (
	"fmt"
	"math"
	"sort"
	"time"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/api"
)

// DayKey is the layout of profile day keys.
const DayKey = "2006-01-02"

// Today is the person's own effective day, as the server computed it; the
// viewer's when missing.
func Today(p api.UserProfile, now time.Time) time.Time {
	if t, err := time.Parse(DayKey, p.TodayKey); err == nil {
		return t
	}
	d := api.EffectiveDate(now.Local())
	return time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, time.UTC)
}

// WithLive counts a running timer in: its time goes to the total and to
// today, as on the Board, so the two never disagree.
func WithLive(p api.UserProfile, now time.Time) api.UserProfile {
	if p.StudyingSince == nil {
		return p
	}
	h := max(0, now.Sub(*p.StudyingSince).Hours())
	days := make(map[string]float64, len(p.Days)+1)
	for k, v := range p.Days {
		days[k] = v
	}
	key := Today(p, now).Format(DayKey)
	days[key] += h
	p.Days = days
	p.TotalHours += h
	// ...and to its subject, so the subjects add up to the week.
	subs := append([]api.ProfileSubject(nil), p.Subjects...)
	for i := range subs {
		if subs[i].Name == p.StudyingSubject {
			subs[i].Hours += h
			subs[i].WeekHours += h
			subs[i].MonthHours += h
			break
		}
	}
	p.Subjects = subs
	return p
}

// Level is where total hours put someone: level n starts at 2.5·n·(n-1)
// hours (5h for level 2, 50h for 5, 225h for 10, 950h for 20).
type Level struct {
	N          int
	Title      string
	From, Next float64 // hours where this level starts and the next one
}

func levelStart(n int) float64 { return 2.5 * float64(n) * float64(n-1) }

// LevelFor returns the level for total hours.
func LevelFor(hours float64) Level {
	n := 1
	for levelStart(n+1) <= hours {
		n++
	}
	return Level{N: n, Title: titleFor(n), From: levelStart(n), Next: levelStart(n + 1)}
}

func titleFor(n int) string {
	switch {
	case n >= 30:
		return "Legend"
	case n >= 20:
		return "Master"
	case n >= 15:
		return "Expert"
	case n >= 10:
		return "Scholar"
	case n >= 6:
		return "Student"
	case n >= 3:
		return "Apprentice"
	}
	return "Novice"
}

// Progress is how far into the level hours are, 0 to 1.
func (l Level) Progress(hours float64) float64 {
	if l.Next <= l.From {
		return 1
	}
	return min(1, max(0, (hours-l.From)/(l.Next-l.From)))
}

// mondayOf returns the Monday of t's ISO week.
func mondayOf(t time.Time) time.Time {
	return t.AddDate(0, 0, -((int(t.Weekday()) + 6) % 7))
}

// WeekHours sums Monday to today of the person's own week.
func WeekHours(p api.UserProfile, today time.Time) float64 {
	sum := 0.0
	for d := mondayOf(today); !d.After(today); d = d.AddDate(0, 0, 1) {
		sum += p.Days[d.Format(DayKey)]
	}
	return sum
}

// WeekAverage is this week's hours a day: Monday to today, today counted
// as a day however little of it is gone.
func WeekAverage(p api.UserProfile, today time.Time) float64 {
	days := int(today.Sub(mondayOf(today)).Hours()/24) + 1
	return WeekHours(p, today) / float64(days)
}

// LastDays sums the last n days, today included.
func LastDays(p api.UserProfile, today time.Time, n int) float64 {
	sum := 0.0
	for i := 0; i < n; i++ {
		sum += p.Days[today.AddDate(0, 0, -i).Format(DayKey)]
	}
	return sum
}

// BestDay is the day with the most hours, counting a running timer.
func BestDay(p api.UserProfile, today time.Time) (string, float64) {
	day, h := "", 0.0
	if p.BestDay != nil {
		day, h = p.BestDay.Day, p.BestDay.Hours
	}
	if t := p.Days[today.Format(DayKey)]; t > h {
		day, h = today.Format(DayKey), t
	}
	return day, h
}

// Peak is the three-hour window of the day with the most hours, by the
// person's own clock: its first hour, and its share of all hours.
func Peak(byHour []float64) (start int, share float64, ok bool) {
	if len(byHour) != 24 {
		return 0, 0, false
	}
	total, best := 0.0, -1.0
	for _, h := range byHour {
		total += h
	}
	if total <= 0 {
		return 0, 0, false
	}
	for s := 0; s < 24; s++ {
		w := byHour[s] + byHour[(s+1)%24] + byHour[(s+2)%24]
		if w > best+1e-9 {
			best, start = w, s
		}
	}
	return start, best / total, true
}

// Badge is an achievement: unlocked by hours, streaks or habits.
type Badge struct {
	Name string
	Tier int // 0 bronze, 1 silver, 2 gold: only its colour
}

// Badges lists what the person has unlocked, best first.
func Badges(p api.UserProfile, today time.Time) []Badge {
	var out []Badge
	for i, club := range []float64{1000, 500, 250, 100, 50, 10} {
		if p.TotalHours >= club {
			out = append(out, Badge{fmt.Sprintf("%dh club", int(club)), tierOf(2 - min(2, i/2))})
			break
		}
	}
	for i, run := range []int{100, 30, 7} {
		if p.BestStreak >= run {
			out = append(out, Badge{fmt.Sprintf("%d days in a row", run), tierOf(2 - i)})
			break
		}
	}
	if _, h := BestDay(p, today); h >= 8 {
		out = append(out, Badge{"8-hour day", 2})
	} else if h >= 5 {
		out = append(out, Badge{"5-hour day", 1})
	}
	if start, share, ok := Peak(p.ByHour); ok && share >= 0.4 {
		switch mid := (start + 1) % 24; {
		case mid >= 21 || mid < 4:
			out = append(out, Badge{"Night owl", 0})
		case mid >= 4 && mid < 9:
			out = append(out, Badge{"Early bird", 0})
		}
	}
	if len(p.Subjects) >= 4 {
		out = append(out, Badge{"Polymath", 0})
	}
	return out
}

func tierOf(t int) int { return max(0, min(2, t)) }

// Goal is a badge not unlocked yet, and what is left to do for it.
type Goal struct {
	Name, Left string
}

// NextBadges lists the next badge of each kind not unlocked yet.
func NextBadges(p api.UserProfile, today time.Time) []Goal {
	var out []Goal
	for _, club := range []float64{10, 50, 100, 250, 500, 1000} {
		if p.TotalHours < club {
			out = append(out, Goal{fmt.Sprintf("%dh club", int(club)), FormatHours(club-p.TotalHours) + " to go"})
			break
		}
	}
	for _, run := range []int{7, 30, 100} {
		if p.BestStreak < run {
			out = append(out, Goal{fmt.Sprintf("%d days in a row", run), fmt.Sprintf("best %dd", p.BestStreak)})
			break
		}
	}
	if _, h := BestDay(p, today); h < 8 {
		name := "5-hour day"
		if h >= 5 {
			name = "8-hour day"
		}
		out = append(out, Goal{name, "best " + FormatHours(h)})
	}
	if n := len(p.Subjects); n < 4 {
		out = append(out, Goal{"Polymath", fmt.Sprintf("%d of 4 subjects", n)})
	}
	return out
}

// TopSubject is the subject with the most hours this month, or all time.
func TopSubject(p api.UserProfile) (api.ProfileSubject, bool) {
	if len(p.Subjects) == 0 {
		return api.ProfileSubject{}, false
	}
	s := append([]api.ProfileSubject(nil), p.Subjects...)
	sort.SliceStable(s, func(i, j int) bool {
		if a, b := math.Round(s[i].MonthHours*60), math.Round(s[j].MonthHours*60); a != b {
			return a > b
		}
		return s[i].Hours > s[j].Hours
	})
	return s[0], true
}

// FormatHours: "45m" under an hour, "2.5h" under 100 hours, "418h" from
// there, "0m" for none.
func FormatHours(h float64) string {
	min := int(math.Round(h * 60))
	tenths := (min + 3) / 6
	switch {
	case min <= 0:
		return "0m"
	case min < 60:
		return fmt.Sprintf("%dm", min)
	case tenths < 1000:
		return fmt.Sprintf("%d.%dh", tenths/10, tenths%10)
	}
	return fmt.Sprintf("%dh", (min+30)/60)
}

// FormatLength shows a session's length: "1h 30m", "25m".
func FormatLength(secs int) string {
	m := int(math.Round(float64(secs) / 60))
	if m < 60 {
		return fmt.Sprintf("%dm", max(1, m))
	}
	if m%60 == 0 {
		return fmt.Sprintf("%dh", m/60)
	}
	return fmt.Sprintf("%dh %02dm", m/60, m%60)
}
