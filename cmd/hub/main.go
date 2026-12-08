// Command hub: the tool of the agentic hub (README.md). It answers where a project is and what it is for, checks
// the configuration, keeps the chats between projects and the parking where sessions wait, and installs the
// skill that teaches an agent to use all of that.
// The entry point only wires the process to the CLI: signals, arguments, output streams, exit code.
package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"github.com/Montesk/agentic-hub/internal/cli"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := cli.Execute(ctx, os.Args[1:], os.Stdout, os.Stderr)

	stop()
	os.Exit(code)
}
