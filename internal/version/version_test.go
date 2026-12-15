package version

import (
	"testing"

	"github.com/stretchr/testify/suite"
)

type versionSuite struct {
	suite.Suite
	oldVersion, oldCommit string
}

func TestVersionSuite(t *testing.T) {
	suite.Run(t, new(versionSuite))
}

// SetupTest / TearDownTest keep the package variables as they were (ldflags-less "dev" / "unknown").
func (t *versionSuite) SetupTest() {
	t.oldVersion, t.oldCommit = Version, Commit
}

func (t *versionSuite) TearDownTest() {
	Version, Commit = t.oldVersion, t.oldCommit
}

func (t *versionSuite) TestWithoutLdflagsItSaysDev() {
	t.Equal("hub dev (unknown)", String())
}

func (t *versionSuite) TestGoInstallUsesTheModuleVersionUnlessTheLinkerSetOne() {
	t.Equal("dev", buildVersion("(devel)"))
	t.Equal("dev", buildVersion(""))
	t.Equal("v0.1.0", buildVersion("v0.1.0"))

	Version = "v0.1.1"

	t.Equal("v0.1.1", buildVersion("v0.1.0"))
}

func (t *versionSuite) TestItShowsWhatTheBuildSet() {
	Version, Commit = "v0.1.0-3-gabc1234", "abc1234def"

	t.Equal("hub v0.1.0-3-gabc1234 (abc1234def)", String())
}
