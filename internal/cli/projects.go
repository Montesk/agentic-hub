package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/spf13/cobra"

	"github.com/Montesk/agentic-hub/internal/config"
)

// hub check: the configuration, then the folder of each project.
func newCheckCommand(d Deps, opts *options) *cobra.Command {
	return &cobra.Command{
		Use:   "check",
		Short: "check the configuration and the folder of each project",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, err := opts.read(d)
			if err != nil {
				return err
			}

			out := cmd.OutOrStdout()
			failed, warned := 0, 0

			fmt.Fprintf(out, "configuration: %s + %s\n", config.BaseFile, cfg.LocalFile)

			if !cfg.HasLocal {
				warned++

				fmt.Fprintf(out, "warn  %s does not exist, so the hub knows no projects: copy config.example.json to it\n", cfg.LocalFile)
			}

			problems := cfg.Validate()

			failed += len(problems)
			for _, problem := range problems {
				fmt.Fprintf(out, "FAIL  %s\n", problem)
			}

			if len(problems) == 0 { // the folders are worth a look only when the configuration can be trusted
				var rows [][]string

				for _, st := range cfg.CheckDisk() {
					mark, notes := "ok", ""

					switch {
					case len(st.Problems) > 0:
						failed++
						mark, notes = "FAIL", strings.Join(st.Problems, "; ")
					case len(st.Warnings) > 0:
						warned++
						mark, notes = "warn", strings.Join(st.Warnings, "; ")
					}

					rows = append(rows, []string{mark, st.ID, st.Path, notes})
				}

				if err := table(out, rows); err != nil {
					return err
				}
			}

			fmt.Fprintf(out, "projects: %d, problems: %d, warnings: %d\n", len(cfg.Projects), failed, warned)

			if failed > 0 {
				return fmt.Errorf("the check found %d problem(s)", failed)
			}

			return nil
		},
	}
}

// hub projects: every project in one table.
func newProjectsCommand(d Deps, opts *options) *cobra.Command {
	return &cobra.Command{
		Use:   "projects",
		Short: "list the projects: id, folder, what it is",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, err := opts.load(d)
			if err != nil {
				return err
			}

			rows := [][]string{{"ID", "FOLDER", "WHAT IT IS"}}

			for _, id := range cfg.ProjectIDs() {
				path, err := cfg.ProjectPath(id)
				if err != nil {
					return err
				}

				rows = append(rows, []string{id, path, cfg.Projects[id].Description})
			}

			return table(cmd.OutOrStdout(), rows)
		},
	}
}

// hub show <project>: what the hub knows about one project, and where the project says the rest.
func newShowCommand(d Deps, opts *options) *cobra.Command {
	return &cobra.Command{
		Use:   "show <project>",
		Short: "show one project: folder, what to ask it about, its rules and their priority, who does its tasks",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := opts.load(d)
			if err != nil {
				return err
			}

			id := args[0]

			p, err := cfg.Project(id)
			if err != nil {
				return err
			}

			path, err := cfg.ProjectPath(id)
			if err != nil {
				return err
			}

			rules := filepath.Join(path, config.RulesFile)
			if _, err := os.Stat(rules); err != nil {
				rules = "no " + config.RulesFile + " in the folder: the project has no rules of its own"
			}

			priority, isDefault := cfg.Priority(id)

			priorityText := string(priority)
			if isDefault {
				priorityText += " (the default)"
			}

			rows := [][]string{
				{"project:", id},
				{"folder:", path},
				{"what it is:", p.Description},
			}
			if p.Repository != "" {
				rows = append(rows, []string{"repository:", p.Repository})
			}

			if len(p.Purposes) > 0 {
				rows = append(rows, []string{"ask it about:", strings.Join(p.Purposes, "; ")})
			}

			rows = append(rows,
				[]string{"its rules:", rules},
				[]string{"rules priority:", priorityText},
				[]string{"", priority.Meaning()},
			)
			for _, task := range sortedTasks(p.Delegates) {
				rows = append(rows, []string{"delegates:", task + " -> " + p.Delegates[task]})
			}

			return table(cmd.OutOrStdout(), rows)
		},
	}
}

// hub where <project>: the folder alone, for scripts: cd "$(hub where orbit)".
func newWhereCommand(d Deps, opts *options) *cobra.Command {
	return &cobra.Command{
		Use:   "where <project>",
		Short: "print the folder of a project, and nothing else",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := opts.load(d)
			if err != nil {
				return err
			}

			path, err := cfg.ProjectPath(args[0])
			if err != nil {
				return err
			}

			_, err = fmt.Fprintln(cmd.OutOrStdout(), path)

			return err
		},
	}
}

func sortedTasks(delegates map[string]string) []string {
	tasks := make([]string, 0, len(delegates))
	for task := range delegates {
		tasks = append(tasks, task)
	}

	sort.Strings(tasks)

	return tasks
}
