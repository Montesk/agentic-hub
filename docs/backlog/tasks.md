# Backlog

See the [release plan](releases.md) for the scope of each version. Command names and flags
below are proposals unless the text describes current behavior.

## Fixes

- [x] **Match the installed skill to the platform.** On macOS and Linux the generated
  skill now shows a Unix shell command. On Windows it shows a PowerShell command.
- [x] **Make stop requests visible.** A graceful stop distinguishes sessions finishing
  work from those that have stopped waiting. `hub unpark --all --force` closes hub sessions
  immediately and signals cancellation. `--id` accepts both `abc123` and `orbit.abc123`.
  See [stop waiting](../../README.md#stop-waiting).
- [x] **Cancel one session by ID (0.1.2).** Accept `--force` with either a full
  `--id` or a short ID and its project. Preserve the stop notice for the targeted agent.
- [ ] **Prevent session ID collisions in OpenCode (0.1.2).** Two OpenCode sessions parked
  in the same project using the same ID. The second appeared to replace the first, and the
  user had to inspect debug output to understand why. Sessions with the same full ID share
  a parking journal and acknowledgment history.

  Check which stable identifiers OpenCode provides. When the hub cannot detect one, guide
  agents to choose distinct IDs and reuse them across commands. Detect a second active wait
  for the same ID and explain how to resolve the conflict without disturbing the first wait.
  Verify that two sessions can park concurrently and acknowledge the same message independently.

  Until then, assign each session a unique `--id` within the project and keep using it on
  that session's commands. The `--session` flag sets a display name only.

## Release preparation

- [x] **Install on Windows.** Offer a Windows download and document how to make `hub`
  available in PowerShell and Git Bash while keeping an existing hub's data.
- [x] **Pass CLI arguments through Make.** Support `make unpark ARGS=--all` and document
  how to pass multiple arguments and when to use the installed CLI directly.

## Feature requests

- [ ] **Describe projects.** Add a `--describe` option that lists each project's name,
  description and location. A verbose option (`-v`) should show the full project configuration.
- [ ] **Set up projects from the CLI.** Plan a small set of configuration commands so users
  can register projects after installation without editing JSON by hand. Consider `--config`
  with subcommands. Keep any interactive prompts optional so scripts can use the same commands
  and a future UI can reuse the underlying operations.
- [ ] **Show which configuration is active.** Add a way to print the paths of the configuration
  files in use. Document how to set `HUB_HOME` persistently and how to try another location
  for one command with `--home`.
- [ ] **Update an installed hub.** Add an update command that compares the installed and target
  versions, downloads the new binary and applies any required migrations to configuration
  and local data.
