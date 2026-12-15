// Package version holds what the binary was built from, so "which hub is this" traces back to git.
// Set at build time: -ldflags "-X .../internal/version.Version=v -X .../internal/version.Commit=sha".
package version

import (
	"fmt"
	"runtime/debug"
)

var (
	// Version is the git describe of the build ("dev" for go run / go test).
	Version = "dev"
	// Commit is the full git commit of the build.
	Commit = "unknown"
)

// go install module@version records the version in the binary without our linker flags.
func buildVersion(moduleVersion string) string {
	if Version == "dev" && moduleVersion != "" && moduleVersion != "(devel)" {
		return moduleVersion
	}

	return Version
}

// String is "hub <version> (<commit>)".
func String() string {
	v := Version
	if info, ok := debug.ReadBuildInfo(); ok {
		v = buildVersion(info.Main.Version)
	}

	return fmt.Sprintf("hub %s (%s)", v, Commit)
}
