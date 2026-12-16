package api

import (
	"encoding/json"
	"fmt"
	"time"
)

func (c *Client) rpc(name string, args map[string]interface{}) ([]byte, error) {
	if c.local != nil {
		return nil, ErrOffline
	}
	return c.doRequest("POST", "/rest/v1/rpc/"+name, args, nil)
}

// Reason returns the database's own message for a refused request (for
// example "session ends in the future"), or err's text otherwise.
func Reason(err error) string {
	if err == nil {
		return ""
	}
	return rpcError(err).Error()
}

// rpcError turns a PostgREST error reply into the database's message.
func rpcError(err error) error {
	if apiErr, ok := err.(*APIError); ok {
		var body struct {
			Message string `json:"message"`
		}
		if json.Unmarshal([]byte(apiErr.Body), &body) == nil && body.Message != "" {
			return fmt.Errorf("%s", body.Message)
		}
	}
	return err
}

// BoardMember is one row of the board (everyone_board()): what a user
// shares with everyone signed in. Days and StreakDays hold hours per
// effective day ("2026-12-15"), for the last 400 days, in the member's own
// time zone.
type BoardMember struct {
	UserID            string             `json:"user_id"`
	DisplayName       string             `json:"display_name"`
	IsMe              bool               `json:"is_me"`
	JoinedAt          time.Time          `json:"joined_at"`
	Timezone          string             `json:"timezone"`
	TodayKey          string             `json:"today_key"`
	DailyGoalMinutes  int                `json:"daily_goal_minutes"`
	StreakMinMinutes  int                `json:"streak_min_minutes"`
	LeewayDaysPerWeek int                `json:"leeway_days_per_week"`
	TotalHours        float64            `json:"total_hours"`
	Days              map[string]float64 `json:"days"`
	StreakDays        map[string]float64 `json:"streak_days"`
	// StudyingSince is set while the member's timer runs: now minus
	// StudyingSince is the timer's elapsed time.
	StudyingSince *time.Time `json:"studying_since"`
	LastSeen      *time.Time `json:"last_seen"`
}

// Board reads everyone's board (everyone_board()): every user who finished
// setup, and the caller.
func (c *Client) Board() ([]BoardMember, error) {
	data, err := c.rpc("everyone_board", map[string]interface{}{})
	if err != nil {
		return nil, rpcError(err)
	}
	var rows []BoardMember
	if err := json.Unmarshal(data, &rows); err != nil {
		return nil, fmt.Errorf("decoding board: %w", err)
	}
	return rows, nil
}
