package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"strings"
	"time"
)

func (c *Client) rpc(name string, args map[string]interface{}) ([]byte, error) {
	if c.local != nil {
		return nil, ErrOffline
	}
	return c.doRequest("POST", "/rest/v1/rpc/"+name, args, nil)
}

// Reason returns the database's own message for a refused request (for
// example "session ends in the future"), what is wrong with the connection when
// no reply came, or err's text otherwise.
func Reason(err error) string {
	if err == nil {
		return ""
	}
	var netErr net.Error
	if errors.As(err, &netErr) {
		if netErr.Timeout() {
			return "the server does not answer"
		}
		return "no connection to the server"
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

// ErrNoBoardPage means the server has no board_page() yet: the board is then
// worked out from everyone_board().
var ErrNoBoardPage = errors.New("the server has no board_page")

// BoardPage is one leaderboard as the server ranked it (board_page()).
type BoardPage struct {
	Listed        int `json:"listed"`          // everyone, with hours in the period or without
	People        int `json:"people"`          // ranked: with hours in the period
	ToNextMinutes int `json:"to_next_minutes"` // to the next rank up; 0 when first or unranked
	AheadPercent  int `json:"ahead_percent"`   // 0 when the server gives none
	// Rows is everyone, up to 30 people; above that the top 10 and the
	// caller's neighbours. The caller is always there. People without hours
	// come after the ranked ones, by name.
	Rows []BoardRow `json:"rows"`
}

// BoardRow is one person on a BoardPage.
type BoardRow struct {
	UserID      string `json:"user_id"`
	DisplayName string `json:"display_name"`
	Handle      string `json:"handle"` // their web address, if any
	IsMe        bool   `json:"is_me"`
	Minutes     int    `json:"minutes"`
	Rank        int    `json:"rank"`     // equal minutes share one; 0 when unranked
	Position    int    `json:"position"` // 1 to Listed without gaps
	// StudyingSince is set while their timer runs.
	StudyingSince *time.Time `json:"studying_since"`
}

// BoardPage reads one leaderboard, period "week" or "all".
func (c *Client) BoardPage(period string) (BoardPage, error) {
	var page BoardPage
	data, err := c.rpc("board_page", map[string]interface{}{"period": period})
	if apiErr, ok := err.(*APIError); ok && apiErr.Status == 404 && strings.Contains(apiErr.Body, "PGRST202") {
		return page, ErrNoBoardPage
	}
	if err != nil {
		return page, rpcError(err)
	}
	if err := json.Unmarshal(data, &page); err != nil {
		return page, fmt.Errorf("decoding board: %w", err)
	}
	return page, nil
}
