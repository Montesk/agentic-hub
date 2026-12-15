package agentichub

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/suite"
)

type defaultsSuite struct {
	suite.Suite
}

func TestDefaultsSuite(t *testing.T) {
	suite.Run(t, new(defaultsSuite))
}

func (t *defaultsSuite) TestInitCopiesOnlyThePublicConfiguration() {
	home := filepath.Join(t.T().TempDir(), "new", "hub")
	t.Require().NoError(Init(home))

	files, err := os.ReadDir(home)
	t.Require().NoError(err)
	t.Len(files, 3)

	for _, name := range []string{"config.json", "config.schema.json", "config.example.json"} {
		want, err := os.ReadFile(name)
		t.Require().NoError(err)
		got, err := os.ReadFile(filepath.Join(home, name))
		t.Require().NoError(err)
		t.Equal(want, got)
	}
}

func (t *defaultsSuite) TestInitLeavesAnExistingHubAlone() {
	home := t.T().TempDir()
	path := filepath.Join(home, "config.json")
	t.Require().NoError(os.WriteFile(path, []byte("existing"), 0o600))
	t.ErrorContains(Init(home), "empty folder")

	got, err := os.ReadFile(path)
	t.Require().NoError(err)
	t.Equal("existing", string(got))
	t.NoFileExists(filepath.Join(home, "config.example.json"))
}
