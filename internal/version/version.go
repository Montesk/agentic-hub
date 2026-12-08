// Package version holds what the binary was built from, so "which hub is this" traces back to git.
// Set at build time: -ldflags "-X .../internal/version.Version=v -X .../internal/version.Commit=sha".
package version

import "fmt"

var (
	// Version is the git describe of the build ("dev" for go run / go test).
	Version = "dev"
	// Commit is the full git commit of the build.
	Commit = "unknown"
)

// String is "hub <version> (<commit>)".
func String() string {
	return fmt.Sprintf("hub %s (%s)", Version, Commit)
}
