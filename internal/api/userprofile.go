package api

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
	"unicode"
)

// UserProfile is one person's profile (user_profile()): what others can see of
// them when they are on the public board. Never their daily goal or streak
// settings.
// Day keys ("2026-12-15") are effective days (4:00 start) in the person's
// own time zone.
type UserProfile struct {
	UserID        string             `json:"user_id"`
	DisplayName   string             `json:"display_name"`
	IsMe          bool               `json:"is_me"`
	JoinedAt      time.Time          `json:"joined_at"`
	TodayKey      string             `json:"today_key"`
	TotalHours    float64            `json:"total_hours"`
	SessionCount  int                `json:"session_count"`
	DaysStudied   int                `json:"days_studied"`
	FirstDay      string             `json:"first_day"`
	CurrentStreak int                `json:"current_streak"`
	BestStreak    int                `json:"best_streak"`
	BestDay       *ProfileDay        `json:"best_day"`
	Days          map[string]float64 `json:"days"` // since their first session
	Subjects      []ProfileSubject   `json:"subjects"`
	// ByHour holds all-time hours by the hour sessions started, 0-23, on
	// the person's own clock.
	ByHour []float64        `json:"by_hour"`
	Recent []ProfileSession `json:"recent"`
	// Set while their timer runs.
	StudyingSince   *time.Time `json:"studying_since"`
	StudyingSubject string     `json:"studying_subject"`
	StudyingColor   string     `json:"studying_color"`
	// Set while their timer is paused: how long it ran.
	PausedSeconds *int   `json:"paused_seconds"`
	PausedSubject string `json:"paused_subject"`
	PausedColor   string `json:"paused_color"`
}

// ProfileDay is one day and its hours.
type ProfileDay struct {
	Day   string  `json:"day"`
	Hours float64 `json:"hours"`
}

// ProfileSubject is one subject's hours: all time, this week (Monday to
// today, in the person's time zone) and the last 30 days (today included).
type ProfileSubject struct {
	Name       string  `json:"name"`
	Color      string  `json:"color"`
	Archived   bool    `json:"archived"`
	Hours      float64 `json:"hours"`
	WeekHours  float64 `json:"week_hours"`
	MonthHours float64 `json:"month_hours"`
	Sessions   int     `json:"sessions"`
	LastDay    string  `json:"last_day"`
}

// ProfileSession is one of the latest sessions. Start is the person's own
// wall clock ("2026-12-16T09:12"); Day its effective day.
type ProfileSession struct {
	Subject string `json:"subject"`
	Color   string `json:"color"`
	Start   string `json:"start"`
	Day     string `json:"day"`
	Seconds int    `json:"seconds"`
}

// ErrNoProfile means the person is not listed (gone, or never set up).
var ErrNoProfile = fmt.Errorf("this person is no longer on tpom")

// UserProfile reads one person's profile.
func (c *Client) UserProfile(userID string) (UserProfile, error) {
	data, err := c.rpc("user_profile", map[string]interface{}{"p_user": userID})
	if err != nil {
		return UserProfile{}, rpcError(err)
	}
	if string(data) == "null" || len(data) == 0 {
		return UserProfile{}, ErrNoProfile
	}
	var p UserProfile
	if err := json.Unmarshal(data, &p); err != nil {
		return UserProfile{}, fmt.Errorf("decoding profile: %w", err)
	}
	p.sanitize()
	return p, nil
}

// sanitize drops control characters (terminal escape sequences, for one)
// from everything another person typed, once, before anything shows it.
func (p *UserProfile) sanitize() {
	p.DisplayName = noControl(p.DisplayName)
	p.StudyingSubject, p.StudyingColor = noControl(p.StudyingSubject), noControl(p.StudyingColor)
	p.PausedSubject, p.PausedColor = noControl(p.PausedSubject), noControl(p.PausedColor)
	for i := range p.Subjects {
		p.Subjects[i].Name, p.Subjects[i].Color = noControl(p.Subjects[i].Name), noControl(p.Subjects[i].Color)
	}
	for i := range p.Recent {
		p.Recent[i].Subject, p.Recent[i].Color = noControl(p.Recent[i].Subject), noControl(p.Recent[i].Color)
	}
}

func noControl(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s)
}

// JoinedAt is when the signed-in account was made; zero when offline.
func (c *Client) JoinedAt() (time.Time, error) {
	if c.local != nil || c.userID == "" {
		return time.Time{}, nil
	}
	p, err := c.UserProfile(c.userID)
	return p.JoinedAt, err
}
