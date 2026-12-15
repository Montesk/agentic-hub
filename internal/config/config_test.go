package config

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/suite"
)

// What config.json holds in these tests: the part that is the same on every machine.
const baseJSON = `{
  "schemaVersion": 1,
  "name": "hub",
  "defaultRulesPriority": "project-wins-on-conflict",
  "communication": {"type": "fs", "chatsDir": "chats", "parkingDir": "parking", "dropsDir": "secrets/drops"}
}`

// configSuite gives every test an empty hub folder; write puts a file into it.
type configSuite struct {
	suite.Suite
	home string
}

func TestConfigSuite(t *testing.T) {
	suite.Run(t, new(configSuite))
}

func (t *configSuite) SetupTest()    { t.home = t.T().TempDir() }
func (t *configSuite) SetupSubTest() { t.home = t.T().TempDir() }

func (t *configSuite) write(name, text string) {
	t.Require().NoError(os.WriteFile(filepath.Join(t.home, name), []byte(text), 0o600))
}

// valid is a configuration without problems: two projects under a root, one delegating to the other.
func (t *configSuite) valid() Config {
	return Config{
		SchemaVersion: SchemaVersion,
		Name:          "hub",
		Root:          t.home,
		Communication: &Communication{Type: "fs", ChatsDir: "chats", ParkingDir: "parking", DropsDir: "secrets/drops"},
		Projects: map[string]Project{
			"game":    {Path: "games/game", Description: "a game", Delegates: map[string]string{"deploy": "servers"}},
			"servers": {Path: "network/servers", Description: "the servers"},
		},
	}
}

func (t *configSuite) TestLoadReadsConfigJSONAloneOnAFreshClone() {
	t.write(BaseFile, baseJSON)

	cfg, err := Load(t.home, DefaultEnv)

	t.Require().NoError(err)
	t.False(cfg.HasLocal)
	t.Equal("config.hub.dev.json", cfg.LocalFile)
	t.Equal(t.home, cfg.Home)
	t.Empty(cfg.Projects)
	t.Empty(cfg.Validate())
}

func (t *configSuite) TestLoadLaysTheLocalFileOverConfigJSON() {
	t.write(BaseFile, baseJSON)
	t.write("config.hub.dev.json", `{
	  "schemaVersion": 1,
	  "root": "/home/me/projects",
	  "defaultRulesPriority": "ask-in-session",
	  "projects": {"game": {"path": "games/game", "description": "a game"}}
	}`)

	cfg, err := Load(t.home, DefaultEnv)

	t.Require().NoError(err)
	t.True(cfg.HasLocal)
	t.Equal("hub", cfg.Name, "a key only config.json has stays")
	t.Equal("chats", cfg.Communication.ChatsDir)
	t.Equal("/home/me/projects", cfg.Root, "a key only the local file has is added")
	t.Equal(AskInSession, cfg.DefaultRulesPriority, "a key both have: the local file wins")
	t.Equal([]string{"game"}, cfg.ProjectIDs())
	t.Empty(cfg.Validate())
}

func (t *configSuite) TestLoadTakesTheEnvironmentIntoTheNameOfTheLocalFile() {
	t.write(BaseFile, baseJSON)
	t.write("config.hub.work.json", `{"schemaVersion": 1, "root": "/work"}`)

	cfg, err := Load(t.home, "work")

	t.Require().NoError(err)
	t.Equal("config.hub.work.json", cfg.LocalFile)
	t.Equal("/work", cfg.Root)
}

func (t *configSuite) TestLoadNamesTheFileThatHasAnUnknownKey() {
	t.write(BaseFile, baseJSON)
	t.write("config.hub.dev.json", `{"schemaVersion": 1, "projects": {"game": {"path": "g", "description": "d", "stack": []}}}`)

	_, err := Load(t.home, DefaultEnv)

	t.Require().Error(err)
	t.Contains(err.Error(), "config.hub.dev.json")
	t.Contains(err.Error(), "stack")
}

func (t *configSuite) TestLoadRefusesWhatItCannotRead() {
	t.Run("no config.json", func() {
		_, err := Load(t.home, DefaultEnv)
		t.Require().ErrorIs(err, os.ErrNotExist)
	})
	t.Run("config.json is not JSON", func() {
		t.write(BaseFile, `{"schemaVersion": 1,`)
		_, err := Load(t.home, DefaultEnv)
		t.Require().Error(err)
		t.Contains(err.Error(), BaseFile)
	})
	t.Run("config.json has no name for the local file", func() {
		t.write(BaseFile, `{"schemaVersion": 1}`)
		_, err := Load(t.home, DefaultEnv)
		t.Require().Error(err)
		t.Contains(err.Error(), "name")
	})
	t.Run("an environment that would leave the folder", func() {
		t.write(BaseFile, baseJSON)
		_, err := Load(t.home, "../other")
		t.Require().Error(err)
		t.Contains(err.Error(), "environment")
	})
}

func (t *configSuite) TestLoadPassesOverAByteOrderMark() {
	t.write(BaseFile, "\xef\xbb\xbf"+baseJSON)

	cfg, err := Load(t.home, DefaultEnv)

	t.Require().NoError(err)
	t.Equal("hub", cfg.Name)
}

func (t *configSuite) TestAValidConfigurationHasNoProblems() {
	cfg := t.valid()
	t.Empty(cfg.Validate())
}

func (t *configSuite) TestValidateNamesEveryProblemByItsKey() {
	cases := []struct {
		name   string
		change func(c *Config)
		want   string
	}{
		{"another schema version", func(c *Config) { c.SchemaVersion = 2 }, "schemaVersion: this hub reads version 1"},
		{"no communication", func(c *Config) { c.Communication = nil }, "communication: is missing"},
		{"a kind of communication that does not exist", func(c *Config) { c.Communication.Type = "sqlite" }, `communication.type: only "fs"`},
		{"no folder for the chats", func(c *Config) { c.Communication.ChatsDir = " " }, "communication.chatsDir"},
		{"no folder for the parking", func(c *Config) { c.Communication.ParkingDir = "" }, "communication.parkingDir"},
		{"no folder for the drops", func(c *Config) { c.Communication.DropsDir = "" }, "communication.dropsDir"},
		{"a default priority that does not exist", func(c *Config) { c.DefaultRulesPriority = "hub-only" }, `defaultRulesPriority: "hub-only" is not one of`},
		{"a relative root", func(c *Config) { c.Root = "projects" }, `root: "projects" must be a full path`},
		{"a relative path without a root", func(c *Config) {
			c.Root = ""
			c.Projects["servers"] = Project{Path: "/srv/servers", Description: "a full path needs no root"}
		}, `projects.game.path: "games/game" is relative, so root must be set`},
		{"an id with a capital", func(c *Config) { c.Projects["Game"] = c.Projects["game"] }, "projects.Game: an id is"},
		{"an empty path", func(c *Config) { c.Projects["game"] = Project{Description: "a game"} }, "projects.game.path: is empty"},
		{"an empty description", func(c *Config) { c.Projects["servers"] = Project{Path: "s"} }, "projects.servers.description: is empty"},
		{"a priority that does not exist", func(c *Config) {
			c.Projects["servers"] = Project{Path: "s", Description: "d", RulesPriority: "mine"}
		}, `projects.servers.rulesPriority: "mine" is not one of`},
		{"a task handed to a project that does not exist", func(c *Config) {
			c.Projects["game"] = Project{Path: "g", Description: "d", Delegates: map[string]string{"deploy": "nobody"}}
		}, `projects.game.delegates.deploy: there is no project "nobody"`},
		{"a task handed to itself", func(c *Config) {
			c.Projects["game"] = Project{Path: "g", Description: "d", Delegates: map[string]string{"deploy": "game"}}
		}, "projects.game.delegates.deploy: a project cannot delegate to itself"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func() {
			cfg := t.valid()
			tc.change(&cfg)

			problems := cfg.Validate()

			t.Require().Len(problems, 1, "exactly the one problem: %v", problems)
			t.Contains(problems[0], tc.want)
		})
	}
}

func (t *configSuite) TestValidateReturnsAllProblemsAtOnce() {
	cfg := t.valid()
	cfg.SchemaVersion = 0
	cfg.Communication.Type = ""
	cfg.Projects["game"] = Project{}

	t.Len(cfg.Validate(), 4, "the version, the type, and the path and description of game")
}

func (t *configSuite) TestAProjectPathIsUnderTheRootUnlessItIsFull() {
	cfg := t.valid()
	elsewhere := filepath.Join(t.T().TempDir(), "elsewhere")
	cfg.Projects["far"] = Project{Path: elsewhere, Description: "outside the root"}

	under, err := cfg.ProjectPath("game")
	t.Require().NoError(err)
	t.Equal(filepath.Join(t.home, "games", "game"), under)

	full, err := cfg.ProjectPath("far")
	t.Require().NoError(err)
	t.Equal(elsewhere, full)
}

func (t *configSuite) TestAFullPathIsKnownInBothForms() {
	for _, path := range []string{"/home/me", `C:\Users\me`, "C:/Users/me", "c:/x"} {
		t.True(fullPath(path), path)
	}

	for _, path := range []string{"apps/orbit", "./orbit", "orbit", "", "C:orbit"} {
		t.False(fullPath(path), path)
	}
}

func (t *configSuite) TestAnUnknownProjectListsTheOnesThatExist() {
	cfg := t.valid()

	_, err := cfg.ProjectPath("orbit")

	t.Require().Error(err)
	t.Contains(err.Error(), `no project "orbit"`)
	t.Contains(err.Error(), "game, servers")
}

func (t *configSuite) TestProjectAtFindsTheProjectOfAFolder() {
	cfg := t.valid()
	cfg.Projects["tool"] = Project{Path: "games/game/tools/tool", Description: "a project inside the game"}

	id, ok := cfg.ProjectAt(filepath.Join(t.home, "games", "game", "web", "lobby"))
	t.True(ok)
	t.Equal("game", id, "a folder deep inside the project")

	id, ok = cfg.ProjectAt(filepath.Join(t.home, "games", "game"))
	t.True(ok)
	t.Equal("game", id, "the folder of the project itself")

	id, ok = cfg.ProjectAt(filepath.Join(t.home, "games", "game", "tools", "tool", "cmd"))
	t.True(ok)
	t.Equal("tool", id, "of two projects that hold the folder, the inner one")

	_, ok = cfg.ProjectAt(filepath.Join(t.home, "games", "game-old"))
	t.False(ok, "a folder whose name only starts like the project")

	_, ok = cfg.ProjectAt(t.home)
	t.False(ok, "the root itself belongs to no project")
}

func (t *configSuite) TestThePriorityOfAProject() {
	cfg := t.valid()
	cfg.Projects["servers"] = Project{Path: "s", Description: "d", RulesPriority: ProjectOnly}

	priority, isDefault := cfg.Priority("servers")
	t.Equal(ProjectOnly, priority)
	t.False(isDefault, "the project sets its own")

	priority, isDefault = cfg.Priority("game")
	t.Equal(ProjectWins, priority, "nothing set anywhere: the project's rules win, as before the hub")
	t.True(isDefault)

	cfg.DefaultRulesPriority = HubWins
	priority, isDefault = cfg.Priority("game")
	t.Equal(HubWins, priority, "the default of the configuration")
	t.True(isDefault)
}

func (t *configSuite) TestEveryPriorityHasAMeaning() {
	for _, p := range RulesPriorities() {
		t.True(p.Valid(), string(p))
		t.NotEmpty(p.Meaning(), string(p))
	}

	t.False(RulesPriority("hub-only").Valid())
}

func (t *configSuite) TestCheckDiskLooksAtEveryFolder() {
	cfg := t.valid()
	game := filepath.Join(t.home, "games", "game")
	t.Require().NoError(os.MkdirAll(game, 0o750))
	t.Require().NoError(os.WriteFile(filepath.Join(game, RulesFile), []byte("# rules"), 0o600))
	t.Require().NoError(os.MkdirAll(filepath.Join(t.home, "network", "servers"), 0o750)) // a folder without rules
	t.Require().NoError(os.WriteFile(filepath.Join(t.home, "a-file"), nil, 0o600))

	cfg.Projects["file"] = Project{Path: "a-file", Description: "not a folder"}
	cfg.Projects["gone"] = Project{Path: "nowhere", Description: "no such folder"}
	cfg.Projects["twin"] = Project{Path: "games/game", Description: "the folder of game again"}

	byID := map[string]Status{}
	for _, st := range cfg.CheckDisk() {
		byID[st.ID] = st
	}

	t.Len(byID, 5)
	t.Empty(byID["game"].Problems)
	t.Empty(byID["game"].Warnings)
	t.Equal(game, byID["game"].Path)
	t.Empty(byID["servers"].Problems)
	t.Equal([]string{"no AGENTS.md: the project has no rules of its own"}, byID["servers"].Warnings)
	t.Equal([]string{"it is a file, not a folder"}, byID["file"].Problems)
	t.Equal([]string{"the folder does not exist"}, byID["gone"].Problems)
	t.Equal([]string{"the same folder as game"}, byID["twin"].Problems)
}

func (t *configSuite) TestFindHomeLooksInTheFolderAndAboveIt() {
	t.write(BaseFile, baseJSON)
	t.False(IsHome(t.home), "config.json alone could belong to another application")
	t.write(SchemaFile, `{}`)
	t.True(IsHome(t.home))
	deep := filepath.Join(t.home, "build", "go")
	t.Require().NoError(os.MkdirAll(deep, 0o750))
	t.False(IsHome(deep), "only FindHome looks in parents")

	home, ok := FindHome(deep)
	t.True(ok)
	t.Equal(t.home, home)

	_, ok = FindHome(t.T().TempDir())
	t.False(ok, "a folder with no hub above it")
}

func (t *configSuite) TestTheFoldersOfChatsParkingAndDrops() {
	elsewhere := filepath.Join(t.T().TempDir(), "parking")
	loaded := Loaded{Home: t.home, Config: Config{Communication: &Communication{
		ChatsDir: "data/chats", ParkingDir: elsewhere, DropsDir: "secrets/drops",
	}}}

	t.Equal(filepath.Join(t.home, "data", "chats"), loaded.ChatsDir(), "a relative folder is under the hub")
	t.Equal(elsewhere, loaded.ParkingDir(), "a full path stays")
	t.Equal(filepath.Join(t.home, "secrets", "drops"), loaded.DropsDir())
}
