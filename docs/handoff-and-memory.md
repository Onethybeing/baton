# Handoff and shared memory

baton keeps work moving between accounts and tools without losing what was decided.

## Two kinds of switch

| From → to | What happens |
|---|---|
| Claude account → Claude account | The **same chat** continues: baton resumes it by its session id. History, memory, skills, plugins and MCP servers are shared; only the login differs. |
| Anything else (Claude → Codex, Codex → Gemini, ...), or to/from a [separate account](commands.md#accounts) | A **handoff**: chats can't move between tools, so baton writes a note and starts the next tool with a prompt to read it. |

## Starting on another tool's chat

You don't have to switch to hand work over. When you start any tool with `baton`, its chat menu has
**Continue a chat from another tool...**: pick the newest chat of another account or tool in this folder, and baton
writes the handoff note from it and starts the tool on it (a new chat that reads the note).

## The handoff note

Written to `~/.baton/handoffs/<folder>.md` each time, in this order:

1. **Where things stand**: your latest request, how many todos are open and how many files changed.
2. The previous chat: its title, your recent requests and the start of the last reply (read from the tool's own logs).
3. The repository: changed files, diff size, recent commits.
4. The **project context** (below): decisions, open todos, gotchas and the chain of earlier handoffs.
5. **Before you start**: the open todos and the latest request again.

The important parts sit at the start and the end on purpose: language models read the middle of long text worst
([Lost in the Middle](https://arxiv.org/abs/2307.03172), Liu et al., 2024), and restating open work at the end keeps
it in focus.

So a chain like Claude → Codex → Gemini keeps the first tool's decisions, not just the last tool's chat.

## Shared project memory

Facts that should outlive any single chat:

```bash
baton note decision "REST, not GraphQL"
baton note todo "add pagination"
baton note gotcha "run the tests with -count=1"
baton note done 2          # close todo #2
baton context              # show everything
baton context --json       # every live entry by section, with its number (for scripts)
```

- Every account and tool sees the same entries; the author is recorded (`you`, or the tool and account that wrote it).
- Inside Claude, `/note` records the decisions, todos and gotchas from the current chat, or the text you give it.
- Claude starts with it: a session-start hook (added by `baton install`) loads it when Claude starts, after `/clear`
  and after compaction, the moments when earlier context is lost. Projects without notes add nothing.
- Every handoff adds one line to the chain, and every handoff note includes the whole context.
- `baton context` shows the newest entries of each kind (decisions, open todos, gotchas, notes, handoffs), capped per
  section, long entries shortened, so it stays cheap to read for an agent. `baton context --json` gives every live
  entry instead: `decisions`, `open_todos`, `gotchas`, `notes`, `handoffs`, each `{id, t, by, text}`.
- Old entries are never removed: an entry's number is its line in the file, and `baton note done <n>` points at it.
  Entries are small (about 150 bytes), so even years of notes stay a few megabytes.

Stored in `~/.baton/context/<project>.jsonl` on your PC, outside the repository. All folders inside one git repository
share it. Safe with several terminals at once (writes are locked), and an unreadable file is never overwritten.

## Moving to another PC or a teammate

```bash
baton handoff --export            # one zip: handoff notes + uncommitted changes + new files
baton handoff --import <file>     # on the other side, inside the same repository
```

The import refuses unsafe paths (absolute paths, `..`, `.git`) and prints the prompt for the next tool.
