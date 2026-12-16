# Backlog

See the [release plan](releases.md) for the scope of each version. Command names and flags
below are proposals unless the text describes current behavior.

## Fixes

- [ ] **Match the installed skill to the platform.** On macOS, an agent using GLM flagged
  the PowerShell example in the generated skill. Show Unix shell instructions on macOS and
  Linux and keep the PowerShell example on Windows.
- [ ] **Make it clear when all sessions have stopped waiting.** After `hub unpark --all`,
  a session that already received news can remain listed as `called`. It checks the stop
  request the next time it parks. The active list should reflect that it has stopped waiting.
  If the hub must keep such a session active, provide `hub unpark --all --force`.

  The current workaround is to end the session with `hub unpark --project orbit --id abc123`.
  The `--id` flag should accept both `abc123` and the full name shown by `hub parking`,
  `orbit.abc123`. The positional form `hub unpark orbit.abc123` already requests a stop.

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
