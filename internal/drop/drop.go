// Package drop hands a secret from one project to another without it passing through a chat.
// The giver leaves the secret as a file in the drop of the receiving project. An agent of that project takes it
// once: the file moves into the project's own secrets folder, and the drop is empty again. A chat carries only
// the name of the drop, never its content, and nothing in this package prints or returns the content.
//
//	<dir>/<to>/<from>/<name>     one secret on its way from the project <from> to the project <to>
//
// A drop keeps a secret out of chats, out of git and out of the transcripts of the agents. It does not hide it
// from other processes of the same user: every agent on the machine runs as that user.
package drop

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

// MaxSize is the largest secret a drop takes: a key or a token file, not an archive.
const MaxSize = 1 << 20

// SecretsFolder is the folder of a project that holds its secrets. Every project keeps it out of git, so Take
// puts a secret only into a folder of that name.
const SecretsFolder = "secrets"

var (
	// ErrNotFound is returned by Take when no such drop waits for the project.
	ErrNotFound = errors.New("no such drop")
	// ErrExists is returned when a file is already where the secret should go.
	ErrExists = errors.New("it exists already")

	projectRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)
	nameRe    = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)
)

const maxName = 80

// Box is the folder of the drops. Now is the clock (nil: the real one).
type Box struct {
	Dir string
	Now func() time.Time
}

// Drop is one secret that waits: who gave it, for whom, under which name. Never its content.
type Drop struct {
	To    string
	From  string
	Name  string
	Since time.Time
	Size  int64
}

// Give leaves a secret for the project to. It never replaces a drop that waits under the same name.
func (b Box) Give(from, to, name string, content io.Reader) error {
	if !projectRe.MatchString(from) {
		return fmt.Errorf("from %q: a project id is lower-case letters, digits and dashes", from)
	}

	if !projectRe.MatchString(to) {
		return fmt.Errorf("to %q: a project id is lower-case letters, digits and dashes", to)
	}

	if from == to {
		return errors.New("a project does not hand a secret to itself")
	}

	if err := checkName(name); err != nil {
		return err
	}

	dir := filepath.Join(b.Dir, to, from)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}

	path := filepath.Join(dir, name)

	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if errors.Is(err, os.ErrExist) {
		return fmt.Errorf("the drop %s for %s: %w; it was not replaced", name, to, ErrExists)
	}

	if err != nil {
		return err
	}
	// One byte more than the limit is read, to tell a secret of exactly the limit from one that is too large.
	size, err := io.Copy(f, io.LimitReader(content, MaxSize+1))
	if cerr := f.Close(); err == nil {
		err = cerr
	}

	switch {
	case err == nil && size == 0:
		err = errors.New("the secret is empty")
	case err == nil && size > MaxSize:
		err = fmt.Errorf("the secret is larger than %d bytes", MaxSize)
	}

	if err != nil {
		return errors.Join(err, os.Remove(path)) // no half of a secret stays behind
	}

	now := b.now()

	return os.Chtimes(path, now, now)
}

// Take moves a drop that waits for project into the file into, and the drop is gone. from may be empty when only
// one project left a drop of that name. into must be inside a folder named secrets and must not exist yet.
func (b Box) Take(project, from, name, into string) error {
	if err := checkName(name); err != nil {
		return err
	}

	if !insideSecrets(into) {
		return fmt.Errorf("%s is not inside a folder named %s: a secret goes only where git does not look", into, SecretsFolder)
	}

	drops, err := b.List()
	if err != nil {
		return err
	}

	var found []Drop

	for _, d := range drops {
		if d.To == project && d.Name == name && (from == "" || d.From == from) {
			found = append(found, d)
		}
	}

	switch len(found) {
	case 0:
		return fmt.Errorf("%w: nothing named %s waits for %s", ErrNotFound, name, project)
	case 1:
	default:
		givers := make([]string, 0, len(found))
		for _, d := range found {
			givers = append(givers, d.From)
		}

		return fmt.Errorf("%s was left for %s by several projects (%s): say which with --from", name, project, strings.Join(givers, ", "))
	}

	if _, err := os.Lstat(into); err == nil {
		return fmt.Errorf("%s: %w; it was not replaced, and the drop still waits", into, ErrExists)
	}

	source := filepath.Join(b.Dir, found[0].To, found[0].From, name)
	if err := os.MkdirAll(filepath.Dir(into), 0o700); err != nil {
		return err
	}

	if err := move(source, into); err != nil {
		return err
	}

	_ = os.Remove(filepath.Dir(source)) // the giver's folder, when it is empty now; it is not an error if it is not

	return nil
}

// List returns the drops that wait, by receiving project, giver and name.
func (b Box) List() ([]Drop, error) {
	var drops []Drop

	receivers, err := readDirs(b.Dir)
	if err != nil {
		return nil, err
	}

	for _, to := range receivers {
		givers, err := readDirs(filepath.Join(b.Dir, to))
		if err != nil {
			return nil, err
		}

		for _, from := range givers {
			entries, err := os.ReadDir(filepath.Join(b.Dir, to, from))
			if err != nil {
				return nil, err
			}

			for _, entry := range entries {
				info, err := entry.Info()
				if err != nil || !info.Mode().IsRegular() {
					continue
				}

				drops = append(drops, Drop{To: to, From: from, Name: entry.Name(), Since: info.ModTime(), Size: info.Size()})
			}
		}
	}

	sort.SliceStable(drops, func(i, j int) bool {
		a, c := drops[i], drops[j]
		if a.To != c.To {
			return a.To < c.To
		}

		if a.From != c.From {
			return a.From < c.From
		}

		return a.Name < c.Name
	})

	return drops, nil
}

func (b Box) now() time.Time {
	if b.Now != nil {
		return b.Now()
	}

	return time.Now()
}

func checkName(name string) error {
	if !nameRe.MatchString(name) || len(name) > maxName {
		return fmt.Errorf("name %q: letters, digits, dots, dashes and underscores, such as staging-token", name)
	}

	return nil
}

// insideSecrets reports whether a folder named secrets is on the way to path.
func insideSecrets(path string) bool {
	dir := filepath.Dir(filepath.Clean(path))
	for {
		if strings.EqualFold(filepath.Base(dir), SecretsFolder) {
			return true
		}

		parent := filepath.Dir(dir)
		if parent == dir {
			return false
		}

		dir = parent
	}
}

// move renames the file, and copies it when the two folders are on different disks. Either way the source is gone.
func move(source, into string) error {
	if err := os.Rename(source, into); err == nil {
		return nil
	}

	in, err := os.Open(source)
	if err != nil {
		return err
	}

	out, err := os.OpenFile(into, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return errors.Join(err, in.Close())
	}

	_, err = io.Copy(out, in)

	err = errors.Join(err, out.Close(), in.Close())
	if err != nil {
		return errors.Join(err, os.Remove(into))
	}

	return os.Remove(source)
}

// readDirs returns the names of the folders in dir; none when dir does not exist.
func readDirs(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}

	if err != nil {
		return nil, err
	}

	var names []string

	for _, entry := range entries {
		if entry.IsDir() {
			names = append(names, entry.Name())
		}
	}

	return names, nil
}
