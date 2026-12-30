package cmd

import (
	"fmt"
	"os"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/api"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/setup"
	"github.com/spf13/cobra"
	"golang.org/x/term"
)

var setupCmd = &cobra.Command{
	Use:   "setup",
	Short: "Set your name, subjects, daily goal, time zone and public board",
	RunE: func(cmd *cobra.Command, args []string) error {
		c, err := loggedInClient()
		if err != nil {
			return err
		}
		return setup.Run(c, os.Stdin, os.Stdout, term.IsTerminal(int(os.Stdin.Fd())))
	},
}

// loggedInClient returns an API client, or an error telling how to log in.
func loggedInClient() (*api.Client, error) {
	if !api.IsLoggedIn() {
		return nil, fmt.Errorf("not logged in: run tpom login (or tpom register)")
	}
	c, err := api.NewClient()
	if err != nil {
		return nil, fmt.Errorf("initializing API client: %w", err)
	}
	return c, nil
}

func init() {
	rootCmd.AddCommand(setupCmd)
}
