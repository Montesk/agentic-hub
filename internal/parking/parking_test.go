package parking

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"

	"github.com/Montesk/agentic-hub/internal/party"
)

// The topics of the tests. To the parking a topic is a name and nothing more.
const (
	deploy = "staging-deploy"
	review = "parking-review"
)

// The sessions of the tests: two of one project and one of another. The parking treats them alike.
var (
	e1    = party.Party{Project: "web-deploy", ID: "e1"}
	e2    = party.Party{Project: "web-deploy", ID: "e2"}
	orbit = party.Party{Project: "orbit", ID: "p1"}
)

// asked is one question of the parking to its source.
type asked struct {
	reader party.Party
	seen   map[string]int
	since  time.Time
}

// board is the source of the tests: topics, each with the number of its last message. What lies after the place
// a reader has seen is news to it, whoever the reader is.
type board struct {
	last   map[string]int
	asked  []asked
	err    error
	onScan func()
}

func (b *board) Unseen(reader party.Party, seen map[string]int, since time.Time) ([]News, error) {
	if b.onScan != nil {
		b.onScan()
	}

	copied := map[string]int{}
	for topic, n := range seen {
		copied[topic] = n
	}

	b.asked = append(b.asked, asked{reader: reader, seen: copied, since: since})

	if b.err != nil {
		return nil, b.err
	}

	var news []News

	for topic, last := range b.last {
		if last > seen[topic] {
			news = append(news, News{Topic: topic, First: seen[topic] + 1, Last: last})
		}
	}

	sort.Slice(news, func(i, j int) bool { return news[i].Topic < news[j].Topic })

	return news, nil
}

// parkingSuite gives every test an empty parking and an empty board on one clock. The clock stands still until
// a test moves it: with sleep, which is also what a waiting session calls between two looks.
type parkingSuite struct {
	suite.Suite
	now     time.Time
	lot     Lot
	board   *board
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
	t.now = time.Date(2026, 12, 8, 22, 0, 0, 0, time.FixedZone("", 3*60*60))
	t.lot = Lot{Dir: filepath.Join(t.T().TempDir(), "parking"), Now: func() time.Time { return t.now }}
	t.board = &board{last: map[string]int{}}
	t.sleeps, t.onSleep = 0, nil
	t.waiter = Waiter{Lot: t.lot, Source: t.board, Every: time.Minute, Sleep: t.sleep}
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

func ticket(p party.Party) Ticket {
	return Ticket{Party: p, Session: "Release engineer", Agent: "claude", Dir: "/work/web-deploy",
		Note: "waiting for deploy requests", Refs: map[string]string{"claude-session": "abc-123"}}
}

// outcome parks the session for up to an hour and returns how the wait ended.
func (t *parkingSuite) outcome(p party.Party) Outcome {
	out, err := t.waiter.Wait(context.Background(), ticket(p), time.Hour)
	t.Require().NoError(err)

	return out
}

// wait parks a session that nobody asks to stop, and returns the news it was handed.
func (t *parkingSuite) wait(p party.Party) []News {
	out := t.outcome(p)
	t.False(out.Unparked)

	return out.News
}

// journal returns the lines of the session's journal, without the time of each.
func (t *parkingSuite) journal(p party.Party) []string {
	events, err := readEvents(filepath.Join(t.lot.Dir, p.Project, p.ID+".jsonl"))
	t.Require().NoError(err)

	var lines []string

	for _, e := range events {
		line := e.Event
		if e.Reason != "" {
			line += ": " + e.Reason
		}

		lines = append(lines, line)
	}

	return lines
}

// spot returns the spot of a session.
func (t *parkingSuite) spot(p party.Party) Spot {
	spots, err := t.lot.Spots()
	t.Require().NoError(err)

	for _, s := range spots {
		if s.Party == p {
			return s
		}
	}

	t.Require().Fail("no spot for " + p.String())

	return Spot{}
}

func (t *parkingSuite) TestParkLeavesATicketTheHubCanFindTheSessionBy() {
	t.Require().NoError(t.lot.Park(ticket(e1)))

	spots, err := t.lot.Spots()

	t.Require().NoError(err)
	t.Require().Len(spots, 1)
	t.Equal(ticket(e1), spots[0].Ticket)
	t.Equal(Parked, spots[0].State)
	t.True(spots[0].Since.Equal(t.now))
	t.FileExists(filepath.Join(t.lot.Dir, "web-deploy", "e1.jsonl"))
}

func (t *parkingSuite) TestParkChecksTheNames() {
	t.Require().ErrorContains(t.lot.Park(Ticket{Party: party.Party{Project: "Web Deploy", ID: "s"}}), `project "Web Deploy"`)
	t.Require().ErrorContains(t.lot.Park(Ticket{Party: party.Party{Project: "web-deploy", ID: "../other/s"}}), "id")
	t.Require().ErrorContains(t.lot.Park(Ticket{Party: party.Party{Project: "web-deploy"}}), "id")
	t.NoDirExists(t.lot.Dir, "nothing was written")
}

// A session that was closed or killed cannot say so. Its silence tells.
func (t *parkingSuite) TestAParkedSessionThatGivesNoSignOfLifeIsLost() {
	t.Require().NoError(t.lot.Park(ticket(e1)))

	t.now = t.now.Add(DefaultStale)
	t.Equal(Parked, t.spot(e1).State, "silent for exactly the limit: still parked")

	t.now = t.now.Add(time.Second)
	t.Equal(Lost, t.spot(e1).State)

	t.Require().NoError(t.lot.Beat(e1))
	t.Equal(Parked, t.spot(e1).State, "a sign of life brings it back")
}

// A session that got news works on it and gives no sign meanwhile. One that never parks again was closed.
func (t *parkingSuite) TestACalledSessionThatNeverComesBackIsLost() {
	t.Require().NoError(t.lot.Park(ticket(e1)))
	t.Require().NoError(t.lot.Called(e1, []News{{Topic: deploy, First: 1, Last: 1}}))

	t.now = t.now.Add(DefaultBusy)
	t.Equal(Called, t.spot(e1).State, "it may work for that long")

	t.now = t.now.Add(time.Second)
	t.Equal(Lost, t.spot(e1).State)

	t.Require().NoError(t.lot.Park(ticket(e1)))
	t.Equal(Parked, t.spot(e1).State, "parking again brings it back")
}

func (t *parkingSuite) TestTheJournalIsOnlyAddedTo() {
	path := filepath.Join(t.lot.Dir, "web-deploy", "e1.jsonl")
	t.Require().NoError(t.lot.Park(ticket(e1)))

	first, err := os.ReadFile(path)
	t.Require().NoError(err)

	t.now = t.now.Add(time.Hour)
	news := []News{{Topic: deploy, First: 1, Last: 2}}
	t.Require().NoError(t.lot.Called(e1, news))
	t.Equal(Called, t.spot(e1).State)
	t.Equal(news, t.spot(e1).News)
	t.True(t.spot(e1).Since.Equal(t.now))

	t.Require().NoError(t.lot.Leave(e1, "the session was closed"))
	left := t.spot(e1)
	t.Equal(Left, left.State)
	t.Equal("claude", left.Agent, "the ticket of the last parking stays known")

	all, err := os.ReadFile(path)
	t.Require().NoError(err)
	t.Equal(string(first), string(all[:len(first)]), "the first line is still the first line, unchanged")
	t.Equal(`{"event":"parked","at":"2026-12-08T22:00:00+03:00","ticket":{"project":"web-deploy","id":"e1","session":"Release engineer","agent":"claude","dir":"/work/web-deploy","note":"waiting for deploy requests","refs":{"claude-session":"abc-123"}}}
{"event":"called","at":"2026-12-08T23:00:00+03:00","news":[{"topic":"staging-deploy","first":1,"last":2}],"pending":true}
{"event":"left","at":"2026-12-08T23:00:00+03:00","reason":"the session was closed"}
`, string(all))
}

func (t *parkingSuite) TestALineThatIsNotAnEventIsPassedOver() {
	t.Require().NoError(t.lot.Park(ticket(e1)))
	path := filepath.Join(t.lot.Dir, "web-deploy", "e1.jsonl")
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0)
	t.Require().NoError(err)
	_, err = f.WriteString("a note somebody added by hand\n{\"event\":\"moved\"}\n")
	t.Require().NoError(err)
	t.Require().NoError(f.Close())
	t.Require().NoError(t.lot.Beat(e1))
	t.Require().NoError(os.WriteFile(filepath.Join(t.lot.Dir, "web-deploy", "empty.jsonl"), nil, 0o600))

	spots, err := t.lot.Spots()

	t.Require().NoError(err)
	t.Require().Len(spots, 1, "a journal without a ticket is no spot")
	t.Equal(Parked, spots[0].State)
}

func (t *parkingSuite) TestSpotsAreSortedByProjectAndID() {
	t.Require().NoError(t.lot.Park(Ticket{Party: party.Party{Project: "web-deploy", ID: "b"}}))
	t.Require().NoError(t.lot.Park(Ticket{Party: party.Party{Project: "orbit", ID: "z"}}))
	t.Require().NoError(t.lot.Park(Ticket{Party: party.Party{Project: "web-deploy", ID: "a"}}))

	spots, err := t.lot.Spots()

	t.Require().NoError(err)

	var names []string
	for _, s := range spots {
		names = append(names, s.String())
	}

	t.Equal([]string{"orbit.z", "web-deploy.a", "web-deploy.b"}, names)
}

func (t *parkingSuite) TestAnEmptyParking() {
	spots, err := t.lot.Spots()

	t.Require().NoError(err)
	t.Empty(spots)

	seen, err := t.lot.Seen(e1)

	t.Require().NoError(err)
	t.Empty(seen, "a session that never parked has read nothing")
}

func (t *parkingSuite) TestAcknowledgmentsAreIndependentForEachReaderAndTopic() {
	t.Require().NoError(t.lot.Park(ticket(e1)))
	t.Require().NoError(t.lot.Called(e1, []News{{Topic: deploy, First: 1, Last: 2}, {Topic: review, First: 4, Last: 4}}))
	t.Require().NoError(t.lot.Ack(e1, deploy, 2))
	t.Require().NoError(t.lot.Park(ticket(e1)))
	t.Require().NoError(t.lot.Called(e1, []News{{Topic: deploy, First: 3, Last: 5}}))
	t.Require().NoError(t.lot.Ack(e1, deploy, 5))
	t.Require().NoError(t.lot.Leave(e1, "done"))
	t.Require().NoError(t.lot.Called(e2, []News{{Topic: deploy, First: 1, Last: 9}}))
	t.Require().Error(t.lot.Ack(e1, deploy, 9))
	t.Require().Error(t.lot.Ack(e2, review, 4))

	seen, err := t.lot.Seen(e1)

	t.Require().NoError(err)
	t.Equal(map[string]int{deploy: 5, review: 3}, seen, "the first pending review still starts at four")
}

func (t *parkingSuite) TestLegacyCallsStayReadAndNewCallsSurviveAnInterruptedTurn() {
	t.Require().NoError(t.lot.record(e1, Event{Event: EventCalled, News: []News{{Topic: deploy, First: 1, Last: 2}}}))
	t.board.last[deploy] = 3
	t.Equal([]News{{Topic: deploy, First: 3, Last: 3}}, t.wait(e1))
	t.board.last[deploy] = 4
	t.Equal([]News{{Topic: deploy, First: 3, Last: 4}}, t.wait(e1))

	t.Require().NoError(t.lot.Ack(e1, deploy, 3))
	before := t.journal(e1)
	t.Require().NoError(t.lot.Ack(e1, deploy, 3))
	t.Equal(before, t.journal(e1))
	t.Equal([]News{{Topic: deploy, First: 4, Last: 4}}, t.wait(e1))
}

func (t *parkingSuite) TestWaitEndsAtOnceWhenNewsAlreadyWaits() {
	t.board.last[deploy] = 1

	news := t.wait(e1)

	t.Equal([]News{{Topic: deploy, First: 1, Last: 1}}, news)
	t.Zero(t.sleeps, "it did not sleep")
	t.Equal(Called, t.spot(e1).State)
}

func (t *parkingSuite) TestWaitIsEndedByNewsThatComesLater() {
	t.onSleep = func(n int) error {
		t.Equal(Parked, t.spot(e1).State, "while it waits, the hub sees it parked and alive")

		if n == 3 {
			t.board.last[deploy] = 2
		}

		return nil
	}

	news := t.wait(e1)

	t.Equal([]News{{Topic: deploy, First: 1, Last: 2}}, news)
	t.Equal(3, t.sleeps)
	called := t.spot(e1)
	t.Equal(Called, called.State)
	t.Equal(news, called.News)
}

func (t *parkingSuite) TestTheLastSleepStopsAtTheCutoffAndNewsAtThatInstantWaits() {
	until := t.now.Add(65 * time.Second)
	reader := ticket(e1)
	reader.Until = until
	t.onSleep = func(n int) error {
		if n == 2 {
			t.board.last[deploy] = 1
		}

		return nil
	}
	out, err := t.waiter.Wait(context.Background(), reader, time.Hour)
	t.Require().NoError(err)
	t.True(out.Expired)
	t.True(t.now.Equal(until))
	t.Equal(Left, t.spot(e1).State)
	end, err := t.lot.Deadline(e1)
	t.Require().NoError(err)
	t.True(end.IsZero())
	t.Equal([]News{{Topic: deploy, First: 1, Last: 1}}, t.wait(e1))
}

func (t *parkingSuite) TestWaitGivesUpWhenThereIsNoNews() {
	out, err := t.waiter.Wait(context.Background(), ticket(e1), 25*time.Minute)

	t.Require().NoError(err)
	t.Equal(Outcome{}, out, "no news, and nobody asked it to stop")
	t.Equal(25, t.sleeps, "it looked once a minute for 25 minutes")
	t.Equal(Left, t.spot(e1).State)
}

func (t *parkingSuite) TestWaitLeavesTheParkingWhenItIsInterrupted() {
	t.onSleep = func(n int) error {
		if n == 2 {
			return context.Canceled // the command was stopped (Ctrl-C, SIGTERM)
		}

		return nil
	}

	out, err := t.waiter.Wait(context.Background(), ticket(e1), time.Hour)

	t.Require().ErrorIs(err, context.Canceled)
	t.Equal(Outcome{}, out, "no news, and nobody asked it to stop")
	t.Equal(Left, t.spot(e1).State, "it said that it left, so it is not shown as lost")
}

func (t *parkingSuite) TestWaitLeavesTheParkingWhenTheSourceFails() {
	t.board.err = errors.New("the chats cannot be read")

	out, err := t.waiter.Wait(context.Background(), ticket(e1), time.Hour)

	t.Require().ErrorContains(err, "the chats cannot be read")
	t.Equal(Outcome{}, out, "no news, and nobody asked it to stop")
	t.Equal(Left, t.spot(e1).State)
}

func (t *parkingSuite) TestWaitDoesNotParkASessionWithABadName() {
	_, err := t.waiter.Wait(context.Background(), Ticket{Party: party.Party{Project: "web-deploy", ID: "a b"}}, time.Hour)

	t.Require().Error(err)
	t.Zero(t.sleeps)
	t.Empty(t.board.asked, "the source was not asked")
}

func (t *parkingSuite) TestASecondWaitCannotConsumeTheFirstWaitersStopOrChangeItsJournal() {
	t.onSleep = func(_ int) error {
		t.Require().NoError(t.lot.Unpark(e1, "end review", true))
		before := t.journal(e1)
		other := t.waiter
		other.OnPark = func() { t.Fail("a rejected wait cannot announce a ticket") }
		_, err := other.Wait(context.Background(), ticket(e1), 0)
		t.Require().ErrorIs(err, ErrAlreadyWaiting)
		t.Equal(before, t.journal(e1))

		return nil
	}

	out := t.outcome(e1)
	t.True(out.Forced)
	t.Equal("end review", out.Reason)
	t.onSleep = nil
	t.board.last[review] = 1
	t.Equal([]News{{Topic: review, First: 1, Last: 1}}, t.wait(e1))
}

func (t *parkingSuite) TestWaitLocksAreLocalToTheFullSessionAndReleasedOnInterruption() {
	other := party.Party{Project: "orbit", ID: e1.ID}
	t.onSleep = func(_ int) error {
		_, err := t.waiter.Wait(context.Background(), ticket(other), 0)
		t.Require().NoError(err)

		return context.Canceled
	}
	_, err := t.waiter.Wait(context.Background(), ticket(e1), time.Minute)
	t.Require().ErrorIs(err, context.Canceled)
	_, err = t.waiter.Wait(context.Background(), ticket(e1), 0)
	t.Require().NoError(err)
}

// A message has no receiver. Every session that waits gets it, whether it shares a project with another or not.
func (t *parkingSuite) TestEveryWaitingSessionGetsTheNews() {
	t.board.last[deploy] = 1
	want := []News{{Topic: deploy, First: 1, Last: 1}}

	t.Equal(want, t.wait(e1))
	t.Equal(want, t.wait(e2), "another session of the same project")
	t.Equal(want, t.wait(orbit), "a session of another project")
}

func (t *parkingSuite) TestAcknowledgedNewsIsNotHandedToTheSessionTwice() {
	t.board.last[deploy] = 2
	t.Equal([]News{{Topic: deploy, First: 1, Last: 2}}, t.wait(e1))
	t.Require().NoError(t.lot.Ack(e1, deploy, 2))

	t.onSleep = func(n int) error {
		if n == 2 {
			t.board.last[deploy] = 3
			t.board.last[review] = 1
		}

		return nil
	}

	news := t.wait(e1)

	t.Equal([]News{{Topic: review, First: 1, Last: 1}, {Topic: deploy, First: 3, Last: 3}}, news,
		"it parked again and slept until something new came: only that is handed to it")
	t.Equal(2, t.sleeps)
	t.Equal([]News{{Topic: review, First: 1, Last: 1}, {Topic: deploy, First: 1, Last: 3}}, t.wait(e2),
		"a session that parks for the first time gets all of it")
}

// The parking asks for a reader, with what that reader has seen. What a message says, who wrote it and which
// messages are old enough to be left alone is for the source to know.
func (t *parkingSuite) TestTheSourceIsAskedForTheReaderWithWhatItHasSeen() {
	t.Require().NoError(t.lot.Called(e1, []News{{Topic: deploy, First: 1, Last: 4}}))
	t.Require().NoError(t.lot.Ack(e1, deploy, 4))
	t.waiter.Fresh = 6 * time.Hour

	_, err := t.waiter.Wait(context.Background(), ticket(e1), 2*time.Minute)
	t.Require().NoError(err)

	t.Require().Len(t.board.asked, 3, "at the start, and after each of the two pauses")
	t.Equal(e1, t.board.asked[0].reader)
	t.Equal(map[string]int{deploy: 4}, t.board.asked[0].seen)
	t.True(t.board.asked[0].since.Equal(t.now.Add(-2*time.Minute).Add(-6*time.Hour)), "what is fresh is counted back from the clock")
	t.True(t.board.asked[2].since.Equal(t.now.Add(-6*time.Hour)), "at every look")

	t.reset()
	_, err = t.waiter.Wait(context.Background(), ticket(e1), 0)
	t.Require().NoError(err)

	t.Require().Len(t.board.asked, 1)
	t.True(t.board.asked[0].since.Equal(t.now.Add(-DefaultFresh)))
}

// --- a request to stop waiting

func (t *parkingSuite) TestAStopDuringAScanPrecedesTheNextDelivery() {
	t.board.last[deploy] = 1
	t.board.onScan = func() {
		t.Require().NoError(t.lot.Unpark(e1, "cancelled", true))
	}
	out := t.outcome(e1)
	t.True(out.Forced)
	t.Empty(out.News)
	t.Equal([]string{"parked", "unpark: cancelled", "left: unparked"}, t.journal(e1))
}

func (t *parkingSuite) TestFinishingTracksEachAcknowledgmentWithoutClearingTheStop() {
	t.board.last[deploy], t.board.last[review] = 2, 1
	t.wait(e1)
	t.Require().NoError(t.lot.Unpark(e1, "done", false))
	t.True(t.spot(e1).Finishing())
	t.Require().NoError(t.lot.Ack(e1, deploy, 2))
	t.True(t.spot(e1).Finishing())
	t.Require().NoError(t.lot.Ack(e1, review, 1))
	t.False(t.spot(e1).Finishing())
	t.True(t.outcome(e1).Unparked)
	t.Nil(t.spot(e1).Stop)
}

func (t *parkingSuite) TestAForcedStopIsDeliveredOnceAndNeverAcknowledgesNews() {
	t.board.last[deploy] = 1
	t.wait(e1)
	t.Require().NoError(t.lot.Unpark(e1, "done", true))
	t.False(t.spot(e1).Finishing())
	t.True(t.spot(e1).Stop.Force)
	t.True(t.outcome(e1).Forced)
	t.Nil(t.spot(e1).Stop)
	t.Equal([]News{{Topic: deploy, First: 1, Last: 1}}, t.wait(e1))
}

func (t *parkingSuite) TestARequestToStopEndsTheWait() {
	t.onSleep = func(n int) error {
		if n == 2 {
			t.Require().NoError(t.lot.Unpark(e1, "  review complete ", false))
		}

		return nil
	}

	asked := t.now.Add(2 * time.Minute)
	out := t.outcome(e1)

	t.True(out.Unparked)
	t.Equal("review complete", out.Reason)
	t.True(out.Asked.Equal(asked))
	t.Empty(out.News)
	t.Equal(2, t.sleeps, "it left at its next look")
	t.Equal(Left, t.spot(e1).State)
	t.Equal([]string{"parked", "unpark: review complete", "left: unparked"}, t.journal(e1))
}

// A session that works on news is not waiting. The request waits for it, and ends its next wait before it begins.
func (t *parkingSuite) TestARequestToAWorkingSessionEndsItsNextWaitAtOnce() {
	t.board.last[deploy] = 1
	t.wait(e1)
	t.Require().NoError(t.lot.Unpark(e1, "", false))
	t.Equal(Called, t.spot(e1).State, "a request does not change what the session does")

	t.board.asked = nil
	out := t.outcome(e1)

	t.True(out.Unparked)
	t.Empty(out.Reason)
	t.Zero(t.sleeps)
	t.Empty(t.board.asked, "the source was not asked")
	t.Equal([]string{"parked", "called", "unpark", "left: unparked"}, t.journal(e1), "it did not park")
	t.Equal(Left, t.spot(e1).State)
}

// A request holds until the session answers it. One request ends one wait.
func (t *parkingSuite) TestARequestIsAnsweredOnce() {
	t.Require().NoError(t.lot.Park(ticket(e1)))
	t.Require().NoError(t.lot.Unpark(e1, "enough", false))

	t.True(t.outcome(e1).Unparked)

	out, err := t.waiter.Wait(context.Background(), ticket(e1), time.Minute)

	t.Require().NoError(err)
	t.Equal(Outcome{}, out, "the next wait is a wait like any other")
	t.Equal(1, t.sleeps)
}

// A waiter that did not see the request, and left for a reason of its own, has not answered it.
func (t *parkingSuite) TestARequestOutlivesAWaiterThatDidNotSeeIt() {
	t.Require().NoError(t.lot.Park(ticket(e1)))
	t.Require().NoError(t.lot.Unpark(e1, "enough", false))
	t.Require().NoError(t.lot.Leave(e1, "no news"))

	request, err := t.lot.Asked(e1)
	t.Require().NoError(err)
	t.Require().NotNil(request)
	t.Equal("enough", request.Reason)

	t.True(t.outcome(e1).Unparked)

	request, err = t.lot.Asked(e1)
	t.Require().NoError(err)
	t.Nil(request, "now it is answered")
}

func (t *parkingSuite) TestARequestComesBeforeNews() {
	t.board.last[deploy] = 1
	t.Require().NoError(t.lot.Park(ticket(e1)))
	t.Require().NoError(t.lot.Unpark(e1, "", false))

	t.True(t.outcome(e1).Unparked)
	t.Equal([]News{{Topic: deploy, First: 1, Last: 1}}, t.wait(e1), "the news is still there when it parks again")
}

// Only the session itself says that it is alive.
func (t *parkingSuite) TestARequestIsNoSignOfLife() {
	t.Require().NoError(t.lot.Park(ticket(e1)))
	t.now = t.now.Add(DefaultStale + time.Second)
	t.Equal(Lost, t.spot(e1).State)

	t.Require().NoError(t.lot.Unpark(e1, "", false))

	t.Equal(Lost, t.spot(e1).State)
	t.True(t.spot(e1).Alive.Equal(t.now.Add(-DefaultStale - time.Second)))
}

func (t *parkingSuite) TestOnlyASessionThatParkedCanBeAskedToStop() {
	t.Require().ErrorContains(t.lot.Unpark(e1, "", false), "web-deploy.e1 never parked")
	t.Require().ErrorContains(t.lot.Unpark(party.Party{Project: "web-deploy", ID: "../x"}, "", false), "id")
	t.NoDirExists(t.lot.Dir, "nothing was written")

	request, err := t.lot.Asked(e1)

	t.Require().NoError(err)
	t.Nil(request)
}

func (t *parkingSuite) TestTheRealPauseEndsWithTheContext() {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	t.Require().ErrorIs(realSleep(ctx, time.Hour), context.Canceled)
	t.Require().NoError(realSleep(context.Background(), time.Millisecond))
}
