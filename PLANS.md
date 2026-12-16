# Development plan

## Next

Release 0.1.2 from the reviewed merge on master. For 0.2.0, start with configuration
paths and select the remaining features from the [backlog](docs/backlog/tasks.md).
See the [release plan](docs/backlog/releases.md).

Measure the cost of waiting as chat histories and the number of active sessions grow.

## Implemented

- Project directory and local communication (2026-12-08)
- Skill installation (2026-12-08)
- Per-session reading positions (2026-12-08)
- Chat format transition (2026-12-08)
- Session delivery (2026-12-08)
- Ending a wait (2026-12-09)
- Stopping multiple sessions (2026-12-09)
- Codex and Claude Code skill installation (2026-12-14)
- Per-session acknowledgment and redelivery after interrupted waits (2026-12-14)
- Timed parking across waits and replies (2026-12-14)
- Standalone hub initialization and skill installation without a checkout (2026-12-15)
- GitHub Actions checks and tagged macOS and Linux binary releases (2026-12-15)
- Windows archives and installation checks in PowerShell and Git Bash (2026-12-16)
- Explicit arguments for Make shortcuts (2026-12-16)
- Platform-specific shell commands in the installed skill (2026-12-16)
- Graceful stops, forced cancellation and full session IDs (2026-12-16)
- Force a stop by short or full session ID (0.1.2, 2026-12-16)
- Check release tags against master's first-parent history (2026-12-16)
- OpenCode session identities and duplicate wait protection (0.1.2, 2026-12-16)
- Show the active configuration files with `hub config paths` (0.2.0, 2026-12-16)

## Future work

- Track claims on open requests to help sessions avoid duplicate work.
- Explore event notifications for idle sessions and selective waits on busy projects.
- Evaluate indexed chat storage if filesystem scans become a bottleneck.
- Explore durable workflows for tasks that span several projects.
