package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"

	"github.com/Montesk/agentic-hub/internal/config"
	"github.com/Montesk/agentic-hub/internal/party"
)

const (
	baseJSON = `{
  "schemaVersion": 1,
  "name": "hub",
  "communication": {"type": "fs", "chatsDir": "chats", "parkingDir": "parking", "dropsDir": "secrets/drops"}
}`
	localFile  = "config.hub.dev.json"
	deployChat = "2026-12-08-orbit+web-deploy-staging-deploy"
	secret     = "s3cr3t-value-of-the-token"
)

// cliSuite runs the real command tree in a hub of its own: a temporary hub folder, two projects under a
// temporary root (orbit with rules, web-deploy without), a user home, an environment that is a map, and a clock
// that stands still. A parked session does not sleep: sleep moves the clock, and a test may act meanwhile.
type cliSuite struct {
	suite.Suite
	home    string // the hub
	root    string // the projects
	userDir string // the home folder of the user
	exe     string // where the binary says it is
	cwd     string
	env     map[string]string
	stdin   string
	now     time.Time
	sleeps  int
	onSleep func(n int)
}

func TestCLISuite(t *testing.T) {
	suite.Run(t, new(cliSuite))
}

func (t *cliSuite) SetupTest()    { t.reset() }
func (t *cliSuite) SetupSubTest() { t.reset() }

func (t *cliSuite) reset() {
	dir := t.T().TempDir()
	t.home = filepath.Join(dir, "hub")
	t.root = filepath.Join(dir, "projects")
	t.userDir = filepath.Join(dir, "user")
	t.exe = filepath.Join(t.home, "build", "go", "hub.exe")
	t.cwd = dir
	t.env = map[string]string{"HUB_HOME": t.home}
	t.stdin = ""
	t.now = time.Date(2026, 12, 8, 21, 40, 12, 0, time.FixedZone("", 3*60*60))
	t.sleeps, t.onSleep = 0, nil

	t.write(filepath.Join(t.home, config.BaseFile), baseJSON)
	t.write(filepath.Join(t.home, config.SchemaFile), "{}")
	t.local(localFile, t.projects())
	t.write(filepath.Join(t.orbit(), config.RulesFile), "# rules of orbit")
	t.Require().NoError(os.MkdirAll(t.server(), 0o750))
}

func (t *cliSuite) orbit() string  { return filepath.Join(t.root, "apps", "orbit") }
func (t *cliSuite) server() string { return filepath.Join(t.root, "services", "web-deploy") }

func (t *cliSuite) projects() map[string]config.Project {
	return map[string]config.Project{
		"orbit": {
			Path:        "apps/orbit",
			Repository:  "https://example.com/orbit",
			Description: "A browser game.",
			Purposes:    []string{"the game", "the website"},
			Delegates:   map[string]string{"deploy": "web-deploy"},
		},
		"web-deploy": {Path: "services/web-deploy", Description: "Keeps the servers alive.", RulesPriority: config.ProjectOnly},
	}
}

// local writes a local configuration file with the root of this run and the given projects.
func (t *cliSuite) local(name string, projects map[string]config.Project) {
	data, err := json.Marshal(config.Config{SchemaVersion: config.SchemaVersion, Root: t.root, Projects: projects})
	t.Require().NoError(err)
	t.write(filepath.Join(t.home, name), string(data))
}

func (t *cliSuite) write(path, text string) {
	t.Require().NoError(os.MkdirAll(filepath.Dir(path), 0o750))
	t.Require().NoError(os.WriteFile(path, []byte(text), 0o600))
}

func (t *cliSuite) read(path string) string {
	data, err := os.ReadFile(path)
	t.Require().NoError(err)

	return string(data)
}

func (t *cliSuite) sleep(_ context.Context, d time.Duration) error {
	t.sleeps++

	t.now = t.now.Add(d)
	if t.onSleep != nil {
		t.onSleep(t.sleeps)
	}

	return nil
}

// hub runs one command line.
func (t *cliSuite) hub(args ...string) (stdout, stderr string, code int) {
	var out, errOut bytes.Buffer

	deps := Deps{
		Now:         func() time.Time { return t.now },
		Getenv:      func(key string) string { return t.env[key] },
		Getwd:       func() (string, error) { return t.cwd, nil },
		Executable:  func() (string, error) { return t.exe, nil },
		UserHomeDir: func() (string, error) { return t.userDir, nil },
		Stdin:       strings.NewReader(t.stdin),
		Sleep:       t.sleep,
	}
	code = run(context.Background(), deps, args, &out, &errOut)

	return out.String(), errOut.String(), code
}

// ok runs a command that must succeed and returns what it printed.
func (t *cliSuite) ok(args ...string) string {
	out, errOut, code := t.hub(args...)
	t.Require().Zero(code, "hub %s: %s", strings.Join(args, " "), errOut)

	return out
}

// fails runs a command that must fail and returns what it said about it.
func (t *cliSuite) fails(args ...string) string {
	_, errOut, code := t.hub(args...)
	t.Require().Equal(1, code, "hub %s should fail", strings.Join(args, " "))

	return errOut
}

// ask opens the chat most tests work with: the session p1 of orbit asks for a staging deploy, in a chat that is
// also open in web-deploy.
func (t *cliSuite) ask() string {
	return t.ok("chat", "open", "--project", "orbit", "--id", "p1", "--with", "web-deploy", "--topic", "staging-deploy",
		"-m", "Please deploy 0.9.3 to staging.")
}

// --- the configuration and the projects

func (t *cliSuite) TestStandaloneBinaryCanStartAHubAndInstallItsSkill() {
	delete(t.env, "HUB_HOME")
	t.exe = filepath.Join(t.userDir, ".local", "bin", "hub")
	t.cwd = t.orbit()
	home := filepath.Join(t.userDir, ".agentic-hub")

	t.Contains(t.fails("check"), "hub init")
	t.Contains(t.ok("init"), home)
	t.Contains(t.ok("check"), "config.agentic-hub.dev.json")
	t.NoFileExists(filepath.Join(t.cwd, config.BaseFile))

	t.home = home
	t.local("config.agentic-hub.dev.json", t.projects())
	t.Equal(t.orbit()+"\n", t.ok("where", "orbit"))
	t.ok("skill", "install", "--user", "--agent", "codex")
	text := t.read(filepath.Join(t.userDir, ".agents", "skills", "agentic-hub", "SKILL.md"))
	t.Contains(text, `"`+filepath.ToSlash(t.exe)+`" --home "`+filepath.ToSlash(home)+`"`)
	t.Contains(t.fails("init"), "empty folder")
	t.Contains(t.ok("projects"), "orbit")
}

func (t *cliSuite) TestInitUsesExplicitHomeBeforeEnvironmentAndPreservesDiscoveryOrder() {
	t.env["HUB_HOME"] = filepath.Join(t.userDir, "shared hub")
	custom := t.T().TempDir()
	t.Contains(t.ok("init", "--home", custom), custom)
	t.NoDirExists(t.env["HUB_HOME"])
	t.Contains(t.ok("init"), t.env["HUB_HOME"])
	t.Contains(t.ok("check"), "config.agentic-hub.dev.json")

	delete(t.env, "HUB_HOME")
	t.ok("init")
	t.Contains(t.ok("projects"), "orbit", "the binary's own checkout still wins")
}

func (t *cliSuite) TestConfigPathsShowsOnlyTheSelectedFilesEvenWhenAProjectNeedsFixing() {
	t.env["HUB_ENV"] = "work"
	t.local("config.hub.work.json", map[string]config.Project{"orbit": {Path: "apps/orbit"}})

	out := t.ok("config", "paths")
	base := filepath.Join(t.home, config.BaseFile)
	local := filepath.Join(t.home, "config.hub.work.json")
	t.Equal("base:   "+base+"\nlocal:  "+local+"\n", out)
}

func (t *cliSuite) TestConfigPathsHonorsBothOverridesAndLeavesAMissingLocalFileAlone() {
	other := filepath.Join(t.userDir, "other hub")
	t.write(filepath.Join(other, config.BaseFile), baseJSON)
	t.env["HUB_ENV"] = "work"

	out := t.ok("config", "paths", "--home", other, "--env", "test")
	local := filepath.Join(other, "config.hub.test.json")
	t.Contains(out, filepath.Join(other, config.BaseFile))
	t.Contains(out, local+" (missing)")
	t.NoFileExists(local)
}

func (t *cliSuite) TestCheckPassesAndSaysWhatIsWorthKnowing() {
	out := t.ok("check")

	t.Contains(out, "configuration: config.json + config.hub.dev.json")
	t.Regexp(`ok\s+orbit\s+`, out)
	t.Regexp(`warn\s+web-deploy\s+.*no AGENTS\.md`, out)
	t.Contains(out, "projects: 2, problems: 0, warnings: 1")
}

func (t *cliSuite) TestCheckFailsWhenAFolderIsNotThere() {
	t.Require().NoError(os.Remove(t.server()))

	out, errOut, code := t.hub("check")

	t.Equal(1, code)
	t.Regexp(`FAIL\s+web-deploy\s+.*the folder does not exist`, out)
	t.Contains(out, "projects: 2, problems: 1, warnings: 0")
	t.Contains(errOut, "the check found 1 problem(s)")
}

func (t *cliSuite) TestCheckShowsEveryProblemOfTheConfiguration() {
	projects := t.projects()
	projects["orbit"] = config.Project{Path: "apps/orbit", Description: "A game.", Delegates: map[string]string{"deploy": "nobody"}}
	projects["web-deploy"] = config.Project{Path: "services/web-deploy"}
	t.local(localFile, projects)

	out, _, code := t.hub("check")

	t.Equal(1, code)
	t.Contains(out, `FAIL  projects.orbit.delegates.deploy: there is no project "nobody"`)
	t.Contains(out, "FAIL  projects.web-deploy.description: is empty")
	t.Contains(out, "problems: 2")
}

func (t *cliSuite) TestCheckOnAFreshCloneSaysHowToStart() {
	t.Require().NoError(os.Remove(filepath.Join(t.home, localFile)))

	out := t.ok("check")

	t.Contains(out, "warn  config.hub.dev.json does not exist")
	t.Contains(out, "config.example.json")
	t.Contains(out, "projects: 0, problems: 0, warnings: 1")
}

func (t *cliSuite) TestOtherCommandsRefuseAConfigurationThatIsNotValid() {
	t.local(localFile, map[string]config.Project{"orbit": {Path: "apps/orbit"}})

	said := t.fails("projects")

	t.Contains(said, "the configuration is not valid")
	t.Contains(said, "hub check")
	t.Contains(said, "projects.orbit.description: is empty")
}

func (t *cliSuite) TestProjectsListsEveryProject() {
	out := t.ok("projects")

	t.Regexp(`ID\s+FOLDER\s+WHAT IT IS`, out)
	t.Contains(out, t.orbit())
	t.Contains(out, "A browser game.")
	t.Contains(out, t.server())
}

func (t *cliSuite) TestShowTellsWhatTheHubKnowsAndWhereTheProjectSaysTheRest() {
	out := t.ok("show", "orbit")

	t.Regexp(`project:\s+orbit`, out)
	t.Contains(out, t.orbit())
	t.Regexp(`repository:\s+https://example\.com/orbit`, out)
	t.Regexp(`ask it about:\s+the game; the website`, out)
	t.Contains(out, filepath.Join(t.orbit(), config.RulesFile))
	t.Regexp(`rules priority:\s+project-wins-on-conflict \(the default\)`, out)
	t.Contains(out, config.ProjectWins.Meaning())
	t.Regexp(`delegates:\s+deploy -> web-deploy`, out)

	out = t.ok("show", "web-deploy")

	t.Contains(out, "no AGENTS.md in the folder")
	t.Regexp(`rules priority:\s+project-only\n`, out)
	t.NotContains(out, "repository:")
	t.NotContains(out, "delegates:")
}

func (t *cliSuite) TestWherePrintsTheFolderAndNothingElse() {
	t.Equal(t.orbit()+"\n", t.ok("where", "orbit"))
}

func (t *cliSuite) TestAProjectTheHubDoesNotKnow() {
	t.Contains(t.fails("where", "oribt"), `no project "oribt"; the projects are: orbit, web-deploy`)
	t.Contains(t.fails("show", "oribt"), `no project "oribt"`)
}

func (t *cliSuite) TestTheHubIsFoundWithoutBeingNamed() {
	delete(t.env, "HUB_HOME")

	t.Run("from a folder inside the hub", func() {
		delete(t.env, "HUB_HOME")
		t.cwd = filepath.Join(t.home, "docs")
		t.Require().NoError(os.MkdirAll(t.cwd, 0o750))
		t.Contains(t.ok("projects"), "orbit")
	})
	t.Run("from the folder of the binary, in any project", func() {
		delete(t.env, "HUB_HOME")
		t.cwd = t.orbit()
		t.Contains(t.ok("projects"), "orbit")
	})
	t.Run("with the flag", func() {
		delete(t.env, "HUB_HOME")
		t.exe = filepath.Join(t.userDir, "bin", "hub.exe")
		t.Contains(t.ok("--home", t.home, "projects"), "orbit")
	})
	t.Run("not at all", func() {
		delete(t.env, "HUB_HOME")
		t.exe = filepath.Join(t.userDir, "bin", "hub.exe")
		t.Contains(t.fails("projects"), "the hub's folder was not found")
	})
}

func (t *cliSuite) TestTheEnvironmentPicksTheLocalFile() {
	t.local("config.hub.work.json", map[string]config.Project{"office": {Path: "office", Description: "Another machine."}})

	t.Contains(t.ok("--env", "work", "projects"), "office")
	t.NotContains(t.ok("--env", "work", "projects"), "orbit")

	t.env["HUB_ENV"] = "work"
	t.Contains(t.ok("projects"), "office")
	t.Contains(t.ok("--env", "dev", "projects"), "orbit", "the flag wins over HUB_ENV")
}

// --- the chats

func (t *cliSuite) TestAChatOpenInTwoProjects() {
	out := t.ask()
	t.Contains(out, "opened: "+deployChat+"\n")
	t.Contains(out, filepath.Join(t.home, "chats", deployChat+".md"))
	t.Contains(out, "as:     orbit.p1\n")
	t.Contains(out, "no session is parked for this chat, so the message waits in it")

	t.now = t.now.Add(25 * time.Minute)
	out = t.ok("chat", "say", deployChat, "--project", "web-deploy", "--id", "e1", "-m", "Done: staging runs 0.9.3.")
	t.Contains(out, "added to: "+deployChat+"\n")
	t.Contains(out, "as:       web-deploy.e1\n")
	t.Contains(out, "no session is parked for this chat")

	t.Regexp(`CHAT\s+MESSAGES\s+LAST\s+BY`, t.ok("chat", "list"))
	t.Regexp(regexp.QuoteMeta(deployChat)+`\s+2\s+2026-12-08 22:05\s+web-deploy\.e1`, t.ok("chat", "list", "--for", "orbit"))

	text := t.ok("chat", "read", deployChat)
	t.Equal(t.read(filepath.Join(t.home, "chats", deployChat+".md")), text, "read prints the file as it is")
	t.Contains(text, "\nprojects: orbit, web-deploy\n")
	t.Contains(text, "## 2026-12-08T21:40:12+03:00 | orbit.p1\n\nPlease deploy 0.9.3 to staging.\n")
	t.Contains(text, "## 2026-12-08T22:05:12+03:00 | web-deploy.e1\n\nDone: staging runs 0.9.3.\n")
}

// Two sessions of one project talk with the commands any two sessions talk with.
func (t *cliSuite) TestTwoSessionsOfOneProjectTalkLikeAnyTwoSessions() {
	const reviewChat = "2026-12-08-orbit-parking-review"

	t.cwd = t.orbit()

	out := t.ok("chat", "open", "--id", "a", "--topic", "parking-review", "-m", "Please review the parking.")
	t.Contains(out, "opened: "+reviewChat+"\n")
	t.Contains(t.ok("chat", "read", reviewChat), "\nprojects: orbit\n")

	out = t.ok("park", "--id", "b")
	t.Contains(out, "parked: orbit.b, waiting up to 25m0s for news\n")
	t.Contains(out, "news: "+reviewChat+" (message 1)\n")

	t.ok("chat", "say", reviewChat, "--id", "b", "-m", "Two remarks.")
	t.ok("ack", reviewChat, "1", "--id", "b")
	t.Contains(t.ok("park", "--id", "a"), "news: "+reviewChat+" (message 2)\n", "the answer reaches the session that asked")

	t.Contains(t.ok("park", "--id", "b", "--wait", "0s"), "no news in 0s", "what a session wrote is no news to it")
	t.Contains(t.ok("park", "--project", "web-deploy", "--id", "e1", "--wait", "0s"), "no news in 0s",
		"and a project the chat is not open in does not read it")
	t.Zero(t.sleeps)
}

func (t *cliSuite) TestAMissedWakeupSurvivesAReplyAndTheFreshnessCutoffUntilAcknowledged() {
	t.ask()
	t.cwd = t.server()
	t.env["HUB_ID"] = "e1"
	first := t.ok("park", "--wait", "0s")
	t.Contains(first, "hub ack "+deployChat+" 1 --project web-deploy --id e1")
	t.Contains(t.fails("ack", deployChat, "bogus"), "positive")
	t.Contains(t.fails("ack", deployChat, "1", "--id", "e2"), "no notification")
	t.ok("chat", "say", deployChat, "-m", "Checking.")
	t.now = t.now.Add(48 * time.Hour)
	t.Contains(t.ok("park", "--wait", "0s"), "news: "+deployChat+" (message 1)")
	t.ok("chat", "say", deployChat, "--id", "e2", "-m", "Another question.")
	t.Contains(t.fails("ack", deployChat, "3"), "no notification")
	t.ok("ack", deployChat, "1")
	t.Contains(t.ok("park", "--wait", "0s"), "news: "+deployChat+" (message 3)")
	t.ok("ack", deployChat, "3")
	t.Contains(t.ok("park", "--wait", "0s"), "no news")
}

// Every session of the participating projects gets its own notification.
func (t *cliSuite) TestEveryParkedSessionGetsTheMessage() {
	t.ask()

	news := "news: " + deployChat + " (message 1)\n"

	t.Contains(t.ok("park", "--project", "web-deploy", "--id", "e1"), news)
	t.Contains(t.ok("park", "--project", "web-deploy", "--id", "e2"), news, "a second session of the same project")
	t.Contains(t.ok("park", "--project", "orbit", "--id", "p2"), news, "another session of the writer's project")
	t.Contains(t.ok("park", "--project", "orbit", "--id", "p1", "--wait", "0s"), "no news in 0s", "not the writer")
	t.ok("ack", deployChat, "1", "--project", "web-deploy", "--id", "e1")
	t.Contains(t.ok("park", "--project", "web-deploy", "--id", "e1", "--wait", "0s"), "no news in 0s")

	t.ok("chat", "say", deployChat, "--project", "web-deploy", "--id", "e2", "-m", "I take it.")
	t.ok("chat", "say", deployChat, "--project", "web-deploy", "--id", "e2", "-m", "Done.")

	t.Contains(t.ok("park", "--project", "web-deploy", "--id", "e1"), "news: "+deployChat+" (messages 2-3)\n")
}

// A writer does not have to know whether a project it names is its own.
func (t *cliSuite) TestNamingTheOwnProjectChangesNothing() {
	t.cwd = t.orbit()

	out := t.ok("chat", "open", "--id", "a", "--with", "orbit", "--topic", "parking-review", "-m", "Please review.")

	t.Contains(out, "opened: 2026-12-08-orbit-parking-review\n")
}

func (t *cliSuite) TestTheListOfChats() {
	t.Equal("no chats\n", t.ok("chat", "list"))

	t.ask()
	t.write(filepath.Join(t.home, "chats", "notes.md"), "not a chat")
	t.withBuildFarm()

	out, errOut, code := t.hub("chat", "list", "--for", "build-farm")
	t.Zero(code)
	t.Equal("no chats\n", out, "no chat is open in build-farm")
	t.Contains(errOut, "passed over notes.md")

	t.Contains(t.fails("chat", "list", "--for", "nobody"), `no project "nobody"`)
}

// withBuildFarm adds a third project to the hub of the test.
func (t *cliSuite) withBuildFarm() {
	t.local(localFile, map[string]config.Project{
		"orbit":      t.projects()["orbit"],
		"web-deploy": t.projects()["web-deploy"],
		"build-farm": {Path: "services/build-farm", Description: "A build worker."},
	})
}

// A session does not have to say who it is: the folder names its project, and its agent tool names the session.
func (t *cliSuite) TestTheWriterIsTheSessionOfTheFolderAndOfTheEnvironment() {
	t.cwd = filepath.Join(t.orbit(), "web", "lobby")
	t.Require().NoError(os.MkdirAll(t.cwd, 0o750))
	t.env["CLAUDE_CODE_SESSION_ID"] = "example-session-one"
	id := party.IDFrom("example-session-one")

	out := t.ok("chat", "open", "--with", "web-deploy", "--topic", "staging-deploy", "-m", "Please deploy.")
	t.Contains(out, "opened: "+deployChat+"\n")
	t.Contains(out, "as:     orbit."+id+"\n")

	t.Contains(t.ok("chat", "say", deployChat, "-m", "And the certificate."), "as:       orbit."+id+"\n",
		"every command of one session speaks as the same party")
	t.Contains(t.ok("park", "--wait", "0s"), "parked: orbit."+id+", ")

	t.env["CODEX_THREAD_ID"] = "another-tool"
	t.Contains(t.ok("chat", "say", deployChat, "-m", "Still me."), "as:       orbit."+id+"\n", "the first id that is set counts")

	t.env["HUB_ID"] = "dev-1"
	t.Contains(t.ok("chat", "say", deployChat, "-m", "Under a name I chose."), "as:       orbit.dev-1\n")
	t.Contains(t.ok("chat", "say", deployChat, "--id", "dev-2", "-m", "The flag wins."), "as:       orbit.dev-2\n")
}

func (t *cliSuite) TestAWriterMustBeASessionOfAProject() {
	open := []string{"chat", "open", "--with", "web-deploy", "--topic", "staging-deploy", "-m", "Please deploy."}

	t.Contains(t.fails(open...), "--project is missing, and this folder belongs to no project of the hub")

	t.cwd = t.orbit()
	t.Contains(t.fails(open...), "--id is missing, and the environment names no session")
	t.Contains(t.fails(append(open, "--id", "Not An ID")...), `id "Not An ID"`)
	t.Equal("no chats\n", t.ok("chat", "list"))
}

func (t *cliSuite) assignedID(out string) string {
	match := regexp.MustCompile(`Reuse --id ([a-z0-9-]+\.[a-z2-7]{12}) for this session`).FindStringSubmatch(out)
	t.Require().Len(match, 2, out)
	t.Contains(out, "parked: "+match[1]+",")

	return match[1]
}

func (t *cliSuite) TestSessionsWithoutAnIDGetSeparateReusableIDs() {
	t.cwd = t.orbit()

	first := t.assignedID(t.ok("park", "--wait", "0s"))
	second := t.assignedID(t.ok("park", "--wait", "0s"))
	t.NotEqual(first, second)
	t.Contains(t.ok("chat", "open", "--id", first, "--topic", "review", "-m", "Review this."), first)
	t.Contains(t.ok("park", "--id", first, "--wait", "0s"), "no news")
	t.Contains(t.ok("park", "--id", second, "--wait", "0s"), "news: ")
}

func (t *cliSuite) TestTheOpenCodeHookIdentifiesReadersIndependentlyOfTheirSharedProcess() {
	t.cwd = t.server()
	t.env["OPENCODE_SESSION_ID"] = "first-session"
	first := "web-deploy." + party.IDFrom("first-session")
	second := "web-deploy." + party.IDFrom("second-session")

	t.onSleep = func(n int) {
		switch n {
		case 1:
			t.env["OPENCODE_SESSION_ID"] = "second-session"
			t.Contains(t.ok("park", "--session", "Reviewer"), "news: "+deployChat)
			t.Contains(t.ok("ack", deployChat, "1"), second+" acknowledged")
			t.env["OPENCODE_SESSION_ID"] = "first-session"
		case 2:
			list := t.ok("parking")
			t.Contains(list, first)
			t.Contains(list, second)
			t.Contains(list, "opencode")
			t.Contains(t.ask(), "parked, and they get it now")
		}
	}

	t.Contains(t.ok("park", "--session", "Reviewer"), "news: "+deployChat)
	t.Contains(t.ok("park", "--wait", "0s"), "news: "+deployChat)
	t.Contains(t.ok("ack", deployChat, "1"), first+" acknowledged")
	t.Contains(t.ok("park", "--wait", "0s"), "no news")
	t.env["OPENCODE_SESSION_ID"] = "second-session"
	t.Contains(t.ok("park", "--wait", "0s"), "no news")
	t.env["HUB_ID"] = "chosen"
	t.Contains(t.ok("park", "--wait", "0s"), "parked: web-deploy.chosen,")
	t.Contains(t.ok("park", "--id", "manual", "--wait", "0s"), "parked: web-deploy.manual,")
}

func (t *cliSuite) TestAConflictingWaitGetsANewReaderWithoutChangingTheOriginalTicketOrDeadline() {
	t.cwd = t.server()

	var second string

	t.onSleep = func(n int) {
		switch n {
		case 1:
			out := t.ok("park", "--id", "web-deploy.dev", "--session", "Second")
			t.Contains(out, "web-deploy.dev already has an active wait")
			t.NotContains(out, "session deadline")
			second = t.assignedID(out)
			t.Contains(out, "news: "+deployChat)
			t.Contains(out, "hub ack "+deployChat+" 1 --project web-deploy --id "+strings.TrimPrefix(second, "web-deploy."))
			t.Contains(out, "hub chat say <chat> --id "+second)
			t.Contains(out, "hub park --id "+second)
			t.Contains(out, "hub unpark --id "+second)
			t.ok("ack", deployChat, "1", "--id", second)
		case 2:
			list := t.ok("parking")
			t.Regexp(`web-deploy\.dev\s+First\s+parked`, list)
			t.Regexp(`web-deploy\.[a-z2-7]{12}\s+Second\s+parked`, list)
			t.ask()
		}
	}

	out := t.ok("park", "1h", "--id", "dev", "--session", "First")
	t.Contains(out, "news: "+deployChat)
	t.Contains(out, "Reuse --id web-deploy.dev")
	t.Contains(t.ok("park", "--id", "dev", "--wait", "0s"), "session deadline")
	t.Contains(t.ok("park", "--id", second, "--wait", "0s"), "no news")
	t.ok("ack", deployChat, "1", "--id", "dev")
	t.Contains(t.ok("park", "--id", "dev", "--wait", "0s"), "no news")
}

func (t *cliSuite) TestOnlyAnOverlappingWaitChangesAnExistingIDRegardlessOfTheAgent() {
	t.cwd = t.orbit()
	t.env["HUB_ID"] = "original"
	t.onSleep = func(n int) {
		if n == 1 {
			out := t.ok("park", "--agent", "another-tool", "--wait", "0s")
			t.NotEqual("orbit.original", t.assignedID(out))
		}
	}
	t.Contains(t.ok("park", "--agent", "first-tool", "--wait", "1s"), "parked: orbit.original,")
	t.Contains(t.ok("park", "--agent", "another-tool", "--wait", "0s"), "parked: orbit.original,")
}

func (t *cliSuite) TestAChatIsOpenInProjectsOfTheHub() {
	t.Contains(t.fails("chat", "open", "--project", "orbit", "--id", "p1", "--with", "nobody", "--topic", "x", "-m", "hello"),
		`no project "nobody"`)
	t.Contains(t.fails("chat", "open", "--project", "stranger", "--id", "s1", "--with", "orbit", "--topic", "x", "-m", "hello"),
		`no project "stranger"`)

	t.ask()
	t.withBuildFarm()

	t.Contains(t.fails("chat", "say", "2026-12-08-orbit+web-deploy-other", "--project", "orbit", "--id", "p1", "-m", "hello"),
		"no such chat")
	t.Contains(t.fails("chat", "say", deployChat, "--project", "build-farm", "--id", "t1", "-m", "May I join?"),
		"is not open in build-farm")
}

func (t *cliSuite) TestOpeningTheSameChatAgainPointsToSay() {
	t.ask()

	_, errOut, code := t.hub("chat", "open", "--project", "orbit", "--id", "p2", "--with", "web-deploy", "--topic", "staging-deploy", "-m", "Again.")

	t.Equal(1, code)
	t.Contains(errOut, "the chat exists: "+deployChat)
	t.Contains(errOut, "hub chat say")
}

func (t *cliSuite) TestTheMessageComesFromTheFlagAFileOrTheInput() {
	t.ask()

	say := []string{"chat", "say", deployChat, "--project", "web-deploy", "--id", "e1"}
	file := filepath.Join(t.server(), "tmp", "answer.md")
	t.write(file, "From a file.\n\nWith two paragraphs.\n")

	t.ok(append(say, "--file", file)...)
	t.stdin = "From the input.\n"
	t.ok(append(say, "--file", "-")...)

	text := t.ok("chat", "read", deployChat)
	t.Contains(text, "\n\nFrom a file.\n\nWith two paragraphs.\n")
	t.Contains(text, "\n\nFrom the input.\n")

	t.Contains(t.fails(append(say, "-m", "text", "--file", file)...), "not both")
	t.Contains(t.fails(say...), "the message is missing")
	t.stdin = ""
	t.Contains(t.fails(append(say, "--file", "-")...), "the message is empty")
}

// --- the parking

func (t *cliSuite) TestAParkedSessionIsCalledByNewsThatWaits() {
	t.ask()

	out := t.ok("park", "--project", "web-deploy", "--id", "e1", "--session", "Release engineer", "--note", "waiting for deploys")

	t.Contains(out, "parked: web-deploy.e1, waiting up to 25m0s for news\n")
	t.Contains(out, "news: "+deployChat+" (message 1)\n")
	t.Contains(out, "hub chat read <chat>")
	t.Contains(out, "park again")
	t.NotContains(out, "orbit.p1", "who wrote it is in the chat, not in the call")
	t.Zero(t.sleeps)
	t.Regexp(`SESSION\s+NAME\s+AGENT\s+STATE\s+SINCE\s+NOTE`, t.ok("parking"))
	t.Regexp(`web-deploy\.e1\s+Release engineer\s+called\s+2026-12-08 21:40\s+waiting for deploys`, t.ok("parking"))
}

func (t *cliSuite) TestTheWriterLearnsWhichParkedSessionsGetTheMessage() {
	var whileParked string

	t.onSleep = func(n int) {
		if n == 2 {
			t.Regexp(`web-deploy\.e1\s+parked`, t.ok("parking"))
			whileParked = t.ask()
		}
	}

	out := t.ok("park", "--project", "web-deploy", "--id", "e1")

	t.Contains(whileParked, "parked, and they get it now: web-deploy.e1\n")
	t.Contains(out, "news: "+deployChat+" (message 1)\n")
	t.Equal(2, t.sleeps)
}

func (t *cliSuite) TestADurationSurvivesNewsAndShortWaitsAcrossMidnight() {
	t.cwd = t.server()
	t.env["HUB_ID"] = "reader"
	t.now = t.now.Add(2 * time.Hour)
	start := t.now
	t.ask()

	out := t.ok("park", "2h")
	t.Contains(out, "session deadline: 2026-12-09T01:40:12+03:00")
	t.Contains(out, "news: "+deployChat)
	t.now = t.now.Add(35 * time.Minute)
	t.ok("ack", deployChat, "1")
	t.Contains(t.ok("park", "--wait", "5m", "--every", "10m"), "no news in 5m0s")
	t.True(t.now.Equal(start.Add(40 * time.Minute)))
	t.NotContains(t.ok("park", "--id", "other", "--wait", "0s"), "session deadline")

	out = t.ok("park", "--every", "2h")
	t.Contains(out, "deadline reached")
	t.True(t.now.Equal(start.Add(2 * time.Hour)))
	t.NotContains(t.ok("park", "--wait", "0s"), "session deadline")
}

func (t *cliSuite) TestUntilUsesLocalTimeAndDoesNotRollOverAfterHandlingNews() {
	t.cwd = t.server()
	t.env["HUB_ID"] = "reader"
	t.ask()
	t.Contains(t.ok("park", "--until", "21:41"), "session deadline: 2026-12-08T21:41:00+03:00")
	t.now = t.now.Add(time.Minute)
	t.Contains(t.ok("park"), "deadline reached")
	t.Contains(t.ok("park", "--until", "21:41"), "deadline reached")
	t.Zero(t.sleeps)
	t.Contains(t.ok("park", "--wait", "0s"), "news: "+deployChat)
}

func (t *cliSuite) TestUnparkCancelsTheWindowAndKeepsPendingNews() {
	t.cwd = t.server()
	t.env["HUB_ID"] = "reader"
	t.ask()
	t.Contains(t.ok("park", "15m"), "news: "+deployChat)
	t.ok("unpark", "web-deploy.reader")
	t.Contains(t.ok("park"), "unparked:")
	out := t.ok("park", "--wait", "0s")
	t.NotContains(out, "session deadline")
	t.Contains(out, "news: "+deployChat)
}

func (t *cliSuite) TestShortTimeoutsLeaveTheSessionWindowCancellable() {
	t.cwd = t.server()
	t.env["HUB_ID"] = "reader"
	t.ok("park", "2h", "--wait", "0s")
	t.Contains(t.ok("unpark", "--all"), "between waits")
	t.Contains(t.ok("park"), "unparked:")
	t.ok("park", "2h", "--wait", "0s")
	t.Contains(t.ok("unpark"), "web-deploy.reader: unparked")
	t.NotContains(t.ok("park", "--wait", "0s"), "session deadline")
}

func (t *cliSuite) TestBadWindowsFailBeforeParking() {
	t.cwd = t.server()
	t.env["HUB_ID"] = "reader"
	t.Contains(t.fails("park", "2h", "--until", "03:00"), "either")
	t.Contains(t.fails("park", "2hours"), "positive")
	t.Contains(t.fails("park", "0s"), "positive")
	t.Contains(t.fails("park", "--until", "24:01"), "HH:MM")
	t.Contains(t.fails("park", "--until", "3:0"), "HH:MM")
	t.Equal("nobody is parked\n", t.ok("parking", "--all"))
}

func (t *cliSuite) TestAParkedSessionGivesUpAfterTheLimit() {
	out := t.ok("park", "--project", "web-deploy", "--id", "e1", "--wait", "10m", "--every", "5m")

	t.Contains(out, "no news in 10m0s. Park again to keep waiting.\n")
	t.Equal(2, t.sleeps)
	t.Equal("nobody is parked\n", t.ok("parking"))
	t.Regexp(`web-deploy\.e1\s+left`, t.ok("parking", "--all"))
}

// A chat that was forgotten wakes nobody: a session that was never in it gets only what is fresh.
func (t *cliSuite) TestAnOldChatCallsNobody() {
	t.ask()
	t.now = t.now.Add(48 * time.Hour)

	t.Contains(t.ok("park", "--project", "web-deploy", "--id", "e1", "--wait", "0s"), "no news in 0s")
	t.Contains(t.ok("park", "--project", "web-deploy", "--id", "e1", "--wait", "0s", "--fresh", "72h"),
		"news: "+deployChat+" (message 1)\n", "unless the session asks for older ones")
}

func (t *cliSuite) TestParkTakesTheProjectFromTheFolderAndTheIDFromTheEnvironment() {
	t.cwd = t.orbit()
	t.True(strings.HasPrefix(t.assignedID(t.ok("park", "--wait", "0s")), "orbit."))

	t.env["HUB_ID"] = "p12"
	t.Contains(t.ok("park", "--wait", "0s"), "parked: orbit.p12, ")

	t.cwd = t.root
	t.Contains(t.fails("park", "--wait", "0s"), "--project is missing")
	t.Contains(t.fails("park", "--project", "nobody", "--wait", "0s"), `no project "nobody"`)
}

// The ticket is how the hub finds a session later: it holds what the tools of the session know it by, and never
// a token.
func (t *cliSuite) TestAParkedSessionLeavesWhatItsToolsKnowItByAndNoToken() {
	t.env["CLAUDECODE"] = "1"
	t.env["CLAUDE_CODE_SESSION_ID"] = "abc-123"
	t.env["CLAUDE_CODE_MESSAGING_TOKEN"] = secret
	t.cwd = t.orbit()
	id := party.IDFrom("abc-123")

	t.ok("park", "--session", "Orbit developer", "--ref", "app=local:77", "--note", "waiting for the deploy", "--wait", "0s")

	journal := t.read(filepath.Join(t.home, "parking", "orbit", id+".jsonl"))
	t.Contains(journal, `"project":"orbit","id":"`+id+`","session":"Orbit developer","agent":"claude"`)
	t.Contains(journal, `"note":"waiting for the deploy"`)
	t.Contains(journal, `"refs":{"app":"local:77","claude-session":"abc-123"}`)
	t.NotContains(journal, secret)
	t.Regexp(`orbit\.`+id+`\s+Orbit developer\s+claude\s+left`, t.ok("parking", "--all", "--project", "orbit"))
	t.Equal("nobody is parked\n", t.ok("parking", "--all", "--project", "web-deploy"))

	t.Contains(t.fails("park", "--ref", "nonsense", "--wait", "0s"), "kind=value")
	t.Contains(t.fails("parking", "--project", "nobody"), `no project "nobody"`)
}

// --- unpark

func (t *cliSuite) TestASessionUnparksItself() {
	var said string

	t.onSleep = func(n int) {
		if n == 2 {
			said = t.ok("unpark", "--project", "web-deploy", "--id", "e1")
		}
	}

	out := t.ok("park", "--project", "web-deploy", "--id", "e1")

	t.Equal("web-deploy.e1: unparked; your hub park ends within a few seconds\nDo not park again until you are told to.\n", said)
	t.Contains(out, "unparked: you were asked at 2026-12-08 21:40 to stop waiting\n")
	t.Contains(out, "Do not park again until you are told to.\n")
	t.NotContains(out, "news:")
	t.Equal(2, t.sleeps, "the wait ended at its next look")
	t.Equal("nobody is parked\n", t.ok("parking"))
	t.Regexp(`web-deploy\.e1\s+left`, t.ok("parking", "--all"))
}

// A session that works on news has no wait to end: it says that it left.
func (t *cliSuite) TestASessionThatWorksOnNewsUnparksItselfByLeaving() {
	t.ask()
	t.ok("park", "--project", "web-deploy", "--id", "e1")
	t.ok("ack", deployChat, "1", "--project", "web-deploy", "--id", "e1")
	t.Regexp(`web-deploy\.e1\s+called`, t.ok("parking"))

	out := t.ok("unpark", "--project", "web-deploy", "--id", "e1")

	t.Equal("web-deploy.e1: unparked\nDo not park again until you are told to.\n", out)
	t.Regexp(`web-deploy\.e1\s+left`, t.ok("parking", "--all"))
	t.Contains(t.ok("park", "--project", "web-deploy", "--id", "e1", "--wait", "0s"), "no news in 0s", "told to park again, it parks")
	t.Contains(t.ok("unpark", "--project", "web-deploy", "--id", "e1"), "web-deploy.e1: is not parked\n")

	t.cwd = t.orbit()
	t.Contains(t.fails("unpark"), "--id is missing")
}

// One command ends the waiting of every session: the ones that wait, and the ones that work and would wait again.
func (t *cliSuite) TestEverySessionIsAskedToStopWaiting() {
	t.ask()
	t.ok("park", "--project", "web-deploy", "--id", "e1") // it is handed the request of orbit, and works on it

	var said string

	t.onSleep = func(n int) {
		if n == 1 {
			said = t.ok("unpark", "--all", "--reason", "review complete")
		}
	}

	unparked := "unparked: you were asked at 2026-12-08 21:40 to stop waiting: review complete\n"

	out := t.ok("park", "--project", "orbit", "--id", "p1") // the writer of the request: nothing is news to it

	t.Contains(said, "orbit.p1: stop requested, the current wait ends within a few seconds\n")
	t.Contains(said, "web-deploy.e1: stop requested, finishing work")
	t.Regexp(`web-deploy\.e1\s+finishing`, t.ok("parking"))
	t.Contains(out, unparked)
	t.Equal(1, t.sleeps)

	out = t.ok("park", "--project", "web-deploy", "--id", "e1")

	t.Contains(out, unparked)
	t.Contains(out, "Do not park again until you are told to.\n")
	t.Equal(1, t.sleeps, "it did not wait")

	t.onSleep = nil
	t.Contains(t.ok("park", "--project", "web-deploy", "--id", "e1", "--wait", "0s"), "news: "+deployChat, "unpark preserves pending news")
	t.ok("ack", deployChat, "1", "--project", "web-deploy", "--id", "e1")
	t.Contains(t.ok("park", "--project", "web-deploy", "--id", "e1", "--wait", "0s"), "no news in 0s", "told to park again, it parks")
	t.Equal("nobody is parked\n", t.ok("unpark", "--all"))
}

func (t *cliSuite) TestUnparkNamesSessionsAndProjects() {
	t.ask()
	t.ok("park", "--project", "web-deploy", "--id", "e1")
	t.ok("park", "--project", "web-deploy", "--id", "e2")
	t.ok("park", "--project", "orbit", "--id", "p2")

	out := t.ok("unpark", "web-deploy.e1", "orbit.nobody", "orbit.p1")

	t.Contains(out, "web-deploy.e1: stop requested, finishing work")
	t.Contains(out, "orbit.nobody: is not parked\n", "a session the parking never saw")
	t.Contains(out, "orbit.p1: is not parked\n", "a session that wrote and never parked")

	out = t.ok("unpark", "web-deploy")

	t.Contains(out, "web-deploy.e1: stop requested")
	t.Contains(out, "web-deploy.e2: stop requested")
	t.NotContains(out, "orbit")

	t.ok("ack", deployChat, "1", "--project", "orbit", "--id", "p2")
	t.Contains(t.ok("park", "--project", "orbit", "--id", "p2", "--wait", "0s"), "no news in 0s", "orbit was not asked")
	t.Contains(t.ok("park", "--project", "web-deploy", "--id", "e2"), "unparked: you were asked")
	t.Equal("nobody is parked\n", t.ok("unpark", "orbit"), "no session of orbit waits any more")

	t.Contains(t.fails("unpark", "nobody"), `no project "nobody"`)
	t.Contains(t.fails("unpark", "orbit.Not An ID"), `id "Not An ID"`)
	t.Contains(t.fails("unpark", "--all", "orbit"), "not both")
}

func (t *cliSuite) TestAReplyCanBeDeliveredWhileFinishingAfterEveryoneWasAskedToStop() {
	t.ask()
	t.ok("park", "--id", "web-deploy.e1")
	t.onSleep = func(n int) {
		if n == 1 {
			t.Contains(t.ok("unpark", "--all"), "Replies may still arrive")
			t.NotContains(t.ok("parking"), "orbit.p1")
			t.Regexp(`orbit\.p1\s+stopping`, t.ok("parking", "--all"))
			t.Regexp(`web-deploy\.e1\s+finishing`, t.ok("parking"))
			t.Contains(t.ok("chat", "say", deployChat, "--id", "web-deploy.e1", "-m", "Review complete."), "no session is parked")
		}
	}
	t.Contains(t.ok("park", "--id", "orbit.p1"), "unparked:")
	t.Contains(t.ok("ack", deployChat, "1", "--id", "web-deploy.e1"), "Run hub unpark --id web-deploy.e1")
	t.Equal("nobody is parked\n", t.ok("parking"))
	t.Regexp(`web-deploy\.e1\s+stopping`, t.ok("parking", "--all"))
	t.ok("unpark", "--id", "web-deploy.e1")
	t.Regexp(`web-deploy\.e1\s+left`, t.ok("parking", "--all"))
	t.Contains(t.ok("park", "--id", "orbit.p1", "--wait", "0s"), "news: "+deployChat+" (message 2)")
}

func (t *cliSuite) TestForceClosesFinishingSessionsAndKeepsTheNotificationForRecovery() {
	t.ask()
	t.ok("park", "1h", "--id", "web-deploy.e1")
	t.ok("unpark", "--all", "--reason", "review cancelled")
	t.Contains(t.ok("unpark", "--all"), "finishing")
	t.Contains(t.ok("unpark", "--all", "--force"), "hub session closed")
	t.Equal("nobody is parked\n", t.ok("parking"))
	t.Equal("nobody is parked\n", t.ok("unpark", "--all"))
	t.Regexp(`web-deploy\.e1\s+forced.*No reply is expected`, t.ok("parking", "--all"))
	out := t.ok("park", "--id", "web-deploy.e1")
	t.Contains(out, "review cancelled")
	t.Contains(out, "Forced stop")
	t.Zero(t.sleeps)
	t.Regexp(`web-deploy\.e1\s+left`, t.ok("parking", "--all"))
	out = t.ok("park", "--id", "web-deploy.e1", "--wait", "0s")
	t.Contains(out, "news: "+deployChat)
	t.NotContains(out, "session deadline")
}

func (t *cliSuite) TestFullIDsSelectOneProjectAndConflictsFailBeforeStoppingAnyone() {
	t.ask()
	t.ok("park", "--id", "web-deploy.e1")
	t.ok("park", "--id", "orbit.e1")
	t.Contains(t.fails("unpark", "--project", "orbit", "--id", "web-deploy.e1"), "conflicts")
	t.Contains(t.fails("unpark", "--id", "unknown.e1"), "no project")
	t.Contains(t.fails("unpark", "--id", "orbit.e1.more"), "id")
	t.Contains(t.fails("unpark", "--all", "--id", "orbit.e1"), "one target form")
	t.Contains(t.fails("unpark", "--force"), "requires")
	t.Contains(t.ok("unpark", "web-deploy.e1", "--force"), "hub session closed")
	t.Contains(t.ok("ack", deployChat, "1", "--id", "web-deploy.e1"), "Forced stop")
	t.Contains(t.ok("unpark", "--project", "web-deploy", "--id", "web-deploy.e1"), "web-deploy.e1: unparked")
	t.Regexp(`orbit\.e1\s+called`, t.ok("parking"))
	t.Contains(t.ok("unpark", "--project", "orbit", "--id", "e1"), "orbit.e1: unparked")
}

func (t *cliSuite) TestAnAcknowledgedSessionDoesNotRemainInActiveParking() {
	t.ask()
	t.ok("park", "--id", "web-deploy.e1")
	t.ok("ack", deployChat, "1", "--id", "web-deploy.e1")
	t.Contains(t.ok("unpark", "--all"), "no outstanding notifications")
	t.Equal("nobody is parked\n", t.ok("parking"))
	t.Contains(t.ok("park", "--id", "web-deploy.e1"), "unparked:")
}

func (t *cliSuite) TestForceByFullIDOnlyCancelsTheNamedFinishingSession() {
	t.ask()
	t.ok("park", "--id", "orbit.dev")
	t.ok("park", "--id", "web-deploy.dev")
	t.ok("unpark", "web-deploy.dev")
	out := t.ok("unpark", "--force", "--id", "web-deploy.dev", "--reason", "review cancelled")
	t.Contains(out, "web-deploy.dev: stop requested, hub session closed")
	t.NotContains(out, "orbit.dev")
	t.Regexp(`orbit\.dev\s+called`, t.ok("parking"))
	t.Regexp(`web-deploy\.dev\s+forced`, t.ok("parking", "--all"))
	out = t.ok("park", "--id", "web-deploy.dev")
	t.Contains(out, "review cancelled")
	t.Contains(out, "Forced stop")
	t.Contains(t.ok("park", "--id", "web-deploy.dev", "--wait", "0s"), "news: "+deployChat)
}

func (t *cliSuite) TestForceByShortIDReachesTheRunningWaitInTheSelectedProject() {
	t.cwd = t.orbit()
	t.onSleep = func(n int) {
		if n == 1 {
			t.Contains(t.ok("unpark", "--project", "web-deploy", "--id", "dev", "--force"), "hub session closed")
		}
	}
	t.Contains(t.ok("park", "--id", "web-deploy.dev"), "Forced stop")
	t.Equal(1, t.sleeps)
	t.ask()
	t.ok("park", "--id", "orbit.dev")
	t.Contains(t.ok("unpark", "--id", "dev", "--force"), "orbit.dev: stop requested")
}

func (t *cliSuite) TestForceRejectsConflictingOrImplicitSessionTargets() {
	t.cwd = t.orbit()
	t.env["HUB_ID"] = "dev"
	t.ask()
	t.ok("park")
	t.Contains(t.fails("unpark", "--force"), "requires")
	t.Contains(t.fails("unpark", "--force", "--all", "--id", "orbit.dev"), "--id")
	t.Contains(t.fails("unpark", "--force", "orbit", "--id", "dev"), "--id")
	t.Contains(t.fails("unpark", "--force", "--project", "web-deploy", "--id", "orbit.dev"), "conflicts")
	t.Regexp(`orbit\.dev\s+called`, t.ok("parking"))
}

func (t *cliSuite) TestForceNotifiesAWaitingSessionAndLeavesNewMessagesUnread() {
	t.onSleep = func(n int) {
		if n == 1 {
			t.ok("unpark", "--all", "--force", "--reason", "request cancelled")
			t.Equal("nobody is parked\n", t.ok("parking"))
			t.Contains(t.ask(), "no session is parked")
		}
	}
	out := t.ok("park", "--id", "web-deploy.e1")
	t.Contains(out, "request cancelled")
	t.Contains(out, "No reply is expected")
	t.NotContains(out, "news: ")
	t.Contains(t.ok("park", "--id", "web-deploy.e1", "--wait", "0s"), "news: "+deployChat)
}

// --- secrets

func (t *cliSuite) TestASecretGoesFromOneProjectToTheOtherAndIsNeverPrinted() {
	source := filepath.Join(t.server(), "secrets", "staging-token")
	t.write(source, secret)

	var printed []string

	printed = append(printed, t.ok("secret", "give", "--from", "web-deploy", "--to", "orbit", "--file", source))
	t.Contains(printed[0], "left for orbit: staging-token\n")
	t.Contains(printed[0], "hub secret take staging-token")

	printed = append(printed, t.ok("secret", "list", "--for", "orbit"))
	t.Regexp(`FOR\s+FROM\s+NAME\s+SINCE\s+BYTES`, printed[1])
	t.Regexp(`orbit\s+web-deploy\s+staging-token\s+2026-12-08 21:40\s+25`, printed[1])
	t.Equal("no secret waits\n", t.ok("secret", "list", "--for", "web-deploy"))

	t.cwd = t.orbit()
	target := filepath.Join(t.orbit(), "secrets", "staging-token")
	printed = append(printed, t.ok("secret", "take", "staging-token"))
	t.Contains(printed[2], "taken: "+target+"\n")

	t.Equal(secret, t.read(target), "the secret is in the secrets folder of the project that took it")
	t.Equal(secret, t.read(source), "and the project that gave it still has its own")
	t.Equal("no secret waits\n", t.ok("secret", "list"))
	t.NoDirExists(filepath.Join(t.home, "secrets", "drops", "orbit", "web-deploy"), "nothing of it stays in the hub")

	for _, text := range printed {
		t.NotContains(text, secret)
	}

	t.Contains(t.fails("secret", "take", "staging-token"), "no such drop")
}

func (t *cliSuite) TestASecretFromTheInputGoesWhereItIsAskedTo() {
	t.stdin = secret
	t.ok("secret", "give", "--from", "web-deploy", "--to", "orbit", "--name", "one-time-code", "--file", "-")
	target := filepath.Join(t.orbit(), "secrets", "codes", "otp")

	t.Contains(t.fails("secret", "take", "one-time-code", "--project", "orbit", "--into", filepath.Join(t.orbit(), "docs", "otp")),
		"not inside a folder named secrets")
	t.ok("secret", "take", "one-time-code", "--project", "orbit", "--from", "web-deploy", "--into", target)

	t.Equal(secret, t.read(target))
}

func (t *cliSuite) TestGiveChecksWhatItIsGiven() {
	source := filepath.Join(t.server(), "secrets", "token")
	t.write(source, secret)

	give := []string{"secret", "give", "--from", "web-deploy"}

	t.Contains(t.fails(append(give, "--to", "orbit")...), "--file is missing")
	t.Contains(t.fails(append(give, "--to", "nobody", "--file", source)...), `no project "nobody"`)
	t.Contains(t.fails(append(give, "--to", "orbit", "--file", filepath.Join(t.server(), "secrets", "missing"))...), "missing")
	t.stdin = secret
	said := t.fails(append(give, "--to", "orbit", "--file", "-")...)
	t.Contains(said, "name", "a secret from the input has no file name to be called by")
	t.NotContains(said, secret)
	t.Equal("no secret waits\n", t.ok("secret", "list"))
}

// --- the skill

func (t *cliSuite) TestTheSkillUsesLocalPaths() {
	out := t.ok("skill", "show")

	t.True(strings.HasPrefix(out, "---\nname: agentic-hub\ndescription: "), "the head an agent reads to pick the skill")
	t.Contains(out, "`"+filepath.ToSlash(t.home)+"`")
	t.Contains(out, `"`+filepath.ToSlash(t.exe)+`"`)
	t.NotContains(out, "{{")
	t.NotContains(out, `\`, "forward slashes only: every shell takes them")
}

func (t *cliSuite) TestTheSkillForEveryProjectOfTheUser() {
	target := filepath.Join(t.userDir, ".claude", "skills", "agentic-hub", "SKILL.md")

	out := t.ok("skill", "install", "--user")

	t.Equal("installed: "+target+"\n", out)
	t.Equal(t.ok("skill", "show"), t.read(target))
}

func (t *cliSuite) TestCodexCanUseTheHubIndependentlyAndBothCopiesCanBeRefreshed() {
	codex := filepath.Join(t.userDir, ".agents", "skills", "agentic-hub", "SKILL.md")
	claude := filepath.Join(t.userDir, ".claude", "skills", "agentic-hub", "SKILL.md")

	t.ok("skill", "install", "--user", "--agent", "codex")
	t.Equal(t.ok("skill", "show"), t.read(codex))
	t.NoDirExists(filepath.Join(t.userDir, ".claude"))

	t.exe = filepath.Join(t.home, "new", "hub.exe")
	t.ok("skill", "install", "--user", "--agent", "all")
	t.Equal(t.ok("skill", "show"), t.read(codex))
	t.Equal(t.read(codex), t.read(claude))
}

// A project stays free of the hub in its repository: the installed copy is on the ignore list of the clone.
func (t *cliSuite) TestTheSkillForOneProjectIsHiddenFromItsRepository() {
	exclude := filepath.Join(t.orbit(), ".git", "info", "exclude")
	t.write(exclude, "# local ignores") // no line end after the last line
	target := filepath.Join(t.orbit(), ".claude", "skills", "agentic-hub", "SKILL.md")

	out := t.ok("skill", "install", "--project", "orbit")

	t.Contains(out, "installed: "+target+"\n")
	t.Contains(out, "hidden from the project's repository: "+exclude+"\n")
	t.FileExists(target)
	t.Equal("# local ignores\n/.claude/skills/agentic-hub/\n", t.read(exclude))

	t.ok("skill", "install", "--project", "orbit")
	t.Equal("# local ignores\n/.claude/skills/agentic-hub/\n", t.read(exclude), "a second install adds no second line")

	t.ok("skill", "install", "--project", "orbit", "--agent", "all")
	t.ok("skill", "install", "--project", "orbit", "--agent", "codex")
	t.Equal("# local ignores\n/.claude/skills/agentic-hub/\n/.agents/skills/agentic-hub/\n", t.read(exclude))
	t.Equal(t.read(target), t.read(filepath.Join(t.orbit(), ".agents", "skills", "agentic-hub", "SKILL.md")))

	out = t.ok("skill", "install", "--project", "web-deploy")
	t.NotContains(out, "hidden", "a folder that is not a clone has no repository to hide from")
	t.FileExists(filepath.Join(t.server(), ".claude", "skills", "agentic-hub", "SKILL.md"))
}

func (t *cliSuite) TestAProjectCopyIsWrittenOnlyAfterTheExclusionSucceeds() {
	t.write(filepath.Join(t.orbit(), ".git", "info", "exclude", "blocked"), "")
	t.Contains(t.fails("skill", "install", "--project", "orbit", "--agent", "all"), "exclude")
	t.NoDirExists(filepath.Join(t.orbit(), ".agents"))
	t.NoDirExists(filepath.Join(t.orbit(), ".claude"))
}

func (t *cliSuite) TestTheSkillIntoAnyFolderAndOnlyOnePlaceAtATime() {
	dir := filepath.Join(t.userDir, "other-agent", "skills")

	t.ok("skill", "install", "--dir", dir)

	t.FileExists(filepath.Join(dir, "agentic-hub", "SKILL.md"))
	t.Contains(t.fails("skill", "install"), "say where, once")
	t.Contains(t.fails("skill", "install", "--user", "--project", "orbit"), "say where, once")
	t.Contains(t.fails("skill", "install", "--project", "nobody"), `no project "nobody"`)
	t.Contains(t.fails("skill", "install", "--user", "--agent", "other"), "choose codex, claude or all")
	t.Contains(t.fails("skill", "install", "--dir", dir, "--agent", "codex"), "agent")
}

// --- the rest

func (t *cliSuite) TestVersion() {
	t.True(strings.HasPrefix(t.ok("version"), "hub dev (unknown) go"))
}

func (t *cliSuite) TestWhatIsNotACommand() {
	t.Contains(t.fails("frobnicate"), "unknown command")
	t.Contains(t.fails("where"), "accepts 1 arg(s)")
}
