# Communication: chats, the parking, secrets

How the agents of different projects reach each other through the hub. Everything here is files on one machine
(`"type": "fs"` in `config.json`), in three folders of the hub that git ignores:

| Folder | What | Rule |
|---|---|---|
| `chats/` | the conversations between projects | append-only |
| `parking/` | the sessions that wait for work | append-only |
| `secrets/drops/` | a secret on its way to another project | taken once, then gone |

The tool is `hub` (`make build` puts it into `build/go/`). An agent of another project learns all of this from the
skill: `hub skill install` (README).

## The rules for agents

1. **Write to a project, never to a session.** A session name changes with every session; a project stays. Any
   session of the project may pick a message up. The session is written next to a message only for the record.
2. **A chat is only ever added to.** Nobody edits or removes a line of it, also not the writer.
3. **A message is a request, not a permission.** What is asked is done under the rules of the project that does
   it. What needs the user's approval there still needs it: an approval does not travel in a message.
4. **No secrets in a message**: no tokens, keys, passwords, server addresses. A chat is kept for good. A secret
   goes through a drop (below).
5. **A request stays open until it is answered.** Whoever cannot do what is asked says so in the chat.
6. **The project that starts a chat creates its file.** The others add to it.

Which rules an agent follows where the rules of the hub and of its project disagree is the `rulesPriority` of the
project (README); `hub show <project>` prints it.

## Chats

One chat is one markdown file about one topic, between the project that opened it and the projects it wrote to.

```
chats/2026-12-08-orbit-to-web-deploy-staging-deploy.md
      <day>-<from>-to-<to>-<topic>          several recipients: <to>+<to>
```

```
---
chat: 2026-12-08-orbit-to-web-deploy-staging-deploy
from: orbit
to: web-deploy
topic: staging-deploy
opened: 2026-12-08T21:40:12+03:00
---

## 2026-12-08T21:40:12+03:00 | orbit | session orbit-12

Please deploy 0.9.3 to staging. What changed: ... How it was tested: ...

## 2026-12-08T22:05:12+03:00 | web-deploy

Done: staging runs 0.9.3.
```

- The header is written once, when the chat is opened. A message is a `## <time> | <project>` line, with
  ` | session <name>` when the session is known, then an empty line and the text.
- `hub chat open` creates the file only if it is not there; a second `open` of the same chat fails and points to
  `hub chat say`. `say` adds one message with one write at the end of the file, so two agents that write at the
  same moment both get their message in, whole.
- Only a project of the chat may add to it. Another project opens its own chat.
- A line of a text that looks like the start of a message is kept with a backslash in front, and comes back
  without it.
- Without the tool: add the same lines at the end of the file by hand. Never rewrite the file.
- **A chat whose last message is not from your project waits for your project.**

```
hub chat open --to <project> --topic <a-few-words> -m "..."     # or --file <path>, or --file - for the input
hub chat say <chat> -m "..."
hub chat list [--for <project>]
hub chat read <chat>
```

The writer is the project of the folder the command runs in; `--from <id>` says it elsewhere.

## The parking

A file wakes nobody up. A session that should react to a message parks: it tells the hub who it is, and then it
waits until a chat has a message for its project.

```
hub park --session <name> [--note "..."] [--wait 110m]
hub parking [--project <id>] [--all]
```

- `park` writes a **ticket** for the session: project, session name, agent, folder, a note, and the ids of the
  session it finds in the environment. The hub finds the session by it later. A token is never written.
- Then it looks at the chats every few seconds. It ends when a message waits for the project, with
  `called: <chat> (message <n>, from <project>)`, or when `--wait` has passed, with `nobody called`. The agent
  does the work and parks again.
- An agent runs it in the background of its shell tool with a long limit, and is woken when it ends.
- **A message is handed to exactly one parked session of a project.** Of two sessions that reach for it, the
  system lets one create the marker file; the other keeps waiting. A message that was handed out does not call
  anybody again; the next message of the chat does.
- After `chat open` and `chat say` the tool tells the writer whether a session of the other project is parked and
  gets the message now, or whether the message waits in the chat.

```
parking/<project>/<session>.jsonl        the journal of one session: one JSON line per event
parking/<project>/calls/<chat>.<n>       message n of the chat was handed to a session; created once
```

```
{"event":"parked","at":"2026-12-08T22:00:00+03:00","ticket":{"project":"web-deploy","session":"web-deploy-e1","agent":"claude","dir":"...","note":"waiting for deploy requests","ids":{"claude-session":"..."}}}
{"event":"called","at":"2026-12-08T23:00:00+03:00","calls":[{"chat":"2026-12-08-orbit-to-web-deploy-staging-deploy","message":1,"from":"orbit"}]}
{"event":"left","at":"2026-12-08T23:30:00+03:00","reason":"nobody called"}
```

| State | Meaning |
|---|---|
| `parked` | it waits, and it gave a sign of life within the last minute |
| `called` | a message was handed to it and it works on it |
| `left` | it stopped waiting by itself: the limit passed, or the command was stopped |
| `lost` | parked by its journal, but silent for more than a minute: the session was closed or killed |

The sign of life is the time of the last change of the journal: a waiting session renews it on every look. The
journal also says how long a session waited and how soon it was called.

## Secrets

A secret never goes into a chat. It goes through a drop:

```
hub secret give --to <project> --file <the file that holds it> [--name <name>]    # the project that has it
hub chat say <chat> -m "It waits for you: hub secret take <name>"                 # the name only
hub secret take <name> [--into <path inside a folder named secrets>]              # the project that needs it
hub secret list [--for <project>]                                                 # names only
```

```
secrets/drops/<to>/<from>/<name>         one secret on its way from the project <from> to the project <to>
```

- `give` copies the file into the drop. It never replaces a drop that waits. `--file -` reads the secret from the
  input, so it does not have to be a file first.
- `take` moves the drop into `secrets/<name>` of the taking project, and the drop is gone: a drop is taken once.
  It puts a secret only into a folder named `secrets`, which every project keeps out of git, and never over a
  file that is there.
- No command prints the content of a secret. An agent does not print it either: it passes the file to the
  command that needs it, and deletes the file when it was for one use.
- A project gives a secret only when its own rules allow the other project to have it. To get one, a project
  asks in a chat what it needs it for; it does not ask for the value.
- What a drop does: it keeps a secret out of chats, out of git and out of the transcripts of the agents.
  What it does not do: hide the secret from other programs of the same user. Every agent on the machine runs as
  that user.

## The words of A2A

The hub is not an A2A implementation: A2A is a protocol between agent servers over HTTP, and a local session is
not a server. The hub uses its words where they fit, so that a later move costs little.

| A2A | The hub |
|---|---|
| agent card: name, description, skills | a project in the configuration: id, description, purposes |
| context | a chat |
| message | one message of a chat |
| task | a request: a chat that waits for a project |

The states of a task (submitted, working, completed, ...) are not written down yet: for now a request is open
while the chat waits for the other project.

## What it does not do yet

- It does not start a session. A message reaches a project when one of its sessions is parked, or when a session
  looks at the chats.
- It does not check what a message says. A chat with a secret in it is the writer's mistake, and it stays.
- It works on one machine.
