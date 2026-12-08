package chat

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"
)

const deployChat = "2026-12-08-orbit-to-web-deploy-staging-deploy"

// chatSuite gives every test an empty folder of chats and a clock that stands still until a test moves it.
type chatSuite struct {
	suite.Suite
	store Store
	now   time.Time
}

func TestChatSuite(t *testing.T) {
	suite.Run(t, new(chatSuite))
}

func (t *chatSuite) SetupTest()    { t.reset() }
func (t *chatSuite) SetupSubTest() { t.reset() }

func (t *chatSuite) reset() {
	t.now = time.Date(2026, 12, 8, 21, 40, 12, 0, time.FixedZone("", 3*60*60))
	t.store = Store{Dir: filepath.Join(t.T().TempDir(), "chats"), Now: func() time.Time { return t.now }}
}

// open starts the chat most tests work with: orbit asks web-deploy for a staging deploy.
func (t *chatSuite) open() Chat {
	c, err := t.store.Open("orbit", []string{"web-deploy"}, "staging-deploy", "orbit-12", "Please deploy 0.9.3 to staging.")
	t.Require().NoError(err)

	return c
}

func (t *chatSuite) file(c Chat) string {
	data, err := os.ReadFile(c.Path)
	t.Require().NoError(err)

	return string(data)
}

func (t *chatSuite) TestOpenCreatesTheFileWithItsHeaderAndTheFirstMessage() {
	c := t.open()

	t.Equal(deployChat, c.ID)
	t.Equal(filepath.Join(t.store.Dir, deployChat+".md"), c.Path)
	t.Equal(`---
chat: 2026-12-08-orbit-to-web-deploy-staging-deploy
from: orbit
to: web-deploy
topic: staging-deploy
opened: 2026-12-08T21:40:12+03:00
---

## 2026-12-08T21:40:12+03:00 | orbit | session orbit-12

Please deploy 0.9.3 to staging.
`, t.file(c))
}

func (t *chatSuite) TestOpenWritesToSeveralProjects() {
	c, err := t.store.Open("orbit", []string{"web-deploy", "build-farm"}, "new-port", "", "The game moves to another port.")

	t.Require().NoError(err)
	t.Equal("2026-12-08-orbit-to-web-deploy+build-farm-new-port", c.ID)
	t.Contains(t.file(c), "\nto: web-deploy, build-farm\n")
	t.Contains(t.file(c), "\n## 2026-12-08T21:40:12+03:00 | orbit\n", "without a session the heading ends at the project")

	read, _, err := t.store.Read(c.ID)
	t.Require().NoError(err)
	t.Equal([]string{"orbit", "web-deploy", "build-farm"}, read.Participants())
	t.True(read.Has("build-farm"))
	t.False(read.Has("docs-site"))
}

func (t *chatSuite) TestOpenTheSameChatTwiceFailsAndLeavesTheFileAlone() {
	c := t.open()
	before := t.file(c)

	_, err := t.store.Open("orbit", []string{"web-deploy"}, "staging-deploy", "orbit-13", "Again, from another session.")

	t.Require().ErrorIs(err, ErrExists)
	t.Equal(before, t.file(c))
}

func (t *chatSuite) TestOpenChecksWhatItIsGiven() {
	cases := []struct {
		name  string
		from  string
		to    []string
		topic string
		body  string
		want  string
	}{
		{"nobody to write to", "orbit", nil, "deploy", "text", "name at least one project"},
		{"the sender among the recipients", "orbit", []string{"orbit"}, "deploy", "text", "it is the sender"},
		{"a recipient named twice", "orbit", []string{"a", "a"}, "deploy", "text", "named twice"},
		{"a recipient that is not an id", "orbit", []string{"Web Deploy"}, "deploy", "text", `to "Web Deploy"`},
		{"a sender that is not an id", "Orbit", []string{"a"}, "deploy", "text", `from "Orbit"`},
		{"a topic with spaces", "orbit", []string{"a"}, "staging deploy", "text", "lower-case words joined by dashes"},
		{"a topic that is too long", "orbit", []string{"a"}, strings.Repeat("a", 61), "text", "topic"},
		{"an empty message", "orbit", []string{"a"}, "deploy", " \n ", "the message is empty"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func() {
			_, err := t.store.Open(tc.from, tc.to, tc.topic, "", tc.body)

			t.Require().Error(err)
			t.Contains(err.Error(), tc.want)
			chats, _, err := t.store.List()
			t.Require().NoError(err)
			t.Empty(chats, "nothing was created")
		})
	}
}

// A chat file is append-only: Say may only add bytes after the ones that are there.
func (t *chatSuite) TestSayOnlyAddsAtTheEndOfTheFile() {
	c := t.open()
	before := t.file(c)
	t.now = t.now.Add(25 * time.Minute)

	_, msg, err := t.store.Say(deployChat, "web-deploy", "web-deploy-e1", "Done: staging runs 0.9.3.")

	t.Require().NoError(err)
	t.Equal("web-deploy", msg.From)
	after := t.file(c)
	t.True(strings.HasPrefix(after, before), "everything that was in the file is still there, unchanged")
	t.Equal("\n## 2026-12-08T22:05:12+03:00 | web-deploy | session web-deploy-e1\n\nDone: staging runs 0.9.3.\n",
		strings.TrimPrefix(after, before))
}

func (t *chatSuite) TestSayIsForTheProjectsOfTheChatOnly() {
	c := t.open()
	before := t.file(c)

	_, _, err := t.store.Say(deployChat, "build-farm", "", "May I join?")

	t.Require().Error(err)
	t.Contains(err.Error(), "build-farm is not in the chat")
	t.Contains(err.Error(), "orbit, web-deploy")
	t.Equal(before, t.file(c))
}

func (t *chatSuite) TestSayRefusesWhatCannotBeAMessage() {
	c := t.open()
	before := t.file(c)

	_, _, err := t.store.Say(deployChat, "web-deploy", "", "   ")
	t.Require().Error(err)
	t.Contains(err.Error(), "the message is empty")

	_, _, err = t.store.Say(deployChat, "web-deploy", "two\nlines", "text")
	t.Require().Error(err)
	t.Contains(err.Error(), "one line")

	t.Equal(before, t.file(c))
}

func (t *chatSuite) TestAChatThatDoesNotExist() {
	_, _, err := t.store.Say("2026-12-08-a-to-b-nothing", "a", "", "text")
	t.Require().ErrorIs(err, ErrNotFound)

	_, _, err = t.store.Read("2026-12-08-a-to-b-nothing")
	t.Require().ErrorIs(err, ErrNotFound)
}

func (t *chatSuite) TestAnIDCannotPointOutsideTheFolder() {
	t.open()

	for _, id := range []string{"../secrets", `..\secrets`, "sub/chat", "/etc/passwd", "C:chat", ""} {
		_, _, err := t.store.Read(id)
		t.Require().Error(err, id)
		t.NotErrorIs(err, ErrNotFound, "%q is refused before the disk is touched", id)
	}
}

func (t *chatSuite) TestReadReturnsTheHeaderAndEveryMessage() {
	t.open()
	t.now = t.now.Add(time.Hour)
	_, _, err := t.store.Say(deployChat, "web-deploy", "", "Two things:\n\n1. the port\n2. the certificate\r\n")
	t.Require().NoError(err)

	c, msgs, err := t.store.Read(deployChat + ".md") // the file name works as the id too

	t.Require().NoError(err)
	t.Equal(deployChat, c.ID)
	t.Equal("orbit", c.From)
	t.Equal([]string{"web-deploy"}, c.To)
	t.Equal("staging-deploy", c.Topic)
	t.True(c.Opened.Equal(t.now.Add(-time.Hour)))
	t.Require().Len(msgs, 2)
	t.Equal(Message{At: msgs[0].At, From: "orbit", Session: "orbit-12", Body: "Please deploy 0.9.3 to staging."}, msgs[0])
	t.True(msgs[0].At.Equal(t.now.Add(-time.Hour)))
	t.Equal("web-deploy", msgs[1].From)
	t.Empty(msgs[1].Session)
	t.Equal("Two things:\n\n1. the port\n2. the certificate", msgs[1].Body, "blank lines inside stay, Windows line ends go")
	t.True(msgs[1].At.Equal(t.now))
}

// A body may quote a chat. Its lines that look like the start of a message must not become messages.
func (t *chatSuite) TestALineOfABodyThatLooksLikeAMessageStartStaysInTheBody() {
	quoted := "You wrote:\n## 2026-12-08T21:40:12+03:00 | orbit | session orbit-12\nand a line with a backslash:\n\\## 2026-12-08T21:40:12+03:00 | orbit"

	t.open()

	_, _, err := t.store.Say(deployChat, "web-deploy", "", quoted)
	t.Require().NoError(err)

	_, msgs, err := t.store.Read(deployChat)
	t.Require().NoError(err)
	t.Require().Len(msgs, 2, "the quoted headings did not start messages")
	t.Equal(quoted, msgs[1].Body, "and the body comes back as it was written")
}

// An agent without the tool may add a message by hand, on Windows with its line ends.
func (t *chatSuite) TestReadTakesAMessageAddedByHand() {
	c := t.open()
	f, err := os.OpenFile(c.Path, os.O_WRONLY|os.O_APPEND, 0)
	t.Require().NoError(err)
	_, err = f.WriteString("\r\n## 2026-12-08T22:00:00+03:00 | web-deploy\r\n\r\nOn it.\r\n")
	t.Require().NoError(err)
	t.Require().NoError(f.Close())

	_, msgs, err := t.store.Read(deployChat)

	t.Require().NoError(err)
	t.Require().Len(msgs, 2)
	t.Equal("web-deploy", msgs[1].From)
	t.Equal("On it.", msgs[1].Body)
}

func (t *chatSuite) TestReadSaysWhatIsWrongWithAFile() {
	cases := []struct{ name, text, want string }{
		{"no header", "hello\n", "does not start with a header"},
		{"a header that never ends", "---\nfrom: a\nto: b\n", "header is not closed"},
		{"a header without the projects", "---\ntopic: x\n---\n", "needs from and to"},
		{"a date that is not one", "---\nfrom: a\nto: b\nopened: yesterday\n---\n", "opened"},
		{"text before the first message", "---\nfrom: a\nto: b\n---\nhello\n", "text before the first message"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func() {
			t.Require().NoError(os.MkdirAll(t.store.Dir, 0o750))
			t.Require().NoError(os.WriteFile(filepath.Join(t.store.Dir, "broken.md"), []byte(tc.text), 0o600))

			_, _, err := t.store.Read("broken")

			t.Require().Error(err)
			t.Contains(err.Error(), "broken.md")
			t.Contains(err.Error(), tc.want)
		})
	}
}

func (t *chatSuite) TestListPutsTheNewestMessageFirstAndPassesOverOtherFiles() {
	t.open() // 21:40, one message
	t.now = t.now.Add(time.Hour)
	_, err := t.store.Open("build-farm", []string{"web-deploy"}, "new-server", "", "A server in another region?") // 22:40
	t.Require().NoError(err)
	t.now = t.now.Add(time.Hour)
	_, _, err = t.store.Say(deployChat, "web-deploy", "", "Done.") // 23:40: the older chat has the newest message
	t.Require().NoError(err)
	t.Require().NoError(os.WriteFile(filepath.Join(t.store.Dir, "notes.md"), []byte("not a chat"), 0o600))
	t.Require().NoError(os.WriteFile(filepath.Join(t.store.Dir, "todo.txt"), []byte("not markdown"), 0o600))
	t.Require().NoError(os.Mkdir(filepath.Join(t.store.Dir, "old.md"), 0o750))

	chats, skipped, err := t.store.List()

	t.Require().NoError(err)
	t.Require().Len(chats, 2)
	t.Equal(deployChat, chats[0].ID)
	t.Equal(2, chats[0].Messages)
	t.Equal("web-deploy", chats[0].Last.From)
	t.Equal("Done.", chats[0].Last.Body)
	t.Equal("2026-12-08-build-farm-to-web-deploy-new-server", chats[1].ID)
	t.Equal(1, chats[1].Messages)
	t.Equal([]string{"notes.md"}, skipped, "a markdown file that is not a chat is named; other files and folders are not looked at")
}

func (t *chatSuite) TestTheListOfAFolderThatIsNotThereIsEmpty() {
	chats, skipped, err := t.store.List()

	t.Require().NoError(err)
	t.Empty(chats)
	t.Empty(skipped)
}

func (t *chatSuite) TestTextReturnsTheFileAsItIs() {
	c := t.open()

	text, err := t.store.Text(deployChat)

	t.Require().NoError(err)
	t.Equal(t.file(c), text)
}
