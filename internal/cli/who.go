package cli

import (
	"crypto/rand"
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/Montesk/agentic-hub/internal/config"
	"github.com/Montesk/agentic-hub/internal/party"
)

// Only read known session identifiers, never the rest of an agent's environment.
// The tool name labels the ticket and has no effect on session allocation.
var sessionIDsInEnv = []struct{ env, kind, agent string }{
	{"CLAUDE_CODE_SESSION_ID", "claude-session", "claude"},
	{"CODEX_SESSION_ID", "codex-session", "codex"},
	{"CODEX_THREAD_ID", "codex-thread", "codex"},
	{"OPENCODE_SESSION_ID", "opencode-session", "opencode"},
}

// A new session gets a portable ID independent of its tool and display name.
func newSessionID() string {
	return strings.ToLower(rand.Text()[:12])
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
	return f.resolve(d, cfg, false)
}

// Only park can start a new reader. Commands that affect existing work need
// the caller's actual ID, especially acknowledgments and stop requests.
func (f *whoFlags) resolve(d Deps, cfg *config.Loaded, assign bool) (party.Party, error) {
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

	if id == "" && assign {
		id = newSessionID()
	}

	if id == "" {
		return party.Party{}, fmt.Errorf("--id is missing, and the environment names no session. "+
			"Use your original --id or start a new session with hub park --project %s --wait 0s", project)
	}

	return party.New(project, id)
}

// agentInEnv names the agent whose shell the command runs in, when the environment tells.
func agentInEnv(d Deps) string {
	if d.Getenv("CLAUDECODE") != "" {
		return "claude"
	}

	for _, known := range sessionIDsInEnv {
		if d.Getenv(known.env) != "" {
			return known.agent
		}
	}

	return ""
}
