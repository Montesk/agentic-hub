package cli

import (
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/Montesk/agentic-hub/internal/config"
)

func newConfigCommand(d Deps, opts *options) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "config",
		Short: "inspect the hub configuration",
	}
	cmd.AddCommand(&cobra.Command{
		Use:   "paths",
		Short: "show the absolute paths of the base and local configuration files",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			// Use the same discovery as hub check, even when a project needs fixing.
			cfg, err := opts.read(d)
			if err != nil {
				return err
			}

			local := filepath.Join(cfg.Home, cfg.LocalFile)
			if !cfg.HasLocal {
				local += " (missing)"
			}

			return table(cmd.OutOrStdout(), [][]string{
				{"base:", filepath.Join(cfg.Home, config.BaseFile)},
				{"local:", local},
			})
		},
	})

	return cmd
}
