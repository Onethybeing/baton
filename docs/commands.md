# Command reference

Use `--help` or `-h` directly after a command to see its usage without running it.
For example, `baton note --help` prints usage without saving a note.
Use `baton find -- --help` to search for the literal text `--help`.

For a first-time setup, see the [README](../README.md#install).

## Start and switch

| Command | What it does |
|---|---|
| `baton` | Account menu, then chat menu, then starts the tool. After you `/exit`, **S** passes the baton to another account or tool. |
| `baton -c`, `baton --resume [id]` | Pick the account, skip the chat menu (Claude's own flags). |
| `baton --model opus` (any Claude flag) | Passed to Claude, and kept when you switch Claude accounts. |
| `cc` (Windows PowerShell) | Same as `baton`. |
| `claude-<name>` | Start one Claude account directly (one shell function per account). |

## Accounts

| Command | What it does |
|---|---|
| `baton accounts list [--json]` | All accounts. Without `--json`: one line per account, fields split by the `\x1f` character. |
| `baton accounts add <name> [claude\|codex\|copilot\|gemini\|opencode]` | Add an account (default: claude). Prints its folder. |
| `baton accounts rename <old> <new>` | Rename; the folder stays. |
| `baton accounts remove <name> --yes` | Log it out on this PC. A tool's own folder (`~/.codex`, ...) is kept. |
| `baton accounts bind <name> <folder>` / `unbind <folder>` | Folder rule: in that folder (and below) baton preselects the account. |
| `baton accounts defaults <name> <model\|=\|-> <effort\|=\|->` | Default `--model` / `--effort` (`=` keeps, `-` clears). |
| `baton accounts separate <name> on\|off` | A separate account shares nothing (chats, skills, settings, MCP servers). |

## Shared project memory

| Command | What it does |
|---|---|
| `baton note decision\|todo\|gotcha\|note <text>` | Record a fact for this project; every account and tool sees it. |
| `baton note done <n>` | Close todo `#n`. |
| `baton note drop <n>` | Hide entry #n from context, the session hook and future handoffs. Find IDs with `baton context --json`. The original text stays in the ledger and other IDs stay the same. |
| `baton context` | Show decisions, open todos, gotchas, notes and the chain of handoffs. `baton install` also runs `baton context --hook` when Claude starts, after `/clear` and after compaction, so Claude begins with it (nothing is added for a project without notes). |
| `/note [text]` (inside Claude) | Records the given text, or the decisions and todos from the current chat. |

See [Handoff and shared memory](handoff-and-memory.md).

## Usage

| Command | What it does |
|---|---|
| `baton usage [--json]` | 5-hour and 7-day usage of every Claude account (`/usage-all` inside Claude). |
| `baton usage --history` | Daily peaks of the last 7 days per account. |
| `baton vscode [<account>\|off]` | Which Claude account the VS Code extension uses, or set it. baton writes `CLAUDE_CONFIG_DIR` into `claudeCode.environmentVariables` in VS Code's **user** settings (the extension's setting is machine-scoped, so a folder's `.vscode/settings.json` is ignored; one account for every window). Other variables and settings stay; a settings file with comments is not edited, baton prints the line to paste instead. Reload VS Code after switching. |
| `baton ps [--json]` | Running Claude Code sessions of every account: working, running a command, needs permission, asked you, idle. Sessions that need you come first. Read from the files Claude Code keeps itself (`sessions/*.json` in each account folder), so it needs no hooks. |
| `baton budget` | This Claude account's usage and reset times. `baton install` also runs `baton budget --hook` on every prompt, so Claude sees its own usage from 50% on and plans to finish cleanly (silent below 50%). |

## Fan-out

| Command | What it does |
|---|---|
| `/fanout <task>` (inside Claude) | The lead plans the split and starts the workers. Options: `--bg`, `--tabs`, `--plan`, `--max N`, `--accounts a,b`. |
| `baton fan [watch] [run]` | Live dashboard of the newest (or given) run. `baton fan <run id>` does the same. |
| `baton fan new <goal>` | Create a run (the lead does this for you). |
| `baton fan accounts` | Accounts, tools, models and current usage, for planning. |
| `baton fan plan [run]` / `start [run] [bg\|tabs]` | Show the plan / start the workers. |
| `baton fan status [run]` / `wait [run] [minutes]` | Status, or wait until every worker ends. |
| `baton fan open <run> <id>` / `stop <run> <id>` | Move a worker to a visible terminal / stop it. |
| `baton fan collect [run]` / `cleanup [run]` | Merge finished workers into one branch / remove the worktrees. |
| `baton fan list [--json]` | All runs. |

See the [README](../README.md#fan-out) for how a run works.

## Other tools and other PCs

| Command | What it does |
|---|---|
| `baton handoff --export [file]` | One zip with the handoff notes, uncommitted changes and new files. |
| `baton handoff --import <file>` | Apply such a zip in this repo and print the prompt for the next tool. |
| `baton find <text>` | Search chat titles and your requests across tools, folders and accounts; pick one to reopen it. |
| `baton export <id or search text> [--md] [-o file]` | Write one chat as Markdown with user and assistant turns and one line per group of tool calls. Supports Claude, Codex, Copilot, Gemini and OpenCode in the current folder. Export checks older chat summaries beyond the normal find limit. Ambiguous matches list candidate IDs on stderr. An unavailable OpenCode session list stops export. Use `--` before a query that starts with `-`. File output requires a new path. A write failure may leave a partial file. The export omits tool arguments, tool results and model reasoning. Check messages and titles for sensitive content before sharing. |
| `baton memory` / `baton memory sync [--from <file>] [--write]` | Keep CLAUDE.md, AGENTS.md, GEMINI.md and Copilot's instructions in step (dry run without `--write`). |
| `baton mcp [--list \| --remove <name>]` | Share user-level MCP servers across Claude accounts / remove one everywhere. |
| `baton agents installed [--fresh]` | Coding tools found on PATH. |

## Setup and health

| Command | What it does |
|---|---|
| `baton install` | Profile line, slash commands, setup skill, status line. Safe to run again. |
| `baton doctor [--fix]` | Checks install, logins and links; `--fix` repairs what `baton install` can. |
| `baton shell-init powershell\|bash\|zsh\|fish` | The profile code. For fish, add `~/.baton/bin/baton shell-init fish \| source` to `config.fish` for PATH and tab completion. |
| `baton completion powershell\|bash\|zsh\|fish` | Tab completion (shell-init already loads it). |
| `baton notify on\|off\|test` | Desktop notifications (off by default): when Claude waits for you (a permission prompt or a question; `baton install` adds the `baton notify --hook` Notification hook, which does nothing while notifications are off) and when a fan-out worker ends. |
| `baton version` | Show the Baton version. |
| `baton version --json` | Print a JSON object with the Baton version (`version`), Go version (`go`), operating system (`os`) and architecture (`arch`). |

## Used by baton itself

`baton statusline` (Claude's status line), `baton sessions`, `baton handoff <folder> ...` (positional form) and
`baton fan run` (worker wrapper) are called by baton and its slash commands; you don't need them.
