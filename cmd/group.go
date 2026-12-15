package cmd

import (
	"fmt"
	"strings"
	"unicode"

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
		fmt.Printf("%s  (%d members, %s)\n  join code: %s\n", clean(g.Name), g.Members, clean(public), clean(api.FormatJoinCode(g.JoinCode)))
	}
	return nil
}

// clean drops control characters (such as terminal escape sequences) from
// text that other people wrote, before it is printed.
func clean(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s)
}

// findGroup picks one of the caller's groups by join code or by name
// (case-insensitive), or the only group when ref is empty. A name shared by
// several of your groups is refused: use the join code.
func findGroup(c *api.Client, ref string) (api.Group, error) {
	gs, err := c.MyGroups()
	if err != nil {
		return api.Group{}, err
	}
	if ref == "" {
		if len(gs) == 1 {
			return gs[0], nil
		}
		return api.Group{}, fmt.Errorf("you are in %d groups: pick one with --group <name or join code>", len(gs))
	}
	code := strings.ToLower(strings.ReplaceAll(ref, "-", ""))
	var byName []api.Group
	for _, g := range gs {
		if g.JoinCode == code {
			return g, nil
		}
		if strings.EqualFold(g.Name, ref) {
			byName = append(byName, g)
		}
	}
	switch len(byName) {
	case 1:
		return byName[0], nil
	case 0:
		return api.Group{}, fmt.Errorf("you are not in a group called %q", clean(ref))
	default:
		return api.Group{}, fmt.Errorf("%d of your groups are called %q: use the join code with --group", len(byName), clean(ref))
	}
}

// groupLabel names a group with its join code, so the target is unambiguous.
func groupLabel(g api.Group) string {
	return fmt.Sprintf("%s (%s)", clean(g.Name), api.FormatJoinCode(g.JoinCode))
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
		fmt.Printf("Created %s. Friends join with:\n  tpom group join %s\n", clean(g.Name), api.FormatJoinCode(g.JoinCode))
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
		// Change only what was asked: an unset flag must not overwrite an
		// earlier choice with its default.
		fields := map[string]bool{}
		var said []string
		if cmd.Flags().Changed("public") {
			v, _ := cmd.Flags().GetBool("public")
			fields["share_public"] = v
			said = append(said, "public board "+onOff(v))
		}
		if cmd.Flags().Changed("live") {
			v, _ := cmd.Flags().GetBool("live")
			fields["share_live"] = v
			said = append(said, "studying now "+onOff(v))
		}
		if len(fields) == 0 {
			return fmt.Errorf("say what to change: --public, --public=false, --live or --live=false")
		}
		if err := c.SetMySharing(g.ID, fields); err != nil {
			return err
		}
		fmt.Printf("%s: %s.\n", groupLabel(g), strings.Join(said, ", "))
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
			fmt.Printf("%s is members-only now.\n", groupLabel(g))
		} else {
			fmt.Printf("%s: board public as %q. Members appear once they run: tpom group share --public\n", groupLabel(g), slug)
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
		fmt.Printf("Left %s.\n", groupLabel(g))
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
		c.Flags().String("group", "", "group name or join code (needed when you are in more than one)")
	}
	groupShareCmd.Flags().Bool("public", false, "appear on the group's public board")
	groupShareCmd.Flags().Bool("live", true, "show the group when you are studying right now")
	groupCmd.AddCommand(groupCreateCmd, groupJoinCmd, groupShareCmd, groupPublishCmd, groupLeaveCmd)
	rootCmd.AddCommand(groupCmd)
}
