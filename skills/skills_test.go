package skills

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/suite"
)

type skillsSuite struct {
	suite.Suite
}

func TestSkillsSuite(t *testing.T) {
	suite.Run(t, new(skillsSuite))
}

func (t *skillsSuite) TestTheTemplateIsASkill() {
	head, _, found := strings.Cut(strings.TrimPrefix(template, "---\n"), "\n---\n")

	t.True(strings.HasPrefix(template, "---\n"), "a skill starts with its head")
	t.True(found, "and the head is closed")
	t.Contains(head, "name: "+Name+"\n")
	t.Contains(head, "\ndescription: ")
	t.Len(strings.Split(head, "\n"), 2, "the head is the name and a description of one line")
}

func (t *skillsSuite) TestRenderPutsThePathsOfTheMachineIn() {
	text := Render(`C:\Users\me\hub`, `C:\Users\me\hub\build\go\hub.exe`)

	t.Contains(text, "`C:/Users/me/hub`")
	t.Contains(text, `"C:/Users/me/hub/build/go/hub.exe" --home "C:/Users/me/hub"`)
	t.NotContains(text, "{{", "no placeholder is left")
	t.NotContains(text, `\`, "paths are written with forward slashes")
}

func (t *skillsSuite) TestTheSkillNamesEveryCommandAnAgentNeeds() {
	for _, command := range []string{
		"hub projects", "hub show", "hub where",
		"hub chat list", "hub chat read", "hub chat open", "hub chat say",
		"hub park ", "hub ack ", "hub unpark", "hub parking",
		"hub secret give", "hub secret take",
	} {
		t.Contains(template, command)
	}
}

func (t *skillsSuite) TestTheInvocationMatchesTheTargetShell() {
	for _, goos := range []string{"darwin", "linux"} {
		text := renderForOS("/my hub", "/my bin/hub", goos)
		t.Contains(text, "\n\"/my bin/hub\" --home \"/my hub\"\n")
		t.NotContains(text, "PowerShell")
		t.NotContains(text, "{{")
	}

	text := renderForOS("C:/my hub", "C:/my bin/hub.exe", "windows")
	t.Contains(text, "PowerShell")
	t.Contains(text, "& \"C:/my bin/hub.exe\" --home \"C:/my hub\"")
	t.NotContains(text, "{{")
}

func (t *skillsSuite) TestAgentsReuseTheAssignedIDInsteadOfCopyingASharedExample() {
	text := Render("/hub", "/bin/hub")
	t.Contains(text, "Reuse the printed `--id`")
	t.Contains(text, "another wait already uses")
	t.Contains(text, "Do not ask the user to choose one")
	t.NotContains(text, "--id dev-1")
}
