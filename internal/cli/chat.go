package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/Montesk/agentic-hub/internal/chat"
	"github.com/Montesk/agentic-hub/internal/parking"
	"github.com/Montesk/agentic-hub/internal/party"
)

const timeForm = "2006-01-02 15:04"

// messageFlags are the flags of the commands that write a message: who writes, and the text.
type messageFlags struct {
	who  whoFlags
	text string
	file string
}

func (f *messageFlags) add(cmd *cobra.Command) {
	f.who.add(cmd)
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

// hub chat: the conversations of the hub.
func newChatCommand(d Deps, opts *options) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "chat",
		Short: "the chats: open one, add a message, list, read (docs/communication.md)",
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
		with  []string
		topic string
	)

	cmd := &cobra.Command{
		Use:   "open",
		Short: "start a chat about one topic; the first message goes with it",
		Long: `open starts a chat about one topic and writes its first message. The chat is open in your project, and
in every project you name with --with: the sessions of those projects read it and may add to it. A message has
no receiver. Naming your own project changes nothing.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, err := opts.load(d)
			if err != nil {
				return err
			}

			writer, err := msg.who.party(d, cfg)
			if err != nil {
				return err
			}

			for _, project := range with {
				if _, err := cfg.Project(project); err != nil {
					return err
				}
			}

			body, err := msg.body(d)
			if err != nil {
				return err
			}

			c, err := chatStore(d, cfg).Open(writer, with, topic, body)
			if errors.Is(err, chat.ErrExists) {
				return fmt.Errorf("%w; add to it with: hub chat say <chat>, or pick another topic", err)
			}

			if err != nil {
				return err
			}

			out := cmd.OutOrStdout()
			fmt.Fprintf(out, "opened: %s\nfile:   %s\nas:     %s\n", c.ID, c.Path, writer)
			whoReads(out, parkingLot(d, cfg), c, writer)

			return nil
		},
	}
	msg.add(cmd)
	cmd.Flags().StringSliceVar(&with, "with", nil, "another project whose sessions read the chat; several: --with a,b")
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

			writer, err := msg.who.party(d, cfg)
			if err != nil {
				return err
			}

			body, err := msg.body(d)
			if err != nil {
				return err
			}

			c, _, err := chatStore(d, cfg).Say(args[0], writer, body)
			if err != nil {
				return err
			}

			out := cmd.OutOrStdout()
			fmt.Fprintf(out, "added to: %s\nas:       %s\n", c.ID, writer)
			whoReads(out, parkingLot(d, cfg), c, writer)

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
				if project != "" && !c.In(project) {
					continue
				}

				rows = append(rows, []string{c.ID, strconv.Itoa(c.Messages), c.Last.At.Format(timeForm), c.Last.By.String()})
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
	cmd.Flags().StringVar(&project, "for", "", "only the chats that are open in this project")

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

// whoReads tells the writer which parked sessions get the message now. It is a courtesy: a failure to read the
// parking is not an error here.
func whoReads(out io.Writer, lot parking.Lot, c chat.Chat, writer party.Party) {
	spots, err := lot.Spots()
	if err != nil {
		return
	}

	var parked []string

	for _, spot := range spots {
		if spot.State == parking.Parked && spot.Stop == nil && spot.Party != writer && c.In(spot.Project) {
			parked = append(parked, spot.String())
		}
	}

	if len(parked) == 0 {
		fmt.Fprintln(out, "no session is parked for this chat, so the message waits in it until one parks or reads")

		return
	}

	fmt.Fprintf(out, "parked, and they get it now: %s\n", strings.Join(parked, ", "))
}

// chatNews gives the parking the chats as its source of news. The two packages meet only here.
type chatNews struct {
	chats chat.Store
}

func (s chatNews) Unseen(reader party.Party, seen map[string]int, since time.Time) ([]parking.News, error) {
	unseen, err := s.chats.Unseen(reader, seen, since)
	if err != nil {
		return nil, err
	}

	news := make([]parking.News, 0, len(unseen))
	for _, n := range unseen {
		news = append(news, parking.News{Topic: n.Chat, First: n.First, Last: n.Last})
	}

	return news, nil
}
