package cmd

import (
	"fmt"
	"os"

	"github.com/MaximusBenjamin/terminal-pomodoro/internal/api"
	"github.com/spf13/cobra"
)

var exportCmd = &cobra.Command{
	Use:   "export [folder]",
	Short: "Save all your data in files that open without tpom",
	Long: "Writes all your data to a new folder tpom-export-<date> in your home folder, or in the folder you name:\n" +
		"everything in tpom-data.json, and your sessions, subjects and to-dos as CSV files for Excel.",
	Args: cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		cmd.SilenceUsage = true // a failure from here on is not a wrong command
		var c *api.Client
		var err error
		if !api.IsLoggedIn() && api.HasOfflineData() {
			c, err = api.NewOfflineClient()
		} else {
			c, err = loggedInClient()
		}
		if err != nil {
			return err
		}
		folder := ""
		if len(args) == 1 {
			folder = args[0]
		}
		fmt.Println("Exporting your data…")
		made, err := c.Export(folder)
		if err != nil {
			return fmt.Errorf("not exported: %w", err)
		}
		fmt.Printf("Your data is in %s\n", made.Path)
		if warning := made.Warning(); warning != "" {
			fmt.Fprintln(os.Stderr, warning)
		}
		return nil
	},
}

func init() {
	rootCmd.AddCommand(exportCmd)
}
