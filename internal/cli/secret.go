package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"

	"github.com/spf13/cobra"

	"github.com/Montesk/agentic-hub/internal/drop"
)

// hub secret: hand a secret to another project without writing it into a chat.
// No command of this file prints the content of a secret: only names, sizes and paths.
func newSecretCommand(d Deps, opts *options) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "secret",
		Short: "hand a secret to another project: give it, take it once, list what waits (never through a chat)",
		Long: `A chat never carries a token, a key or a password. The project that has the secret gives it:
the file goes into a drop of the hub that git ignores. In the chat it writes only the name. An agent of the
receiving project takes the drop once: it moves into the secrets folder of that project, and the drop is empty.`,
	}
	cmd.AddCommand(newSecretGiveCommand(d, opts), newSecretTakeCommand(d, opts), newSecretListCommand(d, opts))

	return cmd
}

func newSecretGiveCommand(d Deps, opts *options) *cobra.Command {
	var from, to, name, file string

	cmd := &cobra.Command{
		Use:   "give",
		Short: "leave a secret for another project; tell them its name in a chat, never its content",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, err := opts.load(d)
			if err != nil {
				return err
			}

			giver, err := projectOf(d, cfg, from, "from")
			if err != nil {
				return err
			}

			if _, err := cfg.Project(to); err != nil {
				return err
			}

			var content io.Reader

			switch file {
			case "":
				return errors.New("--file is missing: the file that holds the secret, or - to read it from the input")
			case "-":
				content = d.Stdin
			default:
				f, err := os.Open(file)
				if err != nil {
					return err
				}
				defer f.Close() //nolint:errcheck // a file that was only read

				content = f
			}

			if name == "" && file != "-" {
				name = filepath.Base(file)
			}

			if err := dropBox(d, cfg).Give(giver, to, name, content); err != nil {
				return err
			}

			out := cmd.OutOrStdout()
			fmt.Fprintf(out, "left for %s: %s\n", to, name)
			fmt.Fprintf(out, "tell them in the chat, the name only: hub secret take %s\n", name)

			return nil
		},
	}
	cmd.Flags().StringVar(&from, "from", "", "the project that gives (default: the project of the folder you are in)")
	cmd.Flags().StringVar(&to, "to", "", "the project the secret is for")
	cmd.Flags().StringVar(&name, "name", "", "the name of the drop (default: the name of the file)")
	cmd.Flags().StringVar(&file, "file", "", "the file that holds the secret; - reads it from the input")

	return cmd
}

func newSecretTakeCommand(d Deps, opts *options) *cobra.Command {
	var project, from, into string

	cmd := &cobra.Command{
		Use:   "take <name>",
		Short: "move a secret that waits for your project into its secrets folder; the drop is gone after that",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := opts.load(d)
			if err != nil {
				return err
			}

			taker, err := projectOf(d, cfg, project, "project")
			if err != nil {
				return err
			}

			name := args[0]

			target := into
			if target == "" {
				dir, err := cfg.ProjectPath(taker)
				if err != nil {
					return err
				}

				target = filepath.Join(dir, drop.SecretsFolder, name)
			}

			if target, err = filepath.Abs(target); err != nil {
				return err
			}

			if err := dropBox(d, cfg).Take(taker, from, name, target); err != nil {
				return err
			}

			_, err = fmt.Fprintf(cmd.OutOrStdout(), "taken: %s\nUse the file; do not print it. Delete it when it was for one use.\n", target)

			return err
		},
	}
	cmd.Flags().StringVar(&project, "project", "", "your project (default: the project of the folder you are in)")
	cmd.Flags().StringVar(&from, "from", "", "the project that gave it, when several left a drop of this name")
	cmd.Flags().StringVar(&into, "into", "", "where to put it, inside a folder named secrets (default: <project>/secrets/<name>)")

	return cmd
}

func newSecretListCommand(d Deps, opts *options) *cobra.Command {
	var project string

	cmd := &cobra.Command{
		Use:   "list",
		Short: "list the secrets that wait: for whom, from whom, the name, since when; never the content",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, err := opts.load(d)
			if err != nil {
				return err
			}

			if project != "" {
				if _, err := cfg.Project(project); err != nil {
					return err
				}
			}

			drops, err := dropBox(d, cfg).List()
			if err != nil {
				return err
			}

			zone := d.Now().Location() // the disk gives a time without a zone: show it in the zone of the clock
			rows := [][]string{{"FOR", "FROM", "NAME", "SINCE", "BYTES"}}

			for _, waiting := range drops {
				if project != "" && waiting.To != project {
					continue
				}

				rows = append(rows, []string{
					waiting.To, waiting.From, waiting.Name, waiting.Since.In(zone).Format(timeForm), strconv.FormatInt(waiting.Size, 10),
				})
			}

			out := cmd.OutOrStdout()
			if len(rows) == 1 {
				_, err := fmt.Fprintln(out, "no secret waits")

				return err
			}

			return table(out, rows)
		},
	}
	cmd.Flags().StringVar(&project, "for", "", "only what waits for this project")

	return cmd
}
