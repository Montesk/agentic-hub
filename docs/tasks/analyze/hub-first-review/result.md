# Design notes

## Project discovery

An agent needs to know where a project lives, which tasks it handles and where to find its rules.
Use a short project ID in shared examples. Keep absolute paths and the actual list of projects in a
local configuration file. Read build commands and contribution rules in the relevant repository so
they stay current.

A project's `delegates` field can tell a session where to ask for help. The project doing the work
applies its own approval requirements. A message alone grants no permissions.

## Communication

Start with one append-only file per topic. An agent should be able to inspect a discussion with a text
editor. Keep a reader's progress separate from the conversation so that checking for work does not
modify the chat. Keep credentials out of messages. Use a separate local file for each one-time handoff.

A shared skill can explain the commands and locate the hub on a particular machine. Installing the
skill outside tracked project files keeps the dependency in one direction.

## Storage and workflows

The filesystem is enough for an initial single-machine implementation. Measure the cost of scanning
chat files as the number of sessions grows. An index or SQLite could support larger histories and
queries. A workflow engine would become useful for multi-step tasks that need retries or recovery
after a restart. The initial CLI can coordinate sessions that are already running.
