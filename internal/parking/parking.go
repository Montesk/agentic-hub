// Package parking is where agent sessions wait for news.
// A session that parks tells the hub who it is, and then it waits until a topic it follows has messages it has
// not seen. The parking does not know what a topic is, who writes to it or who else reads it. A Source tells it
// what is new for a reader. Each reader acknowledges its own notifications. A wait that was interrupted
// after delivery can therefore recover the same news.
//
// The parking is files that are only ever added to:
//
//	<dir>/<project>/<id>.jsonl      the journal of one session: one JSON line per event
//
// The time of the last change of a journal is the session's sign of life: a waiting session renews it on every
// look. A session that is parked by its journal but gave no sign for Stale is lost: closed or killed. So is a
// session that was handed news and wrote nothing for Busy.
//
// A wait costs nothing while it lasts, but every end of a wait is a turn of the agent behind it. So a session
// can be asked to stop waiting: the request is a line in its journal, written by anybody. The session answers it
// by leaving, in the wait that runs or at the start of its next one, and the request holds until it is answered.
package parking

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/gofrs/flock"

	"github.com/Montesk/agentic-hub/internal/party"
)

// The events of a journal.
const (
	EventParked = "parked" // the session began to wait; the line carries its ticket
	EventCalled = "called" // news was handed to it; the line carries the news
	EventAck    = "ack"    // the reader confirmed a delivered range
	EventLeft   = "left"   // it stopped waiting; the line carries the reason
	EventUnpark = "unpark" // it was asked to stop waiting; the line carries the reason of the one who asked
)

// ReasonUnparked is the reason a session leaves with when it answers a request to stop waiting.
const ReasonUnparked = "unparked"

const reasonDeadline = "deadline reached"

// State is what a session does now, read from its journal.
type State string

// The states of a spot.
const (
	Parked State = "parked" // waiting, and alive
	Called State = "called" // news was handed to it and it works on it
	Left   State = "left"   // it stopped waiting by itself
	Lost   State = "lost"   // parked or called by its journal, but silent for too long: closed or killed
)

const (
	// DefaultStale is how long a parked session may stay silent before it counts as lost.
	DefaultStale = time.Minute
	// DefaultBusy is how long a called session may work without parking again before it counts as lost.
	DefaultBusy = 2 * time.Hour
	// DefaultEvery is the pause between two looks of a waiting session.
	DefaultEvery = 3 * time.Second
	// DefaultFresh is how old a message may be and still call a reader that was never in its topic.
	DefaultFresh = 24 * time.Hour

	journalExt = ".jsonl"
)

// Ticket is what a session says about itself when it parks: enough for the hub to find it later.
type Ticket struct {
	party.Party
	Session string            `json:"session,omitempty"` // the name its own tool knows it by
	Agent   string            `json:"agent,omitempty"`   // claude, codex, ...
	Dir     string            `json:"dir,omitempty"`     // the folder it works in
	Note    string            `json:"note,omitempty"`    // what it waits for, in its own words
	Until   time.Time         `json:"until,omitzero"`    // session deadline across individual waits
	Refs    map[string]string `json:"refs,omitempty"`    // what else its tools know it by, by kind
}

// News is what a reader has not seen in one topic: the messages First to Last, counted from 1.
type News struct {
	Topic string `json:"topic"`
	First int    `json:"first"`
	Last  int    `json:"last"`
}

// Source reports messages after each topic's cursor. Only topics missing from seen use the freshness
// cutoff. A zero cursor means the reader still needs the first message.
type Source interface {
	Unseen(reader party.Party, seen map[string]int, since time.Time) ([]News, error)
}

// Event is one line of a journal.
type Event struct {
	Event   string    `json:"event"`
	At      time.Time `json:"at"`
	Ticket  *Ticket   `json:"ticket,omitempty"`
	News    []News    `json:"news,omitempty"`
	Pending bool      `json:"pending,omitempty"`
	Force   bool      `json:"force,omitempty"` // stop tracking work immediately, without acknowledging news
	Reason  string    `json:"reason,omitempty"`
}

// Spot is one session in the parking: its ticket and what it does now.
type Spot struct {
	Ticket
	State State
	Since time.Time // when the state began
	Alive time.Time // its last sign of life
	News  []News    // for Called: deliveries still awaiting acknowledgment
	Stop  *Event    // unanswered stop request, independent of the session's last activity
}

// Finishing keeps outstanding deliveries visible during a graceful stop.
func (s Spot) Finishing() bool {
	return s.State == Called && len(s.News) > 0 && s.Stop != nil && !s.Stop.Force
}

// Lot is the parking: a folder. Now is the clock (nil: the real one); Stale and Busy zero mean the defaults.
type Lot struct {
	Dir   string
	Now   func() time.Time
	Stale time.Duration
	Busy  time.Duration
}

// Park writes the ticket into the session's journal: from now the session counts as waiting.
func (l Lot) Park(t Ticket) error {
	if err := t.Check(); err != nil {
		return err
	}

	return l.record(t.Party, Event{Event: EventParked, Ticket: &t})
}

// Beat renews the session's sign of life.
func (l Lot) Beat(p party.Party) error {
	now := l.now()

	return os.Chtimes(l.journal(p), now, now)
}

// Called records delivery. Older journals have no pending flag and counted delivery as acknowledgment.
func (l Lot) Called(p party.Party, news []News) error {
	return l.record(p, Event{Event: EventCalled, News: news, Pending: true})
}

// Ack confirms exactly the end of a range offered to this reader. Retrying an acknowledgment is safe,
// even when a subsequent wait has already reported a longer range.
func (l Lot) Ack(p party.Party, topic string, last int) error {
	if err := p.Check(); err != nil {
		return err
	}

	events, err := readEvents(l.journal(p))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}

	var offered News

	for _, e := range events {
		for _, n := range e.News {
			if n.Topic != topic {
				continue
			}

			if e.Event == EventAck && n.Last >= last && offered.Last > 0 {
				return nil
			}

			if e.Event == EventCalled && e.Pending && n.Last == last {
				offered = n
			}
		}
	}

	if offered.Last <= 0 {
		return fmt.Errorf("%s has no notification for %q ending at message %d", p, topic, last)
	}

	return l.record(p, Event{Event: EventAck, News: []News{offered}})
}

// Leave writes down that the session stopped waiting, and why.
func (l Lot) Leave(p party.Party, reason string) error {
	return l.record(p, Event{Event: EventLeft, Reason: reason})
}

// Unpark asks the session to stop waiting: the request goes into its journal, where its waiter finds it. It is
// not a sign of life of the session, so the time of the journal stays what it was.
func (l Lot) Unpark(p party.Party, reason string, force bool) error {
	if err := p.Check(); err != nil {
		return err
	}

	path := l.journal(p)

	info, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("%s never parked", p)
	}

	if err != nil {
		return err
	}

	if err := l.add(p, Event{Event: EventUnpark, Reason: strings.TrimSpace(reason), Force: force}); err != nil {
		return err
	}

	return os.Chtimes(path, info.ModTime(), info.ModTime())
}

// Asked returns the request to stop waiting that the session has not answered yet; nil when there is none. A
// session answers a request by leaving with ReasonUnparked. Whatever else it does meanwhile does not answer it,
// so a request also reaches a session that was working, or that left for another reason, when it parks next.
func (l Lot) Asked(p party.Party) (*Event, error) {
	events, err := readEvents(l.journal(p))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}

	if err != nil {
		return nil, err
	}

	return pendingStop(events), nil
}

// A stop request survives a concurrent delivery, message acknowledgment or unrelated timeout.
// Use the same journal order for listings and waits, even when timestamps coincide.
func pendingStop(events []Event) *Event {
	for i := len(events) - 1; i >= 0; i-- {
		e := events[i]

		switch {
		case e.Event == EventUnpark:
			return &e
		case e.Event == EventLeft && e.Reason == ReasonUnparked:
			return nil
		}
	}

	return nil
}

// Deadline returns the cutoff to resume after news or a shorter command timeout.
func (l Lot) Deadline(p party.Party) (time.Time, error) {
	if err := p.Check(); err != nil {
		return time.Time{}, err
	}

	events, err := readEvents(l.journal(p))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return time.Time{}, err
	}

	var until time.Time

	for _, e := range events {
		switch {
		case e.Event == EventParked && e.Ticket != nil:
			until = e.Ticket.Until
		case e.Event == EventLeft && (e.Reason == ReasonUnparked || e.Reason == reasonDeadline):
			until = time.Time{}
		}
	}

	return until, nil
}

// Seen returns the last acknowledged position per topic. Pin a newly discovered topic immediately
// before its first pending message, so it survives the freshness cutoff and the reader's own replies.
func (l Lot) Seen(p party.Party) (map[string]int, error) {
	events, err := readEvents(l.journal(p))
	if errors.Is(err, os.ErrNotExist) {
		return map[string]int{}, nil
	}

	if err != nil {
		return nil, err
	}

	seen := map[string]int{}

	for _, e := range events {
		if e.Event != EventCalled && e.Event != EventAck {
			continue
		}

		for _, n := range e.News {
			if e.Event == EventCalled && e.Pending {
				if _, known := seen[n.Topic]; !known {
					seen[n.Topic] = n.First - 1
				}

				continue
			}

			seen[n.Topic] = max(seen[n.Topic], n.Last)
		}
	}

	return seen, nil
}

// Spots returns every session that ever parked, by project and id, with what it does now.
func (l Lot) Spots() ([]Spot, error) {
	projects, err := os.ReadDir(l.Dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}

	if err != nil {
		return nil, err
	}

	var spots []Spot

	for _, project := range projects {
		if !project.IsDir() {
			continue
		}

		journals, err := os.ReadDir(filepath.Join(l.Dir, project.Name()))
		if err != nil {
			return nil, err
		}

		for _, journal := range journals {
			if journal.IsDir() || !strings.HasSuffix(journal.Name(), journalExt) {
				continue
			}

			if spot, ok := l.spot(filepath.Join(l.Dir, project.Name(), journal.Name())); ok {
				spots = append(spots, spot)
			}
		}
	}

	sort.SliceStable(spots, func(i, j int) bool {
		if spots[i].Project != spots[j].Project {
			return spots[i].Project < spots[j].Project
		}

		return spots[i].ID < spots[j].ID
	})

	return spots, nil
}

// spot reads one journal into the spot of its session.
func (l Lot) spot(path string) (Spot, bool) {
	events, err := readEvents(path)
	if err != nil {
		return Spot{}, false
	}

	info, err := os.Stat(path)
	if err != nil {
		return Spot{}, false
	}

	var s Spot

	for _, e := range events {
		switch e.Event {
		case EventParked:
			if e.Ticket != nil {
				s.Ticket = *e.Ticket
			}

			s.State, s.News = Parked, nil
		case EventCalled:
			s.State, s.News = Called, nil
			if e.Pending {
				s.News = e.News
			}
		case EventAck:
			for _, ack := range e.News {
				s.News = slices.DeleteFunc(s.News, func(n News) bool {
					return n.Topic == ack.Topic && n.Last <= ack.Last
				})
			}

			continue
		case EventLeft:
			s.State, s.News = Left, nil
			if e.Reason == ReasonUnparked || e.Reason == reasonDeadline || !s.Until.After(l.now()) {
				s.Until = time.Time{}
			}
		default:
			continue
		}

		s.Since = e.At
	}

	if s.Check() != nil {
		return Spot{}, false
	}

	s.Alive = info.ModTime()
	s.Stop = pendingStop(events)

	if silent := l.now().Sub(s.Alive); (s.State == Parked && silent > l.stale()) || (s.State == Called && silent > l.busy()) {
		s.State = Lost
	}

	return s, true
}

// readEvents reads the lines of a journal. A line that is not an event is passed over: a journal is never
// repaired.
func readEvents(path string) ([]Event, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}

	var events []Event

	for _, line := range strings.Split(string(data), "\n") {
		var e Event
		if json.Unmarshal([]byte(line), &e) == nil && e.Event != "" {
			events = append(events, e)
		}
	}

	return events, nil
}

// record adds an event the session itself wrote, which is also a sign of its life.
func (l Lot) record(p party.Party, e Event) error {
	if err := l.add(p, e); err != nil {
		return err
	}

	return l.Beat(p) // the sign of life follows the Lot's clock, not the disk's
}

// add writes one event at the end of the session's journal, with one write.
func (l Lot) add(p party.Party, e Event) error {
	e.At = l.now().Truncate(time.Second)

	line, err := json.Marshal(e)
	if err != nil {
		return err
	}

	path := l.journal(p)
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return err
	}

	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}

	return writeAndClose(f, string(line)+"\n")
}

func (l Lot) journal(p party.Party) string {
	return filepath.Join(l.Dir, p.Project, p.ID+journalExt)
}

func (l Lot) now() time.Time {
	if l.Now != nil {
		return l.Now()
	}

	return time.Now()
}

func (l Lot) stale() time.Duration {
	if l.Stale > 0 {
		return l.Stale
	}

	return DefaultStale
}

func (l Lot) busy() time.Duration {
	if l.Busy > 0 {
		return l.Busy
	}

	return DefaultBusy
}

// Waiter is a session that waits in the parking for news from a source.
type Waiter struct {
	Lot    Lot
	Source Source
	Every  time.Duration // the pause between two looks; zero means DefaultEvery
	Fresh  time.Duration // how old a message may be to call a reader that was never in its topic; zero means DefaultFresh
	// Sleep waits for the pause or until ctx ends (nil: the real clock).
	Sleep func(ctx context.Context, d time.Duration) error
	// OnPark runs only after the ticket has been recorded.
	OnPark func()
}

// ErrAlreadyWaiting means another process is waiting as the same reader.
var ErrAlreadyWaiting = errors.New("already has an active wait")

// Lock a separate file so other commands can still read and append to the journal.
// The OS releases the lock on exit, including a crash. Keep the file in place so
// a new opener never locks a different file while an earlier handle is in use.
func (l Lot) lockWait(p party.Party) (*flock.Flock, error) {
	path := l.journal(p) + ".lock"
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return nil, err
	}

	lock := flock.New(path)

	ok, err := lock.TryLock()
	if err != nil {
		return nil, fmt.Errorf("lock wait for %s: %w", p, err)
	}

	if !ok {
		return nil, ErrAlreadyWaiting
	}

	return lock, nil
}

// Outcome is how a wait ended: with news, with a request to stop waiting, or, when it holds neither, because
// the limit passed.
type Outcome struct {
	Expired  bool      // the session deadline was reached
	News     []News    // what was handed to the session
	Unparked bool      // the session was asked to stop waiting, and left
	Forced   bool      // the requester cancelled outstanding work
	Reason   string    // the reason of the one who asked, when one was given
	Asked    time.Time // when it was asked
}

// Wait parks the session and asks the source until it has news for it, the session is asked to stop waiting,
// the limit passes or ctx ends. When ctx ends it returns ctx's error. A request to stop that the session has
// not answered yet ends the wait before it begins, and comes before news. Every way out is written into the
// journal: called, or left with the reason.
func (w Waiter) Wait(ctx context.Context, t Ticket, limit time.Duration) (result Outcome, err error) {
	if err := t.Check(); err != nil {
		return Outcome{}, err
	}

	// Acquire before checking for a stop so a duplicate cannot consume the
	// original waiter's pending request or change its ticket.
	lock, err := w.Lot.lockWait(t.Party)
	if err != nil {
		return Outcome{}, err
	}

	defer func() {
		if closeErr := lock.Close(); closeErr != nil {
			err = errors.Join(err, closeErr)
		}
	}()

	if out, asked, err := w.asked(t); asked || err != nil {
		return out, err
	}

	if err := w.Lot.Park(t); err != nil {
		return Outcome{}, err
	}

	if w.OnPark != nil {
		w.OnPark()
	}

	every, fresh, sleep := w.Every, w.Fresh, w.Sleep
	if every <= 0 {
		every = DefaultEvery
	}

	if fresh <= 0 {
		fresh = DefaultFresh
	}

	if sleep == nil {
		sleep = realSleep
	}

	seen, err := w.Lot.Seen(t.Party)
	if err != nil {
		return Outcome{}, w.leave(t, "error", err)
	}

	deadline := w.Lot.now().Add(limit)
	if !t.Until.IsZero() && t.Until.Before(deadline) {
		deadline = t.Until
	}

	for {
		out, asked, err := w.asked(t)
		if err != nil {
			return Outcome{}, w.leave(t, "error", err)
		}

		if asked {
			return out, nil
		}

		now := w.Lot.now()
		if !t.Until.IsZero() && !now.Before(t.Until) {
			return Outcome{Expired: true}, w.Lot.Leave(t.Party, reasonDeadline)
		}

		news, err := w.Source.Unseen(t.Party, seen, now.Add(-fresh))
		if err != nil {
			return Outcome{}, w.leave(t, "error", err)
		}

		// A long scan can cross the cutoff. Leave those messages for the next session window.
		if !t.Until.IsZero() && !w.Lot.now().Before(t.Until) {
			return Outcome{Expired: true}, w.Lot.Leave(t.Party, reasonDeadline)
		}

		if len(news) > 0 {
			// A stop can arrive while the source is being scanned.
			if out, asked, err := w.asked(t); asked || err != nil {
				return out, err
			}

			return Outcome{News: news}, w.Lot.Called(t.Party, news)
		}

		if !w.Lot.now().Before(deadline) {
			return Outcome{}, w.Lot.Leave(t.Party, "no news")
		}

		if err := w.Lot.Beat(t.Party); err != nil {
			return Outcome{}, w.leave(t, "error", err)
		}

		if err := sleep(ctx, min(every, max(0, deadline.Sub(w.Lot.now())))); err != nil {
			return Outcome{}, w.leave(t, "interrupted", err)
		}
	}
}

// asked answers a request to stop waiting, when there is one: the session leaves. It reports whether there
// was one.
func (w Waiter) asked(t Ticket) (Outcome, bool, error) {
	request, err := w.Lot.Asked(t.Party)
	if err != nil || request == nil {
		return Outcome{}, false, err
	}

	if err := w.Lot.Leave(t.Party, ReasonUnparked); err != nil {
		return Outcome{}, false, err
	}

	return Outcome{Unparked: true, Forced: request.Force, Reason: request.Reason, Asked: request.At}, true, nil
}

// leave writes the reason into the journal and returns the error that ended the wait.
func (w Waiter) leave(t Ticket, reason string, cause error) error {
	if err := w.Lot.Leave(t.Party, reason); err != nil {
		return errors.Join(cause, err)
	}

	return cause
}

func realSleep(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()

	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func writeAndClose(f *os.File, text string) error {
	_, err := f.WriteString(text)
	if cerr := f.Close(); err == nil {
		err = cerr
	}

	return err
}
