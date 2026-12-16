# Release plan

The [backlog](tasks.md) tracks open requests. The [history](../../HISTORY.md) records what changed.

## 0.1.2 · Next patch

Resolve [OpenCode session ID collisions](tasks.md#fixes) and support forced stops by
`--id` before starting the 0.2.0 feature release. Two agents working in the same project
must be able to wait and acknowledge messages independently.

## 0.2.0 · Features

The first feature is [finding the active configuration](../../README.md#find-the-active-configuration)
with `hub config paths`. Select one or two more from the [feature requests](tasks.md#feature-requests).

## Released

- [0.1.1](https://github.com/Montesk/agentic-hub/releases/tag/v0.1.1) fixes the generated
  shell instructions and distinguishes graceful stops from forced cancellation. It also
  adds Windows archives, PowerShell and Git Bash setup instructions, and Make arguments.
- [0.1.0](https://github.com/Montesk/agentic-hub/releases/tag/v0.1.0) was the first release.
  It included prebuilt binaries for macOS and Linux and a tagged Go module for `go install`.
