package cli

import (
	"errors"
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/Montesk/agentic-hub/internal/config"
	"github.com/Montesk/agentic-hub/internal/party"
)

// The ids a session has in its environment, by the kind the ticket files them under. Only these names are
// read: a token of the same tool (such as a messaging token) must never reach the hub.
var sessionIDsInEnv = []struct{ env, kind string }{
	{"CLAUDE_CODE_SESSION_ID", "claude-session"},
	{"CODEX_SESSION_ID", "codex-session"},
	{"CODEX_THREAD_ID", "codex-thread"},
}

// whoFlags are the flags by which a session says who it is, where the folder and the environment do not.
type whoFlags struct {
	project string
	id      string
}

func (f *whoFlags) add(cmd *cobra.Command) {
	cmd.Flags().StringVar(&f.project, "project", "", "your project (default: the project of the folder you are in)")
	cmd.Flags().StringVar(&f.id, "id", "",
		"your session ID, short or project.id (default: HUB_ID, then one derived from your agent tool)")
}

// party returns the session that runs the command. A qualified ID supplies its own project.
// The id is the flag, then HUB_ID, then one made from the session id the agent tool put into the environment:
// so every command of one session speaks as the same party, and the session does not have to remember it.
func (f *whoFlags) party(d Deps, cfg *config.Loaded) (party.Party, error) {
	project := f.project
	id := firstNonEmpty(f.id, d.Getenv("HUB_ID"))

	if strings.Contains(id, party.Sep) {
		full, err := party.Parse(id)
		if err != nil {
			return party.Party{}, err
		}

		if project != "" && full.Project != project {
			return party.Party{}, fmt.Errorf("--project %q conflicts with session %q", project, id)
		}

		project, id = full.Project, full.ID
	}

	project, err := projectOf(d, cfg, project, "project")
	if err != nil {
		return party.Party{}, err
	}

	if id == "" {
		for _, known := range sessionIDsInEnv {
			if value := d.Getenv(known.env); value != "" {
				id = party.IDFrom(value)

				break
			}
		}
	}

	if id == "" {
		return party.Party{}, errors.New("--id is missing, and the environment names no session: pick a short id, " +
			"such as dev-1, and give it to every command of this session (--id, or HUB_ID)")
	}

	return party.New(project, id)
}

// agentInEnv names the agent whose shell the command runs in, when the environment tells.
func agentInEnv(d Deps) string {
	switch {
	case d.Getenv("CLAUDECODE") != "":
		return "claude"
	case d.Getenv("CODEX_SESSION_ID") != "" || d.Getenv("CODEX_THREAD_ID") != "":
		return "codex"
	}

	return ""
}
