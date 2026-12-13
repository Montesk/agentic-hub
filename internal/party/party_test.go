package party

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/suite"
)

type partySuite struct {
	suite.Suite
}

func TestPartySuite(t *testing.T) {
	suite.Run(t, new(partySuite))
}

func (t *partySuite) TestAPartyIsWrittenAsTheProjectADotAndTheID() {
	p, err := New("web-deploy", "k3f9q2")

	t.Require().NoError(err)
	t.Equal("web-deploy.k3f9q2", p.String())

	parsed, err := Parse("web-deploy.k3f9q2")

	t.Require().NoError(err)
	t.Equal(p, parsed)
}

func (t *partySuite) TestTwoSessionsOfOneProjectAreTwoParties() {
	first, err := New("orbit", "a")
	t.Require().NoError(err)
	second, err := New("orbit", "b")
	t.Require().NoError(err)

	t.NotEqual(first, second)
}

func (t *partySuite) TestWhatIsNotAParty() {
	cases := []struct{ name, text, want string }{
		{"a project alone", "orbit", "<project>.<id>"},
		{"nothing", "", "<project>.<id>"},
		{"no id after the dot", "orbit.", `id ""`},
		{"no project before the dot", ".k3f9q2", `project ""`},
		{"a project with capitals", "Orbit.k3f9q2", `project "Orbit"`},
		{"an id with a dot", "orbit.k3.f9", `id "k3.f9"`},
		{"an id that leaves the folder", "orbit.../x", `id "../x"`},
		{"an id with a space", "orbit.my session", `id "my session"`},
		{"an id that is too long", "orbit." + strings.Repeat("a", 41), "40 at most"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func() {
			_, err := Parse(tc.text)

			t.Require().Error(err)
			t.Contains(err.Error(), tc.want)
		})
	}
}

func (t *partySuite) TestAnIDMadeFromTheSessionOfAnAgentToolIsShortStableAndAName() {
	id := IDFrom("example-session-one")

	t.Len(id, 6)
	t.True(IsName(id), id)
	t.Equal(id, IDFrom("example-session-one"), "the same session gets the same id")
	t.NotEqual(id, IDFrom("example-session-two"), "another session gets another id")

	_, err := New("orbit", id)
	t.Require().NoError(err)
}

// A ticket of the parking holds a party: its two names are two plain keys.
func (t *partySuite) TestAPartyInJSON() {
	data, err := json.Marshal(Party{Project: "orbit", ID: "k3f9q2"})

	t.Require().NoError(err)
	t.JSONEq(`{"project":"orbit","id":"k3f9q2"}`, string(data))
}
