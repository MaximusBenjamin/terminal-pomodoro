package api

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
)

// Group is one friends group the signed-in user belongs to (my_groups()).
type Group struct {
	ID         string  `json:"id"`
	Name       string  `json:"name"`
	JoinCode   string  `json:"join_code"`
	PublicSlug *string `json:"public_slug"`
	IsCreator  bool    `json:"is_creator"`
	Members    int     `json:"members"`
}

// FormatJoinCode shows a 12-character code as xxxx-xxxx-xxxx.
func FormatJoinCode(code string) string {
	if len(code) != 12 {
		return code
	}
	return code[:4] + "-" + code[4:8] + "-" + code[8:]
}

func (c *Client) rpc(name string, args map[string]interface{}) ([]byte, error) {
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
	g.Name, g.IsCreator, g.Members = name, true, 1
	return g, nil
}

// JoinGroup joins the group with this code. Dashes and case are ignored.
func (c *Client) JoinGroup(code string) error {
	_, err := c.rpc("join_group", map[string]interface{}{"code": strings.TrimSpace(code)})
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

// SetMySharing sets whether the caller appears on the group's public board
// (sharePublic) and shows "studying now" to the group (shareLive).
func (c *Client) SetMySharing(groupID string, sharePublic, shareLive bool) error {
	if c.userID == "" {
		return fmt.Errorf("not signed in")
	}
	path := "/rest/v1/group_members?group_id=eq." + url.QueryEscape(groupID) + "&user_id=eq." + url.QueryEscape(c.userID)
	_, err := c.doRequest("PATCH", path, map[string]interface{}{
		"share_public": sharePublic,
		"share_live":   shareLive,
	}, nil)
	return rpcError(err)
}

// LeaveGroup removes the caller from the group.
func (c *Client) LeaveGroup(groupID string) error {
	if c.userID == "" {
		return fmt.Errorf("not signed in")
	}
	path := "/rest/v1/group_members?group_id=eq." + url.QueryEscape(groupID) + "&user_id=eq." + url.QueryEscape(c.userID)
	_, err := c.doRequest("DELETE", path, nil, nil)
	return rpcError(err)
}
