package cli

import (
	"fmt"
	"path/filepath"

	"github.com/spf13/cobra"

	agentichub "github.com/Montesk/agentic-hub"
)

func userHubDir(d Deps) (string, error) {
	dir, err := d.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("find the home folder: %w", err)
	}

	return filepath.Join(dir, ".agentic-hub"), nil
}

func newInitCommand(d Deps, opts *options) *cobra.Command {
	return &cobra.Command{
		Use:   "init",
		Short: "create a hub in a new or empty folder (--home, HUB_HOME or ~/.agentic-hub)",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			// Initialization never picks a project or a binary directory by discovery.
			home := firstNonEmpty(opts.home, d.Getenv("HUB_HOME"))

			var err error
			if home == "" {
				home, err = userHubDir(d)
			} else {
				home, err = filepath.Abs(home)
			}

			if err != nil {
				return err
			}

			if err := agentichub.Init(home); err != nil {
				return err
			}

			_, err = fmt.Fprintf(cmd.OutOrStdout(), "Created hub in %s\nRun hub check in that folder to see which local file to create.\n", home)

			return err
		},
	}
}
