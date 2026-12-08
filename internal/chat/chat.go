// Package chat keeps the conversations of the hub as files. One chat is one markdown file about one topic, open
// in one or more projects. Every session of those projects may add a message at the end of the file, and every
// one of them reads it: a message has a writer and no receiver. A chat file is append-only: nothing in it is
// ever edited or removed.
//
// A session is a party: its project and, after a dot, its own id. A chat does not ask whether two sessions share
// a project. docs/communication.md has the rules for agents.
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

	"github.com/Montesk/agentic-hub/internal/party"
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

	idRe = regexp.MustCompile(`^[a-z0-9][a-z0-9+-]*$`)
	// The first line of a message: "## <time> | <project>.<id>".
	headingRe = regexp.MustCompile(`^## (\S+) \| ([a-z0-9][a-z0-9-]*\.[a-z0-9][a-z0-9-]*)$`)
)

// Store is the folder of the chats. Now is the clock (nil: the real one).
type Store struct {
	Dir string
	Now func() time.Time
}

// Chat is the header of a chat file.
type Chat struct {
	ID       string   // the file name without .md: <day>-<project>[+<project>]-<topic>
	Projects []string // the projects the chat is open in; the first one opened it
	Topic    string
	Opened   time.Time
	Path     string
}

// Message is one entry of a chat.
type Message struct {
	At   time.Time
	By   party.Party // the session that wrote it
	Body string
}

// Summary is a chat with its size and its last message, for a list.
type Summary struct {
	Chat
	Messages int
	Last     Message
}

// News is what a reader has not seen in one chat: the messages First to Last, counted from 1. No message of the
// reader itself is the first or the last of them.
type News struct {
	Chat  string
	First int
	Last  int
}

// In reports whether the chat is open in the project.
func (c Chat) In(project string) bool {
	for _, p := range c.Projects {
		if p == project {
			return true
		}
	}

	return false
}

// Open creates the file of a new chat with its first message. The chat is open in the project of the writer and
// in the projects of with; a project that is named twice counts once. The file is created only if it does not
// exist: a second Open with the same day, projects and topic fails with ErrExists.
func (s Store) Open(by party.Party, with []string, topic, body string) (Chat, error) {
	msg, err := s.newMessage(by, body)
	if err != nil {
		return Chat{}, err
	}

	projects := []string{by.Project}
	seen := map[string]bool{by.Project: true}

	for _, project := range with {
		if !party.IsName(project) {
			return Chat{}, fmt.Errorf("with %q: a project id is lower-case letters, digits and dashes", project)
		}

		if !seen[project] {
			projects = append(projects, project)
			seen[project] = true
		}
	}

	if !party.IsName(topic) || len(topic) > maxTopic {
		return Chat{}, fmt.Errorf("topic %q: a few lower-case words joined by dashes, such as staging-deploy", topic)
	}

	c := Chat{Projects: projects, Topic: topic, Opened: msg.At}
	c.ID = msg.At.Format(dayForm) + "-" + strings.Join(projects, "+") + "-" + topic
	c.Path = filepath.Join(s.Dir, c.ID+ext)

	if err := os.MkdirAll(s.Dir, 0o750); err != nil {
		return Chat{}, err
	}
	// O_EXCL: of two sessions that open the same chat at the same moment, one creates the file and the other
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

// Say adds a message at the end of a chat. A session writes to the chats that are open in its project.
func (s Store) Say(id string, by party.Party, body string) (Chat, Message, error) {
	c, _, err := s.Read(id)
	if err != nil {
		return Chat{}, Message{}, err
	}

	if !c.In(by.Project) {
		return Chat{}, Message{}, fmt.Errorf("the chat %s is not open in %s (it is open in %s): open a new chat",
			c.ID, by.Project, strings.Join(c.Projects, ", "))
	}

	msg, err := s.newMessage(by, body)
	if err != nil {
		return Chat{}, Message{}, err
	}
	// O_APPEND with one write: the system puts the whole message at the end of the file, also when another
	// session writes at the same moment. The file is never opened for rewriting.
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

	c.ID = strings.TrimSuffix(filepath.Base(path), ext) // the file name is the id, whatever the header says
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
	skipped, err = s.each(func(c Chat, msgs []Message) {
		chats = append(chats, Summary{Chat: c, Messages: len(msgs), Last: msgs[len(msgs)-1]})
	})
	if err != nil {
		return nil, nil, err
	}

	sort.SliceStable(chats, func(i, j int) bool {
		if !chats[i].Last.At.Equal(chats[j].Last.At) {
			return chats[i].Last.At.After(chats[j].Last.At)
		}

		return chats[i].ID < chats[j].ID
	})

	return chats, skipped, nil
}

// Unseen returns what a reader has not seen in the chats that are open in its project, in the order of their
// ids. seen holds, by chat id, the number of the last message the reader has seen. Where the reader starts in a
// chat that is not in seen: after its own first message when it wrote there, since what stood before that it had
// read; and else at the first message written at or after since, so that an old chat calls nobody. A message of
// the reader itself is never news to it.
func (s Store) Unseen(reader party.Party, seen map[string]int, since time.Time) ([]News, error) {
	var news []News

	_, err := s.each(func(c Chat, msgs []Message) {
		if !c.In(reader.Project) {
			return
		}

		start, known := seen[c.ID]
		if !known {
			start = firstBy(msgs, reader)
		}

		fresh := !known && start == 0 // the reader was never in this chat: only what is fresh counts
		n := News{Chat: c.ID}

		for i, m := range msgs {
			number := i + 1
			if number <= start || m.By == reader || (fresh && m.At.Before(since)) {
				continue
			}

			if n.First == 0 {
				n.First = number
			}

			n.Last = number
		}

		if n.First > 0 {
			news = append(news, n)
		}
	})

	return news, err
}

// each calls visit for every readable chat of the folder that has a message, in the order of the file names,
// and returns the names of the markdown files that are not readable chats.
func (s Store) each(visit func(c Chat, msgs []Message)) (skipped []string, err error) {
	entries, err := os.ReadDir(s.Dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}

	if err != nil {
		return nil, err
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

		visit(c, msgs)
	}

	return skipped, nil
}

func (s Store) text(id string) (text, path string, err error) {
	id = strings.TrimSuffix(id, ext)
	if !idRe.MatchString(id) { // also keeps an id from pointing outside the folder
		return "", "", fmt.Errorf("chat %q: an id looks like 2026-12-08-orbit+web-deploy-staging-deploy", id)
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

func (s Store) newMessage(by party.Party, body string) (Message, error) {
	if err := by.Check(); err != nil {
		return Message{}, fmt.Errorf("the writer: %w", err)
	}

	body = strings.TrimSpace(strings.ReplaceAll(body, "\r\n", "\n"))
	if body == "" {
		return Message{}, errors.New("the message is empty")
	}

	now := time.Now
	if s.Now != nil {
		now = s.Now
	}

	return Message{At: now().Truncate(time.Second), By: by, Body: body}, nil
}

// firstBy returns the number, from 1, of the first message the party wrote; 0 when it wrote none.
func firstBy(msgs []Message, by party.Party) int {
	for i, m := range msgs {
		if m.By == by {
			return i + 1
		}
	}

	return 0
}

func header(c Chat) string {
	return fmt.Sprintf("---\nchat: %s\nprojects: %s\ntopic: %s\nopened: %s\n---\n",
		c.ID, strings.Join(c.Projects, ", "), c.Topic, c.Opened.Format(time.RFC3339))
}

func block(m Message) string {
	return "\n## " + m.At.Format(time.RFC3339) + " | " + m.By.String() + "\n\n" + escape(m.Body) + "\n"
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

// heading reads the first line of a message: when it was written and by whom.
func heading(line string) (Message, bool) {
	m := headingRe.FindStringSubmatch(line)
	if m == nil {
		return Message{}, false
	}

	at, err := time.Parse(time.RFC3339, m[1])
	if err != nil {
		return Message{}, false
	}

	by, err := party.Parse(m[2])
	if err != nil {
		return Message{}, false
	}

	return Message{At: at, By: by}, true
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

	c := Chat{Topic: fields["topic"]}
	for _, project := range strings.Split(fields["projects"], ",") {
		if project = strings.TrimSpace(project); project != "" {
			c.Projects = append(c.Projects, project)
		}
	}

	if len(c.Projects) == 0 {
		return Chat{}, nil, errors.New("its header names no projects")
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
		if msg, ok := heading(line); ok {
			closeMessage()

			msgs = append(msgs, msg)

			continue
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
