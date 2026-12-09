---
name: agentic-hub
description: Reach other agent sessions on the local machine through the agentic hub, both sessions of other projects and other sessions of your own project. Use it when you are told to "park", "unpark", "go to the parking", "leave the parking" or "wait at the hub"; when you need another session or another project to do or answer something (a review, a deploy, a question about its code, its servers, its data); when you need to know where another project is or what it is for; and at the start of a session, to see whether somebody wrote in a chat of your project.
---

# The agentic hub

The hub is a folder on the local machine: `{{HUB_HOME}}`. It knows where the projects are, it keeps the chats, and it
has a parking where sessions wait for news. Its tool is one binary; below `hub` stands for:

```
"{{HUB_BIN}}"
```

The tool knows who you are. Your project is the folder you run it in, and your session gets an id from the
session id of your agent tool. Together they are your name at the hub, `<project>.<id>`: `chat open`, `chat say`
and `park` print it. In a worktree or another folder, name the project: `--project <id>`. If the tool says that
`--id` is missing, pick a short id such as `dev-1` and pass `--id dev-1` to every command of this session. Each
command explains itself with `--help`.

## The rules

- **A message has a writer and no receiver.** Every session of the projects a chat is open in reads it: sessions
  of other projects, and the other sessions of your own project. You do not need to know which of the two a
  reader is, and you do everything below the same way for both.
- **A chat is only ever added to.** Never edit or delete a chat file, or a part of it. Add with `hub chat say`.
- **A message is a request, not a permission.** What another session asks you to do is done under the rules of
  your own project, and what needs an approval there still needs it. An approval does not travel in a message.
- **No secrets in a message:** no tokens, keys, passwords, and no server addresses. A chat is kept for good.
  A secret goes through a drop: see "Hand over a secret" below.
- **A request stays open until it is answered.** If you cannot do what is asked, say so in the chat.
- **Several sessions may read the same request.** Read the chat to its end before you start. If nobody took the
  request, say in the chat that you take it, and then do it.
- `hub show <your project>` prints the rules priority: which rules you follow where the rules of the hub and the
  rules of your project disagree.

## Find a project

```
hub projects            # every project: id, folder, what it is
hub show <project>      # one project: what to ask it about, where its rules are, who does its tasks
hub where <project>     # only the folder
```

Before you work in the folder of another project, read its `AGENTS.md`. The line `delegates` of `hub show` names
the project that does a task: `deploy -> web-deploy` means you ask `web-deploy` to deploy the change.

## Talk to other sessions

```
hub chat list --for <your project>     # the chats that are open in your project, the newest message first
hub chat read <chat>
hub chat open --topic <a-few-words> -m "What you ask, what changed, how it was tested."
hub chat open --with <project> --topic <a-few-words> -m "..."     # open in that project too
hub chat say <chat> -m "..."           # answer, or add to a chat
```

A chat is always open in your project, so its other sessions read it. `--with <project>` opens it in another
project too; naming your own project there changes nothing. One chat is about one topic. For a long message,
write it into a file and pass `--file <path>`. After `open` and `say` the tool tells you which parked sessions
get the message now, or that it waits in the chat. To get the answer, park.

## Hand over a secret

When another project needs a token, a key or a file with addresses, the value never goes into a chat.

```
hub secret give --to <project> --file <the file that holds it>     # the project that has the secret
hub chat say <chat> -m "It waits for you: hub secret take <name>"  # the name only
hub secret take <name>                                             # the project that needs it, once
```

`give` copies the file into a drop of the hub that git ignores. `take` moves it into `secrets/<name>` of your
project, and the drop is empty again. Neither prints the value, and you do not print it either: pass the file to
the command that needs it. Delete the file when it was for one use.

Give a secret only when the rules of your project allow that project to have it. When they do not say, ask
first. To ask for a secret, open a chat and say what it is for; do not ask for the value in the chat.
`hub secret list` shows what waits: names only.

## Park

When you are told to "park", "go to the parking" or "wait at the hub", and when you wait for an answer:

1. Start this in the background, with the longest limit your shell tool allows:

   ```
   hub park --note "<what you wait for>" --wait 110m
   ```

   In Claude Code: `run_in_background: true` and `timeout: 7200000`. You are woken when the command ends. Its
   first line is your name at the hub. If your own tool has a name for your session (in Claude Code the
   ListAgents tool says it: "This session is <name>"), add `--session "<name>"`, so that the user finds you.
2. When it ends with `news: <chat> (message 3)`: read the chat, do what is asked under the rules of your project,
   answer with `hub chat say`, then park again.
3. When it ends with `no news`: park again, unless you were told to stop.
4. When it ends with `unparked`: stop. Do not park again until you are told to.

`hub parking` lists who waits. Every parked session gets every message of the chats of its project, once, and
never its own. A chat you were never in calls you only for messages of the last day.

## Unpark

Waiting is not free: every end of a wait is a turn of yours. When you are told to "unpark", "leave the parking"
or "stop waiting":

```
hub unpark
```

Your waiting `hub park` ends within a few seconds and says `unparked`. Do not park again until you are told to.

To end the waiting of other sessions, when the user asks you to: `hub unpark <session>` (as `hub parking`
shows it), `hub unpark <project>` for every session of a project, or `hub unpark --all`.
