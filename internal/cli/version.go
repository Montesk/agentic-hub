package cli

import (
	"fmt"
	"runtime"

	"github.com/spf13/cobra"

	"github.com/Montesk/agentic-hub/internal/version"
)

func newVersionCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "print version, git commit and platform of this binary",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			_, err := fmt.Fprintf(cmd.OutOrStdout(), "%s %s %s/%s\n", version.String(), runtime.Version(), runtime.GOOS, runtime.GOARCH)

			return err
		},
	}
}
