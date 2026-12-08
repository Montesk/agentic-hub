package parking

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"

	"github.com/Montesk/agentic-hub/internal/chat"
)

// parkingSuite gives every test an empty parking and an empty folder of chats on one clock. The clock stands
// still until a test moves it: with sleep, which is also what a waiting session calls between two looks.
type parkingSuite struct {
	suite.Suite
	now     time.Time
	lot     Lot
	chats   chat.Store
	waiter  Waiter
	sleeps  int
	onSleep func(n int) error // what happens while the session sleeps for the n-th time (from 1)
}

func TestParkingSuite(t *testing.T) {
	suite.Run(t, new(parkingSuite))
}

func (t *parkingSuite) SetupTest()    { t.reset() }
func (t *parkingSuite) SetupSubTest() { t.reset() }

func (t *parkingSuite) reset() {
	dir := t.T().TempDir()
	clock := func() time.Time { return t.now }
	t.now = time.Date(2026, 12, 8, 22, 0, 0, 0, time.FixedZone("", 3*60*60))
	t.lot = Lot{Dir: filepath.Join(dir, "parking"), Now: clock}
	t.chats = chat.Store{Dir: filepath.Join(dir, "chats"), Now: clock}
	t.sleeps, t.onSleep = 0, nil
	t.waiter = Waiter{Lot: t.lot, Chats: t.chats, Every: time.Minute, Sleep: t.sleep}
}

// sleep is the waiter's pause: the clock jumps ahead, and the test may let something happen meanwhile.
func (t *parkingSuite) sleep(_ context.Context, d time.Duration) error {
	t.sleeps++

	t.now = t.now.Add(d)
	if t.onSleep != nil {
		return t.onSleep(t.sleeps)
	}

	return nil
}

func server(session string) Ticket {
	return Ticket{Project: "web-deploy", Session: session, Agent: "claude", Dir: "/work/web-deploy",
		Note: "waiting for deploy requests", IDs: map[string]string{"claude-session": "abc-123"}}
}

// The session most tests park.
const e1 = "web-deploy-e1"

// spot returns the spot of the session e1.
func (t *parkingSuite) spot() Spot {
	spots, err := t.lot.Spots()
	t.Require().NoError(err)

	for _, s := range spots {
		if s.Session == e1 {
			return s
		}
	}

	t.Require().Fail("no spot for " + e1)

	return Spot{}
}

// ask opens a chat from orbit to web-deploy and returns its summary list, as a waiting session would see it.
func (t *parkingSuite) ask(topic string) []chat.Summary {
	_, err := t.chats.Open("orbit", []string{"web-deploy"}, topic, "", "Please deploy.")
	t.Require().NoError(err)

	return t.list()
}

func (t *parkingSuite) list() []chat.Summary {
	chats, _, err := t.chats.List()
	t.Require().NoError(err)

	return chats
}

func (t *parkingSuite) TestParkLeavesATicketTheHubCanFindTheSessionBy() {
	t.Require().NoError(t.lot.Park(server("web-deploy-e1")))

	spots, err := t.lot.Spots()

	t.Require().NoError(err)
	t.Require().Len(spots, 1)
	t.Equal(server("web-deploy-e1"), spots[0].Ticket)
	t.Equal(Parked, spots[0].State)
	t.True(spots[0].Since.Equal(t.now))
	t.FileExists(filepath.Join(t.lot.Dir, "web-deploy", "web-deploy-e1.jsonl"))
}

func (t *parkingSuite) TestParkChecksTheNames() {
	t.Require().ErrorContains(t.lot.Park(Ticket{Project: "Web Deploy", Session: "s"}), `project "Web Deploy"`)
	t.Require().ErrorContains(t.lot.Park(Ticket{Project: "web-deploy", Session: "../other/s"}), "session")
	t.Require().ErrorContains(t.lot.Park(Ticket{Project: "web-deploy", Session: ""}), "session")
	t.NoDirExists(t.lot.Dir, "nothing was written")
}

// A session that was closed or killed cannot say so. Its silence tells.
func (t *parkingSuite) TestAParkedSessionThatGivesNoSignOfLifeIsLost() {
	t.Require().NoError(t.lot.Park(server("web-deploy-e1")))

	t.now = t.now.Add(DefaultStale)
	t.Equal(Parked, t.spot().State, "silent for exactly the limit: still parked")

	t.now = t.now.Add(time.Second)
	t.Equal(Lost, t.spot().State)

	t.Require().NoError(t.lot.Beat("web-deploy", "web-deploy-e1"))
	t.Equal(Parked, t.spot().State, "a sign of life brings it back")
}

func (t *parkingSuite) TestTheJournalIsOnlyAddedTo() {
	path := filepath.Join(t.lot.Dir, "web-deploy", "web-deploy-e1.jsonl")
	t.Require().NoError(t.lot.Park(server("web-deploy-e1")))

	first, err := os.ReadFile(path)
	t.Require().NoError(err)

	t.now = t.now.Add(time.Hour)
	call := Call{Chat: "2026-12-08-orbit-to-web-deploy-staging-deploy", Message: 1, From: "orbit"}
	t.Require().NoError(t.lot.Called("web-deploy", "web-deploy-e1", []Call{call}))
	t.Equal(Called, t.spot().State)
	t.Equal([]Call{call}, t.spot().Calls)
	t.True(t.spot().Since.Equal(t.now))

	t.Require().NoError(t.lot.Leave("web-deploy", "web-deploy-e1", "the session was closed"))
	left := t.spot()
	t.Equal(Left, left.State)
	t.Equal("claude", left.Agent, "the ticket of the last parking stays known")

	all, err := os.ReadFile(path)
	t.Require().NoError(err)
	t.Equal(string(first), string(all[:len(first)]), "the first line is still the first line, unchanged")
	t.Equal(`{"event":"parked","at":"2026-12-08T22:00:00+03:00","ticket":{"project":"web-deploy","session":"web-deploy-e1","agent":"claude","dir":"/work/web-deploy","note":"waiting for deploy requests","ids":{"claude-session":"abc-123"}}}
{"event":"called","at":"2026-12-08T23:00:00+03:00","calls":[{"chat":"2026-12-08-orbit-to-web-deploy-staging-deploy","message":1,"from":"orbit"}]}
{"event":"left","at":"2026-12-08T23:00:00+03:00","reason":"the session was closed"}
`, string(all))
}

func (t *parkingSuite) TestALineThatIsNotAnEventIsPassedOver() {
	t.Require().NoError(t.lot.Park(server("web-deploy-e1")))
	path := filepath.Join(t.lot.Dir, "web-deploy", "web-deploy-e1.jsonl")
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0)
	t.Require().NoError(err)
	_, err = f.WriteString("a note somebody added by hand\n{\"event\":\"moved\"}\n")
	t.Require().NoError(err)
	t.Require().NoError(f.Close())
	t.Require().NoError(t.lot.Beat("web-deploy", "web-deploy-e1"))
	t.Require().NoError(os.WriteFile(filepath.Join(t.lot.Dir, "web-deploy", "empty.jsonl"), nil, 0o600))

	spots, err := t.lot.Spots()

	t.Require().NoError(err)
	t.Require().Len(spots, 1, "a journal without a ticket is no spot")
	t.Equal(Parked, spots[0].State)
}

func (t *parkingSuite) TestSpotsAreSortedByProjectAndSession() {
	t.Require().NoError(t.lot.Park(Ticket{Project: "web-deploy", Session: "b"}))
	t.Require().NoError(t.lot.Park(Ticket{Project: "orbit", Session: "z"}))
	t.Require().NoError(t.lot.Park(Ticket{Project: "web-deploy", Session: "a"}))

	spots, err := t.lot.Spots()

	t.Require().NoError(err)

	var names []string
	for _, s := range spots {
		names = append(names, s.Project+"/"+s.Session)
	}

	t.Equal([]string{"orbit/z", "web-deploy/a", "web-deploy/b"}, names)
}

func (t *parkingSuite) TestAnEmptyParking() {
	spots, err := t.lot.Spots()

	t.Require().NoError(err)
	t.Empty(spots)
}

// Several sessions of one project may wait at once: a message goes to exactly one of them.
func (t *parkingSuite) TestAMessageIsHandedToOneSessionOfTheProjectOnly() {
	chats := t.ask("staging-deploy")

	first, err := t.lot.Claim("web-deploy", "web-deploy-e1", chats)
	t.Require().NoError(err)
	second, err := t.lot.Claim("web-deploy", "web-deploy-e2", chats)
	t.Require().NoError(err)

	t.Equal([]Call{{Chat: "2026-12-08-orbit-to-web-deploy-staging-deploy", Message: 1, From: "orbit"}}, first)
	t.Empty(second, "the other session of the project gets nothing")
	again, err := t.lot.Claim("web-deploy", "web-deploy-e1", chats)
	t.Require().NoError(err)
	t.Empty(again, "and the first one is not handed the same message twice")
}

func (t *parkingSuite) TestClaimHandsOutOnlyWhatWaitsForTheProject() {
	chats := t.ask("staging-deploy")

	t.Run("the writer of the last message is not called by it", func() {
		calls, err := t.lot.Claim("orbit", "orbit-12", chats)
		t.Require().NoError(err)
		t.Empty(calls)
	})
	t.Run("a project outside the chat is not called", func() {
		calls, err := t.lot.Claim("build-farm", "gt-1", chats)
		t.Require().NoError(err)
		t.Empty(calls)
	})
}

func (t *parkingSuite) TestEveryNewMessageIsANewCall() {
	const id = "2026-12-08-orbit-to-web-deploy-staging-deploy"

	calls, err := t.lot.Claim("web-deploy", "web-deploy-e1", t.ask("staging-deploy"))
	t.Require().NoError(err)
	t.Require().Len(calls, 1)

	_, _, err = t.chats.Say(id, "web-deploy", "", "Done.")
	t.Require().NoError(err)
	calls, err = t.lot.Claim("orbit", "orbit-12", t.list())
	t.Require().NoError(err)
	t.Equal([]Call{{Chat: id, Message: 2, From: "web-deploy"}}, calls, "the answer calls the one who asked")

	_, _, err = t.chats.Say(id, "orbit", "", "Thanks. Now production, please.")
	t.Require().NoError(err)
	calls, err = t.lot.Claim("web-deploy", "web-deploy-e2", t.list())
	t.Require().NoError(err)
	t.Equal([]Call{{Chat: id, Message: 3, From: "orbit"}}, calls, "and the next request may go to another session of the project")
}

func (t *parkingSuite) TestWaitEndsAtOnceWhenAMessageAlreadyWaits() {
	t.ask("staging-deploy")

	calls, err := t.waiter.Wait(context.Background(), server("web-deploy-e1"), time.Hour)

	t.Require().NoError(err)
	t.Require().Len(calls, 1)
	t.Equal("orbit", calls[0].From)
	t.Zero(t.sleeps, "it did not sleep")
	t.Equal(Called, t.spot().State)
}

func (t *parkingSuite) TestWaitIsEndedByAMessageThatComesLater() {
	t.onSleep = func(n int) error {
		t.Equal(Parked, t.spot().State, "while it waits, the hub sees it parked and alive")

		if n == 3 {
			t.ask("staging-deploy")
		}

		return nil
	}

	calls, err := t.waiter.Wait(context.Background(), server("web-deploy-e1"), time.Hour)

	t.Require().NoError(err)
	t.Equal([]Call{{Chat: "2026-12-08-orbit-to-web-deploy-staging-deploy", Message: 1, From: "orbit"}}, calls)
	t.Equal(3, t.sleeps)
	called := t.spot()
	t.Equal(Called, called.State)
	t.Equal(calls, called.Calls)
}

func (t *parkingSuite) TestWaitGivesUpWhenNobodyCalls() {
	calls, err := t.waiter.Wait(context.Background(), server("web-deploy-e1"), 25*time.Minute)

	t.Require().NoError(err)
	t.Empty(calls)
	t.Equal(25, t.sleeps, "it looked once a minute for 25 minutes")
	t.Equal(Left, t.spot().State)
}

func (t *parkingSuite) TestWaitLeavesTheParkingWhenItIsInterrupted() {
	t.onSleep = func(n int) error {
		if n == 2 {
			return context.Canceled // the command was stopped (Ctrl-C, SIGTERM)
		}

		return nil
	}

	calls, err := t.waiter.Wait(context.Background(), server("web-deploy-e1"), time.Hour)

	t.Require().ErrorIs(err, context.Canceled)
	t.Empty(calls)
	t.Equal(Left, t.spot().State, "it said that it left, so it is not shown as lost")
}

func (t *parkingSuite) TestWaitDoesNotParkASessionWithABadName() {
	_, err := t.waiter.Wait(context.Background(), Ticket{Project: "web-deploy", Session: "a b"}, time.Hour)

	t.Require().Error(err)
	t.Zero(t.sleeps)
}

// Two sessions of one project wait at the same time; two requests arrive. Each request goes to one session.
func (t *parkingSuite) TestTwoWaitingSessionsOfOneProjectShareTheRequests() {
	t.ask("staging-deploy")
	first, err := t.waiter.Wait(context.Background(), server("web-deploy-e1"), time.Hour)
	t.Require().NoError(err)
	t.Require().Len(first, 1)

	t.onSleep = func(n int) error {
		if n == 1 {
			t.ask("prod-deploy")
		}

		return nil
	}
	second, err := t.waiter.Wait(context.Background(), server("web-deploy-e2"), time.Hour)

	t.Require().NoError(err)
	t.Equal([]Call{{Chat: "2026-12-08-orbit-to-web-deploy-prod-deploy", Message: 1, From: "orbit"}}, second,
		"the second session is not woken by the request the first one took, only by the new one")
}

func (t *parkingSuite) TestTheRealPauseEndsWithTheContext() {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	t.Require().ErrorIs(realSleep(ctx, time.Hour), context.Canceled)
	t.Require().NoError(realSleep(context.Background(), time.Millisecond))
}
