// Package config reads the hub's configuration. config.json is tracked and the same on every machine. The local
// file config.<name>.<env>.json is git-ignored and holds what belongs to one machine: the root folder and the
// projects. The local file is laid over config.json: a key of the local file replaces the same key of config.json.
package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

const (
	// BaseFile is the tracked part of the configuration, in the hub's folder.
	BaseFile = "config.json"
	// SchemaFile is the JSON Schema (draft-07) of both files; the IDE checks them against it.
	SchemaFile = "config.schema.json"
	// SchemaVersion is the only version this code reads.
	SchemaVersion = 1
	// DefaultEnv names the local file when neither --env nor HUB_ENV is set.
	DefaultEnv = "dev"
	// RulesFile is where a project keeps its rules for agents.
	RulesFile = "AGENTS.md"
	// IDPattern is the form of a project id, of the hub's name and of an environment: lower-case words and
	// digits joined by dashes. The schema has the same pattern.
	IDPattern = `^[a-z0-9][a-z0-9-]*$`
)

var (
	idRe = regexp.MustCompile(IDPattern)
	// A Windows path with its drive, such as C:/Users or C:\Users.
	driveRe = regexp.MustCompile(`^[A-Za-z]:[\\/]`)
)

// ValidID reports whether s can be a project id.
func ValidID(s string) bool { return idRe.MatchString(s) }

// RulesPriority says which rules an agent follows in a project when the hub's rules and the project's own
// rules disagree.
type RulesPriority string

// The priorities. A project without rules of its own simply follows the hub's.
const (
	HubWins      RulesPriority = "hub-wins-on-conflict"
	ProjectWins  RulesPriority = "project-wins-on-conflict"
	ProjectOnly  RulesPriority = "project-only"
	AskInSession RulesPriority = "ask-in-session"
)

// RulesPriorities lists the allowed values, in the order of the schema.
func RulesPriorities() []RulesPriority {
	return []RulesPriority{HubWins, ProjectWins, ProjectOnly, AskInSession}
}

// Meaning explains a priority in one sentence; it is empty for a value that does not exist.
func (p RulesPriority) Meaning() string {
	switch p {
	case HubWins:
		return "the hub's rules and the project's both apply; where they disagree, the hub's rule is followed"
	case ProjectWins:
		return "the hub's rules and the project's both apply; where they disagree, the project's rule is followed"
	case ProjectOnly:
		return "only the project's own rules apply; the hub's are not used there"
	case AskInSession:
		return "where the hub's rules and the project's disagree, the agent asks the user; the answer holds for that session"
	}

	return ""
}

// Valid reports whether p is one of RulesPriorities.
func (p RulesPriority) Valid() bool { return p.Meaning() != "" }

// Config is the shape of both files and of the two merged. The json names are the keys of the schema.
type Config struct {
	Schema               string             `json:"$schema,omitempty"`
	SchemaVersion        int                `json:"schemaVersion"`
	Name                 string             `json:"name,omitempty"`
	Repository           string             `json:"repository,omitempty"`
	Root                 string             `json:"root,omitempty"`
	DefaultRulesPriority RulesPriority      `json:"defaultRulesPriority,omitempty"`
	Communication        *Communication     `json:"communication,omitempty"`
	Projects             map[string]Project `json:"projects,omitempty"`
}

// Communication says how agents of different projects reach each other. Today: files (type "fs") in three
// folders: the chats (internal/chat), the parking where sessions wait (internal/parking), and the drops where
// a secret waits for the project it is handed to (internal/drop).
type Communication struct {
	Type       string `json:"type"`
	ChatsDir   string `json:"chatsDir"`
	ParkingDir string `json:"parkingDir"`
	DropsDir   string `json:"dropsDir"`
}

// Project is what the hub knows about one project: only what the project cannot say about itself.
// Everything else (stack, rules, how to build) is in the project's own README.md and AGENTS.md at Path.
type Project struct {
	Path          string            `json:"path"`
	Repository    string            `json:"repository,omitempty"`
	Description   string            `json:"description"`
	Purposes      []string          `json:"purposes,omitempty"`
	RulesPriority RulesPriority     `json:"rulesPriority,omitempty"`
	Delegates     map[string]string `json:"delegates,omitempty"`
}

// Loaded is the merged configuration and where it came from.
type Loaded struct {
	Config
	Home      string // the hub's folder
	LocalFile string // the name of the local file: config.<name>.<env>.json
	HasLocal  bool   // false: the local file does not exist, so only config.json was read
}

// LocalFileName is config.<name>.<env>.json.
func LocalFileName(name, env string) string {
	return "config." + name + "." + env + ".json"
}

// Load reads config.json from home and lays the local file of env over it. It checks the shape of each file (an
// unknown key is an error) but not the content: that is Validate.
func Load(home, env string) (*Loaded, error) {
	if !ValidID(env) {
		return nil, fmt.Errorf("environment %q: use lower-case letters, digits and dashes", env)
	}

	merged, err := readFile(filepath.Join(home, BaseFile))
	if err != nil {
		return nil, err
	}

	var name string
	if raw, ok := merged["name"]; ok {
		if err := json.Unmarshal(raw, &name); err != nil {
			return nil, fmt.Errorf("%s: name: %w", BaseFile, err)
		}
	}

	if !ValidID(name) {
		return nil, fmt.Errorf("%s: name %q: it names the local file, so use lower-case letters, digits and dashes", BaseFile, name)
	}

	out := &Loaded{Home: home, LocalFile: LocalFileName(name, env)}

	local, err := readFile(filepath.Join(home, out.LocalFile))
	switch {
	case errors.Is(err, os.ErrNotExist):
		// A fresh clone: config.json alone is a valid, empty hub.
	case err != nil:
		return nil, err
	default:
		out.HasLocal = true

		for key, value := range local {
			merged[key] = value
		}
	}

	data, err := json.Marshal(merged)
	if err != nil {
		return nil, fmt.Errorf("merge %s and %s: %w", BaseFile, out.LocalFile, err)
	}

	if err := json.Unmarshal(data, &out.Config); err != nil {
		return nil, fmt.Errorf("merge %s and %s: %w", BaseFile, out.LocalFile, err)
	}

	return out, nil
}

// readFile reads one configuration file strictly and returns its top-level keys.
func readFile(path string) (map[string]json.RawMessage, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}

	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf")) // a byte order mark, as some Windows editors write
	name := filepath.Base(path)

	strict := json.NewDecoder(bytes.NewReader(data))
	strict.DisallowUnknownFields()

	var shape Config
	if err := strict.Decode(&shape); err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}

	var keys map[string]json.RawMessage
	if err := json.Unmarshal(data, &keys); err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}

	return keys, nil
}

// Validate checks the content of the merged configuration without touching the disk and returns every problem,
// each as one line that names the key.
func (c *Config) Validate() []string {
	var problems []string

	add := func(format string, args ...any) {
		problems = append(problems, fmt.Sprintf(format, args...))
	}

	if c.SchemaVersion != SchemaVersion {
		add("schemaVersion: this hub reads version %d, the configuration says %d", SchemaVersion, c.SchemaVersion)
	}

	if c.Communication == nil {
		add("communication: is missing")
	} else {
		if c.Communication.Type != "fs" {
			add(`communication.type: only "fs" (files) exists, the configuration says %q`, c.Communication.Type)
		}

		if strings.TrimSpace(c.Communication.ChatsDir) == "" {
			add("communication.chatsDir: name the folder of the chats")
		}

		if strings.TrimSpace(c.Communication.ParkingDir) == "" {
			add("communication.parkingDir: name the folder of the parking")
		}

		if strings.TrimSpace(c.Communication.DropsDir) == "" {
			add("communication.dropsDir: name the folder of the drops")
		}
	}

	if c.DefaultRulesPriority != "" && !c.DefaultRulesPriority.Valid() {
		add("defaultRulesPriority: %q is not one of: %s", c.DefaultRulesPriority, priorityNames())
	}

	if c.Root != "" && !fullPath(c.Root) {
		add("root: %q must be a full path", c.Root)
	}

	for _, id := range c.ProjectIDs() {
		p := c.Projects[id]
		if !ValidID(id) {
			add("projects.%s: an id is lower-case letters, digits and dashes", id)
		}

		switch {
		case strings.TrimSpace(p.Path) == "":
			add("projects.%s.path: is empty", id)
		case c.Root == "" && !fullPath(p.Path):
			add("projects.%s.path: %q is relative, so root must be set", id, p.Path)
		}

		if strings.TrimSpace(p.Description) == "" {
			add("projects.%s.description: is empty", id)
		}

		if p.RulesPriority != "" && !p.RulesPriority.Valid() {
			add("projects.%s.rulesPriority: %q is not one of: %s", id, p.RulesPriority, priorityNames())
		}

		for _, task := range sortedKeys(p.Delegates) {
			target := p.Delegates[task]
			switch {
			case strings.TrimSpace(task) == "":
				add("projects.%s.delegates: a task has no name", id)
			case target == id:
				add("projects.%s.delegates.%s: a project cannot delegate to itself", id, task)
			default:
				if _, ok := c.Projects[target]; !ok {
					add("projects.%s.delegates.%s: there is no project %q", id, task, target)
				}
			}
		}
	}

	return problems
}

// ProjectIDs returns the ids in alphabetical order.
func (c *Config) ProjectIDs() []string {
	return sortedKeys(c.Projects)
}

// Project returns one project. The error for an unknown id lists the ids that exist.
func (c *Config) Project(id string) (Project, error) {
	p, ok := c.Projects[id]
	if !ok {
		known := strings.Join(c.ProjectIDs(), ", ")
		if known == "" {
			known = "none yet"
		}

		return Project{}, fmt.Errorf("no project %q; the projects are: %s", id, known)
	}

	return p, nil
}

// ProjectPath returns the full path of a project's folder. A relative path of the configuration is under root.
func (c *Config) ProjectPath(id string) (string, error) {
	p, err := c.Project(id)
	if err != nil {
		return "", err
	}

	path := filepath.FromSlash(p.Path)
	if !fullPath(p.Path) {
		path = filepath.Join(filepath.FromSlash(c.Root), path)
	}

	return filepath.Clean(path), nil
}

// ProjectAt returns the project whose folder holds dir. With one project inside another, it is the inner one.
func (c *Config) ProjectAt(dir string) (string, bool) {
	best, bestLen := "", -1

	for _, id := range c.ProjectIDs() {
		path, err := c.ProjectPath(id)
		if err != nil {
			continue
		}

		rel, err := filepath.Rel(path, dir)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			continue
		}

		if len(path) > bestLen {
			best, bestLen = id, len(path)
		}
	}

	return best, best != ""
}

// Priority returns the rules priority of a project and whether it is the default (the project sets none).
// The default is the configuration's defaultRulesPriority, and without it the project's rules win.
func (c *Config) Priority(id string) (RulesPriority, bool) {
	if p := c.Projects[id].RulesPriority; p != "" {
		return p, false
	}

	if c.DefaultRulesPriority != "" {
		return c.DefaultRulesPriority, true
	}

	return ProjectWins, true
}

// ChatsDir is the full path of the folder with the chats.
func (l *Loaded) ChatsDir() string {
	if l.Communication == nil {
		return l.under("")
	}

	return l.under(l.Communication.ChatsDir)
}

// ParkingDir is the full path of the folder where sessions wait.
func (l *Loaded) ParkingDir() string {
	if l.Communication == nil {
		return l.under("")
	}

	return l.under(l.Communication.ParkingDir)
}

// DropsDir is the full path of the folder where a secret waits for the project it is handed to.
func (l *Loaded) DropsDir() string {
	if l.Communication == nil {
		return l.under("")
	}

	return l.under(l.Communication.DropsDir)
}

// under resolves a folder of the configuration: a relative one is under the hub's folder.
func (l *Loaded) under(dir string) string {
	if fullPath(dir) {
		return filepath.Clean(filepath.FromSlash(dir))
	}

	return filepath.Join(l.Home, filepath.FromSlash(dir))
}

// Status is what the disk says about one project.
type Status struct {
	ID       string
	Path     string
	Problems []string // the check fails
	Warnings []string // worth knowing, the check passes
}

// CheckDisk looks at each project's folder: it exists, it is a folder, no other project has it, and it has rules.
func (c *Config) CheckDisk() []Status {
	var out []Status

	holder := map[string]string{} // folder -> the first project that has it

	for _, id := range c.ProjectIDs() {
		st := Status{ID: id}

		path, err := c.ProjectPath(id)
		if err != nil {
			st.Problems = append(st.Problems, err.Error())
			out = append(out, st)

			continue
		}

		st.Path = path

		key := strings.ToLower(path) // Windows folders do not differ by case
		if first, taken := holder[key]; taken {
			st.Problems = append(st.Problems, "the same folder as "+first)
		} else {
			holder[key] = id
		}

		info, err := os.Stat(path)
		switch {
		case errors.Is(err, os.ErrNotExist):
			st.Problems = append(st.Problems, "the folder does not exist")
		case err != nil:
			st.Problems = append(st.Problems, err.Error())
		case !info.IsDir():
			st.Problems = append(st.Problems, "it is a file, not a folder")
		default:
			if _, err := os.Stat(filepath.Join(path, RulesFile)); err != nil {
				st.Warnings = append(st.Warnings, "no "+RulesFile+": the project has no rules of its own")
			}
		}

		out = append(out, st)
	}

	return out
}

// IsHome recognizes a hub by the pair of configuration files in that folder.
func IsHome(dir string) bool {
	return isFile(filepath.Join(dir, BaseFile)) && isFile(filepath.Join(dir, SchemaFile))
}

// FindHome returns the hub's folder: the first of start and its parents that holds config.json and its schema.
func FindHome(start string) (string, bool) {
	dir, err := filepath.Abs(start)
	if err != nil {
		return "", false
	}

	for {
		if IsHome(dir) {
			return dir, true
		}

		parent := filepath.Dir(dir)
		if parent == dir {
			return "", false
		}

		dir = parent
	}
}

// fullPath reports whether a path of the configuration is a full one. It knows both forms, /home/me and
// C:/Users/me, on every system: the example file and the tests must mean the same on Windows and on Linux.
func fullPath(path string) bool {
	return filepath.IsAbs(filepath.FromSlash(path)) || strings.HasPrefix(path, "/") || driveRe.MatchString(path)
}

func isFile(path string) bool {
	info, err := os.Stat(path)

	return err == nil && !info.IsDir()
}

func priorityNames() string {
	names := make([]string, 0, len(RulesPriorities()))
	for _, p := range RulesPriorities() {
		names = append(names, string(p))
	}

	return strings.Join(names, ", ")
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}

	sort.Strings(keys)

	return keys
}
