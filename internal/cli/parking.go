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

const forcedNotice = "Forced stop. No reply is expected. Stop work safely and end this hub session."

// A duration starts a new window. A wall-clock cutoff belongs to today in the command's time zone.
// With neither option the next wait resumes the session's previous cutoff.
func parkDeadline(lot parking.Lot, reader party.Party, now time.Time, args []string, until string) (time.Time, error) {
	if len(args) != 0 {
		if until != "" {
			return time.Time{}, errors.New("choose either a duration or --until")
		}

		duration, err := time.ParseDuration(args[0])
		if err != nil || duration <= 0 {
			return time.Time{}, errors.New("park duration must be positive, such as 2h or 15m")
		}

		return now.Add(duration), nil
	}

	if until == "" {
		return lot.Deadline(reader)
	}

	clock, err := time.Parse("15:04", until)
	if err != nil || len(until) != len("15:04") {
		return time.Time{}, errors.New("--until expects today's local time in HH:MM format")
	}

	year, month, day := now.Date()

	return time.Date(year, month, day, clock.Hour(), clock.Minute(), 0, 0, now.Location()), nil
}

// hub park: the session tells the hub who it is, and waits for news.
func newParkCommand(d Deps, opts *options) *cobra.Command {
	var (
		who                         whoFlags
		session, agent, note, until string
		refs                        []string
		wait, every, fresh          time.Duration
	)

	cmd := &cobra.Command{
		Use:   "park [duration]",
		Short: "park your session at the hub: say who you are, then wait until a chat has news for you",
		Long: `park writes a ticket for your session (project, id, agent, what your tools know you by) so that the hub
can find it, and then waits. It ends when a chat that is open in your project has messages you have not seen
and did not write, or when --wait has passed. Every parked session gets every message; the hub remembers how
far each one has read. Keep one wait running per session. After handling each chat, run the printed hub ack
command. Unacknowledged messages return on your next wait.

If no ID is available or a wait already owns it, the hub assigns a new session.
Reuse the printed --id for replies, acknowledgments, later waits and your own unpark.

Start a window with 'hub park 2h' or 'hub park --until 03:00' (today, local time). Resume with 'hub park'
after handling news. Use --wait to cap an individual command. Stop after 'deadline reached' or 'unparked'.`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := opts.load(d)
			if err != nil {
				return err
			}

			requested, err := who.resolve(d, cfg, true)
			if err != nil {
				return err
			}

			ticket := parking.Ticket{
				Party:   requested,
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
			waiter := parking.Waiter{
				Lot:    parkingLot(d, cfg),
				Source: chatNews{chats: chatStore(d, cfg)},
				Every:  every,
				Fresh:  fresh,
				Sleep:  d.Sleep,
			}

			var (
				end   parking.Outcome
				limit time.Duration
			)

			waiter.OnPark = func() {
				if ticket.Party != requested {
					fmt.Fprintf(out, "%s already has an active wait. Started a separate session.\n", requested)
				}

				if !ticket.Until.IsZero() {
					fmt.Fprintf(out, "session deadline: %s\n", ticket.Until.In(d.Now().Location()).Format(time.RFC3339))
				}

				fmt.Fprintf(out, "parked: %s, waiting up to %s for news\n", ticket.Party, limit)
				fmt.Fprintf(out, "Reuse --id %s for this session.\n", ticket.Party)
			}

			for {
				// Resolve the deadline per reader. A new session must never inherit
				// another waiter's window, even when both requested the same ID.
				now := d.Now()

				ticket.Until, err = parkDeadline(waiter.Lot, ticket.Party, now, args, until)
				if err != nil {
					return err
				}

				limit = wait

				if !ticket.Until.IsZero() {
					remaining := max(0, ticket.Until.Sub(now))
					if !cmd.Flags().Changed("wait") || remaining < limit {
						limit = remaining
					}
				}

				end, err = waiter.Wait(cmd.Context(), ticket, limit)
				if errors.Is(err, parking.ErrAlreadyWaiting) {
					ticket.ID = newSessionID()

					continue
				}

				if err != nil {
					return err
				}

				break
			}

			if end.Unparked {
				fmt.Fprintf(out, "unparked: you were asked at %s to stop waiting%s\n",
					end.Asked.In(d.Now().Location()).Format(timeForm), because(end.Reason))

				if end.Forced {
					fmt.Fprintln(out, forcedNotice)
				}

				fmt.Fprintln(out, "Do not park again until you are told to.")

				return nil
			}

			if end.Expired {
				fmt.Fprintln(out, "deadline reached. Do not park again until you are told to.")

				return nil
			}

			reader := ticket.Party

			if len(end.News) == 0 {
				fmt.Fprintf(out, "no news in %s. Park again to keep waiting.\n", limit)
				fmt.Fprintf(out, "Resume with hub park --id %s\n", reader)

				return nil
			}

			for _, n := range end.News {
				fmt.Fprintf(out, "news: %s (%s)\n", n.Topic, messages(n))
				fmt.Fprintf(out, "after handling: hub ack %s %d --project %s --id %s\n", n.Topic, n.Last, reader.Project, reader.ID)
			}

			fmt.Fprintln(out, "read:   hub chat read <chat>")
			fmt.Fprintf(out, "answer: hub chat say <chat> --id %s -m \"...\"\n", reader)
			fmt.Fprintln(out, "Check your row in hub parking --all before replying. On forced, stop safely.")
			fmt.Fprintf(out, "If still waiting, park again with hub park --id %s. When done, run hub unpark --id %s.\n", reader, reader)

			return nil
		},
	}
	who.add(cmd)
	cmd.Flags().StringVar(&session, "session", "", "display name only, use a distinct --id for each session")
	cmd.Flags().StringVar(&agent, "agent", "", "which agent you are: claude, codex, ... (default: read from the environment)")
	cmd.Flags().StringVar(&note, "note", "", "what you wait for, in a few words")
	cmd.Flags().StringArrayVar(&refs, "ref", nil, "what else your tools know your session by, as kind=value; may be given several times")
	cmd.Flags().StringVar(&until, "until", "", "end the session's waits today at local HH:MM")
	cmd.Flags().DurationVar(&wait, "wait", defaultWait, "limit this command only (a timed session otherwise waits until its deadline)")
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

			lot := parkingLot(d, cfg)
			if err := lot.Ack(reader, args[0], last); err != nil {
				return err
			}

			out := cmd.OutOrStdout()
			if _, err := fmt.Fprintf(out, "%s acknowledged %s through message %d\n", reader, args[0], last); err != nil {
				return err
			}

			stop, err := lot.Asked(reader)
			if err != nil || stop == nil {
				return err
			}

			notice := "Finish outstanding replies."
			if stop.Force {
				notice = forcedNotice
			}

			_, err = fmt.Fprintf(out, "Stop requested%s. %s Run hub unpark --id %s.\n", because(stop.Reason), notice, reader)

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
		force  bool
		reason string
	)

	cmd := &cobra.Command{
		Use:   "unpark [<session> | <project>]...",
		Short: "stop waiting at the hub: your own session, or the sessions you name, so that nothing is spent on waiting",
		Long: `A parked session costs a turn of its agent every time its wait ends. unpark ends the waiting.

  hub unpark                  your own session
  hub unpark --id orbit.dev   your own session, with a full ID from any folder
  hub unpark orbit.k3f9q2     one session, as hub parking shows it
  hub unpark orbit            every session of a project
  hub unpark --all            every session
  hub unpark --all --force    close all hub sessions and signal cancellation

Cancel one session with a full ID or a short ID in its project:

  hub unpark --id orbit.dev --force
  hub unpark --project orbit --id dev --force

A waiting session confirms within a few seconds. Sessions with outstanding notifications
stay visible as 'finishing' while they reply. Use 'hub parking --all' to see pending stops.
With --force agents see a cancellation notice on their next check. This preserves unread
messages and cannot kill an agent's running process.`,
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := opts.load(d)
			if err != nil {
				return err
			}

			if all && len(args) > 0 {
				return errors.New("name sessions or projects, or say --all, not both")
			}

			if (all || len(args) > 0) && (who.id != "" || who.project != "") {
				return errors.New("choose one target form: --id with optional --project, positional names, or --all")
			}

			if force && !all && len(args) == 0 && who.id == "" {
				return errors.New("--force requires --all, --id or a session or project name")
			}

			lot := parkingLot(d, cfg)

			spots, err := lot.Spots()
			if err != nil {
				return err
			}

			out := cmd.OutOrStdout()

			if !all && len(args) == 0 {
				session, err := who.party(d, cfg)
				if err != nil {
					return err
				}

				if !force {
					return unparkSelf(out, lot, spots, session, reason)
				}

				// An explicit cancellation must reach the named agent. Only that agent
				// can confirm receipt of the stop, even when the caller used --id.
				args = []string{session.String()}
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
				if err := unparkOther(out, lot, spot, reason, force); err != nil {
					return err
				}
			}

			return nil
		},
	}
	who.add(cmd)
	cmd.Flags().BoolVar(&all, "all", false, "every session that waits or works on news")
	cmd.Flags().BoolVar(&force, "force", false, "close hub sessions immediately and tell agents to stop safely on their next check")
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

// A session with a timed window can also be between two short waits.
func waits(spot parking.Spot) bool {
	if spot.Stop != nil {
		return spot.Finishing()
	}

	return spot.State == parking.Parked || spot.State == parking.Called ||
		(spot.State == parking.Left && !spot.Until.IsZero())
}

// unparkOther asks another session to stop waiting, and says what will happen.
func unparkOther(out io.Writer, lot parking.Lot, spot parking.Spot, reason string, force bool) error {
	if spot.Stop != nil && !spot.Finishing() {
		_, err := fmt.Fprintf(out, "%s: stop already requested\n", spot)

		return err
	}

	if !waits(spot) {
		_, err := fmt.Fprintf(out, "%s: is not parked\n", spot)

		return err
	}

	if spot.Stop == nil || force {
		if spot.Stop != nil && reason == "" {
			reason = spot.Stop.Reason
		}

		if err := lot.Unpark(spot.Party, reason, force); err != nil {
			return err
		}
	}

	then := "the current wait ends within a few seconds"

	switch {
	case spot.State == parking.Called && len(spot.News) > 0 && !force:
		then = "finishing work on unacknowledged messages. Replies may still arrive. Use --force to remove it now"
	case force:
		then = "hub session closed. The agent will see the cancellation on its next check"
	case spot.State == parking.Called:
		then = "no outstanding notifications. Its next park ends immediately"
	case spot.State == parking.Left:
		then = "between waits, its next park ends immediately"
	}

	_, err := fmt.Fprintf(out, "%s: stop requested, %s\n", spot, then)

	return err
}

// unparkSelf ends the waiting of the session that runs the command. A wait that runs is asked to stop, so
// that the hub park of the session ends by itself. A session that works on news has no wait to end: it leaves.
func unparkSelf(out io.Writer, lot parking.Lot, spots []parking.Spot, self party.Party, reason string) error {
	var own parking.Spot

	for _, spot := range spots {
		if spot.Party == self {
			own = spot
		}
	}

	switch {
	case own.State == parking.Parked:
		if own.Stop == nil {
			if err := lot.Unpark(self, reason, false); err != nil {
				return err
			}
		}

		fmt.Fprintf(out, "%s: unparked; your hub park ends within a few seconds\n", self)
	case own.Stop != nil || waits(own):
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
		Short: "list waiting sessions, sessions working on news and sessions finishing after a stop request",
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

				state, since := string(spot.State), spot.Since
				switch {
				case spot.Finishing():
					state, since = "finishing", spot.Stop.At
				case !all && (spot.Stop != nil || (spot.State != parking.Parked && spot.State != parking.Called)):
					continue
				case spot.Stop != nil && spot.Stop.Force:
					state, since = "forced", spot.Stop.At
					spot.Note = strings.TrimSpace(forcedNotice + " " + spot.Stop.Reason)
				case spot.Stop != nil:
					state, since = "stopping", spot.Stop.At
				}

				rows = append(rows, []string{
					spot.String(), spot.Session, spot.Agent, state, since.In(d.Now().Location()).Format(timeForm), spot.Note,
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
	cmd.Flags().BoolVar(&all, "all", false, "also show stopping, forced, left and lost sessions")

	return cmd
}
