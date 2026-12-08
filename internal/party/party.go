// Package party names an agent session at the hub: its project and, after a dot, an id that no other session of
// the project has, such as orbit.k3f9q2. A party writes messages and reads them. The hub tells sessions apart by
// this name alone, so two sessions of one project are as different to it as two sessions of two projects.
package party

import (
	"crypto/sha256"
	"encoding/base32"
	"fmt"
	"regexp"
	"strings"
)

const (
	// Sep stands between the project and the id.
	Sep = "."

	maxID      = 40
	derivedLen = 6
)

var nameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)

// Party is one agent session at the hub.
type Party struct {
	Project string `json:"project"`
	ID      string `json:"id"` // unique among the sessions of the project
}

// New returns the party of a project with an id, after checking both.
func New(project, id string) (Party, error) {
	p := Party{Project: project, ID: id}

	return p, p.Check()
}

// Parse reads a party written as <project>.<id>.
func Parse(text string) (Party, error) {
	project, id, ok := strings.Cut(text, Sep)
	if !ok {
		return Party{}, fmt.Errorf("%q: a session is written as <project>.<id>, such as orbit.k3f9q2", text)
	}

	return New(project, id)
}

// Check says what is wrong with the names of the party; nil when nothing is.
func (p Party) Check() error {
	if !IsName(p.Project) {
		return fmt.Errorf("project %q: a project id is lower-case letters, digits and dashes", p.Project)
	}

	if !IsName(p.ID) || len(p.ID) > maxID {
		return fmt.Errorf("id %q: the id of a session is lower-case letters, digits and dashes, %d at most", p.ID, maxID)
	}

	return nil
}

// String writes the party as <project>.<id>.
func (p Party) String() string {
	return p.Project + Sep + p.ID
}

// IsName reports whether text may be a project id or a session id: lower-case letters, digits and dashes, the
// first one a letter or a digit. Such a name has no dot in it and is safe as a part of a file name.
func IsName(text string) bool {
	return nameRe.MatchString(text)
}

// IDFrom makes a session id from a value that only this session has, such as the session id its agent tool
// gives it. The same value always makes the same id, so a session does not have to remember it.
func IDFrom(unique string) string {
	sum := sha256.Sum256([]byte(unique))

	return strings.ToLower(base32.StdEncoding.EncodeToString(sum[:]))[:derivedLen]
}
