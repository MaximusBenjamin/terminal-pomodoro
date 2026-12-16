// Package board is the Board tab: two leaderboards of everyone using tpom,
// hours this week and hours all time, with who is studying right now. A
// row opens that person's profile.
package board

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/api"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/profile"
)

// Period is what a leaderboard ranks by.
type Period int

const (
	Week    Period = iota // Monday to today, each in the member's own time zone
	AllTime               // every hour ever logged
)

func (p Period) String() string {
	if p == AllTime {
		return "All time"
	}
	return "This week"
}

// Other is the other leaderboard.
func (p Period) Other() Period { return 1 - p }

// Row is one member as the board shows them.
type Row struct {
	UserID   string
	Name     string
	IsMe     bool
	Rank     int // 1-based; members with equal hours share a rank
	Week     float64
	Total    float64
	Studying bool
	For      time.Duration // how long the running timer has gone, when Studying
}

// Hours returns the row's hours for p.
func (r Row) Hours(p Period) float64 {
	if p == AllTime {
		return r.Total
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

// BuildRows turns board members into rows ranked by p: most hours first; on
// equal hours, whoever is studying now, then more hours in the other
// leaderboard, then by name. Equal hours share a rank. A running timer
// counts in both.
func BuildRows(members []api.BoardMember, p Period, now time.Time) []Row {
	rows := make([]Row, 0, len(members))
	for _, m := range members {
		today := memberToday(m, now)
		r := Row{
			UserID: m.UserID,
			Name:   CleanName(m.DisplayName),
			IsMe:   m.IsMe,
			Week:   weekHours(m, today),
			Total:  m.TotalHours,
		}
		if m.StudyingSince != nil {
			r.Studying = true
			r.For = max(0, now.Sub(*m.StudyingSince))
			h := r.For.Hours()
			r.Week += h
			r.Total += h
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
		if oa, ob := roundH(a.Hours(p.Other())), roundH(b.Hours(p.Other())); oa != ob {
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

// indexOf is the position of the user in rows, or -1.
func indexOf(rows []Row, userID string) int {
	for i, r := range rows {
		if r.UserID == userID {
			return i
		}
	}
	return -1
}

// FormatHours shows hours like the Stats tab: "45m" under an hour, "2.5h"
// from an hour on, "0m" for none; whole hours from 100 on.
func FormatHours(h float64) string { return profile.FormatHours(h) }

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
func CleanName(s string) string { return profile.CleanName(s) }
