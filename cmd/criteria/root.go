// Root command wiring for the criteria CLI.
package main

import (
	"github.com/spf13/cobra"

	"github.com/brokenbots/criteria/internal/cli"
)

// newRootCmd builds the root command with every CLI subcommand registered.
func newRootCmd() *cobra.Command {
	root := &cobra.Command{
		Use:           "criteria",
		Short:         "Criteria agent — local workflow executor",
		SilenceErrors: true,
	}
	root.AddCommand(cli.NewCompileCmd())
	root.AddCommand(cli.NewPlanCmd())
	root.AddCommand(cli.NewApplyCmd())
	root.AddCommand(cli.NewAgentCmd())
	root.AddCommand(cli.NewValidateCmd())
	root.AddCommand(cli.NewSpecCmd())
	root.AddCommand(cli.NewStatusCmd())
	root.AddCommand(cli.NewStopCmd())
	root.AddCommand(cli.NewPauseCmd())
	root.AddCommand(cli.NewResumeCmd())
	root.AddCommand(cli.NewApproveCmd())
	root.AddCommand(cli.NewWatchCmd())
	root.AddCommand(cli.NewServeUICmd())
	root.AddCommand(cli.NewSubmitCmd())
	root.AddCommand(cli.NewInspectCmd())
	root.AddCommand(cli.NewAdapterCmd())
	root.AddCommand(cli.NewPeerCmd())
	root.AddCommand(cli.NewServeAdapterCmd())
	root.AddCommand(cli.NewCacheCmd())
	root.AddCommand(cli.NewLangserverCmd())
	root.AddCommand(cli.NewVersionCmd())
	return root
}
