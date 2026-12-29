package api

import (
	"encoding/json"
	"fmt"
	"net/url"
	"time"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/common"
)

// Profile is the person's user_settings row: what first-run setup asks for
// and the streak rule. See migration 20261216000001_profile_settings. Listed
// (20261230000000_listed_and_delete) puts them on the public board.
type Profile struct {
	DisplayName      *string `json:"display_name"`
	Timezone         string  `json:"timezone"`
	DailyGoalMinutes int     `json:"daily_goal_minutes"`
	StreakMinMinutes int     `json:"streak_min_minutes"`
	LeewayPerWeek    int     `json:"leeway_days_per_week"`
	SetupDone        bool    `json:"setup_done"`
	Listed           bool    `json:"listed"`
}

const profileColumns = "display_name,timezone,daily_goal_minutes,streak_min_minutes,leeway_days_per_week,setup_done,listed"

// GetProfile reads the signed-in user's settings row.
func (c *Client) GetProfile() (Profile, error) {
	if c.local != nil {
		return c.local.profile()
	}
	data, err := c.doRequest("GET", "/rest/v1/user_settings?select="+profileColumns, nil, map[string]string{
		"Accept": "application/vnd.pgrst.object+json",
	})
	if err != nil {
		return Profile{}, err
	}
	var p Profile
	if err := json.Unmarshal(data, &p); err != nil {
		return Profile{}, fmt.Errorf("decoding settings: %w", err)
	}
	c.remember(func(r *remembered) { r.SetupDone = p.SetupDone })
	return p, nil
}

// SaveProfile writes the given settings columns to the signed-in user's row.
// The row filter is required: the project rejects unfiltered UPDATEs
// (pg_safeupdate).
func (c *Client) SaveProfile(fields map[string]interface{}) error {
	if c.local != nil {
		return c.local.saveProfile(fields)
	}
	if c.userID == "" {
		return fmt.Errorf("not signed in")
	}
	fields["updated_at"] = time.Now().UTC().Format(time.RFC3339)
	_, err := c.doRequest("PATCH", "/rest/v1/user_settings?user_id=eq."+url.QueryEscape(c.userID), fields, nil)
	return err
}

// DailyStreakSeconds returns, per effective day (4 AM start, "2006-01-02"),
// the seconds on habits that count for the streak, for the last days days.
// Habits not in the active list (archived) always count: their hours were
// real study, and the board's SQL counts them the same way.
func (c *Client) DailyStreakSeconds(days int, habits []common.Habit) (map[string]int, error) {
	excluded := make(map[int]bool)
	for _, h := range habits {
		if !h.CountsForStreak {
			excluded[h.ID] = true
		}
	}
	sessions, err := c.fetchAllSessions()
	if err != nil {
		return nil, err
	}
	today := EffectiveDate(time.Now().Local())
	start := today.AddDate(0, 0, -days)
	out := make(map[string]int)
	for _, s := range sessions {
		if excluded[s.HabitID] {
			continue
		}
		d := EffectiveDate(s.StartTime.Local())
		if d.Before(start) || d.After(today) {
			continue
		}
		out[d.Format("2006-01-02")] += s.ActualSeconds
	}
	return out, nil
}
