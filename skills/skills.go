// Package skills holds the skill that teaches an agent of any project to use the hub: a SKILL.md in the Agent
// Skills format. The file in the repository is a template; Render puts the paths of one machine into it.
package skills

import (
	_ "embed" // the skill is part of the binary, so hub skill install needs no source tree
	"runtime"
	"strings"
)

// Name is the name of the skill and of its folder.
const Name = "agentic-hub"

// FileName is the file a skill folder must hold.
const FileName = "SKILL.md"

//go:embed agentic-hub/SKILL.md
var template string

// Render returns the skill for one machine: home is the hub's folder, bin is the hub binary.
// Both are written with forward slashes, which every shell on Windows takes.
func Render(home, bin string) string {
	return renderForOS(home, bin, runtime.GOOS)
}

func renderForOS(home, bin, goos string) string {
	shell, call := "Unix shell", ""
	if goos == "windows" {
		shell, call = "PowerShell", "& "
	}

	return strings.NewReplacer(
		"{{SHELL}}", shell,
		"{{CALL}}", call,
		"{{HUB_HOME}}", strings.ReplaceAll(home, `\`, "/"),
		"{{HUB_BIN}}", strings.ReplaceAll(bin, `\`, "/"),
	).Replace(template)
}
