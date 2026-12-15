package cmd

import (
	"fmt"
	"os"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/api"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/app"
	"github.com/MaximusBenjamin/terminal-pomodoro/internal/setup"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/spf13/cobra"
)

var appVersion string

// SetVersion sets the application version (injected at build time).
func SetVersion(v string) {
	appVersion = v
	rootCmd.Version = appVersion
}

var rootCmd = &cobra.Command{
	Use:   "tpom",
	Short: "A minimalist pomodoro timer for the terminal",
	RunE: func(cmd *cobra.Command, args []string) error {
		if !api.IsLoggedIn() {
			fmt.Println("Please run: tpom login")
			fmt.Println("Or register: tpom register")
			return nil
		}

		c, err := api.NewClient()
		if err != nil {
			return fmt.Errorf("initializing API client: %w", err)
		}
		defer c.Close()

		// First run: ask name, subjects, daily goal and time zone before the
		// full-screen app. Skipped when the settings cannot be read.
		if setup.Needed(c) {
			if err := setup.Run(c, os.Stdin, os.Stdout); err != nil {
				return fmt.Errorf("setup: %w", err)
			}
		}

		m := app.New(c)
		p := tea.NewProgram(m, tea.WithAltScreen())
		finalModel, err := p.Run()
		if err != nil {
			return err
		}
		// Bubble Tea does not flush pending commands after tea.Quit, so if the
		// user quit mid-run, best-effort clear the published live_state here.
		if am, ok := finalModel.(app.Model); ok && am.TimerWasActive() {
			_ = c.ClearLiveState()
		}
		return nil
	},
}

// Execute runs the root command.
func Execute() {
	if err := rootCmd.Execute(); err != nil {
		os.Exit(1)
	}
}
