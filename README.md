# Agentic Hub

Agentic Hub is a Go CLI for coordinating coding agents across local repositories. Agents can find a
project by name, discuss a task in a shared chat, wait for a reply and hand off a file for one-time
retrieval. The hub stores its data locally. The repositories it indexes can be cloned independently.

## What you can do

| Task | Commands |
|---|---|
| Locate configuration files and check the setup | [`hub config paths`](#find-the-active-configuration), `hub check` |
| Find a project and see what it does | `hub projects`, `hub show <project>`, `hub where <project>` |
| Start a discussion or reply | `hub chat open`, `hub chat say`, `hub chat list`, `hub chat read` |
| Wait for messages and see who is waiting | `hub park`, `hub ack`, `hub parking`, `hub unpark` |
| Hand off a file for one-time retrieval | `hub secret give`, `hub secret take`, `hub secret list` |
| Teach an agent how to use the hub | `hub skill install` |

Each project keeps its own build instructions and rules. The hub needs no tracked files in those projects.

## Quick start

Already using the hub? [Upgrade the hub and refresh the skill](#upgrade-the-hub-and-refresh-the-skill).

### Install on Windows

In [GitHub Releases](https://github.com/Montesk/agentic-hub/releases/tag/v0.2.0), download
`checksums.txt` and either `hub_windows_amd64.tar.gz` (Intel or AMD) or
`hub_windows_arm64.tar.gz` (Windows on ARM). Save both files in the same folder.
Open PowerShell there and run these commands. On ARM, change `amd64` to `arm64` first.
Windows 10 version 1803 and later include `tar.exe`.

```powershell
$archive = 'hub_windows_amd64.tar.gz'
$bin = Join-Path $HOME '.local\bin'
$hash = (Get-FileHash $archive -Algorithm SHA256 -ErrorAction Stop).Hash
if (!(Select-String -Path checksums.txt -Pattern "^$hash [ *]$([regex]::Escape($archive))$")) {
    throw 'Windows archive checksum mismatch'
}
New-Item -ItemType Directory -Force -Path $bin | Out-Null
tar.exe -xzf $archive -C $bin hub.exe
if ($LASTEXITCODE -ne 0) { throw 'Extraction failed' }
& "$bin\hub.exe" version
```

Alternatively, with Go 1.27 on your path, install the tagged module from PowerShell.
Use this method for `v0.1.0`, which has no Windows archive.

```powershell
$env:GOBIN = Join-Path $HOME '.local\bin'
go install github.com/Montesk/agentic-hub/cmd/hub@v0.2.0
```

For either method, search Windows for **Edit environment variables for your account**.
Under **User variables**, edit **Path**, choose **New** and enter `%USERPROFILE%\.local\bin`.
If you already have a hub, also set the user variable `HUB_HOME` to the folder containing
your existing `config.json`, local configuration, chats and parking journals.

Close and reopen your terminal app or IDE so new shells inherit the changes. Run
`Get-Command hub` in PowerShell or `type -a hub` in Git Bash to confirm which executable
will run. Check `hub version` in both. If another program named `hub` comes first, use the
full path or adjust the order of your user Path entries. Continue with
[setup](#set-up-an-installed-binary).

### Install on macOS or Linux

Download a binary from [GitHub Releases](https://github.com/Montesk/agentic-hub/releases) on the
machine where your agents run. The commands below install `v0.2.0`. They select Apple
Silicon or Intel on macOS and ARM64 or x86-64 on Linux, check the archive and install `hub` in
`~/.local/bin`. You need no checkout, Go toolchain, Docker or administrator access.

```sh
(
  set -eu
  version=v0.2.0
  base="https://github.com/Montesk/agentic-hub/releases/download/$version"
  case "$(uname -s)" in
    Darwin) os=darwin ;;
    Linux)  os=linux ;;
    *) echo "Unsupported operating system" >&2; exit 1 ;;
  esac
  case "$(uname -m)" in
    arm64|aarch64) arch=arm64 ;;
    x86_64)        arch=amd64 ;;
    *) echo "Unsupported architecture" >&2; exit 1 ;;
  esac
  archive="hub_${os}_$arch.tar.gz"
  tmp=$(mktemp -d)
  trap 'rm -rf "$tmp"' EXIT
  cd "$tmp"
  curl -fsSLO "$base/$archive"
  curl -fsSLO "$base/checksums.txt"
  grep -F "$archive" checksums.txt > selected.sha256
  if command -v sha256sum >/dev/null; then
    sha256sum -c selected.sha256
  else
    shasum -a 256 -c selected.sha256
  fi
  tar -xzf "$archive" hub
  mkdir -p "$HOME/.local/bin"
  install -m 755 hub "$HOME/.local/bin/hub"
)
```

Alternatively, with Go 1.27 installed, build the same tagged version directly on the target machine.

```sh
GOBIN="$HOME/.local/bin" go install github.com/Montesk/agentic-hub/cmd/hub@v0.2.0
```

For either method, add the `export` line to your shell startup file (for example, `~/.zshrc` on macOS).
Run both lines now and check that the output shows the expected version and platform.

```sh
export PATH="$HOME/.local/bin:$PATH"
hub version
```

### Set up an installed binary

For an existing hub, follow the [upgrade instructions](#upgrade-the-hub-and-refresh-the-skill).

On a new machine, run this once to create `~/.agentic-hub` with the base configuration, the schema
and an example. To use a different new or empty directory, set `HUB_HOME` first.

```sh
hub init
```

Create `config.agentic-hub.dev.json` in your hub directory (by default `~/.agentic-hub`).
Replace the path below with the absolute path of a project on this machine.
On Windows, use forward slashes in JSON paths, for example `C:/Projects/orbit`.

```json
{
  "$schema": "./config.schema.json",
  "schemaVersion": 1,
  "projects": {
    "orbit": { "path": "/Users/me/projects/orbit", "description": "A browser game." }
  }
}
```

Check the paths and install the skill for Codex and Claude Code, or select just `codex` or `claude`.

```sh
hub check
hub where orbit
hub skill install --user --agent all
```

The installed skill records the absolute binary path and passes `--home` on every command.
Agents can use it from the project directory without a copy of the hub source.

### Upgrade the hub and refresh the skill

You can upgrade directly from `v0.1.1` to `v0.2.0`, which includes the `v0.1.2` parking fixes.
**Replacing the binary leaves installed skills unchanged.** Each binary includes a skill
template. Run the installer from the new binary to refresh the copies your agents read.

1. Run `hub parking` and finish active waits before replacing the binary. Keep
   [`HUB_HOME`](#find-the-active-configuration) pointed at your existing hub directory
   to reuse your configuration, chats and parking journals. Skip `hub init`.
2. Repeat the installation for [Windows](#install-on-windows) or
   [macOS or Linux](#install-on-macos-or-linux). Use the same binary location as before.
3. Check that the version and configuration paths are the ones you expect. Resolve
   any errors from `hub check` before refreshing the skill.

   ```sh
   hub version
   hub config paths
   hub check
   ```

4. Refresh both user copies with the new binary.

   ```sh
   hub skill install --user --agent all
   ```

   This rewrites `agentic-hub/SKILL.md` under `~/.agents/skills/` (Codex and OpenCode)
   and `~/.claude/skills/` (Claude Code) with the current binary and hub paths.
   For [project or custom installations](#the-skill), rerun the original
   `--project` or `--dir` command for each location.
5. Start fresh agent sessions so they load the updated instructions, including how to
   reuse the session ID printed by `hub park`.

### Build from a checkout

Install Go 1.27, GNU Make and Git. On Windows, Make uses the shell from Git for Windows.
Docker runs the linter, race tests and standalone installation test.

1. `make build` builds `build/go/hub` (on Windows `hub.exe`).
2. Copy `config.example.json` to `config.agentic-hub.dev.json`. Set `root` and the paths to your projects.
3. `make doctor` checks the configuration and the folder of each project.
4. Run `make skill-install AGENT=all` for Codex and Claude Code across your projects. For just one tool,
   use `AGENT=codex` or `AGENT=claude`. Add `PROJECT=<id>` to install for one project only.

### Try a review with two sessions

Use a configured project ID in place of `orbit`. With `hub` on your path, wait for a review request
in the first terminal.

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
hub ack "$CHAT" 1 --project orbit --id reviewer
hub unpark --project orbit --id reviewer
```

In the second terminal, pass the same chat ID to `hub chat read` to see the reply. A session expecting more messages
can run `hub park` again. To stop all waiting sessions, use `hub unpark --all`.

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

The tool checks `--home`, `HUB_HOME`, the working directory and its parents, the binary directory
and its parents, then `~/.agentic-hub`, in that order. Only `hub init` creates a hub. It uses
`--home`, `HUB_HOME` or `~/.agentic-hub` and skips directory discovery.

### Find the active configuration

`hub config paths` shows the absolute paths of the base and local files.
If the local file is missing, the command marks its expected path with
`(missing)` and leaves the directory unchanged. Use `hub check` to validate the setup.

Try another hub or environment for one command without changing your defaults.

```sh
hub config paths
hub --home "/path/to/another hub" --env work config paths
```

To keep using the same hub in new terminals, set `HUB_HOME` to the directory containing
`config.json`. Substitute your own directory in the examples below.

In PowerShell, run this once and reopen your terminal or IDE.

```powershell
[Environment]::SetEnvironmentVariable('HUB_HOME', 'C:\Projects\my-hub', 'User')
```

For Bash or Zsh, add this line to `~/.bashrc` or `~/.zshrc` and start a new shell.

```sh
export HUB_HOME="$HOME/projects/my-hub"
```

## Features

### Chats

Each chat is an append-only Markdown file about one topic. A session has a name such as `orbit.reviewer`.
Every other session in a participating project can read its messages. Use `--with <project>` when opening a
chat to include another project. See [communication rules and file formats](docs/communication.md).

### Parking

#### Park multiple agents

Since `v0.1.2`, you can ask each agent to park as usual. Run `hub parking` to
see their names and notes. Two readers can share a display name. Each receives and
acknowledges messages independently.

The hub keeps an existing ID unless another running wait already uses it in the same
project. In that case the first wait continues unchanged and the new wait gets a fresh
ID. The hub also assigns an ID when the agent has none. If you're running commands by
hand, reuse the ID printed by `hub park` for later waits, replies and acknowledgments.
See [session identity](docs/communication.md#who-a-session-is) for details.

On `v0.1.1`, choose distinct IDs manually until you [upgrade](#upgrade-the-hub-and-refresh-the-skill).

#### Wait for messages

`hub park` waits for new messages. After handling each chat, run the `hub ack` command printed by the wait.
The number is the last message in that notification. A later reply stays pending. If a turn ends before
acknowledgment, the next wait reports the messages again. Check the chat before repeating work. When a
session first encounters a chat, it looks back one day by default. A wait ends when the session has news,
the timeout expires or another session requests a stop. Each new wait may cost an agent turn.

Unacknowledged notifications return on the next wait, even after an upgrade.

| Command | When the wait ends |
|---|---|
| `hub park 2h` | Start a two-hour window, including time spent handling messages. |
| `hub park --until 03:00` | Stop at 03:00 today on the local clock. A past cutoff ends immediately. |
| `hub park --wait 10m` | Cap this command at ten minutes, keeping any earlier session cutoff. |
| `hub park` | Resume the current window. With no window, wait up to 25 minutes. |

After news, acknowledge each chat and resume with `hub park`. Repeating `hub park 2h` starts a new
two-hour window. A deadline ends waiting. It cannot interrupt work already running in an agent.

#### Stop waiting

Use `hub unpark orbit.dev` for one session, `hub unpark orbit` for a project or
`hub unpark --all` for everyone. A waiting session leaves within a few seconds.

| Command | What happens to work in progress |
|---|---|
| `hub unpark --all` | Agents can finish and reply. Sessions with unacknowledged deliveries remain visible as `finishing` while active. |
| `hub unpark --all --force` | Close active hub sessions immediately and tell the agents to stop safely. No further reply is expected. |
| `hub parking --all` | Show pending stops (`stopping` or `forced`) and sessions that have left, alongside active sessions. |

Use `--reason "review cancelled"` to explain a stop. You can also apply `--force` to a named
session or project. To cancel one agent, use `hub unpark orbit.dev --force` (available in
`v0.1.1`). Since `v0.1.2`, you can also use `hub unpark --id orbit.dev --force` or
`hub unpark --project orbit --id dev --force`. Inside the project, the short ID alone
works with `--force`. A forced stop requires an explicit target.

An agent running another tool receives the notice when it checks its parking status,
acknowledges a delivery or parks again.
The hub cannot terminate that process. Both modes preserve unacknowledged messages.

If the requester has already left, a reply stays in the chat. Use `hub chat read <chat>`
to read it. To keep a requester waiting for the reply, unpark only the responding project
or session. A session confirming its own departure can use either `hub unpark --id orbit.dev`
or `hub unpark --project orbit --id dev`.

### Secrets

Keep credentials out of chats. `hub secret give` places a file in a local, Git-ignored drop. The receiving
project can use `hub secret take` once to save it under `secrets/`. The CLI does not print the contents.

### The skill

`hub skill install` writes the local paths to the hub and its binary into each installed
`SKILL.md`. The generated command uses PowerShell on Windows and a Unix shell on macOS and
Linux. [Refresh the skill](#upgrade-the-hub-and-refresh-the-skill) after upgrading or moving the hub.

| Command | User skills folder |
|---|---|
| `hub skill install --user --agent codex` | `~/.agents/skills/agentic-hub/` (Codex and OpenCode) |
| `hub skill install --user --agent claude` | `~/.claude/skills/agentic-hub/` |
| `hub skill install --user --agent all` | Both folders |

Omitting `--agent` keeps the original Claude Code default. Replace `--user` with `--project <id>` to use the
project folder as the base. The installer adds each skill folder to the clone's `.git/info/exclude` before
writing the copies. For a linked worktree use `--user`. For another tool, `hub skill install --dir <folder>`
writes directly into a skills folder of your choice.

## CI and releases

GitHub Actions runs `make check` and `make test-dist` on branch pushes, pull requests and stable
version tags. Download the `hub-binaries` workflow artifact to try the archives before a release.
The Linux test runs in an offline Alpine container with only the release directory mounted.
It checks configuration, both agent skills, message delivery and acknowledgment. A Windows
runner downloads the same artifact, verifies the AMD64 archive and tests a temporary installation
in PowerShell and Git Bash. Both jobs must pass before publication.

Merge the reviewed pull request into `master` first. After release approval, fetch
`origin/master` and tag the resulting commit on `master`. For example, substitute the
approved version and the full commit SHA shown on the merged pull request below.

```sh
git fetch origin master
git log --first-parent --oneline origin/master -10
git tag -a vMAJOR.MINOR.PATCH <merge-sha> -m "Agentic Hub vMAJOR.MINOR.PATCH"
git push origin refs/tags/vMAJOR.MINOR.PATCH
```

CI checks that the tagged commit appears in the first-parent history of `master`.
This excludes a PR branch tip even after a merge commit has incorporated its changes.
Only a tag matching `vMAJOR.MINOR.PATCH` triggers publication. The release job verifies the checksums and publishes
`hub_{darwin,linux,windows}_{amd64,arm64}.tar.gz` and `checksums.txt` to GitHub Releases. Each archive
contains `hub` (`hub.exe` on Windows) and `LICENSE`. Run `make test-dist VERSION=v0.1.1` to preview
a release locally. On Windows, follow it with
`powershell.exe -NoProfile -File scripts/test-windows.ps1 -Commit (git rev-parse HEAD)` in PowerShell.

## Make commands

`make` runs its recipes in the bash of Git on Windows, so the commands work from PowerShell, cmd, the IDE terminal
and Git Bash. Set `GO=` to override the Go executable.

For daily use, run the installed CLI directly, for example `hub unpark --all`. The Make
shortcuts build and run the current checkout. Make parses bare options itself, so pass hub
options in `ARGS`. Quote the entire assignment when it contains spaces.

```sh
make unpark                              # defaults to --all
make unpark ARGS=--all
make unpark "ARGS=--all --force"         # cancel outstanding requests
make unpark "ARGS=--id orbit.dev --force"  # cancel one session
make unpark WHO=orbit.dev
make unpark "ARGS=--project orbit --id dev"
make parking ARGS=--all
make chats "ARGS=--for orbit"
make skill-install "ARGS=--user --agent all"
```

For `doctor`, `projects`, `chats`, `parking`, `unpark`, `secrets`, `skill` and `skill-install`,
`ARGS` supplies the complete argument list after the subcommand. It replaces defaults and
shortcut variables such as `WHO` and `AGENT`. Make runs this text through a shell. Use the
CLI directly for arguments containing shell metacharacters or complex quoting.
For a preview without running the command, use `make -n unpark ARGS=--all`.

| Command | What |
|---|---|
| `make check` | the iteration, between two features and before every commit: `tidy`, `gen`, `lint`, `test` |
| `make tidy` | `go mod tidy`, `go mod vendor` (`vendor/` is local, not committed) |
| `make gen` | `go generate ./...` |
| `make lint` | golangci-lint in its pinned Docker image |
| `make lint-fix` | the same, and it repairs what it can: empty lines, formatting |
| `make test` | `go test -race ./...` in the same image, then check Make argument forwarding with a stand-in CLI |
| `make test-host` | `go test ./...` locally without Docker or `-race` |
| `make build` | `build/go/hub`, with the version and the commit in it |
| `make dist` | Cross-compile macOS, Linux and Windows binaries for AMD64 and ARM64 and write archives and SHA-256 checksums to `build/dist/` |
| `make test-dist` | Run `make dist` and test the Linux archive in a clean Docker container |
| `make doctor` | `hub check`: the configuration and the folder of each project |
| `make projects` | the projects the hub knows |
| `make chats [FOR=<project>]` | the chats, the newest message first |
| `make parking [ALL=1]` | List active sessions, including agents finishing work. Use `ALL=1` for all states. |
| `make unpark [WHO=<session or project>]` | Request a graceful stop for everyone or the named target. Use `ARGS="--all --force"` to cancel. |
| `make secrets` | the secrets that wait to be taken: names only |
| `make skill` | print the skill with the paths of the local machine |
| `make skill-install [AGENT=<name>] [PROJECT=<id>]` | install for `codex`, `claude` (default) or `all`, for this user or one project |
| `make help` | this list |

## Further reading
* [Release plan](docs/backlog/releases.md) and [backlog](docs/backlog/tasks.md)
* [docs/communication.md](docs/communication.md): chats, the parking, secrets
* [AGENTS.md](AGENTS.md): the rules for agents that work on the hub itself
* [docs/tasks/analyze/hub-first-review/result.md](docs/tasks/analyze/hub-first-review/result.md): initial design and storage tradeoffs
* [A2A](https://github.com/a2aproject/a2a): the hub borrows its words, not its protocol

## License

[MIT](LICENSE)
