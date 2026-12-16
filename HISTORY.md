# History

## 2026-12-16 — Active configuration paths

`hub config paths` uses the same home and environment selection as `hub check`.
It shows the absolute paths before project validation so a user can locate a file
that needs a correction. On a fresh installation it marks the expected local file
as missing without creating it or printing configuration values.

## 2026-12-16 — Independent readers

The hub assigns an ID when none is available or a running wait already owns the requested
ID. This works across tools. The skill tells agents to reuse the ID printed by the hub.
OpenCode 1.19.4 also exposes a session ID to its `shell.env` hook. The hub can read that
value from `OPENCODE_SESSION_ID` without relying on a shared process ID.

Two concurrent waits previously wrote to the same journal and the second could hide the
first. Each wait now holds an OS file lock through `gofrs/flock` on a separate file.
This leaves the journal accessible to other commands and allows recovery after a crash.
The isolated installation test starts two processes and checks independent acknowledgment.

## 2026-12-16 — Release tags after merge

Tag builds fetch the full history and verify that the commit is on the first-parent line
of `master`. A branch tip can be an ancestor of a merge without being the reviewed merge
commit. The first-parent check also allows a release to finish if master advances during CI.

## 2026-12-16 — Forced stops by ID

With `--force`, an explicit `--id` identifies the target of a cancellation. The same
session can be selected by its full name or a short ID within a project. Routing these
commands through the named stop path preserves the notice for the agent to confirm.

## 2026-12-16 — Session identity follow-up

The next patch, 0.1.2, takes priority over 0.2.0. Two OpenCode sessions using the same full
ID share a journal. The investigation covers identity detection, the fallback instructions
in the skill and how to report a second active wait.

## 2026-12-16 — Graceful stops and cancellation

A delivered request may still need a reply. A graceful stop keeps those sessions visible as
`finishing` until their outstanding deliveries are acknowledged or the session leaves.
`--force` records cancellation and closes active parking immediately. The journal keeps the
stop request independent of message acknowledgment so unfinished work can be recovered.
A full session ID now supplies the project, with explicit conflicts rejected before any write.

## 2026-12-16 — Platform-specific skills

The skill renderer uses the binary's target operating system to choose the shell example.
PowerShell needs the call operator before a quoted executable. Unix shells run the quoted
path directly.

## 2026-12-16 — Make arguments

The CLI shortcuts accept a complete argument list through `ARGS`. Explicit arguments replace
the defaults so targeting one session never adds an implicit `--all`. Tests substitute `echo`
for the binary to check each command without touching a user's hub.

## 2026-12-16 — Windows installation

Release archives now include Windows AMD64 and ARM64 builds. The archive layout uses the same
tar and checksum tools across platforms. A Windows job checks the AMD64 artifact in a temporary
user profile with PowerShell and Git Bash before publication.

## 2026-12-16 — Release planning

The release plan and backlog live in `docs/backlog/` so requests and proposed versions can be
reviewed alongside the code. The plan separates release preparation from the two candidate fixes.

## 2026-12-15 — CI and Unix release archives

GitHub Actions runs the existing lint and race checks, cross-compiles four Unix binaries and tests
installation in an offline container. A stable version tag gives a separate job permission to publish
the tested archives and SHA-256 checksums. The README covers installation on the target machine
from GitHub Releases or a versioned Go module.

## 2026-12-15 — Standalone installation

`hub init` copies the three public configuration files embedded in the binary into a new or empty
folder. Checkout discovery still takes priority over the new `~/.agentic-hub` fallback. Installed
skills pass the chosen home explicitly so agents can run from another project without inheriting
shell settings. Binaries built by `go install` use the Go module version when available.

## 2026-12-14 — Timed parking

`hub park 2h` and `hub park --until 03:00` set a session cutoff. Each resumed wait uses the time left
after handling news. `--wait` still caps an individual command. The last polling interval is shortened
to end at the earlier limit.

## 2026-12-14 — Recovering missed notifications

An interrupted turn could lose a wake-up because delivery advanced the reader's position. Each new
notification stays pending until that session acknowledges it with `hub ack`. Earlier journals keep
their existing positions. The shared skill describes how to collect the wait result and recover safely.

## 2026-12-14 — Codex and Claude Code skill installation

Choose `--agent codex`, `--agent claude` or `--agent all`. The installer prepares Git exclusions before
writing project copies. The shared guide describes how to keep one wait open and leave after a single
reply.

## 2026-12-09 — Stopping multiple sessions

A project or the whole set of sessions can be unparked in one command. A session can resume waiting
after it has acknowledged the stop request.

## 2026-12-09 — Ending a wait

The unpark command records a stop request in a session journal. A waiting session sees the request on
its next check. A busy session sees it on its next wait. Acknowledging the request clears it.

## 2026-12-08 — Session delivery

Two sessions in a single project exchanged messages through the same mechanism used for multi-project
discussions. Each session can read the other session's replies.

## 2026-12-08 — Chat format transition

The chat list reports files it cannot parse. Start a new topic for the current format and preserve older
files as written. A running wait continues to use the binary that started it.

## 2026-12-08 — Per-session reading positions

Each chat lists the participating projects. A session publishes under its own ID. Every reader keeps a
separate position in its journal. A new reader starts with the last day of messages by default.

## 2026-12-08 — Skill installation

The user-level skill can locate the binary from a different repository. A project installation uses a
local Git exclusion to keep the skill out of commits.

## 2026-12-08 — Project directory and local communication

The Go CLI loads project paths and delegation rules from configuration. It stores chats and parking
journals locally, supports one-time secret drops and installs a skill with the paths to the hub and its
CLI.
