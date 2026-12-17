package cmd

import "github.com/spf13/cobra"

// tpom is a full-screen app, so started by a double click in Explorer it can
// run in the console window Windows opens for it. Cobra would otherwise only
// say "This is a command line tool" there and exit.
func init() { cobra.MousetrapHelpText = "" }
