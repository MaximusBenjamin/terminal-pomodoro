// Package board is the Board tab: everyone using tpom ranked by hours today
// and this week, with who is studying right now.
package board

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/api"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/stats"
)

// Period is what the board ranks by.
type Period int

const (
	Week Period = iota // Monday to today, each in the member's own time zone
	Today
)

func (p Period) String() string {
	if p == Today {
		return "Today"
	}
	return "This week"
}

// Row is one member as the board shows them.
type Row struct {
	Name     string
	IsMe     bool
	Rank     int // 1-based; members with equal hours share a rank
	Today    float64
	Week     float64
	GoalH    float64 // daily goal in hours
	Streak   int
	Studying bool
	For      time.Duration // how long the running timer has gone, when Studying
	// WeekDays holds Monday to Sunday of the member's week; -1 for days
	// still to come.
	WeekDays [7]float64
}

// Hours returns the row's hours for p.
func (r Row) Hours(p Period) float64 {
	if p == Today {
		return r.Today
	}
	return r.Week
}

// dayKey is the layout of the board's day keys and today_key.
const dayKey = "2006-01-02"

// memberToday is the member's own effective day (4:00 start in their time
// zone), as the database computed it; falls back to the viewer's day.
func memberToday(m api.BoardMember, now time.Time) time.Time {
	if t, err := time.Parse(dayKey, m.TodayKey); err == nil {
		return t
	}
	d := api.EffectiveDate(now.Local())
	return time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, time.UTC)
}

// mondayOf returns the Monday of t's ISO week.
func mondayOf(t time.Time) time.Time {
	back := (int(t.Weekday()) + 6) % 7 // Monday 0 ... Sunday 6
	return t.AddDate(0, 0, -back)
}

// weekHours sums the member's hours from their Monday to their today.
func weekHours(m api.BoardMember, today time.Time) float64 {
	sum := 0.0
	for d := mondayOf(today); !d.After(today); d = d.AddDate(0, 0, 1) {
		sum += m.Days[d.Format(dayKey)]
	}
	return sum
}

// streakOf applies the shared streak rule to the member's streak days.
func streakOf(m api.BoardMember, today time.Time) int {
	daily := make(map[string]int, len(m.StreakDays))
	for k, h := range m.StreakDays {
		daily[k] = int(math.Round(h * 3600))
	}
	return stats.StreakAt(daily, m.StreakMinMinutes, m.LeewayDaysPerWeek, today).CurrentStreak
}

// BuildRows turns board members into rows ranked by p: most hours first; on
// equal hours, whoever is studying now, then more hours in the other period,
// then by name. Equal hours share a rank.
func BuildRows(members []api.BoardMember, p Period, now time.Time) []Row {
	rows := make([]Row, 0, len(members))
	for _, m := range members {
		today := memberToday(m, now)
		r := Row{
			Name:   CleanName(m.DisplayName),
			IsMe:   m.IsMe,
			Today:  m.Days[today.Format(dayKey)],
			Week:   weekHours(m, today),
			GoalH:  float64(m.DailyGoalMinutes) / 60,
			Streak: streakOf(m, today),
		}
		for i, d := 0, mondayOf(today); i < 7; i, d = i+1, d.AddDate(0, 0, 1) {
			r.WeekDays[i] = -1
			if !d.After(today) {
				r.WeekDays[i] = m.Days[d.Format(dayKey)]
			}
		}
		if m.StudyingSince != nil {
			r.Studying = true
			r.For = max(0, now.Sub(*m.StudyingSince))
			// The running session counts already, so "studying 1h 20m"
			// never sits next to "0m" today.
			h := r.For.Hours()
			r.Today += h
			r.Week += h
			if r.WeekDays[(int(today.Weekday())+6)%7] >= 0 {
				r.WeekDays[(int(today.Weekday())+6)%7] += h
			}
		}
		rows = append(rows, r)
	}
	sort.SliceStable(rows, func(i, j int) bool {
		a, b := rows[i], rows[j]
		if ha, hb := roundH(a.Hours(p)), roundH(b.Hours(p)); ha != hb {
			return ha > hb
		}
		if a.Studying != b.Studying {
			return a.Studying
		}
		if oa, ob := roundH(a.Hours(1-p)), roundH(b.Hours(1-p)); oa != ob {
			return oa > ob
		}
		return strings.ToLower(a.Name) < strings.ToLower(b.Name)
	})
	for i := range rows {
		if i > 0 && roundH(rows[i].Hours(p)) == roundH(rows[i-1].Hours(p)) {
			rows[i].Rank = rows[i-1].Rank
		} else {
			rows[i].Rank = i + 1
		}
	}
	return rows
}

// roundH compares hours at the precision the board shows (whole minutes), so
// rows that look equal share a rank.
func roundH(h float64) int { return int(math.Round(h * 60)) }

// FormatHours shows hours like the Stats tab: "45m" under an hour, "2.5h"
// from an hour on, "0m" for none.
func FormatHours(h float64) string {
	min := int(math.Round(h * 60))
	if min <= 0 {
		return "0m"
	}
	if min < 60 {
		return fmt.Sprintf("%dm", min)
	}
	return fmt.Sprintf("%.1fh", h)
}

// FormatFor shows a running timer's length: "1h 20m", "12m", "<1m".
func FormatFor(d time.Duration) string {
	min := int(d / time.Minute)
	switch {
	case min < 1:
		return "<1m"
	case min < 60:
		return fmt.Sprintf("%dm", min)
	default:
		return fmt.Sprintf("%dh %dm", min/60, min%60)
	}
}

// CleanName drops control characters (such as terminal escape sequences)
// from a name another person chose, and trims it.
func CleanName(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s)
	s = strings.TrimSpace(s)
	if s == "" {
		return "Someone"
	}
	return s
}
