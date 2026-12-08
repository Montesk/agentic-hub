package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"

	"github.com/Montesk/agentic-hub/internal/config"
)

const (
	baseJSON = `{
  "schemaVersion": 1,
  "name": "hub",
  "communication": {"type": "fs", "chatsDir": "chats", "parkingDir": "parking", "dropsDir": "secrets/drops"}
}`
	localFile  = "config.hub.dev.json"
	deployChat = "2026-12-08-orbit-to-web-deploy-staging-deploy"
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

// ask opens the chat most tests work with: orbit asks web-deploy for a staging deploy.
func (t *cliSuite) ask() string {
	return t.ok("chat", "open", "--from", "orbit", "--to", "web-deploy", "--topic", "staging-deploy",
		"--session", "orbit-12", "-m", "Please deploy 0.9.3 to staging.")
}

// --- the configuration and the projects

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

func (t *cliSuite) TestAChatBetweenTwoProjects() {
	out := t.ask()
	t.Contains(out, "opened: "+deployChat)
	t.Contains(out, filepath.Join(t.home, "chats", deployChat+".md"))
	t.Contains(out, "web-deploy: no session is parked, so the message waits in the chat")

	t.now = t.now.Add(25 * time.Minute)
	out = t.ok("chat", "say", deployChat, "--from", "web-deploy", "-m", "Done: staging runs 0.9.3.")
	t.Contains(out, "added to: "+deployChat)
	t.Contains(out, "orbit: no session is parked")

	t.Regexp(`CHAT\s+MESSAGES\s+LAST\s+BY`, t.ok("chat", "list"))
	t.Regexp(deployChat+`\s+2\s+2026-12-08 22:05\s+web-deploy`, t.ok("chat", "list", "--for", "orbit"))

	text := t.ok("chat", "read", deployChat)
	t.Equal(t.read(filepath.Join(t.home, "chats", deployChat+".md")), text, "read prints the file as it is")
	t.Contains(text, "## 2026-12-08T21:40:12+03:00 | orbit | session orbit-12\n\nPlease deploy 0.9.3 to staging.\n")
	t.Contains(text, "## 2026-12-08T22:05:12+03:00 | web-deploy\n\nDone: staging runs 0.9.3.\n")
}

func (t *cliSuite) TestTheListOfChats() {
	t.Equal("no chats\n", t.ok("chat", "list"))

	t.ask()
	t.write(filepath.Join(t.home, "chats", "notes.md"), "not a chat")
	t.local(localFile, map[string]config.Project{
		"orbit":      t.projects()["orbit"],
		"web-deploy": t.projects()["web-deploy"],
		"build-farm": {Path: "services/build-farm", Description: "A build worker."},
	})

	out, errOut, code := t.hub("chat", "list", "--for", "build-farm")
	t.Zero(code)
	t.Equal("no chats\n", out, "build-farm is in no chat")
	t.Contains(errOut, "passed over notes.md")

	t.Contains(t.fails("chat", "list", "--for", "nobody"), `no project "nobody"`)
}

func (t *cliSuite) TestTheWriterIsTheProjectOfTheFolder() {
	t.cwd = filepath.Join(t.orbit(), "web", "lobby")
	t.Require().NoError(os.MkdirAll(t.cwd, 0o750))

	out := t.ok("chat", "open", "--to", "web-deploy", "--topic", "staging-deploy", "-m", "Please deploy.")

	t.Contains(out, "opened: "+deployChat)
}

func (t *cliSuite) TestAWriterOutsideEveryProjectMustSayWhoItIs() {
	said := t.fails("chat", "open", "--to", "web-deploy", "--topic", "staging-deploy", "-m", "Please deploy.")

	t.Contains(said, "--from is missing, and this folder belongs to no project of the hub")
}

func (t *cliSuite) TestAChatIsBetweenProjectsOfTheHub() {
	t.Contains(t.fails("chat", "open", "--from", "orbit", "--to", "nobody", "--topic", "x", "-m", "hello"), `no project "nobody"`)
	t.Contains(t.fails("chat", "open", "--from", "stranger", "--to", "orbit", "--topic", "x", "-m", "hello"), `no project "stranger"`)

	t.ask()
	t.Contains(t.fails("chat", "say", "2026-12-08-orbit-to-web-deploy-other", "--from", "orbit", "-m", "hello"), "no such chat")
}

func (t *cliSuite) TestOpeningTheSameChatAgainPointsToSay() {
	t.ask()

	_, errOut, code := t.hub("chat", "open", "--from", "orbit", "--to", "web-deploy", "--topic", "staging-deploy", "-m", "Again.")

	t.Equal(1, code)
	t.Contains(errOut, "the chat exists: "+deployChat)
	t.Contains(errOut, "hub chat say")
}

func (t *cliSuite) TestTheMessageComesFromTheFlagAFileOrTheInput() {
	t.ask()

	say := []string{"chat", "say", deployChat, "--from", "web-deploy"}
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

func (t *cliSuite) TestHUBSESSIONNamesTheSessionOfAMessage() {
	t.env["HUB_SESSION"] = "orbit-7"

	t.ok("chat", "open", "--from", "orbit", "--to", "web-deploy", "--topic", "staging-deploy", "-m", "Please deploy.")

	t.Contains(t.ok("chat", "read", deployChat), "| orbit | session orbit-7\n")
}

// --- the parking

func (t *cliSuite) TestAParkedSessionIsCalledByAMessageThatWaits() {
	t.ask()

	out := t.ok("park", "--project", "web-deploy", "--session", "web-deploy-e1", "--note", "waiting for deploys")

	t.Contains(out, "parked: web-deploy / web-deploy-e1, waiting up to 25m0s for a message\n")
	t.Contains(out, "called: "+deployChat+" (message 1, from orbit)\n")
	t.Contains(out, "hub chat read <chat>")
	t.Contains(out, "park again")
	t.Zero(t.sleeps)
	t.Regexp(`PROJECT\s+SESSION\s+AGENT\s+STATE\s+SINCE\s+NOTE`, t.ok("parking"))
	t.Regexp(`web-deploy\s+web-deploy-e1\s+called\s+2026-12-08 21:40\s+waiting for deploys`, t.ok("parking"))
}

func (t *cliSuite) TestTheWriterLearnsThatAParkedSessionGetsTheMessage() {
	var whileParked string

	t.onSleep = func(n int) {
		if n == 2 {
			t.Regexp(`web-deploy\s+web-deploy-e1\s+parked`, t.ok("parking"))
			whileParked = t.ask()
		}
	}

	out := t.ok("park", "--project", "web-deploy", "--session", "web-deploy-e1")

	t.Contains(whileParked, "web-deploy: parked, one of them will be called: web-deploy-e1\n")
	t.Contains(out, "called: "+deployChat+" (message 1, from orbit)\n")
	t.Equal(2, t.sleeps)
}

func (t *cliSuite) TestAParkedSessionGivesUpAfterTheLimit() {
	out := t.ok("park", "--project", "web-deploy", "--session", "web-deploy-e1", "--wait", "10m", "--every", "5m")

	t.Contains(out, "nobody called in 10m0s. Park again to keep waiting.\n")
	t.Equal(2, t.sleeps)
	t.Equal("nobody is parked\n", t.ok("parking"))
	t.Regexp(`web-deploy\s+web-deploy-e1\s+left`, t.ok("parking", "--all"))
}

func (t *cliSuite) TestParkTakesTheProjectFromTheFolderAndTheNameFromHUBSESSION() {
	t.cwd = t.orbit()
	t.Contains(t.fails("park", "--wait", "0s"), "--session is missing")

	t.env["HUB_SESSION"] = "orbit-12"
	t.Contains(t.ok("park", "--wait", "0s"), "parked: orbit / orbit-12, ")

	t.cwd = t.root
	t.Contains(t.fails("park", "--wait", "0s"), "--project is missing")
	t.Contains(t.fails("park", "--project", "nobody", "--wait", "0s"), `no project "nobody"`)
}

// The ticket is how the hub finds a session later: it holds the ids of the session, and never a token.
func (t *cliSuite) TestAParkedSessionLeavesItsIDsAndNoToken() {
	t.env["CLAUDECODE"] = "1"
	t.env["CLAUDE_CODE_SESSION_ID"] = "abc-123"
	t.env["CLAUDE_CODE_MESSAGING_TOKEN"] = secret
	t.cwd = t.orbit()

	t.ok("park", "--session", "orbit-12", "--id", "app=local:77", "--note", "waiting for the deploy", "--wait", "0s")

	journal := t.read(filepath.Join(t.home, "parking", "orbit", "orbit-12.jsonl"))
	t.Contains(journal, `"project":"orbit","session":"orbit-12","agent":"claude"`)
	t.Contains(journal, `"note":"waiting for the deploy"`)
	t.Contains(journal, `"ids":{"app":"local:77","claude-session":"abc-123"}`)
	t.NotContains(journal, secret)
	t.Regexp(`orbit\s+orbit-12\s+claude\s+left`, t.ok("parking", "--all", "--project", "orbit"))
	t.Equal("nobody is parked\n", t.ok("parking", "--all", "--project", "web-deploy"))

	t.Contains(t.fails("park", "--session", "orbit-12", "--id", "nonsense", "--wait", "0s"), "kind=value")
	t.Contains(t.fails("parking", "--project", "nobody"), `no project "nobody"`)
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

	out = t.ok("skill", "install", "--project", "web-deploy")
	t.NotContains(out, "hidden", "a folder that is not a clone has no repository to hide from")
	t.FileExists(filepath.Join(t.server(), ".claude", "skills", "agentic-hub", "SKILL.md"))
}

func (t *cliSuite) TestTheSkillIntoAnyFolderAndOnlyOnePlaceAtATime() {
	dir := filepath.Join(t.userDir, "other-agent", "skills")

	t.ok("skill", "install", "--dir", dir)

	t.FileExists(filepath.Join(dir, "agentic-hub", "SKILL.md"))
	t.Contains(t.fails("skill", "install"), "say where, once")
	t.Contains(t.fails("skill", "install", "--user", "--project", "orbit"), "say where, once")
	t.Contains(t.fails("skill", "install", "--project", "nobody"), `no project "nobody"`)
}

// --- the rest

func (t *cliSuite) TestVersion() {
	t.True(strings.HasPrefix(t.ok("version"), "hub dev (unknown) go"))
}

func (t *cliSuite) TestWhatIsNotACommand() {
	t.Contains(t.fails("frobnicate"), "unknown command")
	t.Contains(t.fails("where"), "accepts 1 arg(s)")
}
