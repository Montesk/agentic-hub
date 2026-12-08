package cli

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/Montesk/agentic-hub/internal/config"
	"github.com/Montesk/agentic-hub/skills"
)

// The folder, under a user's home or under a project, where an agent looks for skills.
var skillsFolder = filepath.Join(".claude", "skills")

// hub skill: the skill that teaches an agent of any project to use the hub.
func newSkillCommand(d Deps, opts *options) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "skill",
		Short: "the skill that teaches an agent of any project to use the hub: show it, install it",
	}
	cmd.AddCommand(newSkillShowCommand(d, opts), newSkillInstallCommand(d, opts))

	return cmd
}

func newSkillShowCommand(d Deps, opts *options) *cobra.Command {
	return &cobra.Command{
		Use:   "show",
		Short: "print the skill with the paths of the local machine",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, err := opts.load(d)
			if err != nil {
				return err
			}

			text, err := renderSkill(d, cfg)
			if err != nil {
				return err
			}

			_, err = io.WriteString(cmd.OutOrStdout(), text)

			return err
		},
	}
}

func newSkillInstallCommand(d Deps, opts *options) *cobra.Command {
	var (
		user    bool
		project string
		dir     string
	)

	cmd := &cobra.Command{
		Use:   "install",
		Short: "write the skill where agents find it: for every project of this user, for one project, or into a folder",
		Long: `install writes the skill with the paths of the local machine into a skills folder:

  --user           <home>/.claude/skills: every session of this user gets it, in any project
  --project <id>   <project>/.claude/skills: only sessions in that project get it. The copy is added to
                   .git/info/exclude of the project, so its repository does not see it
  --dir <folder>   any other skills folder

Run it again after the hub's folder or its binary has moved: the installed copy holds their paths.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, err := opts.load(d)
			if err != nil {
				return err
			}

			targets := 0

			for _, chosen := range []bool{user, project != "", dir != ""} {
				if chosen {
					targets++
				}
			}

			if targets != 1 {
				return errors.New("say where, once: --user (every project), --project <id> (one project), or --dir <skills folder>")
			}

			var folder, projectDir string

			switch {
			case user:
				home, err := d.UserHomeDir()
				if err != nil {
					return fmt.Errorf("find the home folder: %w", err)
				}

				folder = filepath.Join(home, skillsFolder)
			case project != "":
				if projectDir, err = cfg.ProjectPath(project); err != nil {
					return err
				}

				folder = filepath.Join(projectDir, skillsFolder)
			default:
				if folder, err = filepath.Abs(dir); err != nil {
					return err
				}
			}

			text, err := renderSkill(d, cfg)
			if err != nil {
				return err
			}

			target := filepath.Join(folder, skills.Name, skills.FileName)
			if err := os.MkdirAll(filepath.Dir(target), 0o750); err != nil {
				return err
			}

			if err := os.WriteFile(target, []byte(text), 0o600); err != nil {
				return err
			}

			out := cmd.OutOrStdout()
			fmt.Fprintf(out, "installed: %s\n", target)

			if projectDir == "" {
				return nil
			}

			exclude, err := hideFromGit(projectDir)
			if err != nil {
				return err
			}

			if exclude != "" {
				fmt.Fprintf(out, "hidden from the project's repository: %s\n", exclude)
			}

			return nil
		},
	}
	cmd.Flags().BoolVar(&user, "user", false, "for every project of this user")
	cmd.Flags().StringVar(&project, "project", "", "for one project of the hub")
	cmd.Flags().StringVar(&dir, "dir", "", "into this skills folder")

	return cmd
}

// renderSkill fills the skill with the hub's folder and the path of the binary that runs now.
func renderSkill(d Deps, cfg *config.Loaded) (string, error) {
	bin, err := d.Executable()
	if err != nil {
		return "", fmt.Errorf("find this binary: %w", err)
	}

	return skills.Render(cfg.Home, bin), nil
}

// hideFromGit keeps a skill installed into a project out of the project's repository: it adds the folder of the
// skill to .git/info/exclude, the ignore list that belongs to one clone and is never committed. It returns the
// path of that file, or "" when the project is not a clone (no .git folder), where there is nothing to hide from.
func hideFromGit(projectDir string) (string, error) {
	if info, err := os.Stat(filepath.Join(projectDir, ".git")); err != nil || !info.IsDir() {
		return "", nil
	}

	line := "/" + filepath.ToSlash(skillsFolder) + "/" + skills.Name + "/"
	exclude := filepath.Join(projectDir, ".git", "info", "exclude")

	have, err := os.ReadFile(exclude)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", err
	}

	for _, existing := range strings.Split(strings.ReplaceAll(string(have), "\r\n", "\n"), "\n") {
		if strings.TrimSpace(existing) == line {
			return exclude, nil
		}
	}

	if err := os.MkdirAll(filepath.Dir(exclude), 0o750); err != nil {
		return "", err
	}

	f, err := os.OpenFile(exclude, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
	if err != nil {
		return "", err
	}

	if len(have) > 0 && !bytes.HasSuffix(have, []byte("\n")) {
		line = "\n" + line
	}

	_, err = f.WriteString(line + "\n")
	if cerr := f.Close(); err == nil {
		err = cerr
	}

	return exclude, err
}
