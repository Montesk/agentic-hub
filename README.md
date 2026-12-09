# Agentic Hub

Agentic Hub is a Go CLI for coordinating coding agents across local repositories. Agents can find a
project by name, discuss a task in a shared chat, wait for a reply and hand off a file for one-time
retrieval. The hub stores its data locally. The repositories it indexes can be cloned independently.

## What you can do

| Task | Commands |
|---|---|
| Find a project and see what it does | `hub projects`, `hub show <project>`, `hub where <project>` |
| Start a discussion or reply | `hub chat open`, `hub chat say`, `hub chat list`, `hub chat read` |
| Wait for messages and see who is waiting | `hub park`, `hub parking`, `hub unpark` |
| Hand off a file for one-time retrieval | `hub secret give`, `hub secret take`, `hub secret list` |
| Teach an agent how to use the hub | `hub skill install` |

Each project keeps its own build instructions and rules. The hub needs no tracked files in those projects.

## Quick start

Install Go 1.27, GNU Make and Git. On Windows, Make uses the shell from Git for Windows.
You only need Docker to run the linter and race tests.

1. `make build` builds `build/go/hub` (on Windows `hub.exe`).
2. Copy `config.example.json` to `config.agentic-hub.dev.json`. Set `root` and the paths to your projects.
3. `make doctor` checks the configuration and the folder of each project.
4. `make skill-install` gives the skill to the agents of every project of your user. For one project only:
   `make skill-install PROJECT=<id>`.

### Try a review with two sessions

Use a configured project ID in place of `orbit`. Run these commands from the hub folder with the built
`hub` executable on your path. In the first terminal, wait for a review request.

```sh
hub park --project orbit --id reviewer --wait 10m
```

In the second terminal, open a topic. The command prints the new chat ID.

```sh
hub chat open --project orbit --id dev --topic release-check -m "Could you check the release notes?"
```

When the first terminal reports news, set `CHAT` to the reported ID, read the request and post a reply there.

```sh
CHAT="paste-the-chat-id-here"
hub chat read "$CHAT"
hub chat say "$CHAT" --project orbit --id reviewer -m "I can check them now."
hub unpark --project orbit --id reviewer
```

In the second terminal, pass the same chat ID to `hub chat read` to see the reply. A session expecting more messages
can run `hub park` again. To stop all waiting sessions, use `make unpark`.

## Configuration

| File | Tracked | What |
|---|---|---|
| `config.json` | yes | what is the same on every machine: the name of the hub, the default rules priority, the folders of the chats, the parking and the drops |
| `config.<name>.<env>.json` | no | what belongs to one machine: `root` and the projects. `<name>` is `name` of `config.json`; `<env>` is `--env`, then `HUB_ENV`, then `dev`. Here: `config.agentic-hub.dev.json` |
| `config.example.json` | yes | an example of the local file |
| `config.schema.json` | yes | the JSON Schema (draft-07) of both files. Each file points to it with `$schema`, so the IDE checks it and offers the keys |

The local file is laid over `config.json`: a key of the local file replaces the same key of `config.json`.
`hub check` reads both and checks the result.

A project holds only what it cannot say about itself. Stack, rules and commands stay in its own `README.md` and
`AGENTS.md`.

| Key | What |
|---|---|
| `path` | the folder: a full path, or a path under `root` |
| `repository` | where its repository is |
| `description` | what it is, in one line |
| `purposes` | what to ask its agents about |
| `rulesPriority` | which rules win where the rules of the hub and of the project disagree (below) |
| `delegates` | the tasks another project does for it: `{ "deploy": "web-deploy" }` |

| `rulesPriority` | Meaning |
|---|---|
| `hub-wins-on-conflict` | both apply; where they disagree, the rule of the hub is followed |
| `project-wins-on-conflict` | both apply; where they disagree, the rule of the project is followed. The default |
| `project-only` | only the rules of the project apply |
| `ask-in-session` | where they disagree, the agent asks the user; the answer holds for that session |

A project without rules of its own follows the rules of the hub. `defaultRulesPriority` in `config.json` sets the
default for every project.

The tool finds the hub by `--home`, then `HUB_HOME`, then the folder it runs in, then the folder of its binary. So
the binary built inside the hub works from the folder of any project.

## Features

### Chats

Each chat is an append-only Markdown file about one topic. A session has a name such as `orbit.reviewer`.
Every other session in a participating project can read its messages. Use `--with <project>` when opening a
chat to include another project. See [communication rules and file formats](docs/communication.md).

### Parking

`hub park` waits for new messages. It checks local files and records how far each session has read. When a
session first encounters a chat, it looks back one day by default. A wait ends when the session has news,
the timeout expires or another session requests a stop. Each new wait may cost an agent turn.

Use `hub unpark <project>.<id>` to stop one session, `hub unpark <project>` for a project or `hub unpark --all`
for every session. A waiting session checks for stop requests every few seconds. A busy one checks the next
time it parks.

### Secrets

Keep credentials out of chats. `hub secret give` places a file in a local, Git-ignored drop. The receiving
project can use `hub secret take` once to save it under `secrets/`. The CLI does not print the contents.

### The skill
`skills/agentic-hub/SKILL.md` teaches an agent of any project to use all of the above. `hub skill install` writes
it, with the paths of the local machine, for every project of the user (`--user`), for one project (`--project <id>`,
kept out of that project's repository through `.git/info/exclude`), or into any skills folder (`--dir`).

## Make commands

`make` runs its recipes in the bash of Git on Windows, so the commands work from PowerShell, cmd, the IDE terminal
and Git Bash. Set `GO=` to override the Go executable.

| Command | What |
|---|---|
| `make check` | the iteration, between two features and before every commit: `tidy`, `gen`, `lint`, `test` |
| `make tidy` | `go mod tidy`, `go mod vendor` (`vendor/` is local, not committed) |
| `make gen` | `go generate ./...` |
| `make lint` | golangci-lint in its pinned Docker image |
| `make lint-fix` | the same, and it repairs what it can: empty lines, formatting |
| `make test` | `go test -race ./...` in the same image |
| `make test-host` | `go test ./...` locally without Docker or `-race` |
| `make build` | `build/go/hub`, with the version and the commit in it |
| `make doctor` | `hub check`: the configuration and the folder of each project |
| `make projects` | the projects the hub knows |
| `make chats [FOR=<project>]` | the chats, the newest message first |
| `make parking [ALL=1]` | the sessions that wait at the hub; `ALL=1` also the ones that left |
| `make unpark [WHO=<session or project>]` | every session stops waiting; with `WHO`, one session or the sessions of one project |
| `make secrets` | the secrets that wait to be taken: names only |
| `make skill` | print the skill with the paths of the local machine |
| `make skill-install [PROJECT=<id>]` | install the skill for every project of this user, or for one project |
| `make help` | this list |

## Further reading
* [docs/communication.md](docs/communication.md): chats, the parking, secrets
* [AGENTS.md](AGENTS.md): the rules for agents that work on the hub itself
* [docs/tasks/analyze/hub-first-review/result.md](docs/tasks/analyze/hub-first-review/result.md): initial design and storage tradeoffs
* [A2A](https://github.com/a2aproject/a2a): the hub borrows its words, not its protocol

## License

[MIT](LICENSE)
