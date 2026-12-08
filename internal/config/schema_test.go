package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/stretchr/testify/suite"
)

// The tracked files in the root of the repository, seen from this package.
const repoRoot = "../.."

// schemaSuite keeps config.schema.json (what the IDE checks) and this package (what the tool checks) the same:
// the tool has no JSON Schema engine, so a key or a value added on one side only would go unnoticed.
type schemaSuite struct {
	suite.Suite
	schema map[string]any
}

func TestSchemaSuite(t *testing.T) {
	suite.Run(t, new(schemaSuite))
}

func (t *schemaSuite) SetupSuite() {
	data, err := os.ReadFile(filepath.Join(repoRoot, SchemaFile))
	t.Require().NoError(err)
	t.Require().NoError(json.Unmarshal(data, &t.schema))
}

// at walks into the schema: at("definitions", "project", "properties").
func (t *schemaSuite) at(path ...string) map[string]any {
	node := t.schema
	for _, key := range path {
		next, ok := node[key].(map[string]any)
		t.Require().True(ok, "the schema has no object at %s", strings.Join(path, "."))

		node = next
	}

	return node
}

func keysOf(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}

	sort.Strings(keys)

	return keys
}

// jsonKeys returns the json names of a struct's fields.
func jsonKeys(v any) []string {
	typ := reflect.TypeOf(v)

	keys := make([]string, 0, typ.NumField())
	for i := range typ.NumField() {
		name, _, _ := strings.Cut(typ.Field(i).Tag.Get("json"), ",")
		keys = append(keys, name)
	}

	sort.Strings(keys)

	return keys
}

func (t *schemaSuite) TestItIsDraft07() {
	t.Equal("http://json-schema.org/draft-07/schema#", t.schema["$schema"])
}

func (t *schemaSuite) TestItHasTheKeysOfTheCode() {
	t.Equal(jsonKeys(Config{}), keysOf(t.at("properties")), "the top level")
	t.Equal(jsonKeys(Project{}), keysOf(t.at("definitions", "project", "properties")), "a project")
	t.Equal(jsonKeys(Communication{}), keysOf(t.at("definitions", "communication", "properties")), "communication")
}

func (t *schemaSuite) TestItAllowsNoOtherKeys() {
	t.Equal(false, t.schema["additionalProperties"], "the top level")
	t.Equal(false, t.at("definitions", "project")["additionalProperties"], "a project")
	t.Equal(false, t.at("definitions", "communication")["additionalProperties"], "communication")
}

func (t *schemaSuite) TestItHasThePrioritiesOfTheCode() {
	var want []any
	for _, p := range RulesPriorities() {
		want = append(want, string(p))
	}

	t.Equal(want, t.at("definitions", "rulesPriority")["enum"])
}

func (t *schemaSuite) TestItHasTheIDPatternAndTheVersionOfTheCode() {
	t.Equal(IDPattern, t.at("definitions", "id")["pattern"])
	t.InDelta(SchemaVersion, t.at("properties", "schemaVersion")["const"], 0)
	t.Equal([]any{"fs"}, t.at("definitions", "communication", "properties", "type")["enum"])
}

// The two tracked configuration files must be what the tool accepts: config.json alone (a fresh clone), and the
// example as the local file of a new machine.
func (t *schemaSuite) TestTheTrackedFilesAreAValidHub() {
	home := t.T().TempDir()
	base, err := os.ReadFile(filepath.Join(repoRoot, BaseFile))
	t.Require().NoError(err)
	t.Require().NoError(os.WriteFile(filepath.Join(home, BaseFile), base, 0o600))

	fresh, err := Load(home, DefaultEnv)
	t.Require().NoError(err)
	t.Empty(fresh.Validate(), "config.json alone")

	example, err := os.ReadFile(filepath.Join(repoRoot, "config.example.json"))
	t.Require().NoError(err)
	t.Require().NoError(os.WriteFile(filepath.Join(home, fresh.LocalFile), example, 0o600))

	cfg, err := Load(home, DefaultEnv)
	t.Require().NoError(err)
	t.Empty(cfg.Validate(), "config.json with the example as the local file")
	t.NotEmpty(cfg.Projects)
	t.Equal("./"+SchemaFile, cfg.Schema, "the example points the IDE at the schema")
}
