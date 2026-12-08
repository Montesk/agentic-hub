// Package parking is where agent sessions wait for work.
// A session that parks tells the hub who it is: its project, the name other sessions reach it by, its ids. Then
// it waits until a chat has a message for its project. Every message is handed to exactly one parked session of
// the project, so two sessions of one project never pick up the same message.
//
// Like the chats, the parking is files that are only ever added to:
//
//	<dir>/<project>/<session>.jsonl      the journal of one session: one JSON line per event
//	<dir>/<project>/calls/<chat>.<n>     message n of a chat was handed to a session; created once
//
// The time of the last change of a journal is the session's sign of life: a waiting session renews it on every
// look. A session that is parked by its journal but gave no sign for Stale is lost: closed or killed.
package parking

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/Montesk/agentic-hub/internal/chat"
)

// The events of a journal.
const (
	EventParked = "parked" // the session began to wait; the line carries its ticket
	EventCalled = "called" // messages were handed to it; the line carries the calls
	EventLeft   = "left"   // it stopped waiting by itself; the line carries the reason
)

// State is what a session does now, read from its journal.
type State string

// The states of a spot.
const (
	Parked State = "parked" // waiting, and alive
	Called State = "called" // a message was handed to it and it works on it
	Left   State = "left"   // it stopped waiting by itself
	Lost   State = "lost"   // parked by its journal, but silent: closed or killed
)

const (
	// DefaultStale is how long a parked session may stay silent before it counts as lost.
	DefaultStale = time.Minute
	// DefaultEvery is the pause between two looks of a waiting session.
	DefaultEvery = 3 * time.Second

	journalExt = ".jsonl"
	callsDir   = "calls"
	maxSession = 80
)

var (
	projectRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)
	sessionRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)
)

// Ticket is what a session says about itself when it parks: enough for the hub to find it later.
type Ticket struct {
	Project string            `json:"project"`
	Session string            `json:"session"`         // the name other sessions reach it by
	Agent   string            `json:"agent,omitempty"` // claude, codex, ...
	Dir     string            `json:"dir,omitempty"`   // the folder it works in
	Note    string            `json:"note,omitempty"`  // what it waits for, in its own words
	IDs     map[string]string `json:"ids,omitempty"`   // other ids of the session, by kind
}

// Call is one message handed to a parked session: the last message of a chat, by its number from 1.
type Call struct {
	Chat    string `json:"chat"`
	Message int    `json:"message"`
	From    string `json:"from"`
}

// Event is one line of a journal.
type Event struct {
	Event  string    `json:"event"`
	At     time.Time `json:"at"`
	Ticket *Ticket   `json:"ticket,omitempty"`
	Calls  []Call    `json:"calls,omitempty"`
	Reason string    `json:"reason,omitempty"`
}

// Spot is one session in the parking: its ticket and what it does now.
type Spot struct {
	Ticket
	State State
	Since time.Time // when the state began
	Seen  time.Time // its last sign of life
	Calls []Call    // for Called: what it was handed
}

// Lot is the parking: a folder. Now is the clock (nil: the real one); Stale zero means DefaultStale.
type Lot struct {
	Dir   string
	Now   func() time.Time
	Stale time.Duration
}

// Park writes the ticket into the session's journal: from now the session counts as waiting.
func (l Lot) Park(t Ticket) error {
	if !projectRe.MatchString(t.Project) {
		return fmt.Errorf("project %q: a project id is lower-case letters, digits and dashes", t.Project)
	}

	if !sessionRe.MatchString(t.Session) || len(t.Session) > maxSession {
		return fmt.Errorf("session %q: a session name is letters, digits, dots, dashes and underscores", t.Session)
	}

	return l.record(t.Project, t.Session, Event{Event: EventParked, Ticket: &t})
}

// Beat renews the session's sign of life.
func (l Lot) Beat(project, session string) error {
	now := l.now()

	return os.Chtimes(l.journal(project, session), now, now)
}

// Called writes down what was handed to the session.
func (l Lot) Called(project, session string, calls []Call) error {
	return l.record(project, session, Event{Event: EventCalled, Calls: calls})
}

// Leave writes down that the session stopped waiting, and why.
func (l Lot) Leave(project, session, reason string) error {
	return l.record(project, session, Event{Event: EventLeft, Reason: reason})
}

// Take hands one message to a session. It reports false when a session of the project has that message already.
func (l Lot) Take(project, session string, c Call) (bool, error) {
	dir := filepath.Join(l.Dir, project, callsDir)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return false, err
	}
	// O_EXCL: of two sessions that reach for the same message, the system lets exactly one create the file.
	f, err := os.OpenFile(filepath.Join(dir, fmt.Sprintf("%s.%d", c.Chat, c.Message)), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if errors.Is(err, os.ErrExist) {
		return false, nil
	}

	if err != nil {
		return false, err
	}

	return true, writeAndClose(f, session+" "+l.now().Format(time.RFC3339)+"\n")
}

// Claim hands to the session every message that waits for its project: the last message of a chat the project
// is in, written by another project, and not handed to any session yet.
func (l Lot) Claim(project, session string, chats []chat.Summary) ([]Call, error) {
	var calls []Call

	for _, c := range chats {
		if !c.Has(project) || c.Last.From == project {
			continue
		}

		call := Call{Chat: c.ID, Message: c.Messages, From: c.Last.From}

		mine, err := l.Take(project, session, call)
		if err != nil {
			return calls, err
		}

		if mine {
			calls = append(calls, call)
		}
	}

	return calls, nil
}

// Spots returns every session that ever parked, by project and session name, with what it does now.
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

		return spots[i].Session < spots[j].Session
	})

	return spots, nil
}

// spot reads one journal. A line that is not an event is passed over: a journal is never repaired.
func (l Lot) spot(path string) (Spot, bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Spot{}, false
	}

	info, err := os.Stat(path)
	if err != nil {
		return Spot{}, false
	}

	var s Spot

	for _, line := range strings.Split(string(data), "\n") {
		var e Event
		if json.Unmarshal([]byte(line), &e) != nil {
			continue
		}

		switch e.Event {
		case EventParked:
			if e.Ticket != nil {
				s.Ticket = *e.Ticket
			}

			s.State, s.Calls = Parked, nil
		case EventCalled:
			s.State, s.Calls = Called, e.Calls
		case EventLeft:
			s.State, s.Calls = Left, nil
		default:
			continue
		}

		s.Since = e.At
	}

	if s.Project == "" || s.Session == "" {
		return Spot{}, false
	}

	s.Seen = info.ModTime()

	stale := l.Stale
	if stale == 0 {
		stale = DefaultStale
	}

	if s.State == Parked && l.now().Sub(s.Seen) > stale {
		s.State = Lost
	}

	return s, true
}

func (l Lot) record(project, session string, e Event) error {
	e.At = l.now().Truncate(time.Second)

	line, err := json.Marshal(e)
	if err != nil {
		return err
	}

	path := l.journal(project, session)
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return err
	}

	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}

	if err := writeAndClose(f, string(line)+"\n"); err != nil {
		return err
	}

	return l.Beat(project, session) // the sign of life follows the Lot's clock, not the disk's
}

func (l Lot) journal(project, session string) string {
	return filepath.Join(l.Dir, project, session+journalExt)
}

func (l Lot) now() time.Time {
	if l.Now != nil {
		return l.Now()
	}

	return time.Now()
}

// Waiter is a session that waits in the parking for a message in the chats.
type Waiter struct {
	Lot   Lot
	Chats chat.Store
	Every time.Duration // the pause between two looks; zero means DefaultEvery
	// Sleep waits for the pause or until ctx ends (nil: the real clock).
	Sleep func(ctx context.Context, d time.Duration) error
}

// Wait parks the session and looks at the chats until a message is handed to it, the limit passes or ctx ends.
// It returns the calls, and none when the limit passed. When ctx ends it returns ctx's error.
// Every way out is written into the journal: called, or left with the reason.
func (w Waiter) Wait(ctx context.Context, t Ticket, limit time.Duration) ([]Call, error) {
	if err := w.Lot.Park(t); err != nil {
		return nil, err
	}

	every, sleep := w.Every, w.Sleep
	if every <= 0 {
		every = DefaultEvery
	}

	if sleep == nil {
		sleep = realSleep
	}

	deadline := w.Lot.now().Add(limit)
	for {
		chats, _, err := w.Chats.List()
		if err != nil {
			return nil, w.leave(t, "error", err)
		}

		calls, err := w.Lot.Claim(t.Project, t.Session, chats)
		if err != nil {
			return nil, w.leave(t, "error", err)
		}

		if len(calls) > 0 {
			return calls, w.Lot.Called(t.Project, t.Session, calls)
		}

		if !w.Lot.now().Before(deadline) {
			return nil, w.Lot.Leave(t.Project, t.Session, "nobody called")
		}

		if err := w.Lot.Beat(t.Project, t.Session); err != nil {
			return nil, w.leave(t, "error", err)
		}

		if err := sleep(ctx, every); err != nil {
			return nil, w.leave(t, "interrupted", err)
		}
	}
}

// leave writes the reason into the journal and returns the error that ended the wait.
func (w Waiter) leave(t Ticket, reason string, cause error) error {
	if err := w.Lot.Leave(t.Project, t.Session, reason); err != nil {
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
