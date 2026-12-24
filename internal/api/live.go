package api

import "time"

// SwitchLiveHabit puts another subject on the published run. Never on a
// phone's: that may have started one while this timer is paused.
func (c *Client) SwitchLiveHabit(habitID int) error {
	if c.userID == "" || c.local != nil {
		return nil // no one to show it to; never an unscoped UPDATE
	}
	_, err := c.doRequest("PATCH", "/rest/v1/live_state"+c.liveStateFilter()+"&source=eq.terminal", map[string]interface{}{
		"habit_id":   habitID,
		"updated_at": time.Now().UTC().Format(time.RFC3339),
	}, nil)
	return err
}
