package chat

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"

	"github.com/Montesk/agentic-hub/internal/party"
)

const deployChat = "2026-12-08-orbit+web-deploy-staging-deploy"

// The sessions of the tests: two of orbit, one of web-deploy, one of a project that is in no chat.
var (
	orbitA = party.Party{Project: "orbit", ID: "a"}
	orbitB = party.Party{Project: "orbit", ID: "b"}
	server = party.Party{Project: "web-deploy", ID: "e1"}
	runner = party.Party{Project: "build-farm", ID: "t1"}
)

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

// open starts the chat most tests work with: a session of orbit asks for a staging deploy, in a chat that is
// also open in web-deploy.
func (t *chatSuite) open() Chat {
	c, err := t.store.Open(orbitA, []string{"web-deploy"}, "staging-deploy", "Please deploy 0.9.3 to staging.")
	t.Require().NoError(err)

	return c
}

// say adds a message a minute after the last one.
func (t *chatSuite) say(id string, by party.Party, body string) {
	t.now = t.now.Add(time.Minute)
	_, _, err := t.store.Say(id, by, body)
	t.Require().NoError(err)
}

func (t *chatSuite) unseen(reader party.Party, seen map[string]int) []News {
	news, err := t.store.Unseen(reader, seen, t.now.Add(-24*time.Hour))
	t.Require().NoError(err)

	return news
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
chat: 2026-12-08-orbit+web-deploy-staging-deploy
projects: orbit, web-deploy
topic: staging-deploy
opened: 2026-12-08T21:40:12+03:00
---

## 2026-12-08T21:40:12+03:00 | orbit.a

Please deploy 0.9.3 to staging.
`, t.file(c))
}

// A chat inside one project is a chat like any other: its list of projects has one entry.
func (t *chatSuite) TestAChatOpenInTheProjectOfTheWriterOnly() {
	c, err := t.store.Open(orbitA, nil, "parking-review", "Please review the parking.")

	t.Require().NoError(err)
	t.Equal("2026-12-08-orbit-parking-review", c.ID)
	t.Equal([]string{"orbit"}, c.Projects)
	t.Contains(t.file(c), "\nprojects: orbit\n")

	_, msg, err := t.store.Say(c.ID, orbitB, "Reviewed: two remarks.")

	t.Require().NoError(err)
	t.Equal(orbitB, msg.By)
}

func (t *chatSuite) TestOpenInSeveralProjects() {
	c, err := t.store.Open(orbitA, []string{"web-deploy", "build-farm"}, "new-port", "The game moves to another port.")

	t.Require().NoError(err)
	t.Equal("2026-12-08-orbit+web-deploy+build-farm-new-port", c.ID)
	t.Contains(t.file(c), "\nprojects: orbit, web-deploy, build-farm\n")

	read, _, err := t.store.Read(c.ID)
	t.Require().NoError(err)
	t.Equal([]string{"orbit", "web-deploy", "build-farm"}, read.Projects)
	t.True(read.In("build-farm"))
	t.False(read.In("docs-site"))
}

// A writer does not have to know whether a project it names is its own.
func (t *chatSuite) TestAProjectNamedTwiceCountsOnce() {
	c, err := t.store.Open(orbitA, []string{"orbit", "web-deploy", "web-deploy"}, "new-port", "The game moves.")

	t.Require().NoError(err)
	t.Equal([]string{"orbit", "web-deploy"}, c.Projects)
	t.Equal("2026-12-08-orbit+web-deploy-new-port", c.ID)
}

func (t *chatSuite) TestOpenTheSameChatTwiceFailsAndLeavesTheFileAlone() {
	c := t.open()
	before := t.file(c)

	_, err := t.store.Open(orbitB, []string{"web-deploy"}, "staging-deploy", "Again, from another session.")

	t.Require().ErrorIs(err, ErrExists)
	t.Equal(before, t.file(c))
}

func (t *chatSuite) TestOpenChecksWhatItIsGiven() {
	cases := []struct {
		name  string
		by    party.Party
		with  []string
		topic string
		body  string
		want  string
	}{
		{"a project that is not an id", orbitA, []string{"Web Deploy"}, "deploy", "text", `with "Web Deploy"`},
		{"a writer without an id", party.Party{Project: "orbit"}, nil, "deploy", "text", `the writer: id ""`},
		{"a writer whose project is not an id", party.Party{Project: "Orbit", ID: "a"}, nil, "deploy", "text", `project "Orbit"`},
		{"a topic with spaces", orbitA, nil, "staging deploy", "text", "lower-case words joined by dashes"},
		{"a topic that is too long", orbitA, nil, strings.Repeat("a", 61), "text", "topic"},
		{"an empty message", orbitA, nil, "deploy", " \n ", "the message is empty"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func() {
			_, err := t.store.Open(tc.by, tc.with, tc.topic, tc.body)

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

	_, msg, err := t.store.Say(deployChat, server, "Done: staging runs 0.9.3.")

	t.Require().NoError(err)
	t.Equal(server, msg.By)
	after := t.file(c)
	t.True(strings.HasPrefix(after, before), "everything that was in the file is still there, unchanged")
	t.Equal("\n## 2026-12-08T22:05:12+03:00 | web-deploy.e1\n\nDone: staging runs 0.9.3.\n", strings.TrimPrefix(after, before))
}

func (t *chatSuite) TestSayIsForTheSessionsOfTheProjectsTheChatIsOpenIn() {
	c := t.open()
	before := t.file(c)

	_, _, err := t.store.Say(deployChat, runner, "May I join?")

	t.Require().Error(err)
	t.Contains(err.Error(), "is not open in build-farm")
	t.Contains(err.Error(), "orbit, web-deploy")
	t.Equal(before, t.file(c))
}

func (t *chatSuite) TestSayRefusesWhatCannotBeAMessage() {
	c := t.open()
	before := t.file(c)

	_, _, err := t.store.Say(deployChat, server, "   ")
	t.Require().Error(err)
	t.Contains(err.Error(), "the message is empty")

	_, _, err = t.store.Say(deployChat, party.Party{Project: "web-deploy", ID: "two\nlines"}, "text")
	t.Require().Error(err)
	t.Contains(err.Error(), "the writer")

	t.Equal(before, t.file(c))
}

func (t *chatSuite) TestAChatThatDoesNotExist() {
	_, _, err := t.store.Say("2026-12-08-a+b-nothing", orbitA, "text")
	t.Require().ErrorIs(err, ErrNotFound)

	_, _, err = t.store.Read("2026-12-08-a+b-nothing")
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
	_, _, err := t.store.Say(deployChat, server, "Two things:\n\n1. the port\n2. the certificate\r\n")
	t.Require().NoError(err)

	c, msgs, err := t.store.Read(deployChat + ".md") // the file name works as the id too

	t.Require().NoError(err)
	t.Equal(deployChat, c.ID)
	t.Equal([]string{"orbit", "web-deploy"}, c.Projects)
	t.Equal("staging-deploy", c.Topic)
	t.True(c.Opened.Equal(t.now.Add(-time.Hour)))
	t.Require().Len(msgs, 2)
	t.Equal(Message{At: msgs[0].At, By: orbitA, Body: "Please deploy 0.9.3 to staging."}, msgs[0])
	t.True(msgs[0].At.Equal(t.now.Add(-time.Hour)))
	t.Equal(server, msgs[1].By)
	t.Equal("Two things:\n\n1. the port\n2. the certificate", msgs[1].Body, "blank lines inside stay, Windows line ends go")
	t.True(msgs[1].At.Equal(t.now))
}

// A body may quote a chat. Its lines that look like the start of a message must not become messages.
func (t *chatSuite) TestALineOfABodyThatLooksLikeAMessageStartStaysInTheBody() {
	quoted := "You wrote:\n## 2026-12-08T21:40:12+03:00 | orbit.a\nand a line with a backslash:\n\\## 2026-12-08T21:40:12+03:00 | orbit.a"

	t.open()

	_, _, err := t.store.Say(deployChat, server, quoted)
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
	_, err = f.WriteString("\r\n## 2026-12-08T22:00:00+03:00 | web-deploy.by-hand\r\n\r\nOn it.\r\n")
	t.Require().NoError(err)
	t.Require().NoError(f.Close())

	_, msgs, err := t.store.Read(deployChat)

	t.Require().NoError(err)
	t.Require().Len(msgs, 2)
	t.Equal(party.Party{Project: "web-deploy", ID: "by-hand"}, msgs[1].By)
	t.Equal("On it.", msgs[1].Body)
}

// A line that names a project without the id of a session starts no message: a writer is always a session.
func (t *chatSuite) TestAHeadingWithoutASessionIsText() {
	c := t.open()
	f, err := os.OpenFile(c.Path, os.O_WRONLY|os.O_APPEND, 0)
	t.Require().NoError(err)
	_, err = f.WriteString("\n## 2026-12-08T22:00:00+03:00 | web-deploy\n\nOn it.\n")
	t.Require().NoError(err)
	t.Require().NoError(f.Close())

	_, msgs, err := t.store.Read(deployChat)

	t.Require().NoError(err)
	t.Require().Len(msgs, 1)
	t.Contains(msgs[0].Body, "## 2026-12-08T22:00:00+03:00 | web-deploy\n\nOn it.")
}

func (t *chatSuite) TestReadSaysWhatIsWrongWithAFile() {
	cases := []struct{ name, text, want string }{
		{"no header", "hello\n", "does not start with a header"},
		{"a header that never ends", "---\nprojects: a, b\n", "header is not closed"},
		{"a header without the projects", "---\ntopic: x\n---\n", "names no projects"},
		{"a date that is not one", "---\nprojects: a, b\nopened: yesterday\n---\n", "opened"},
		{"text before the first message", "---\nprojects: a, b\n---\nhello\n", "text before the first message"},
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
	_, err := t.store.Open(runner, []string{"web-deploy"}, "new-server", "A server in another region?") // 22:40
	t.Require().NoError(err)
	t.now = t.now.Add(time.Hour)
	_, _, err = t.store.Say(deployChat, server, "Done.") // 23:40: the older chat has the newest message
	t.Require().NoError(err)
	t.Require().NoError(os.WriteFile(filepath.Join(t.store.Dir, "notes.md"), []byte("not a chat"), 0o600))
	t.Require().NoError(os.WriteFile(filepath.Join(t.store.Dir, "todo.txt"), []byte("not markdown"), 0o600))
	t.Require().NoError(os.Mkdir(filepath.Join(t.store.Dir, "old.md"), 0o750))

	chats, skipped, err := t.store.List()

	t.Require().NoError(err)
	t.Require().Len(chats, 2)
	t.Equal(deployChat, chats[0].ID)
	t.Equal(2, chats[0].Messages)
	t.Equal(server, chats[0].Last.By)
	t.Equal("Done.", chats[0].Last.Body)
	t.Equal("2026-12-08-build-farm+web-deploy-new-server", chats[1].ID)
	t.Equal(1, chats[1].Messages)
	t.Equal([]string{"notes.md"}, skipped, "a markdown file that is not a chat is named; other files and folders are not looked at")
}

func (t *chatSuite) TestTheListOfAFolderThatIsNotThereIsEmpty() {
	chats, skipped, err := t.store.List()

	t.Require().NoError(err)
	t.Empty(chats)
	t.Empty(skipped)

	news, err := t.store.Unseen(server, nil, t.now)

	t.Require().NoError(err)
	t.Empty(news)
}

func (t *chatSuite) TestTextReturnsTheFileAsItIs() {
	c := t.open()

	text, err := t.store.Text(deployChat)

	t.Require().NoError(err)
	t.Equal(t.file(c), text)
}

// --- what a reader has not seen

// A message has no receiver: every session of the projects the chat is open in reads it, except its writer.
func (t *chatSuite) TestAMessageIsNewsToEverySessionOfTheChatButItsWriter() {
	t.open()

	want := []News{{Chat: deployChat, First: 1, Last: 1}}

	t.Equal(want, t.unseen(server, nil), "a session of the other project")
	t.Equal(want, t.unseen(party.Party{Project: "web-deploy", ID: "e2"}, nil), "and another one of it, as well")
	t.Equal(want, t.unseen(orbitB, nil), "another session of the writer's project")
	t.Empty(t.unseen(orbitA, nil), "not the writer")
	t.Empty(t.unseen(runner, nil), "not a session of a project the chat is not open in")
}

// Two sessions of one project talk in a chat that is open in that project alone.
func (t *chatSuite) TestTwoSessionsOfOneProjectReadEachOther() {
	c, err := t.store.Open(orbitA, nil, "parking-review", "Please review the parking.")
	t.Require().NoError(err)

	t.Equal([]News{{Chat: c.ID, First: 1, Last: 1}}, t.unseen(orbitB, nil))
	t.Empty(t.unseen(orbitA, nil))
	t.Empty(t.unseen(server, nil), "another project does not read it")

	t.say(c.ID, orbitB, "Reviewed: two remarks.")

	t.Equal([]News{{Chat: c.ID, First: 2, Last: 2}}, t.unseen(orbitA, nil), "the answer is news to the one who asked")
	t.Empty(t.unseen(orbitB, map[string]int{c.ID: 1}))
}

func (t *chatSuite) TestWhatAReaderHasSeenIsNoNewsAgain() {
	t.open()
	t.say(deployChat, server, "On it.")
	t.say(deployChat, orbitA, "Thanks.")
	t.say(deployChat, orbitB, "And the certificate?")

	silent := party.Party{Project: "web-deploy", ID: "silent"}

	t.Equal([]News{{Chat: deployChat, First: 1, Last: 4}}, t.unseen(silent, nil), "a reader that saw nothing and wrote nothing")
	t.Equal([]News{{Chat: deployChat, First: 3, Last: 4}}, t.unseen(server, map[string]int{deployChat: 1}),
		"its own message 2 is no news to it")
	t.Equal([]News{{Chat: deployChat, First: 4, Last: 4}}, t.unseen(server, map[string]int{deployChat: 3}))
	t.Empty(t.unseen(server, map[string]int{deployChat: 4}))
	t.Equal([]News{{Chat: deployChat, First: 2, Last: 3}}, t.unseen(orbitB, map[string]int{deployChat: 1}),
		"the news ends before its own message 4")
	t.Empty(t.unseen(orbitB, nil), "and without a place of its own it starts after that message")
}

// A session that wrote in a chat had read what stood before its first message.
func (t *chatSuite) TestAReaderStartsAfterItsOwnFirstMessage() {
	t.open()
	t.say(deployChat, orbitB, "And the certificate, please.")
	t.say(deployChat, server, "On it.")
	t.say(deployChat, orbitB, "Thanks.")
	t.say(deployChat, server, "Done.")

	t.Equal([]News{{Chat: deployChat, First: 4, Last: 4}}, t.unseen(server, nil), "after its message 3; its message 5 is its own")
	t.Equal([]News{{Chat: deployChat, First: 3, Last: 5}}, t.unseen(orbitB, nil), "after its message 2")
}

// An old chat calls nobody: a reader that was never in a chat gets only what is fresh.
func (t *chatSuite) TestAReaderThatWasNeverInAChatGetsOnlyWhatIsFresh() {
	t.open()
	t.now = t.now.Add(48 * time.Hour)

	t.Empty(t.unseen(server, nil), "the request is two days old")

	t.say(deployChat, orbitA, "Is anybody there?")

	t.Equal([]News{{Chat: deployChat, First: 2, Last: 2}}, t.unseen(server, nil), "only the fresh message")
	t.Equal([]News{{Chat: deployChat, First: 1, Last: 2}}, t.unseen(server, map[string]int{deployChat: 0}),
		"a reader that is in the chat already gets all it has not seen, however old")
}

// The answer to an old question still reaches the session that asked.
func (t *chatSuite) TestAnOldAnswerIsNewsToTheOneWhoAsked() {
	t.open()
	t.say(deployChat, server, "Done.")
	t.now = t.now.Add(48 * time.Hour)

	t.Equal([]News{{Chat: deployChat, First: 2, Last: 2}}, t.unseen(orbitA, nil))
}

func (t *chatSuite) TestNewsOfSeveralChatsComeInTheOrderOfTheirIDs() {
	t.open()
	_, err := t.store.Open(orbitA, []string{"web-deploy"}, "prod-deploy", "And production.")
	t.Require().NoError(err)
	_, err = t.store.Open(orbitA, nil, "parking-review", "Only for orbit.")
	t.Require().NoError(err)
	t.Require().NoError(os.WriteFile(filepath.Join(t.store.Dir, "notes.md"), []byte("not a chat"), 0o600))

	t.Equal([]News{
		{Chat: "2026-12-08-orbit+web-deploy-prod-deploy", First: 1, Last: 1},
		{Chat: deployChat, First: 1, Last: 1},
	}, t.unseen(server, nil))
}
