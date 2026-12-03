<p align="center"><img src="docs/banner.svg" alt="baton - pass the baton between Claude accounts" width="900"></p>

**Baton** lets you use several Claude accounts (for example work and personal) on one computer. Pick an
account and a chat in two key presses, and when one account hits its limit, **pass the baton** to another
account and keep the same chat.

<p align="center"><img src="docs/menu.svg" alt="Account menu and chat menu" width="820"></p>

## Features

| | |
|---|---|
| **Account + chat menus** | `baton` asks which account, then which chat: new, recent (with titles and times) or Claude's full list. |
| **Pass the baton, keep the chat** | `/exit`, press **S**, pick another account, then "Continue this chat". Resumed by exact session ID, so it never grabs another terminal's chat. Your flags (`--model` ...) are kept. |
| **Shared context** | All accounts share chat history, memory, skills, plugins, commands and agents. Only the login differs. Settings and `CLAUDE.md` sync (newest copy wins). |
| **Shared MCP servers** | User-level MCP servers are copied to every account at launch. Remove one everywhere from the manage menu. |
| **Folder rules** | Bind a folder to an account; in that folder (and below) baton preselects it and marks it `<- this folder`. |
| **Per-account defaults** | Default `--model` and `--effort` per account. Flags you type still win. |
| **Limit warning** | At 90% usage the status bar suggests the account with the most room left. |
| **`/usage-all`** | 5-hour and 7-day usage of every account in one table. |
| **Other coding agents** | Accounts can also be **Codex** or **GitHub Copilot CLI** (each with its own login). Switching between tools hands over a short notes file (recent requests, last reply, changed files), so the next tool picks up the work. |
| **Easy login** | Shows which email each account uses, and how to log a new account in through a private window so the others stay logged in. |
| **Safe by design** | Never reads or prints credentials. Deleting an account unlinks shared folders first, so shared data is never touched. A damaged account list is backed up and recovered. |

<p align="center"><img src="docs/switch.svg" alt="Pass the baton: switch account and continue the same chat" width="820"></p>

<p align="center">
  <img src="docs/statusline.svg" alt="Status bar with account tag and limit warning" width="700"><br>
  <img src="docs/usage.svg" alt="/usage-all table" width="700">
</p>

## Install

Needs [Claude Code](https://code.claude.com) and [Node.js](https://nodejs.org). The repo must live in `~/.baton`.

**Windows** (PowerShell 5.1 or 7):

```powershell
gh repo clone <owner>/baton "$HOME\.baton"; & "$HOME\.baton\install.ps1"
```

**macOS / Linux** (bash or zsh):

```bash
gh repo clone <owner>/baton ~/.baton && ~/.baton/install.sh
```

The installer adds `baton` to your shell profile, installs `/usage-all`, and points the status line at
`statusline.js`. Your existing status line is kept and shown after the account tag (backup: `settings.json.bak`).
Then open a new terminal and run `baton` (on Windows `cc` works too).

## Use

| Command | What it does |
|---|---|
| `baton` | Pick account (folder rule, else last used), then chat |
| `baton -c`, `baton --resume` | Pick account, skip the chat menu |
| `baton --model sonnet` | Any Claude flag passes through (and survives a switch) |
| **M** in the account menu | Add, rename, delete, folder rules, default model/effort, remove a shared MCP server |
| `claude-<name>` (Windows) | Start one account directly, one command per account |
| `/usage-all` (inside Claude) | Usage of all accounts |

<p align="center"><img src="docs/manage.svg" alt="Manage accounts menu" width="520"></p>

**Other tools (Codex, Copilot):** when you add an account and more than one tool is installed, baton asks which tool it is
for. The first account of a tool uses that tool's existing login (`~/.codex`, `~/.copilot`); more accounts get their own
folder. A chat can't move between different tools (each stores chats in its own format), so a switch to another tool
offers **"Continue with handoff"**: baton writes `~/.baton/handoffs/<folder>.md` (title, recent requests and last reply of the
previous chat, plus git status, diff size and recent commits) and starts the next tool with a prompt to read it.
It works in both directions: from Claude it reads the exact chat you were in; from Codex or Copilot it reads their
newest chat in the same folder from their own logs (Codex's compressed `.jsonl.zst` files need Node 22.15+).
Claude to Claude switches still continue the exact same chat.

**Logging in a new account:** add it, type `/login` in Claude, close the page that opens, and open the printed
link in a private/incognito window. Otherwise the browser reuses the account it is already signed in to.

Set `BATON_WARN` (default `90`) to change the limit-warning threshold.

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

    work -->|"status line"| sl["statusline.js"]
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
other account gets `~/.claude-<name>`, whose `projects`, `file-history`, `skills`, `plugins`, `commands` and
`agents` folders are links (junctions on Windows, symlinks elsewhere) to `~/.claude`. So every account sees the
same chats and memory, and `--resume <id>` works across accounts. The account list is `accounts.json` in
`~/.baton` (not committed).

| File | Role |
|---|---|
| `baton.ps1` / `baton.sh` | Launcher (Windows / macOS + Linux) |
| `shell.ps1` | Defines `baton`, `cc` and the `claude-<name>` commands on Windows |
| `accounts.js` | Account list helper used by `baton.sh` |
| `sessions.js` | Recent chats of a folder |
| `mcp-sync.js` | Shares user-level MCP servers across accounts |
| `statusline.js` | Account tag, limit warning, usage snapshots, current chat ID |
| `agents.js` | Codex / Copilot launch details and handoff notes |
| `usage.js`, `commands/usage-all.md` | `/usage-all` |
| `install.ps1`, `install.sh`, `setup-statusline.js` | Installers |

## Compared with other switchers

| | **baton** | [fprochazka/claude-code-auth-switch](https://github.com/fprochazka/claude-code-auth-switch) | [ukogan/claude-account-switcher](https://github.com/ukogan/claude-account-switcher) | [keven-bardales/claude-account-switcher](https://github.com/keven-bardales/claude-account-switcher) |
|---|---|---|---|---|
| Windows | ✅ native | ❌ Linux only | ❌ | ✅ |
| macOS / Linux | ✅ | ✅ (macOS untested) | ✅ | Linux |
| Interactive menus | ✅ | ❌ | ❌ | confirm prompt |
| Switch and keep the same chat | ✅ | ❌ | ❌ | ❌ |
| Chat picker with titles | ✅ | ❌ | ❌ | ❌ |
| Shared history / memory | ✅ | ✅ | partly | ❌ |
| Usage of every account in one view | ✅ | ❌ (captures it per profile) | ❌ | ❌ |
| Limit warning + suggestion | ✅ | ❌ | ❌ | ❌ |
| Folder → account rules | ✅ | `add_dirs` only | ❌ | ✅ |
| Per-account model / effort | ✅ | ✅ (+ env, roles) | ❌ | ❌ |

## Limits

- A running Claude session can't change its account; `/exit`, then **S**, is the fastest switch.
- Usage numbers update only while an account is in use (Claude Code sends usage to the running account only).
- MCP servers are shared union-style: removing one with `claude mcp remove` in a single account brings it back at
  the next launch; use **M → Remove a shared MCP server** instead.
- Not on winget/scoop yet: both need a public repository.
