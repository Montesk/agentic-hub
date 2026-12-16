# Contributing to Agentic Hub

Keep the integration local. Other repositories must remain usable independently. Install the hub
skill outside their tracked files and keep machine-specific paths in the local configuration.

## Project layout

- `README.md` covers setup, configuration and make targets. `docs/communication.md` describes file formats.
- `cmd/hub/main.go` wires the CLI. Packages under `internal/` implement configuration, chats,
  parking, secret drops, commands and version reporting.
- `skills/agentic-hub/SKILL.md` is the shared template. The installer supplies local paths.
- `PLANS.md` tracks open work. `HISTORY.md` records technical changes by date.

## Development

- Use Go 1.27. Run `make check` between features and before each commit. It runs module maintenance,
  vendoring, generation, lint and the race tests. Use `make test-host` for a quick local test.
- Use Cobra for CLI commands. Pass the clock, environment, directories and input through `cli.Deps`.
- Add tests alongside changes to each package except `main`. Use testify suites, a receiver named `t`
  and descriptive test names. Compare times as instants and display stored times in the clock's zone.
- Keep `config.schema.json` and `internal/config` in sync. Use `make lint-fix` for formatting and spacing.
- Explain behavior in comments and record design decisions in the dated history.

## Local data

Chats and parking journals are append-only. Never rewrite their contents. A secret drop can be taken
once. Keep credentials out of chat messages, error text, logs, tests, commits and pull requests.

## Workflow

- Start a `feature/<slug>` or `bugfix/<slug>` branch. Keep each change and its tests in one commit.
- Prefix additions with `[+]`, removals with `[-]` and changes with `[~]`. Give a short reason for changes.
  Credit any collaborating agent in a `Co-Authored-By` trailer.
- Keep IDE files, site-specific configuration, build output and generated dependencies out of Git.
  Use a dated folder under `tmp/` for reversible local removal.
- Update `PLANS.md` and `HISTORY.md` for meaningful changes. Document every make target in `README.md`.
- Obtain approval before publishing changes, merging to master or rewriting shared history.
  Check pending reviews and ask for explicit approval immediately before each merge.
  Cut releases from master after the reviewed changes have merged.

## Communication model

- A session is `<project>.<id>`. Each message has a writer. Every parked session of a participating
  project sees each new message from other sessions. Keep delivery independent of addresses and roles.
- A chat can span one or more projects. Use the same logic for every chat.
- `internal/parking` tracks each reader's progress. It asks a `Source` for unseen items and has no
  dependency on chat authors or `internal/chat`. The CLI connects the two packages.
