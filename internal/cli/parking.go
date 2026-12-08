package cli

import (
	"fmt"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/Montesk/agentic-hub/internal/parking"
)

// defaultWait fits under the 30 minutes an agent's shell tool gives a background command by default.
const defaultWait = 25 * time.Minute

// hub park: the session tells the hub who it is, and waits for news.
func newParkCommand(d Deps, opts *options) *cobra.Command {
	var (
		who                  whoFlags
		session, agent, note string
		refs                 []string
		wait, every, fresh   time.Duration
	)

	cmd := &cobra.Command{
		Use:   "park",
		Short: "park your session at the hub: say who you are, then wait until a chat has news for you",
		Long: `park writes a ticket for your session (project, id, agent, what your tools know you by) so that the hub
can find it, and then waits. It ends when a chat that is open in your project has messages you have not seen
and did not write, or when --wait has passed. Every parked session gets every message; the hub remembers how
far each one has read. Run it in the background with a long limit, do the work when it ends, park again.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, err := opts.load(d)
			if err != nil {
				return err
			}

			reader, err := who.party(d, cfg)
			if err != nil {
				return err
			}

			ticket := parking.Ticket{
				Party:   reader,
				Session: session,
				Agent:   firstNonEmpty(agent, agentInEnv(d)),
				Note:    note,
				Refs:    map[string]string{},
			}
			if cwd, err := d.Getwd(); err == nil {
				ticket.Dir = cwd
			}

			for _, known := range sessionIDsInEnv {
				if value := d.Getenv(known.env); value != "" {
					ticket.Refs[known.kind] = value
				}
			}

			for _, pair := range refs {
				kind, value, ok := strings.Cut(pair, "=")
				if !ok || kind == "" || value == "" {
					return fmt.Errorf("--ref %q: write it as kind=value, such as app=local:1234", pair)
				}

				ticket.Refs[kind] = value
			}

			out := cmd.OutOrStdout()
			fmt.Fprintf(out, "parked: %s, waiting up to %s for news\n", reader, wait)

			waiter := parking.Waiter{
				Lot:    parkingLot(d, cfg),
				Source: chatNews{chats: chatStore(d, cfg)},
				Every:  every,
				Fresh:  fresh,
				Sleep:  d.Sleep,
			}

			news, err := waiter.Wait(cmd.Context(), ticket, wait)
			if err != nil {
				return err
			}

			if len(news) == 0 {
				fmt.Fprintf(out, "no news in %s. Park again to keep waiting.\n", wait)

				return nil
			}

			for _, n := range news {
				fmt.Fprintf(out, "news: %s (%s)\n", n.Topic, messages(n))
			}

			fmt.Fprintln(out, "read:   hub chat read <chat>")
			fmt.Fprintln(out, `answer: hub chat say <chat> -m "..."`)
			fmt.Fprintln(out, "When the work is done, park again.")

			return nil
		},
	}
	who.add(cmd)
	cmd.Flags().StringVar(&session, "session", "", "the name your own tool knows your session by, for the one who looks for it")
	cmd.Flags().StringVar(&agent, "agent", "", "which agent you are: claude, codex, ... (default: read from the environment)")
	cmd.Flags().StringVar(&note, "note", "", "what you wait for, in a few words")
	cmd.Flags().StringArrayVar(&refs, "ref", nil, "what else your tools know your session by, as kind=value; may be given several times")
	cmd.Flags().DurationVar(&wait, "wait", defaultWait, "how long to wait before giving up, such as 25m or 110m")
	cmd.Flags().DurationVar(&every, "every", parking.DefaultEvery, "the pause between two looks at the chats")
	cmd.Flags().DurationVar(&fresh, "fresh", parking.DefaultFresh,
		"in a chat you were never in: how old a message may be and still be news to you")

	return cmd
}

// messages names the messages of a piece of news: "message 3", or "messages 3-5".
func messages(n parking.News) string {
	if n.First == n.Last {
		return fmt.Sprintf("message %d", n.First)
	}

	return fmt.Sprintf("messages %d-%d", n.First, n.Last)
}

// hub parking: who waits at the hub.
func newParkingCommand(d Deps, opts *options) *cobra.Command {
	var (
		project string
		all     bool
	)

	cmd := &cobra.Command{
		Use:   "parking",
		Short: "list the sessions at the hub: parked (waiting) and called (working on news)",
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

			rows := [][]string{{"SESSION", "NAME", "AGENT", "STATE", "SINCE", "NOTE"}}

			for _, spot := range spots {
				if project != "" && spot.Project != project {
					continue
				}

				if !all && spot.State != parking.Parked && spot.State != parking.Called {
					continue
				}

				rows = append(rows, []string{
					spot.String(), spot.Session, spot.Agent, string(spot.State), spot.Since.Format(timeForm), spot.Note,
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
	cmd.Flags().BoolVar(&all, "all", false, "also the sessions that left, and the lost ones (silent for too long)")

	return cmd
}
