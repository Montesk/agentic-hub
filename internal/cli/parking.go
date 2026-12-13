package cli

import (
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/Montesk/agentic-hub/internal/config"
	"github.com/Montesk/agentic-hub/internal/parking"
	"github.com/Montesk/agentic-hub/internal/party"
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
far each one has read. Keep one wait running per session. After handling each chat, run the printed hub ack
command. Unacknowledged messages return on your next wait.`,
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

			end, err := waiter.Wait(cmd.Context(), ticket, wait)
			if err != nil {
				return err
			}

			if end.Unparked {
				fmt.Fprintf(out, "unparked: you were asked at %s to stop waiting%s\n",
					end.Asked.In(d.Now().Location()).Format(timeForm), because(end.Reason))
				fmt.Fprintln(out, "Do not park again until you are told to.")

				return nil
			}

			if len(end.News) == 0 {
				fmt.Fprintf(out, "no news in %s. Park again to keep waiting.\n", wait)

				return nil
			}

			for _, n := range end.News {
				fmt.Fprintf(out, "news: %s (%s)\n", n.Topic, messages(n))
				fmt.Fprintf(out, "after handling: hub ack %s %d --project %s --id %s\n", n.Topic, n.Last, reader.Project, reader.ID)
			}

			fmt.Fprintln(out, "read:   hub chat read <chat>")
			fmt.Fprintln(out, `answer: hub chat say <chat> -m "..."`)
			fmt.Fprintln(out, "If still waiting, park again. When done, run hub unpark.")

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

func newAckCommand(d Deps, opts *options) *cobra.Command {
	var who whoFlags

	cmd := &cobra.Command{
		Use:   "ack <chat> <last>",
		Short: "confirm a notification through the last message number printed by park",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			last, err := strconv.Atoi(args[1])
			if err != nil || last < 1 {
				return errors.New("use the positive last message number printed by park")
			}

			cfg, err := opts.load(d)
			if err != nil {
				return err
			}

			reader, err := who.party(d, cfg)
			if err != nil {
				return err
			}

			if err := parkingLot(d, cfg).Ack(reader, args[0], last); err != nil {
				return err
			}

			_, err = fmt.Fprintf(cmd.OutOrStdout(), "%s acknowledged %s through message %d\n", reader, args[0], last)

			return err
		},
	}
	who.add(cmd)

	return cmd
}

// messages names the messages of a piece of news: "message 3", or "messages 3-5".
func messages(n parking.News) string {
	if n.First == n.Last {
		return fmt.Sprintf("message %d", n.First)
	}

	return fmt.Sprintf("messages %d-%d", n.First, n.Last)
}

// because puts a reason behind a sentence, when there is one.
func because(reason string) string {
	if reason == "" {
		return ""
	}

	return ": " + reason
}

// hub unpark: a session stops waiting, by itself or because it is asked to.
func newUnparkCommand(d Deps, opts *options) *cobra.Command {
	var (
		who    whoFlags
		all    bool
		reason string
	)

	cmd := &cobra.Command{
		Use:   "unpark [<session> | <project>]...",
		Short: "stop waiting at the hub: your own session, or the sessions you name, so that nothing is spent on waiting",
		Long: `A parked session costs a turn of its agent every time its wait ends. unpark ends the waiting.

  hub unpark                  your own session
  hub unpark orbit.k3f9q2     one session, as hub parking shows it
  hub unpark orbit            every session of a project
  hub unpark --all            every session

A session that waits leaves within a few seconds, and its hub park says that it was unparked. A session that
works on news is told when it parks next: that park ends at once. Either way its agent does not park again
until it is told to.`,
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := opts.load(d)
			if err != nil {
				return err
			}

			if all && len(args) > 0 {
				return errors.New("name sessions or projects, or say --all, not both")
			}

			lot := parkingLot(d, cfg)

			spots, err := lot.Spots()
			if err != nil {
				return err
			}

			out := cmd.OutOrStdout()

			if !all && len(args) == 0 {
				self, err := who.party(d, cfg)
				if err != nil {
					return err
				}

				return unparkSelf(out, lot, spots, self, reason)
			}

			targets, err := unparkTargets(cfg, spots, args)
			if err != nil {
				return err
			}

			if len(targets) == 0 {
				_, err := fmt.Fprintln(out, "nobody is parked")

				return err
			}

			for _, spot := range targets {
				if err := unparkOther(out, lot, spot, reason); err != nil {
					return err
				}
			}

			return nil
		},
	}
	who.add(cmd)
	cmd.Flags().BoolVar(&all, "all", false, "every session that waits or works on news")
	cmd.Flags().StringVar(&reason, "reason", "", "why, in a few words: the sessions are told")

	return cmd
}

// unparkTargets returns the sessions the arguments name: a session as <project>.<id>, or a project for all of
// its sessions that wait or work on news. Without arguments it is every such session.
func unparkTargets(cfg *config.Loaded, spots []parking.Spot, args []string) ([]parking.Spot, error) {
	var targets []parking.Spot

	if len(args) == 0 {
		for _, spot := range spots {
			if waits(spot) {
				targets = append(targets, spot)
			}
		}

		return targets, nil
	}

	for _, arg := range args {
		if !strings.Contains(arg, party.Sep) {
			if _, err := cfg.Project(arg); err != nil {
				return nil, err
			}

			for _, spot := range spots {
				if spot.Project == arg && waits(spot) {
					targets = append(targets, spot)
				}
			}

			continue
		}

		session, err := party.Parse(arg)
		if err != nil {
			return nil, err
		}

		// A session that is named is answered also when it does not wait: its line says so.
		spot := parking.Spot{Ticket: parking.Ticket{Party: session}}

		for _, known := range spots {
			if known.Party == session {
				spot = known
			}
		}

		targets = append(targets, spot)
	}

	return targets, nil
}

// waits reports whether the session waits, or works on news and will wait again.
func waits(spot parking.Spot) bool {
	return spot.State == parking.Parked || spot.State == parking.Called
}

// unparkOther asks another session to stop waiting, and says what will happen.
func unparkOther(out io.Writer, lot parking.Lot, spot parking.Spot, reason string) error {
	if !waits(spot) {
		_, err := fmt.Fprintf(out, "%s: is not parked\n", spot)

		return err
	}

	if err := lot.Unpark(spot.Party, reason); err != nil {
		return err
	}

	then := "it waits: its wait ends within a few seconds"
	if spot.State == parking.Called {
		then = "it works on news: its next park ends at once"
	}

	_, err := fmt.Fprintf(out, "%s: asked to stop waiting; %s\n", spot, then)

	return err
}

// unparkSelf ends the waiting of the session that runs the command. A wait that runs is asked to stop, so
// that the hub park of the session ends by itself. A session that works on news has no wait to end: it leaves.
func unparkSelf(out io.Writer, lot parking.Lot, spots []parking.Spot, self party.Party, reason string) error {
	state := parking.Left

	for _, spot := range spots {
		if spot.Party == self {
			state = spot.State
		}
	}

	switch state {
	case parking.Parked:
		if err := lot.Unpark(self, reason); err != nil {
			return err
		}

		fmt.Fprintf(out, "%s: unparked; your hub park ends within a few seconds\n", self)
	case parking.Called:
		if err := lot.Leave(self, parking.ReasonUnparked); err != nil {
			return err
		}

		fmt.Fprintf(out, "%s: unparked\n", self)
	default:
		fmt.Fprintf(out, "%s: is not parked\n", self)
	}

	_, err := fmt.Fprintln(out, "Do not park again until you are told to.")

	return err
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
