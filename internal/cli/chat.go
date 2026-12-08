package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/Montesk/agentic-hub/internal/chat"
	"github.com/Montesk/agentic-hub/internal/parking"
)

const timeForm = "2006-01-02 15:04"

// messageFlags are the flags of the commands that write a message.
type messageFlags struct {
	from    string
	session string
	text    string
	file    string
}

func (f *messageFlags) add(cmd *cobra.Command) {
	cmd.Flags().StringVar(&f.from, "from", "", "the project that writes (default: the project of the folder you are in)")
	cmd.Flags().StringVar(&f.session, "session", "", "the name of your session, for the record (default: HUB_SESSION)")
	cmd.Flags().StringVarP(&f.text, "message", "m", "", "the message")
	cmd.Flags().StringVar(&f.file, "file", "", "read the message from this file; - reads it from the input")
}

// body returns the message: -m, or the file, or the input for "--file -".
func (f *messageFlags) body(d Deps) (string, error) {
	switch {
	case f.text != "" && f.file != "":
		return "", errors.New("give the message with -m or with --file, not both")
	case f.text != "":
		return f.text, nil
	case f.file == "-":
		data, err := io.ReadAll(d.Stdin)

		return string(data), err
	case f.file != "":
		data, err := os.ReadFile(f.file)

		return string(data), err
	}

	return "", errors.New(`the message is missing: -m "text", or --file <path>, or --file - to read it from the input`)
}

// hub chat: the conversations between projects.
func newChatCommand(d Deps, opts *options) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "chat",
		Short: "the chats between projects: open one, add a message, list, read (docs/communication.md)",
	}
	cmd.AddCommand(
		newChatOpenCommand(d, opts),
		newChatSayCommand(d, opts),
		newChatListCommand(d, opts),
		newChatReadCommand(d, opts),
	)

	return cmd
}

func newChatOpenCommand(d Deps, opts *options) *cobra.Command {
	var (
		msg   messageFlags
		to    []string
		topic string
	)

	cmd := &cobra.Command{
		Use:   "open",
		Short: "start a chat with one or more projects about one topic; the first message goes with it",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, err := opts.load(d)
			if err != nil {
				return err
			}

			from, err := projectOf(d, cfg, msg.from, "from")
			if err != nil {
				return err
			}

			for _, project := range to {
				if _, err := cfg.Project(project); err != nil {
					return err
				}
			}

			body, err := msg.body(d)
			if err != nil {
				return err
			}

			c, err := chatStore(d, cfg).Open(from, to, topic, firstNonEmpty(msg.session, d.Getenv("HUB_SESSION")), body)
			if errors.Is(err, chat.ErrExists) {
				return fmt.Errorf("%w; add to it with: hub chat say <chat>, or pick another topic", err)
			}

			if err != nil {
				return err
			}

			out := cmd.OutOrStdout()
			fmt.Fprintf(out, "opened: %s\nfile:   %s\n", c.ID, c.Path)
			whoWaits(out, parkingLot(d, cfg), c, from)

			return nil
		},
	}
	msg.add(cmd)
	cmd.Flags().StringSliceVar(&to, "to", nil, "the project to write to; several: --to a,b")
	cmd.Flags().StringVar(&topic, "topic", "", "what the chat is about: a few lower-case words joined by dashes")

	return cmd
}

func newChatSayCommand(d Deps, opts *options) *cobra.Command {
	var msg messageFlags

	cmd := &cobra.Command{
		Use:   "say <chat>",
		Short: "add a message at the end of a chat",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := opts.load(d)
			if err != nil {
				return err
			}

			from, err := projectOf(d, cfg, msg.from, "from")
			if err != nil {
				return err
			}

			body, err := msg.body(d)
			if err != nil {
				return err
			}

			c, _, err := chatStore(d, cfg).Say(args[0], from, firstNonEmpty(msg.session, d.Getenv("HUB_SESSION")), body)
			if err != nil {
				return err
			}

			out := cmd.OutOrStdout()
			fmt.Fprintf(out, "added to: %s\n", c.ID)
			whoWaits(out, parkingLot(d, cfg), c, from)

			return nil
		},
	}
	msg.add(cmd)

	return cmd
}

func newChatListCommand(d Deps, opts *options) *cobra.Command {
	var project string

	cmd := &cobra.Command{
		Use:   "list",
		Short: "list the chats, the one with the newest message first",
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

			chats, skipped, err := chatStore(d, cfg).List()
			if err != nil {
				return err
			}

			out := cmd.OutOrStdout()
			rows := [][]string{{"CHAT", "MESSAGES", "LAST", "BY"}}

			for _, c := range chats {
				if project != "" && !c.Has(project) {
					continue
				}

				rows = append(rows, []string{c.ID, strconv.Itoa(c.Messages), c.Last.At.Format(timeForm), c.Last.From})
			}

			if len(rows) == 1 {
				fmt.Fprintln(out, "no chats")
			} else if err := table(out, rows); err != nil {
				return err
			}

			for _, name := range skipped {
				fmt.Fprintf(cmd.ErrOrStderr(), "passed over %s: it is not a readable chat\n", name)
			}

			return nil
		},
	}
	cmd.Flags().StringVar(&project, "for", "", "only the chats this project is in")

	return cmd
}

func newChatReadCommand(d Deps, opts *options) *cobra.Command {
	return &cobra.Command{
		Use:   "read <chat>",
		Short: "print a chat as it is in its file",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := opts.load(d)
			if err != nil {
				return err
			}

			text, err := chatStore(d, cfg).Text(args[0])
			if err != nil {
				return err
			}

			_, err = io.WriteString(cmd.OutOrStdout(), text)

			return err
		},
	}
}

// whoWaits tells the writer, for each other project of the chat, whether a parked session will get the message
// now or the message waits in the file. It is a courtesy: a failure to read the parking is not an error here.
func whoWaits(out io.Writer, lot parking.Lot, c chat.Chat, writer string) {
	spots, err := lot.Spots()
	if err != nil {
		return
	}

	for _, project := range c.Participants() {
		if project == writer {
			continue
		}

		var parked []string

		for _, spot := range spots {
			if spot.Project == project && spot.State == parking.Parked {
				parked = append(parked, spot.Session)
			}
		}

		if len(parked) == 0 {
			fmt.Fprintf(out, "%s: no session is parked, so the message waits in the chat until one parks or reads\n", project)

			continue
		}

		fmt.Fprintf(out, "%s: parked, one of them will be called: %s\n", project, strings.Join(parked, ", "))
	}
}
