package cli

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/Montesk/agentic-hub/internal/parking"
)

// defaultWait fits under the 30 minutes an agent's shell tool gives a background command by default.
const defaultWait = 25 * time.Minute

// The ids a session has in its environment, by the kind the ticket files them under. Only these names are
// read: a token of the same tool (such as a messaging token) must never reach a ticket.
var sessionIDsInEnv = []struct{ env, kind string }{
	{"CLAUDE_CODE_SESSION_ID", "claude-session"},
	{"CODEX_SESSION_ID", "codex-session"},
	{"CODEX_THREAD_ID", "codex-thread"},
}

// hub park: the session tells the hub who it is, and waits for a message.
func newParkCommand(d Deps, opts *options) *cobra.Command {
	var (
		project, session, agent, note string
		ids                           []string
		wait, every                   time.Duration
	)

	cmd := &cobra.Command{
		Use:   "park",
		Short: "park your session at the hub: say who you are, then wait until a chat has a message for your project",
		Long: `park writes a ticket for your session (project, session name, agent, ids) so that the hub can find it,
and then waits. It ends when a chat has a message for your project that no other session of the project took,
or when --wait has passed. Run it in the background with a long limit, do the work when it ends, park again.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, err := opts.load(d)
			if err != nil {
				return err
			}

			id, err := projectOf(d, cfg, project, "project")
			if err != nil {
				return err
			}

			name := firstNonEmpty(session, d.Getenv("HUB_SESSION"))
			if name == "" {
				return errors.New("--session is missing: give the name other sessions reach you by " +
					"(in Claude Code, ListAgents shows it); any short name will do")
			}

			ticket := parking.Ticket{
				Project: id,
				Session: name,
				Agent:   firstNonEmpty(agent, agentInEnv(d)),
				Note:    note,
				IDs:     map[string]string{},
			}
			if cwd, err := d.Getwd(); err == nil {
				ticket.Dir = cwd
			}

			for _, known := range sessionIDsInEnv {
				if value := d.Getenv(known.env); value != "" {
					ticket.IDs[known.kind] = value
				}
			}

			for _, pair := range ids {
				kind, value, ok := strings.Cut(pair, "=")
				if !ok || kind == "" || value == "" {
					return fmt.Errorf("--id %q: write it as kind=value, such as app=local:1234", pair)
				}

				ticket.IDs[kind] = value
			}

			out := cmd.OutOrStdout()
			fmt.Fprintf(out, "parked: %s / %s, waiting up to %s for a message\n", id, name, wait)

			waiter := parking.Waiter{Lot: parkingLot(d, cfg), Chats: chatStore(d, cfg), Every: every, Sleep: d.Sleep}

			calls, err := waiter.Wait(cmd.Context(), ticket, wait)
			if err != nil {
				return err
			}

			if len(calls) == 0 {
				fmt.Fprintf(out, "nobody called in %s. Park again to keep waiting.\n", wait)

				return nil
			}

			for _, call := range calls {
				fmt.Fprintf(out, "called: %s (message %d, from %s)\n", call.Chat, call.Message, call.From)
			}

			fmt.Fprintln(out, "read:   hub chat read <chat>")
			fmt.Fprintln(out, `answer: hub chat say <chat> -m "..."`)
			fmt.Fprintln(out, "When the work is done, park again.")

			return nil
		},
	}
	cmd.Flags().StringVar(&project, "project", "", "your project (default: the project of the folder you are in)")
	cmd.Flags().StringVar(&session, "session", "", "the name other sessions reach you by (default: HUB_SESSION)")
	cmd.Flags().StringVar(&agent, "agent", "", "which agent you are: claude, codex, ... (default: read from the environment)")
	cmd.Flags().StringVar(&note, "note", "", "what you wait for, in a few words")
	cmd.Flags().StringArrayVar(&ids, "id", nil, "another id of your session, as kind=value; may be given several times")
	cmd.Flags().DurationVar(&wait, "wait", defaultWait, "how long to wait before giving up, such as 25m or 110m")
	cmd.Flags().DurationVar(&every, "every", parking.DefaultEvery, "the pause between two looks at the chats")

	return cmd
}

// hub parking: who waits at the hub.
func newParkingCommand(d Deps, opts *options) *cobra.Command {
	var (
		project string
		all     bool
	)

	cmd := &cobra.Command{
		Use:   "parking",
		Short: "list the sessions at the hub: parked (waiting) and called (working on a message)",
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

			spots, err := parkingLot(d, cfg).Spots()
			if err != nil {
				return err
			}

			rows := [][]string{{"PROJECT", "SESSION", "AGENT", "STATE", "SINCE", "NOTE"}}

			for _, spot := range spots {
				if project != "" && spot.Project != project {
					continue
				}

				if !all && spot.State != parking.Parked && spot.State != parking.Called {
					continue
				}

				rows = append(rows, []string{
					spot.Project, spot.Session, spot.Agent, string(spot.State), spot.Since.Format(timeForm), spot.Note,
				})
			}

			out := cmd.OutOrStdout()
			if len(rows) == 1 {
				_, err := fmt.Fprintln(out, "nobody is parked")

				return err
			}

			return table(out, rows)
		},
	}
	cmd.Flags().StringVar(&project, "project", "", "only the sessions of this project")
	cmd.Flags().BoolVar(&all, "all", false, "also the sessions that left, and the lost ones (parked, but silent)")

	return cmd
}

// agentInEnv names the agent whose shell the command runs in, when the environment tells.
func agentInEnv(d Deps) string {
	switch {
	case d.Getenv("CLAUDECODE") != "":
		return "claude"
	case d.Getenv("CODEX_SESSION_ID") != "" || d.Getenv("CODEX_THREAD_ID") != "":
		return "codex"
	}

	return ""
}
