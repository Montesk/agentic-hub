// Package cli is the cobra command tree of hub. Everything a command takes from outside the process (the clock,
// the environment, the folder it runs in, the input) comes in through Deps, so every command is unit-tested.
// The files of the hub are real files: the tests give each run its own temporary hub.
package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	"github.com/Montesk/agentic-hub/internal/chat"
	"github.com/Montesk/agentic-hub/internal/config"
	"github.com/Montesk/agentic-hub/internal/drop"
	"github.com/Montesk/agentic-hub/internal/parking"
)

// Deps are the outside world of the commands; DefaultDeps is the real one.
type Deps struct {
	Now        func() time.Time
	Getenv     func(string) string
	Getwd      func() (string, error)
	Executable func() (string, error)
	// UserHomeDir is the home folder of the user, where an agent looks for the skills of every project.
	UserHomeDir func() (string, error)
	Stdin       io.Reader
	// Sleep is the pause between two looks of a parked session (nil: the real clock).
	Sleep func(ctx context.Context, d time.Duration) error
}

// DefaultDeps returns the real clock, environment, working folder, binary path, home folder and input.
func DefaultDeps() Deps {
	return Deps{
		Now:         time.Now,
		Getenv:      os.Getenv,
		Getwd:       os.Getwd,
		Executable:  os.Executable,
		UserHomeDir: os.UserHomeDir,
		Stdin:       os.Stdin,
	}
}

// Execute runs the command line and returns the process exit code (0 ok, 1 error). main's only call.
func Execute(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	return run(ctx, DefaultDeps(), args, stdout, stderr)
}

func run(ctx context.Context, d Deps, args []string, stdout, stderr io.Writer) int {
	root := NewRootCommand(d)
	root.SetArgs(args)
	root.SetOut(stdout)
	root.SetErr(stderr)

	if err := root.ExecuteContext(ctx); err != nil {
		fmt.Fprintf(stderr, "hub: %v\n", err)

		return 1
	}

	return 0
}

// options shared by all commands (persistent flags).
type options struct {
	home string
	env  string
}

// NewRootCommand builds `hub` with its subcommands.
func NewRootCommand(d Deps) *cobra.Command {
	opts := &options{}
	root := &cobra.Command{
		Use:           "hub",
		Short:         "the agentic hub: where the projects are, the chats of their sessions, the parking, secrets, the skill (README.md)",
		SilenceUsage:  true,
		SilenceErrors: true,
	}
	root.CompletionOptions.DisableDefaultCmd = true
	root.PersistentFlags().StringVar(&opts.home, "home", "",
		"the hub's folder (default: HUB_HOME, then the folder you are in, then the folder of this binary)")
	root.PersistentFlags().StringVar(&opts.env, "env", "",
		"the local file to read, config.<name>.<env>.json (default: HUB_ENV, then "+config.DefaultEnv+")")
	root.AddCommand(
		newCheckCommand(d, opts),
		newProjectsCommand(d, opts),
		newShowCommand(d, opts),
		newWhereCommand(d, opts),
		newChatCommand(d, opts),
		newParkCommand(d, opts),
		newAckCommand(d, opts),
		newUnparkCommand(d, opts),
		newParkingCommand(d, opts),
		newSecretCommand(d, opts),
		newSkillCommand(d, opts),
		newVersionCommand(),
	)

	return root
}

// read loads the configuration without judging its content (hub check does that itself).
func (o *options) read(d Deps) (*config.Loaded, error) {
	home, err := o.findHome(d)
	if err != nil {
		return nil, err
	}

	return config.Load(home, firstNonEmpty(o.env, d.Getenv("HUB_ENV"), config.DefaultEnv))
}

// load is read for the commands that work with the configuration: they refuse one that is not valid.
func (o *options) load(d Deps) (*config.Loaded, error) {
	cfg, err := o.read(d)
	if err != nil {
		return nil, err
	}

	if problems := cfg.Validate(); len(problems) > 0 {
		return nil, fmt.Errorf("the configuration is not valid (hub check shows it all):\n  %s", strings.Join(problems, "\n  "))
	}

	return cfg, nil
}

// findHome: --home, then HUB_HOME, then the folder the command runs in or one above it, then the folder of the
// binary or one above it (make build puts the binary into build/go/ inside the hub).
func (o *options) findHome(d Deps) (string, error) {
	if home := firstNonEmpty(o.home, d.Getenv("HUB_HOME")); home != "" {
		return filepath.Abs(home)
	}

	if cwd, err := d.Getwd(); err == nil {
		if home, ok := config.FindHome(cwd); ok {
			return home, nil
		}
	}

	if exe, err := d.Executable(); err == nil {
		if home, ok := config.FindHome(filepath.Dir(exe)); ok {
			return home, nil
		}
	}

	return "", errors.New("the hub's folder was not found: pass --home, set HUB_HOME, or use the binary built inside the hub")
}

// projectOf returns the id a flag gives, or else the project of the folder the command runs in.
func projectOf(d Deps, cfg *config.Loaded, flagValue, flagName string) (string, error) {
	id := flagValue
	if id == "" {
		if cwd, err := d.Getwd(); err == nil {
			id, _ = cfg.ProjectAt(cwd)
		}
	}

	if id == "" {
		return "", fmt.Errorf("--%s is missing, and this folder belongs to no project of the hub", flagName)
	}

	if _, err := cfg.Project(id); err != nil {
		return "", err
	}

	return id, nil
}

func chatStore(d Deps, cfg *config.Loaded) chat.Store {
	return chat.Store{Dir: cfg.ChatsDir(), Now: d.Now}
}

func parkingLot(d Deps, cfg *config.Loaded) parking.Lot {
	return parking.Lot{Dir: cfg.ParkingDir(), Now: d.Now}
}

func dropBox(d Deps, cfg *config.Loaded) drop.Box {
	return drop.Box{Dir: cfg.DropsDir(), Now: d.Now}
}

// table prints rows in columns. The first row is the heading.
func table(out io.Writer, rows [][]string) error {
	w := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
	for _, row := range rows {
		if _, err := fmt.Fprintln(w, strings.Join(row, "\t")); err != nil {
			return err
		}
	}

	return w.Flush()
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}

	return ""
}
