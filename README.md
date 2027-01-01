<p align="center"><img src="docs/banner.svg" alt="baton - pass the baton between Claude accounts" width="900"></p>

<p align="center">
  <a href="https://github.com/Onethybeing/baton/actions/workflows/go.yml"><img src="https://github.com/Onethybeing/baton/actions/workflows/go.yml/badge.svg" alt="CI"></a>
  <a href="https://github.com/Onethybeing/baton/releases/latest"><img src="https://img.shields.io/github/v/release/Onethybeing/baton" alt="Latest release"></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-MIT-blue" alt="MIT license"></a>
  <a href="https://buymeacoffee.com/onethybeing"><img src="https://img.shields.io/badge/Buy%20me%20a%20coffee-support-ffdd00" alt="Buy me a coffee"></a>
</p>

**Switch Claude Code accounts mid-task and keep the same chat. Hand work to Codex, Copilot, Gemini or OpenCode. One small binary.**

Keep your work and personal Claude accounts on one computer, pick an account and a chat in two key presses, and
**pass the baton** to another account, or to Codex / GitHub Copilot CLI / Gemini CLI / OpenCode, without losing the thread.

**Docs:** [commands](docs/commands.md) · [handoff and shared memory](docs/handoff-and-memory.md) · [configuration](docs/configuration.md) · [troubleshooting](docs/troubleshooting.md)

**Quick start**

1. Install (one line, see [Install](#install)), then open a new terminal.
2. Run `baton`, pick an account and a chat. Add more accounts with **M**.
3. In Claude, `/exit`, press **S**, pick another account: the same chat continues. `baton doctor` checks the setup.

<p align="center"><img src="docs/demo.svg" alt="Demo: the baton start screen, a chat on one account continued on another with the relay handoff, then handed to Codex" width="820"></p>

## Features

| | |
|---|---|
| **Account + chat menus** | `baton` asks which account, then which chat: new, recent (with titles and times) or Claude's full list. Each Claude account shows its 5-hour usage bar and when it resets (or hits the limit); "Pass the baton to" preselects the account with the most room. |
| **Pass the baton, keep the chat** | `/exit`, press **S**, pick another account, then "Continue this chat". Resumed by exact session ID, so it never grabs another terminal's chat. Your flags (`--model` ...) are kept. |
| **Shared context** | All accounts share chat history, memory, skills, plugins, commands and agents. Only the login differs. Settings and `CLAUDE.md` sync (newest copy wins). |
| **Shared MCP servers** | User-level MCP servers are copied to every account at launch. Remove one everywhere from the manage menu. |
| **Separate accounts** | `baton accounts separate <name> on` keeps an account apart (e.g. a work org): its own chats, skills, settings and MCP servers. Switching to or from it hands over with a notes file instead of resuming the same chat. |
| **Folder rules** | Bind a folder to an account; in that folder (and below) baton preselects it and marks it `<- this folder`. |
| **Per-account defaults** | Default `--model` and `--effort` per account. Flags you type still win. |
| **Usage warning** | At 90% usage the status bar warns you and shows when the window resets. |
| **`/usage-all`** | 5-hour and 7-day usage of every account in one table. |
| **Other coding agents** | Accounts can also be **Codex**, **GitHub Copilot CLI**, **Gemini CLI** or **OpenCode** (each with its own login). Switching between tools hands over a short notes file (recent requests, last reply, changed files), so the next tool picks up the work. |
| **Fan-out** | `/fanout <task>` inside Claude: the lead splits the task into independent parts, gives each worker a short shared brief plus its own task card, and runs them in parallel, each in its own git worktree, on the account or tool that fits each part. Background (auto-edit) or visible terminals, switchable per worker; a live dashboard (`baton fan`); results merged into one branch. |
| **Easy login** | Shows which email each account uses, and how to log a new account in through a private window so the others stay logged in. |
| **Safe by design** | Never reads or prints credentials. Deleting an account unlinks shared folders first, so shared data is never touched. A damaged account list is backed up and recovered. |

<p align="center"><img src="docs/switch.svg" alt="Pass the baton: switch account and continue the same chat" width="820"></p>

<p align="center">
  <img src="docs/statusline.svg" alt="Status bar with account tag and usage warning" width="700"><br>
  <img src="docs/usage.svg" alt="/usage-all table" width="700">
</p>

## Install

baton is one small binary (no Node.js or other runtime needed). Needs [Claude Code](https://code.claude.com).

**Windows** (PowerShell 5.1 or 7):

```powershell
irm https://github.com/Onethybeing/baton/releases/latest/download/install.ps1 | iex
```

**macOS / Linux** (bash or zsh):

```bash
curl -fsSL https://github.com/Onethybeing/baton/releases/latest/download/install.sh | bash
```

The installer puts the binary in `~/.baton/bin` (after checking its SHA-256) and runs `baton install`, which adds one
line to your shell profile, installs `/usage-all` and `/fanout`, and points the status line at `baton statusline`.
Your existing status line is kept and shown after the account tag (backup: `settings.json.bak`). Run it again to
update. Then open a new terminal and run `baton` (`cc` works too).

**Package managers** (from the next release on):

```
brew install --cask onethybeing/tap/baton
scoop bucket add baton https://github.com/Onethybeing/scoop-bucket; scoop install baton
winget install Onethybeing.baton
```

**As a Claude Code plugin** (adds `/baton:usage-all`, `/baton:fanout` and the setup skill, which installs the binary; the short `/usage-all` and `/fanout` names come from `baton install`):

```
/plugin install baton --marketplace Onethybeing/baton
```

**Let your coding agent do it:** ask Claude Code, Codex or Copilot to *"set up baton using `skills/baton-setup/SKILL.md`
from github.com/Onethybeing/baton"*. The skill covers checks, install, verification, accounts and troubleshooting, and
never touches your logins (you sign in yourself). `baton install` also copies it to `~/.claude/skills/baton-setup/`, so
later you can just ask Claude to add an account or fix baton.

## Use

| Command | What it does |
|---|---|
| `baton` | Pick account (folder rule, else last used), then chat |
| `baton -c`, `baton --resume` | Pick account, skip the chat menu |
| `baton --model sonnet` | Any Claude flag passes through (and survives a switch) |
| **M** in the account menu | Add, rename, delete, folder rules, default model/effort, remove a shared MCP server |
| `claude-<name>` | Start one account directly, one command per account |
| `/usage-all` (inside Claude) | Usage of all accounts |
| `/fanout <task>` (inside Claude) | Split a task across accounts and tools; `--bg`, `--tabs`, `--plan`, `--max N`, `--accounts a,b` |
| `baton fan` | Live dashboard of the newest fan-out run |
| `baton handoff --export` / `--import <file>` | One zip with the handoff notes, uncommitted changes and new files, to continue on another PC or hand to a teammate |
| `baton memory` / `memory sync --write` | Keep CLAUDE.md, AGENTS.md, GEMINI.md and Copilot's instructions in step (dry run without `--write`) |
| `baton note drop <n>` | Hide entry #n from shared context and future handoffs. Find IDs with `baton context --json`. |
| `baton note [decision\|todo\|gotcha] <text>`, `baton note done <n>` | Shared project memory: facts every account and tool sees (also `/note` inside Claude) |
| `baton context [--json]` | Show it: decisions, open todos, gotchas and the chain of handoffs. Every handoff note includes it, and Claude loads it when it starts, after `/clear` and after compaction |
| `baton find <text> [--json]` | Search chats of every tool, folder and account (titles and your requests; OpenCode: titles of the current folder); pick one to reopen it. `--json` prints an array of matches with agent, account, id, title, folder and time (Unix milliseconds). Claude titles taken from a prompt are blank in JSON. Use `baton find -- --json` to search for the literal flag. |
| `baton export <id or search text> [--md] [-o file]` | Write one chat as Markdown with user and assistant turns and one line per group of tool calls. Supports Claude, Codex, Copilot, Gemini and OpenCode in the current folder. Use an exact ID for ambiguous matches. `-o` creates a new file. Review the text before sharing. |
| `baton usage --history` | Daily usage peaks of the last 7 days per account |
| `baton vscode <account>` | Use that account in the Claude Code VS Code extension (`off` = main). VS Code applies it to every window |
| `baton ps` | Every running Claude Code session across accounts, the ones that need you (permission or a question) first |
| `baton budget` | This account's usage. Claude also gets it on each prompt from 50% on (a hook `baton install` adds), so it can finish cleanly instead of stopping mid-task |
| `baton accounts list --table` | Show aligned account names, tools, login emails and folder rules |
| `--json` on `baton find`, `baton ps`, `baton accounts list`, `baton usage`, `baton fan list` | Machine-readable output for scripts |
| `baton completion powershell\|bash\|zsh\|fish` | Tab completion. In fish, run `baton completion fish \| source`. |
| `NO_COLOR=1` | Turns off colors everywhere (bold and the selected row stay) |
| `BATON_NO_ANIMATION=1` | Turns off the start screen and the relay handoff animation |
| `baton notify on` / `off` / `test` | Desktop notification when Claude waits for you (a permission or a question) or a fan-out worker finishes or fails (off by default) |
| `baton doctor` | Checks the install, logins and links. `--fix` repairs install issues. `--json` returns an array of checks with name, status (ok/warn/fail) and detail. Repair notes go to stderr in JSON mode. |

<p align="center"><img src="docs/manage.svg" alt="Manage accounts menu" width="520"></p>

**Other tools (Codex, Copilot, Gemini, OpenCode):** when you add an account and more than one tool is installed, baton asks which tool it is
for. The first account of a tool uses that tool's existing login (`~/.codex`, `~/.copilot`); more accounts get their own
folder. A chat can't move between different tools (each stores chats in its own format), so a switch to another tool
offers **"Continue with handoff"**: baton writes `~/.baton/handoffs/<folder>.md` (title, recent requests and last reply of the
previous chat, plus git status, diff size and recent commits) and starts the next tool with a prompt to read it.
It works in both directions: from Claude it reads the exact chat you were in; from Codex, Copilot, Gemini or OpenCode it reads their
newest chat in the same folder from their own logs (including Codex's compressed `.jsonl.zst` files).
Claude to Claude switches still continue the exact same chat. You can also start any tool on another tool's chat:
its start menu has **Continue a chat from another tool...**.

**Logging in a new account:** add it, type `/login` in Claude, close the page that opens, and open the printed
link in a private/incognito window. Otherwise the browser reuses the account it is already signed in to.

Set `BATON_WARN` (default `90`) to change the usage-warning threshold.

## Fan-out

`/fanout add login, signup and their tests` (inside Claude, in a git repo):

1. **Plan.** The lead Claude looks only at what it needs, decides whether the task really splits into independent parts
   (if not, it says so and does it directly), and assigns each part: hard parts to a Claude account (Opus if
   you like), mechanical ones (tests, docs, boilerplate) to Codex, Copilot or a cheaper model.
2. **Context, compact.** Every worker gets the same short `brief.md` (goal, conventions, exact contracts between parts)
   and its own `card-<id>.md` (owned files, check to run). No chat history, so each worker starts lean.
3. **Run.** You choose per run, and can switch per worker:
   - **Background (auto-edit):** headless; workers edit and run commands only inside their own worktree.
   - **Visible terminals:** a Windows Terminal tab (tmux on macOS/Linux) with the dashboard on top and one pane per worker.
4. **Watch.** `baton fan`: state, files changed and last action per worker. `t` moves a background worker into a
   terminal with the same chat; exiting a terminal worker offers to send it back to the background. `k` stops one.
5. **Merge.** Each worker writes a short `result.md`. `collect` merges finished branches into `fan/<run>/all` in a separate
   worktree (your folder is untouched), reports conflicts, and the lead runs the checks there. Nothing is pushed
   without asking.

```
 baton fan · add login, signup and their tests              02:14 elapsed
    #   Task          Agent·account       State          Files  Last action
  › 1   Login API     claude·work         ● working      4      Edit src/auth/session.ts
    2   Signup API    claude·personal     ● working      3      Bash npm test
    3   Tests         codex·cx            ✔ done         2      finished
 ──────────────────────────────────────────────────────────────────────────────
 [↑↓] select  [Enter] details  [t] open in terminal  [k] stop  [m] merge finished  [q] quit
```

## Speed and size

Measured with `tests/perf` (CI fails if a budget is exceeded):

| | Linux | Windows | Budget |
|---|---|---|---|
| Binary | 4.7 MB | 5.1 MB | 15 MB |
| `baton version` (start to exit) | 3 ms | 18 ms | 100 ms |
| Status line refresh (start to exit) | 3 ms | 19 ms | 150 ms |
| Status line peak memory | 5 MB | (not reported) | 30 MB |

## How it works

**How it's wired:** every account is its own Claude config folder with its own login, but the folders that hold
chats, memory and skills are links to one shared place. The status line reports usage and the current chat back to baton.

```mermaid
flowchart LR
    you(["You"]) -->|"baton"| menu["Account menu<br/>+ chat menu"]
    menu -->|"CLAUDE_CONFIG_DIR=~/.claude"| work["Claude as 'work'<br/>login: ~/.claude"]
    menu -->|"CLAUDE_CONFIG_DIR=~/.claude-personal"| pers["Claude as 'personal'<br/>login: ~/.claude-personal"]

    subgraph shared["Shared by every account (in ~/.claude)"]
        hist[("projects<br/>chats + memory")]
        tools[("skills, plugins,<br/>commands, agents")]
    end

    work --- hist
    work --- tools
    pers -. "linked" .-> hist
    pers -. "linked" .-> tools

    work -->|"status line"| sl["baton statusline"]
    pers -->|"status line"| sl
    sl -->|"usage %"| usage[("usage/*.json")]
    sl -->|"current chat ID"| runs[("runs/*.txt")]
    usage --> warn["/usage-all<br/>+ limit warning"]
    runs -->|"Continue this chat"| menu
    menu -->|"CODEX_HOME / COPILOT_HOME"| other["Codex / Copilot<br/>own logins"]
    other -. "switch tool" .-> notes[("handoffs/*.md<br/>notes for the next tool")]
    work -. "switch tool" .-> notes
```

**Passing the baton:** the chat lives in the shared history, so another account can pick it up by its ID.

```mermaid
sequenceDiagram
    actor You
    participant B as baton
    participant W as Claude (work)
    participant H as Shared history
    participant P as Claude (personal)

    You->>B: baton, pick "work", "New chat"
    B->>W: start with --session-id X
    W->>H: saves chat X
    W-->>B: status line reports chat X
    Note over W: usage hits 90%, warning shown
    You->>W: /exit
    You->>B: S, pick "personal", "Continue this chat"
    B->>P: start with --resume X
    H->>P: loads chat X
    P-->>You: same chat continues on the other account
```

Claude Code keeps one login per config folder (`CLAUDE_CONFIG_DIR`). The first account uses `~/.claude`; each
other account gets `~/.claude-<name>`, whose `projects`, `file-history`, `skills`, `plugins`, `commands`,
`agents`, `rules` and `output-styles` folders are links (junctions on Windows, symlinks elsewhere) to `~/.claude`. So every account sees the
same chats and memory, and `--resume <id>` works across accounts. The account list is `accounts.json` in
`~/.baton` (not committed).

| File | Role |
|---|---|
| `cmd/baton` | The `baton` command (subcommands: menus, `fan`, `install`, `shell-init`, `statusline`, `usage`, ...) |
| `internal/accounts` | `accounts.json`: load/repair/save, add, rename, delete, folder rules, defaults |
| `internal/share` | Links the shared folders (junctions / symlinks), newest-wins settings, safe delete |
| `internal/launch` | Starts Claude / Codex / Copilot as an account; the pass-the-baton loop |
| `internal/tui` | Account, chat and manage menus |
| `internal/claude` | Recent chats, usage snapshots and table, MCP sharing |
| `internal/statusline` | Account tag, limit warning, usage snapshots, current chat ID |
| `internal/agents` | Codex / Copilot / Gemini / OpenCode launch details, chat readers, handoff notes |
| `internal/fanout` | Fan-out: worktrees, workers, terminals, dashboard, merge |
| `internal/shell` | `baton install` and `baton shell-init` (profile line, status line, slash commands) |
| `commands/*.md` | `/usage-all` and `/fanout` (embedded in the binary) |
| `skills/baton-setup/SKILL.md` | Agent skill: lets a coding agent install, check, extend or repair baton (embedded, installed to `~/.claude/skills`) |
| `install.ps1`, `install.sh` | Download the release binary, check it, run `baton install` |
| `tests/e2e` | Terminal end-to-end tests with stand-in agents (`pty_test.py`) |

## Limits

- A running Claude session can't change its account; `/exit`, then **S**, is the fastest switch.
- Usage numbers update only while an account is in use (Claude Code sends usage to the running account only).
- MCP servers are shared union-style: removing one with `claude mcp remove` in a single account brings it back at
  the next launch; use **M → Remove a shared MCP server** instead.
- Fan-out workers in the background run with edits and shell commands allowed inside their worktree (Claude:
  `acceptEdits` + Bash; Codex: `workspace-write` sandbox; Copilot: `--allow-all-tools`; Gemini: `--approval-mode=yolo`, after you trust `~/.baton/fanout` in Gemini once; OpenCode: `run --auto`). Use visible terminals to approve each step.
- Gemini CLI: Google no longer accepts personal Google logins for it (it points to Antigravity). Personal accounts need an API key (`GEMINI_API_KEY`) or Vertex AI.
- Homebrew, Scoop and winget packages are published from the next release on (winget after Microsoft's review).

## Support

baton is free and open source. If it saves you time, you can [buy me a coffee](https://buymeacoffee.com/onethybeing).

## License

[MIT](LICENSE)
