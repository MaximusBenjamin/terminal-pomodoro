package cmd

import (
	"os"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/update"
	"github.com/spf13/cobra"
)

var updateCmd = &cobra.Command{
	Use:   "update",
	Short: "Update tpom to the latest release",
	RunE: func(cmd *cobra.Command, args []string) error {
		return update.Run(cmd.Context(), appVersion, os.Stdout)
	},
}

func init() {
	rootCmd.AddCommand(updateCmd)
}
