// Package chat keeps the conversations between projects as files. One chat is one markdown file about one topic.
// The project that starts the chat creates the file; after that every participant only adds messages at its end.
// A chat file is append-only: nothing in it is ever edited or removed.
//
// A message is addressed to a project, never to a session: session names change, projects stay. The session is
// written next to the message only for the record. docs/communication.md has the rules for agents.
package chat

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

const (
	ext      = ".md"
	maxTopic = 60
	dayForm  = "2006-01-02"
)

var (
	// ErrExists is returned by Open when the chat file is already there.
	ErrExists = errors.New("the chat exists")
	// ErrNotFound is returned when no chat has the id.
	ErrNotFound = errors.New("no such chat")

	nameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)
	idRe   = regexp.MustCompile(`^[a-z0-9][a-z0-9+-]*$`)
	// The first line of a message: "## <time> | <project>" and, when it is known, " | session <name>".
	headingRe = regexp.MustCompile(`^## (\S+) \| ([a-z0-9][a-z0-9-]*)(?: \| session (.+))?$`)
)

// Store is the folder of the chats. Now is the clock (nil: the real one).
type Store struct {
	Dir string
	Now func() time.Time
}

// Chat is the header of a chat file.
type Chat struct {
	ID     string // the file name without .md: <day>-<from>-to-<to>-<topic>
	From   string // the project that opened the chat
	To     []string
	Topic  string
	Opened time.Time
	Path   string
}

// Message is one entry of a chat.
type Message struct {
	At      time.Time
	From    string // a project
	Session string // the agent session that wrote it, for the record; may be empty
	Body    string
}

// Summary is a chat with its size and its last message, for a list.
type Summary struct {
	Chat
	Messages int
	Last     Message
}

// Participants returns the project that opened the chat and the projects it wrote to.
func (c Chat) Participants() []string {
	return append([]string{c.From}, c.To...)
}

// Has reports whether project is a participant.
func (c Chat) Has(project string) bool {
	for _, p := range c.Participants() {
		if p == project {
			return true
		}
	}

	return false
}

// Open creates the file of a new chat with its first message. The file is created only if it does not exist:
// a second Open with the same day, sender, recipients and topic fails with ErrExists.
func (s Store) Open(from string, to []string, topic, session, body string) (Chat, error) {
	if len(to) == 0 {
		return Chat{}, errors.New("name at least one project to write to")
	}

	seen := map[string]bool{from: true}

	for _, project := range to {
		if !nameRe.MatchString(project) {
			return Chat{}, fmt.Errorf("to %q: a project id is lower-case letters, digits and dashes", project)
		}

		if seen[project] {
			return Chat{}, fmt.Errorf("to %q: it is the sender, or it is named twice", project)
		}

		seen[project] = true
	}

	if !nameRe.MatchString(topic) || len(topic) > maxTopic {
		return Chat{}, fmt.Errorf("topic %q: a few lower-case words joined by dashes, such as staging-deploy", topic)
	}

	msg, err := s.newMessage(from, session, body)
	if err != nil {
		return Chat{}, err
	}

	c := Chat{From: from, To: append([]string(nil), to...), Topic: topic, Opened: msg.At}
	c.ID = msg.At.Format(dayForm) + "-" + from + "-to-" + strings.Join(to, "+") + "-" + topic
	c.Path = filepath.Join(s.Dir, c.ID+ext)

	if err := os.MkdirAll(s.Dir, 0o750); err != nil {
		return Chat{}, err
	}
	// O_EXCL: of two agents that open the same chat at the same moment, one creates the file and the other
	// gets ErrExists and adds to it.
	f, err := os.OpenFile(c.Path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if errors.Is(err, os.ErrExist) {
		return Chat{}, fmt.Errorf("%w: %s", ErrExists, c.ID)
	}

	if err != nil {
		return Chat{}, err
	}

	return c, writeAndClose(f, header(c)+block(msg))
}

// Say adds a message at the end of a chat. Only a participant may write.
func (s Store) Say(id, from, session, body string) (Chat, Message, error) {
	c, _, err := s.Read(id)
	if err != nil {
		return Chat{}, Message{}, err
	}

	if !c.Has(from) {
		return Chat{}, Message{}, fmt.Errorf("%s is not in the chat %s (it is between %s): open a new chat",
			from, c.ID, strings.Join(c.Participants(), ", "))
	}

	msg, err := s.newMessage(from, session, body)
	if err != nil {
		return Chat{}, Message{}, err
	}
	// O_APPEND with one write: the system puts the whole message at the end of the file, also when another
	// agent writes at the same moment. The file is never opened for rewriting.
	f, err := os.OpenFile(c.Path, os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		return Chat{}, Message{}, err
	}

	return c, msg, writeAndClose(f, block(msg))
}

// Read returns the header and the messages of a chat. The id may carry the .md of the file name.
func (s Store) Read(id string) (Chat, []Message, error) {
	text, path, err := s.text(id)
	if err != nil {
		return Chat{}, nil, err
	}

	c, msgs, err := parse(text)
	if err != nil {
		return Chat{}, nil, fmt.Errorf("%s: %w", filepath.Base(path), err)
	}

	c.ID = strings.TrimSuffix(filepath.Base(path), ext) // the file name is the address, whatever the header says
	c.Path = path

	return c, msgs, nil
}

// Text returns a chat file as it is on the disk.
func (s Store) Text(id string) (string, error) {
	text, _, err := s.text(id)

	return text, err
}

// List returns the chats, the one with the newest message first. A file that is not a readable chat is not an
// error: its name comes back in skipped.
func (s Store) List() (chats []Summary, skipped []string, err error) {
	entries, err := os.ReadDir(s.Dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil, nil
	}

	if err != nil {
		return nil, nil, err
	}

	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ext) {
			continue
		}

		c, msgs, err := s.Read(name)
		if err != nil || len(msgs) == 0 {
			skipped = append(skipped, name)

			continue
		}

		chats = append(chats, Summary{Chat: c, Messages: len(msgs), Last: msgs[len(msgs)-1]})
	}

	sort.SliceStable(chats, func(i, j int) bool {
		if !chats[i].Last.At.Equal(chats[j].Last.At) {
			return chats[i].Last.At.After(chats[j].Last.At)
		}

		return chats[i].ID < chats[j].ID
	})

	return chats, skipped, nil
}

func (s Store) text(id string) (text, path string, err error) {
	id = strings.TrimSuffix(id, ext)
	if !idRe.MatchString(id) { // also keeps an id from pointing outside the folder
		return "", "", fmt.Errorf("chat %q: an id looks like 2026-12-08-orbit-to-web-deploy-staging-deploy", id)
	}

	path = filepath.Join(s.Dir, id+ext)

	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return "", "", fmt.Errorf("%w: %s", ErrNotFound, id)
	}

	if err != nil {
		return "", "", err
	}

	return string(data), path, nil
}

func (s Store) newMessage(from, session, body string) (Message, error) {
	if !nameRe.MatchString(from) {
		return Message{}, fmt.Errorf("from %q: a project id is lower-case letters, digits and dashes", from)
	}

	session = strings.TrimSpace(session)
	if strings.ContainsAny(session, "\r\n") {
		return Message{}, errors.New("the session name must be one line")
	}

	body = strings.TrimSpace(strings.ReplaceAll(body, "\r\n", "\n"))
	if body == "" {
		return Message{}, errors.New("the message is empty")
	}

	now := time.Now
	if s.Now != nil {
		now = s.Now
	}

	return Message{At: now().Truncate(time.Second), From: from, Session: session, Body: body}, nil
}

func header(c Chat) string {
	return fmt.Sprintf("---\nchat: %s\nfrom: %s\nto: %s\ntopic: %s\nopened: %s\n---\n",
		c.ID, c.From, strings.Join(c.To, ", "), c.Topic, c.Opened.Format(time.RFC3339))
}

func block(m Message) string {
	head := "## " + m.At.Format(time.RFC3339) + " | " + m.From
	if m.Session != "" {
		head += " | session " + m.Session
	}

	return "\n" + head + "\n\n" + escape(m.Body) + "\n"
}

// escape keeps a line of a body from being read as the start of a message: it gets a backslash in front.
func escape(body string) string {
	lines := strings.Split(body, "\n")
	for i, line := range lines {
		if headingRe.MatchString(strings.TrimLeft(line, `\`)) {
			lines[i] = `\` + line
		}
	}

	return strings.Join(lines, "\n")
}

func unescape(body string) string {
	lines := strings.Split(body, "\n")
	for i, line := range lines {
		if rest, ok := strings.CutPrefix(line, `\`); ok && headingRe.MatchString(strings.TrimLeft(rest, `\`)) {
			lines[i] = rest
		}
	}

	return strings.Join(lines, "\n")
}

// parse reads a chat file: the header between two "---" lines, then the messages.
func parse(text string) (Chat, []Message, error) {
	text = strings.ReplaceAll(text, "\r\n", "\n") // a message added by hand on Windows

	rest, ok := strings.CutPrefix(text, "---\n")
	if !ok {
		return Chat{}, nil, errors.New("it does not start with a header (---)")
	}

	head, body, ok := strings.Cut(rest, "\n---\n")
	if !ok {
		return Chat{}, nil, errors.New("its header is not closed (---)")
	}

	fields := map[string]string{}

	for _, line := range strings.Split(head, "\n") {
		if key, value, ok := strings.Cut(line, ":"); ok {
			fields[strings.TrimSpace(key)] = strings.TrimSpace(value)
		}
	}

	c := Chat{From: fields["from"], Topic: fields["topic"]}
	for _, project := range strings.Split(fields["to"], ",") {
		if project = strings.TrimSpace(project); project != "" {
			c.To = append(c.To, project)
		}
	}

	if c.From == "" || len(c.To) == 0 {
		return Chat{}, nil, errors.New("its header needs from and to")
	}

	if opened := fields["opened"]; opened != "" {
		at, err := time.Parse(time.RFC3339, opened)
		if err != nil {
			return Chat{}, nil, fmt.Errorf("its header: opened: %w", err)
		}

		c.Opened = at
	}

	var (
		msgs  []Message
		lines []string
	)

	closeMessage := func() {
		if len(msgs) > 0 {
			msgs[len(msgs)-1].Body = unescape(strings.Trim(strings.Join(lines, "\n"), "\n"))
		}

		lines = nil
	}

	for _, line := range strings.Split(body, "\n") {
		if m := headingRe.FindStringSubmatch(line); m != nil {
			if at, err := time.Parse(time.RFC3339, m[1]); err == nil {
				closeMessage()

				msgs = append(msgs, Message{At: at, From: m[2], Session: m[3]})

				continue
			}
		}

		if len(msgs) == 0 && strings.TrimSpace(line) != "" {
			return Chat{}, nil, errors.New("there is text before the first message")
		}

		lines = append(lines, line)
	}

	closeMessage()

	return c, msgs, nil
}

func writeAndClose(f *os.File, text string) error {
	_, err := f.WriteString(text)
	if cerr := f.Close(); err == nil {
		err = cerr
	}

	return err
}
