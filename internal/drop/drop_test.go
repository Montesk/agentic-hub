package drop

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"
)

const token = "s3cr3t-value-of-the-token"

// dropSuite gives every test an empty box of drops, a project folder to take secrets into, and a still clock.
type dropSuite struct {
	suite.Suite
	box     Box
	project string // the folder of the receiving project
	now     time.Time
}

func TestDropSuite(t *testing.T) {
	suite.Run(t, new(dropSuite))
}

func (t *dropSuite) SetupTest()    { t.reset() }
func (t *dropSuite) SetupSubTest() { t.reset() }

func (t *dropSuite) reset() {
	dir := t.T().TempDir()
	t.now = time.Date(2026, 12, 8, 23, 0, 0, 0, time.UTC)
	t.box = Box{Dir: filepath.Join(dir, "hub", "secrets", "drops"), Now: func() time.Time { return t.now }}
	t.project = filepath.Join(dir, "orbit")
}

func (t *dropSuite) give(from, to, name, content string) {
	t.Require().NoError(t.box.Give(from, to, name, strings.NewReader(content)))
}

// drops lists what waits, with the times in UTC: the disk gives them back in the zone of the machine.
func (t *dropSuite) drops() []Drop {
	drops, err := t.box.List()
	t.Require().NoError(err)

	for i := range drops {
		drops[i].Since = drops[i].Since.UTC()
	}

	return drops
}

func (t *dropSuite) TestGiveLeavesTheSecretForTheOtherProject() {
	t.give("web-deploy", "orbit", "staging-token", token)

	t.Equal([]Drop{{To: "orbit", From: "web-deploy", Name: "staging-token", Since: t.now, Size: int64(len(token))}}, t.drops())
	data, err := os.ReadFile(filepath.Join(t.box.Dir, "orbit", "web-deploy", "staging-token"))
	t.Require().NoError(err)
	t.Equal(token, string(data))
}

func (t *dropSuite) TestGiveNeverReplacesADropThatWaits() {
	t.give("web-deploy", "orbit", "staging-token", token)

	err := t.box.Give("web-deploy", "orbit", "staging-token", strings.NewReader("another value"))

	t.Require().ErrorIs(err, ErrExists)
	data, err := os.ReadFile(filepath.Join(t.box.Dir, "orbit", "web-deploy", "staging-token"))
	t.Require().NoError(err)
	t.Equal(token, string(data), "the first secret is still the one that waits")
}

func (t *dropSuite) TestGiveChecksWhatItIsGiven() {
	cases := []struct{ name, from, to, drop, content, want string }{
		{"a giver that is not an id", "OPS", "orbit", "token", token, `from "OPS"`},
		{"a receiver that is not an id", "web-deploy", "../orbit", "token", token, `to "../orbit"`},
		{"a project to itself", "orbit", "orbit", "token", token, "to itself"},
		{"a name that would leave the folder", "web-deploy", "orbit", "../token", token, "name"},
		{"a name with a space", "web-deploy", "orbit", "the token", token, "name"},
		{"an empty secret", "web-deploy", "orbit", "token", "", "the secret is empty"},
		{"a secret that is too large", "web-deploy", "orbit", "token", strings.Repeat("x", MaxSize+1), "larger than"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func() {
			err := t.box.Give(tc.from, tc.to, tc.drop, strings.NewReader(tc.content))

			t.Require().Error(err)
			t.Contains(err.Error(), tc.want)
			t.NotContains(err.Error(), token, "an error never carries the secret")
			t.Empty(t.drops(), "nothing stays behind, also no half of a secret")
		})
	}
}

func (t *dropSuite) TestASecretOfExactlyTheLimitIsTaken() {
	t.give("web-deploy", "orbit", "big", strings.Repeat("x", MaxSize))

	t.Require().Len(t.drops(), 1)
	t.EqualValues(MaxSize, t.drops()[0].Size)
}

// The hand-over: after Take the secret is in the project's secrets folder, and nowhere in the hub.
func (t *dropSuite) TestTakeMovesTheSecretIntoTheProjectAndTheDropIsGone() {
	t.give("web-deploy", "orbit", "staging-token", token)
	into := filepath.Join(t.project, "secrets", "staging-token")

	t.Require().NoError(t.box.Take("orbit", "", "staging-token", into))

	data, err := os.ReadFile(into)
	t.Require().NoError(err)
	t.Equal(token, string(data))
	t.Empty(t.drops())
	t.NoFileExists(filepath.Join(t.box.Dir, "orbit", "web-deploy", "staging-token"))
	t.NoDirExists(filepath.Join(t.box.Dir, "orbit", "web-deploy"), "the empty folder of the giver is gone too")

	err = t.box.Take("orbit", "", "staging-token", filepath.Join(t.project, "secrets", "again"))
	t.Require().ErrorIs(err, ErrNotFound, "a drop is taken once")
}

func (t *dropSuite) TestTakeIsForTheProjectTheDropWasLeftFor() {
	t.give("web-deploy", "orbit", "staging-token", token)

	err := t.box.Take("build-farm", "", "staging-token", filepath.Join(t.project, "secrets", "staging-token"))

	t.Require().ErrorIs(err, ErrNotFound)
	t.Len(t.drops(), 1, "the drop still waits for orbit")
}

func (t *dropSuite) TestTakePutsASecretOnlyIntoASecretsFolder() {
	t.give("web-deploy", "orbit", "staging-token", token)

	for _, into := range []string{
		filepath.Join(t.project, "staging-token"),
		filepath.Join(t.project, "docs", "staging-token"),
		filepath.Join(t.project, "secrets"), // the folder itself, not a file inside it
		filepath.Join(t.project, "my-secrets", "staging-token"),
	} {
		err := t.box.Take("orbit", "", "staging-token", into)
		t.Require().Error(err, into)
		t.Contains(err.Error(), "not inside a folder named secrets")
		t.NoFileExists(into)
	}

	t.Len(t.drops(), 1, "the drop still waits")

	deep := filepath.Join(t.project, "Secrets", "staging", "token") // any depth, any case of the letters
	t.Require().NoError(t.box.Take("orbit", "", "staging-token", deep))
	t.FileExists(deep)
}

func (t *dropSuite) TestTakeNeverReplacesAFile() {
	t.give("web-deploy", "orbit", "staging-token", token)
	into := filepath.Join(t.project, "secrets", "staging-token")
	t.Require().NoError(os.MkdirAll(filepath.Dir(into), 0o700))
	t.Require().NoError(os.WriteFile(into, []byte("the old token"), 0o600))

	err := t.box.Take("orbit", "", "staging-token", into)

	t.Require().ErrorIs(err, ErrExists)
	data, err := os.ReadFile(into)
	t.Require().NoError(err)
	t.Equal("the old token", string(data))
	t.Len(t.drops(), 1, "the drop still waits")
}

func (t *dropSuite) TestTwoProjectsLeftADropOfTheSameName() {
	t.give("web-deploy", "orbit", "token", "from the servers")
	t.give("build-farm", "orbit", "token", "from the build worker")
	into := filepath.Join(t.project, "secrets", "token")

	err := t.box.Take("orbit", "", "token", into)
	t.Require().Error(err)
	t.Contains(err.Error(), "build-farm, web-deploy")
	t.Contains(err.Error(), "--from")
	t.NoFileExists(into)

	t.Require().NoError(t.box.Take("orbit", "build-farm", "token", into))
	data, err := os.ReadFile(into)
	t.Require().NoError(err)
	t.Equal("from the build worker", string(data))
	t.Equal([]Drop{{To: "orbit", From: "web-deploy", Name: "token", Since: t.now, Size: 16}}, t.drops())
}

func (t *dropSuite) TestListIsSortedAndAnEmptyBoxIsEmpty() {
	t.Empty(t.drops())

	t.give("web-deploy", "orbit", "b", token)
	t.give("web-deploy", "build-farm", "key", token)
	t.give("build-farm", "orbit", "z", token)
	t.give("web-deploy", "orbit", "a", token)

	var names []string
	for _, d := range t.drops() {
		names = append(names, d.To+" <- "+d.From+": "+d.Name)
	}

	t.Equal([]string{
		"build-farm <- web-deploy: key",
		"orbit <- build-farm: z",
		"orbit <- web-deploy: a",
		"orbit <- web-deploy: b",
	}, names)
}

func (t *dropSuite) TestMoveCopiesWhenItCannotRename() {
	// A rename fails when the target's folder is not there; move then copies, and the source is still removed
	// only after the copy is complete. Here the copy fails too, so the source must stay.
	source := filepath.Join(t.T().TempDir(), "source")
	t.Require().NoError(os.WriteFile(source, []byte(token), 0o600))

	err := move(source, filepath.Join(t.T().TempDir(), "no-such-folder", "target"))

	t.Require().Error(err)
	t.FileExists(source)
}
