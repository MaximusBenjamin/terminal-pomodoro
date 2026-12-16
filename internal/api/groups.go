package api

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"time"
)

// Group is one friends group the signed-in user belongs to (my_groups()).
type Group struct {
	ID         string  `json:"id"`
	Name       string  `json:"name"`
	JoinCode   string  `json:"join_code"`
	PublicSlug *string `json:"public_slug"`
	IsCreator  bool    `json:"is_creator"`
	Members    int     `json:"members"`
	// What the caller shares with this group: "studying now" (ShareLive)
	// and appearing on its public board (SharePublic).
	ShareLive   bool `json:"-"`
	SharePublic bool `json:"-"`
}

// FormatJoinCode shows a 12-character code as xxxx-xxxx-xxxx.
func FormatJoinCode(code string) string {
	if len(code) != 12 {
		return code
	}
	return code[:4] + "-" + code[4:8] + "-" + code[8:]
}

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

// rpcError turns a PostgREST error reply into the database's message, such
// as "unknown code".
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

// CreateGroup creates a group with the caller as its first member.
func (c *Client) CreateGroup(name string) (Group, error) {
	data, err := c.rpc("create_group", map[string]interface{}{"group_name": name})
	if err != nil {
		return Group{}, rpcError(err)
	}
	var rows []Group
	if err := json.Unmarshal(data, &rows); err != nil || len(rows) == 0 {
		return Group{}, fmt.Errorf("unexpected reply from create_group")
	}
	g := rows[0]
	g.Name, g.IsCreator, g.Members, g.ShareLive = name, true, 1, true
	return g, nil
}

// NormalizeJoinCode is a code as stored: lower case, without dashes or spaces.
func NormalizeJoinCode(code string) string {
	return strings.ToLower(strings.NewReplacer("-", "", " ", "", "\t", "").Replace(code))
}

// JoinGroup joins the group with this code. Dashes, spaces and case are ignored.
func (c *Client) JoinGroup(code string) error {
	// Spaces are ignored too: "ab12 cd34 ef56" is how people read a code out.
	_, err := c.rpc("join_group", map[string]interface{}{"code": strings.Join(strings.Fields(code), "")})
	return rpcError(err)
}

// MyGroups lists the caller's groups with their join codes.
func (c *Client) MyGroups() ([]Group, error) {
	data, err := c.rpc("my_groups", map[string]interface{}{})
	if err != nil {
		return nil, rpcError(err)
	}
	var gs []Group
	if err := json.Unmarshal(data, &gs); err != nil {
		return nil, fmt.Errorf("decoding groups: %w", err)
	}
	if len(gs) == 0 || c.userID == "" {
		return gs, nil
	}
	// The caller's own sharing choices, from their membership rows.
	data, err = c.doRequest("GET", "/rest/v1/group_members?select=group_id,share_live,share_public&user_id=eq."+url.QueryEscape(c.userID), nil, nil)
	if err != nil {
		return nil, rpcError(err)
	}
	var mine []struct {
		GroupID     string `json:"group_id"`
		ShareLive   bool   `json:"share_live"`
		SharePublic bool   `json:"share_public"`
	}
	if err := json.Unmarshal(data, &mine); err != nil {
		return nil, fmt.Errorf("decoding memberships: %w", err)
	}
	for i := range gs {
		for _, m := range mine {
			if m.GroupID == gs[i].ID {
				gs[i].ShareLive, gs[i].SharePublic = m.ShareLive, m.SharePublic
			}
		}
	}
	return gs, nil
}

// SetGroupPublic publishes the group's board under slug, or makes it
// members-only again when slug is empty. Only the creator may.
func (c *Client) SetGroupPublic(groupID, slug string) error {
	var s interface{}
	if slug != "" {
		s = slug
	}
	_, err := c.rpc("set_group_public", map[string]interface{}{"g": groupID, "slug": s})
	return rpcError(err)
}

// SetMySharing changes only the given settings of the caller's membership:
// "share_public" (appear on the group's public board) and/or "share_live"
// (show "studying now" to the group).
func (c *Client) SetMySharing(groupID string, fields map[string]bool) error {
	if c.local != nil {
		return ErrOffline
	}
	if c.userID == "" {
		return fmt.Errorf("not signed in")
	}
	if len(fields) == 0 {
		return fmt.Errorf("nothing to change")
	}
	body := map[string]interface{}{}
	for k, v := range fields {
		if k != "share_public" && k != "share_live" {
			return fmt.Errorf("unknown setting %q", k)
		}
		body[k] = v
	}
	path := "/rest/v1/group_members?group_id=eq." + url.QueryEscape(groupID) + "&user_id=eq." + url.QueryEscape(c.userID)
	_, err := c.doRequest("PATCH", path, body, nil)
	return rpcError(err)
}

// LeaveGroup removes the caller from the group.
func (c *Client) LeaveGroup(groupID string) error {
	if c.local != nil {
		return ErrOffline
	}
	if c.userID == "" {
		return fmt.Errorf("not signed in")
	}
	path := "/rest/v1/group_members?group_id=eq." + url.QueryEscape(groupID) + "&user_id=eq." + url.QueryEscape(c.userID)
	_, err := c.doRequest("DELETE", path, nil, nil)
	return rpcError(err)
}

// BoardMember is one row of a group's board (group_board()): what a member
// shares with the group. Days and StreakDays hold hours per effective day
// ("2026-12-15"), for the last 400 days, in the member's own time zone.
type BoardMember struct {
	UserID            string             `json:"user_id"`
	DisplayName       string             `json:"display_name"`
	IsMe              bool               `json:"is_me"`
	JoinedAt          time.Time          `json:"joined_at"`
	SharePublic       bool               `json:"share_public"`
	Timezone          string             `json:"timezone"`
	TodayKey          string             `json:"today_key"`
	DailyGoalMinutes  int                `json:"daily_goal_minutes"`
	StreakMinMinutes  int                `json:"streak_min_minutes"`
	LeewayDaysPerWeek int                `json:"leeway_days_per_week"`
	TotalHours        float64            `json:"total_hours"`
	Days              map[string]float64 `json:"days"`
	StreakDays        map[string]float64 `json:"streak_days"`
	// StudyingSince is set while the member's timer runs (and they share
	// it): now minus StudyingSince is the timer's elapsed time.
	StudyingSince *time.Time `json:"studying_since"`
	LastSeen      *time.Time `json:"last_seen"`
}

// GroupBoard reads the board of one of the caller's groups.
func (c *Client) GroupBoard(groupID string) ([]BoardMember, error) {
	data, err := c.rpc("group_board", map[string]interface{}{"g": groupID})
	if err != nil {
		return nil, rpcError(err)
	}
	var rows []BoardMember
	if err := json.Unmarshal(data, &rows); err != nil {
		return nil, fmt.Errorf("decoding board: %w", err)
	}
	return rows, nil
}
