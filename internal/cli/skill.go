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
		user                bool
		project, dir, agent string
	)

	cmd := &cobra.Command{
		Use:   "install",
		Short: "write the skill where agents find it: for every project of this user, for one project, or into a folder",
		Long: `install writes the skill with the paths of the local machine into a skills folder:

  --user           under your home folder, for all your projects
  --project <id>   under one project, hidden through its .git/info/exclude
  --dir <folder>   directly into a custom skills folder

With --user or --project, choose --agent codex (.agents/skills), claude (.claude/skills, the default),
or all (both). Each copy works independently.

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

			text, err := renderSkill(d, cfg)
			if err != nil {
				return err
			}

			out := cmd.OutOrStdout()

			if dir != "" {
				folder, err := filepath.Abs(dir)
				if err != nil {
					return err
				}

				return writeSkill(out, folder, text)
			}

			folders, err := skillFolders(agent)
			if err != nil {
				return err
			}

			var root string
			if user {
				root, err = d.UserHomeDir()
				if err != nil {
					return fmt.Errorf("find the home folder: %w", err)
				}
			} else {
				root, err = cfg.ProjectPath(project)
				if err != nil {
					return err
				}

				exclude, err := hideFromGit(root, folders)
				if err != nil {
					return err
				}

				if exclude != "" {
					fmt.Fprintf(out, "hidden from the project's repository: %s\n", exclude)
				}
			}

			for _, folder := range folders {
				if err := writeSkill(out, filepath.Join(root, folder), text); err != nil {
					return err
				}
			}

			return nil
		},
	}
	cmd.Flags().BoolVar(&user, "user", false, "for every project of this user")
	cmd.Flags().StringVar(&project, "project", "", "for one project of the hub")
	cmd.Flags().StringVar(&dir, "dir", "", "into this skills folder")
	cmd.Flags().StringVar(&agent, "agent", "claude", "which skills folders to use: codex, claude or all")
	cmd.MarkFlagsMutuallyExclusive("dir", "agent")

	return cmd
}

func skillFolders(agent string) ([]string, error) {
	codex := filepath.Join(".agents", "skills")
	claude := filepath.Join(".claude", "skills")

	switch agent {
	case "codex":
		return []string{codex}, nil
	case "claude":
		return []string{claude}, nil
	case "all":
		return []string{codex, claude}, nil
	default:
		return nil, fmt.Errorf("unknown agent %q: choose codex, claude or all", agent)
	}
}

func writeSkill(out io.Writer, folder, text string) error {
	target := filepath.Join(folder, skills.Name, skills.FileName)
	if err := os.MkdirAll(filepath.Dir(target), 0o750); err != nil {
		return err
	}

	if err := os.WriteFile(target, []byte(text), 0o600); err != nil {
		return err
	}

	fmt.Fprintf(out, "installed: %s\n", target)

	return nil
}

// renderSkill fills the skill with the hub's folder and the path of the binary that runs now.
func renderSkill(d Deps, cfg *config.Loaded) (string, error) {
	bin, err := d.Executable()
	if err != nil {
		return "", fmt.Errorf("find this binary: %w", err)
	}

	return skills.Render(cfg.Home, bin), nil
}

// hideFromGit excludes each project copy before installation. A project without .git needs no exclusions.
func hideFromGit(projectDir string, folders []string) (string, error) {
	info, err := os.Stat(filepath.Join(projectDir, ".git"))
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}

	if err != nil {
		return "", err
	}

	if !info.IsDir() {
		return "", errors.New("cannot set a local exclusion without a .git directory: use --user instead")
	}

	exclude := filepath.Join(projectDir, ".git", "info", "exclude")

	have, err := os.ReadFile(exclude)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", err
	}

	ignored := make(map[string]bool)
	for _, existing := range strings.Split(string(have), "\n") {
		ignored[strings.TrimSpace(existing)] = true
	}

	var lines []string

	for _, folder := range folders {
		line := "/" + filepath.ToSlash(folder) + "/" + skills.Name + "/"
		if !ignored[line] {
			lines = append(lines, line)
		}
	}

	if len(lines) == 0 {
		return exclude, nil
	}

	if err := os.MkdirAll(filepath.Dir(exclude), 0o750); err != nil {
		return "", err
	}

	f, err := os.OpenFile(exclude, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
	if err != nil {
		return "", err
	}

	add := strings.Join(lines, "\n") + "\n"
	if len(have) > 0 && !bytes.HasSuffix(have, []byte("\n")) {
		add = "\n" + add
	}

	_, err = f.WriteString(add)
	if cerr := f.Close(); err == nil {
		err = cerr
	}

	return exclude, err
}
