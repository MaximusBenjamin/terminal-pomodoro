package cmd

import (
	"fmt"
	"strings"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/api"
	"github.com/spf13/cobra"
)

var groupCmd = &cobra.Command{
	Use:   "group",
	Short: "Friends groups: create one, join with a code, list your groups",
	RunE: func(cmd *cobra.Command, args []string) error {
		return listGroups()
	},
}

func listGroups() error {
	c, err := loggedInClient()
	if err != nil {
		return err
	}
	gs, err := c.MyGroups()
	if err != nil {
		return err
	}
	if len(gs) == 0 {
		fmt.Println("You are in no group yet. Create one: tpom group create <name>, or join: tpom group join <code>")
		return nil
	}
	for _, g := range gs {
		public := "members only"
		if g.PublicSlug != nil {
			public = "public board: " + *g.PublicSlug
		}
		fmt.Printf("%s  (%d members, %s)\n  join code: %s\n", g.Name, g.Members, public, api.FormatJoinCode(g.JoinCode))
	}
	return nil
}

// findGroup picks one of the caller's groups by name (case-insensitive), or
// the only group when name is empty.
func findGroup(c *api.Client, name string) (api.Group, error) {
	gs, err := c.MyGroups()
	if err != nil {
		return api.Group{}, err
	}
	if name == "" && len(gs) == 1 {
		return gs[0], nil
	}
	for _, g := range gs {
		if strings.EqualFold(g.Name, name) {
			return g, nil
		}
	}
	if name == "" {
		return api.Group{}, fmt.Errorf("you are in %d groups: name one with --group", len(gs))
	}
	return api.Group{}, fmt.Errorf("you are not in a group called %q", name)
}

var groupCreateCmd = &cobra.Command{
	Use:   "create <name>",
	Short: "Create a friends group and show its join code",
	Args:  cobra.MinimumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		c, err := loggedInClient()
		if err != nil {
			return err
		}
		g, err := c.CreateGroup(strings.Join(args, " "))
		if err != nil {
			return err
		}
		fmt.Printf("Created %q. Friends join with:\n  tpom group join %s\n", g.Name, api.FormatJoinCode(g.JoinCode))
		return nil
	},
}

var groupJoinCmd = &cobra.Command{
	Use:   "join <code>",
	Short: "Join a friends group with its code",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		c, err := loggedInClient()
		if err != nil {
			return err
		}
		if err := c.JoinGroup(args[0]); err != nil {
			return err
		}
		fmt.Println("Joined. Your daily hours and \"studying now\" are visible to the group's members.")
		return nil
	},
}

var groupShareCmd = &cobra.Command{
	Use:   "share",
	Short: "Choose what the group sees of you",
	Long: "Choose whether you appear on the group's public board (if its creator\n" +
		"publishes one) and whether the group sees you studying right now.",
	RunE: func(cmd *cobra.Command, args []string) error {
		c, err := loggedInClient()
		if err != nil {
			return err
		}
		name, _ := cmd.Flags().GetString("group")
		g, err := findGroup(c, name)
		if err != nil {
			return err
		}
		public, _ := cmd.Flags().GetBool("public")
		live, _ := cmd.Flags().GetBool("live")
		if err := c.SetMySharing(g.ID, public, live); err != nil {
			return err
		}
		fmt.Printf("%s: public board %s, studying now %s.\n", g.Name, onOff(public), onOff(live))
		return nil
	},
}

var groupPublishCmd = &cobra.Command{
	Use:   "publish <slug|off>",
	Short: "Creator only: publish the group's board for anyone, or make it members-only",
	Long: "Publish the board under a slug (letters, digits, dashes), readable without\n" +
		"logging in. Only members who chose `tpom group share --public` appear on it.\n" +
		"Use `off` to make it members-only again.",
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		c, err := loggedInClient()
		if err != nil {
			return err
		}
		name, _ := cmd.Flags().GetString("group")
		g, err := findGroup(c, name)
		if err != nil {
			return err
		}
		slug := strings.ToLower(args[0])
		if slug == "off" {
			slug = ""
		}
		if err := c.SetGroupPublic(g.ID, slug); err != nil {
			return err
		}
		if slug == "" {
			fmt.Printf("%s is members-only now.\n", g.Name)
		} else {
			fmt.Printf("%s's board is public as %q. Members appear once they run: tpom group share --public\n", g.Name, slug)
		}
		return nil
	},
}

var groupLeaveCmd = &cobra.Command{
	Use:   "leave",
	Short: "Leave a friends group",
	RunE: func(cmd *cobra.Command, args []string) error {
		c, err := loggedInClient()
		if err != nil {
			return err
		}
		name, _ := cmd.Flags().GetString("group")
		g, err := findGroup(c, name)
		if err != nil {
			return err
		}
		if err := c.LeaveGroup(g.ID); err != nil {
			return err
		}
		fmt.Printf("Left %s.\n", g.Name)
		return nil
	},
}

func onOff(b bool) string {
	if b {
		return "on"
	}
	return "off"
}

func init() {
	for _, c := range []*cobra.Command{groupShareCmd, groupPublishCmd, groupLeaveCmd} {
		c.Flags().String("group", "", "group name (needed when you are in more than one)")
	}
	groupShareCmd.Flags().Bool("public", false, "appear on the group's public board")
	groupShareCmd.Flags().Bool("live", true, "show the group when you are studying right now")
	groupCmd.AddCommand(groupCreateCmd, groupJoinCmd, groupShareCmd, groupPublishCmd, groupLeaveCmd)
	rootCmd.AddCommand(groupCmd)
}
