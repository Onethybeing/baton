---
name: baton-setup
description: Install, configure, check or repair baton (switch between several Claude Code accounts and keep the same chat; hand work to Codex, Copilot, Gemini CLI or OpenCode; fan out tasks). Use when the user asks to set up or update baton, add or log in another Claude/Codex/Copilot account, fix "baton not recognized", a missing status bar tag, /usage-all or /fanout, or to uninstall baton.
---

# Set up baton for the user

baton is one binary in `~/.baton/bin` (data lives in `~/.baton`). It adds the command `baton` (PowerShell also `cc`,
every shell `claude-<account>`), a status bar tag with the active account, and the slash commands `/usage-all` and `/fanout`.

## Rules (always)

- Never open, print, copy or commit credential files (`.credentials.json`, `auth.json`, tokens, keys). Logging in is done
  by the user in their browser; you only tell them how.
- Never delete `~/.claude`, `~/.codex` or `~/.copilot`, and never delete an account folder by hand (it holds links into the
  main account). Use `baton accounts remove`, which unlinks first and keeps a tool's own folder.
- Say what you will change before changing it: `baton install` edits shell profiles and Claude's `settings.json`.
- Keep answers short. Show the exact command when the user must type something themselves.

## 1. Check what is there

| Check | Command | Need |
|---|---|---|
| OS and shell | Windows: PowerShell 5.1 or 7; macOS/Linux: bash or zsh | |
| Claude Code | `claude --version` | installed and logged in once |
| Already installed? | `~/.baton/bin/baton version` | use `baton version --json` for build details, then skip to step 3 (or rerun step 2 to update) |
| GitHub CLI (private repo only) | `gh auth status` | logged in, with access to the baton repository |
| Other agents (optional) | `codex --version`, `copilot --version` | only if the user wants them |

## 2. Install or update

Download the installer from the latest release and run it; it is safe to run again (that is also how to update).

- Windows (PowerShell): `gh release download --repo Onethybeing/baton --pattern install.ps1 --dir $env:TEMP --clobber; & "$env:TEMP\install.ps1"`
- macOS / Linux: `gh release download --repo Onethybeing/baton --pattern install.sh --dir /tmp --clobber && bash /tmp/install.sh`
- Once the repository is public: `irm https://github.com/Onethybeing/baton/releases/latest/download/install.ps1 | iex`
  or `curl -fsSL https://github.com/Onethybeing/baton/releases/latest/download/install.sh | bash`

The installer checks the binary's SHA-256 against `checksums.txt`, puts it in `~/.baton/bin` and runs `baton install`, which:
1. adds one line to the shell profile(s) (Windows: both PowerShell `profile.ps1` files; macOS/Linux: `~/.bashrc`, `~/.zshrc`,
   and on macOS `~/.bash_profile`) and removes lines of the old PowerShell/Node version,
2. copies `/usage-all`, `/fanout` and this skill into `~/.claude/`,
3. points Claude Code's status line to `~/.baton/bin/baton statusline` and keeps the old status line after the account tag
   (backup: `settings.json.bak`).

For fish, the installer leaves `config.fish` alone. The user can add
`~/.baton/bin/baton shell-init fish | source` there for PATH and tab completion.

An existing `~/.baton` (accounts, folder rules, usage) keeps working; nothing needs migrating.

## 3. Verify

- The user opens a **new** terminal and runs `baton`: an account menu appears (old terminals don't have the command).
- `~/.baton/bin/baton version` prints a version, and `baton doctor` shows no ✖.
- `~/.claude/settings.json` has `"statusLine"` with the command `~/.baton/bin/baton statusline`.
- The account tag shows the context percentage when Claude Code supplies it. At 80% or higher it suggests saving a `/note` or handing off before compaction.

## 4. Accounts

The default account is `~/.claude` (named `main` until renamed). Extra Claude accounts each get their own login folder and
share chat history, memory, skills, plugins, commands and agents with the main one.

| Task | Command |
|---|---|
| find chats | `baton find <text> --json` returns up to 20 matches, newest first. Each result has agent, account, id, title, folder and time (Unix milliseconds). A Claude prompt used as a title is blank in JSON. Use `baton find --json -- <text>` for literal queries. |
| export chat | `baton export <id or search text> [--md] [-o file]` writes one chat as Markdown with user and assistant turns and one line per group of tool calls. Supports Claude, Codex, Copilot, Gemini and OpenCode in the current folder. Use an exact ID for ambiguous matches. `-o` creates a new file. Review the text before sharing. |
| running sessions | `baton ps` lists every running Claude Code session across accounts (needs permission / asked you first); `baton ps --json` gives account, id, name, folder, state, needs_you, pid, updated. |
| VS Code extension | `baton vscode <account>` makes the Claude Code extension use that account in every VS Code window (`baton vscode off` = main); the user reloads VS Code. Per-folder accounts are not possible (the setting is machine-scoped). |
| list | `baton accounts list --table` for people or `baton accounts list --json` (array of {name, dir, model, effort, email, folders, agent}); without flags, fields are separated by the `\x1f` character |
| separate | `baton accounts separate <name> on\|off`: on = the account shares no chats, skills, settings or MCP servers (for work and personal kept apart) |
| add | `baton accounts add <name> [claude\|codex\|copilot\|gemini\|opencode]` (names: lowercase letters, digits, `-`, `_`) |
| rename | `baton accounts rename <old> <new>` |
| delete | `baton accounts remove <name> --yes` (only when the user asked; it logs that account out on this PC) |
| default model / effort | `baton accounts defaults <name> <model\|=\|-> <effort\|=\|->` (`=` keeps, `-` clears) |
| folder rule | `baton accounts bind <name> <folder>` / `baton accounts unbind <folder>` |

The first Codex / Copilot / Gemini account uses that tool's existing login (`~/.codex`, `~/.copilot`, `~/.gemini`, `~/.local/share/opencode`); later ones get a new folder.

**Log in** (the user does this, you can't): run `baton`, pick the new account, start a new chat, type `/login`. Tell them:
don't use the browser tab that opens automatically (it is signed in to the other account); copy the link Claude prints into
a **Private/Incognito** window and sign in to the new account there. The other accounts stay logged in.

## 5. Show the user how to use it (one short table)

| Command | What it does |
|---|---|
| `baton` | pick an account, then a chat |
| `baton note --help` | show usage without saving a note. Every subcommand accepts `--help` or `-h` immediately after its name. |
| `/exit`, then **S** | pass the baton: switch account (same chat) or tool (handoff notes) |
| `/usage-all` (in Claude) | 5-hour and 7-day usage of every account |
| `/fanout <task>` (in Claude) | split a task across accounts/tools in parallel worktrees; `baton fan` shows the dashboard |
| `/note` (in Claude), `baton note <kind> <text>` | shared project memory (decisions, todos, gotchas) that every account and tool sees; `baton context` shows it. Find IDs with `baton context --json` and hide mistakes with `baton note drop <n>` |

## Troubleshooting

| Problem | Fix |
|---|---|
| anything | first run `baton doctor` (or `~/.baton/bin/baton doctor`): it lists problems and fixes; `--fix` repairs install issues. Use `baton doctor --json` for scripts and read the checks even on exit code 1 |
| `baton` not recognized | open a new terminal; else run `~/.baton/bin/baton install` again |
| Windows: "running scripts is disabled" | `Set-ExecutionPolicy -Scope CurrentUser RemoteSigned` (ask the user first) |
| no account tag in the status bar | `~/.baton/bin/baton install`, then restart Claude |
| account shows "(not logged in)" | the user logs in as in step 4 |
| `accounts.json` damaged | run `baton` once: it keeps a copy (`accounts.broken-*.json`) and recovers the accounts |
| chats or memory disappeared after `claude purge` or short `cleanupPeriodDays` | sharing Claude accounts link `projects/`; raise `cleanupPeriodDays` in each sharing account's `settings.json` to match main (`baton doctor` flags lower values), or isolate an account with `baton accounts separate <name> on` |
| Codex worker fails in `/fanout` with a model error | set a model Codex accepts: `baton accounts defaults <codex account> <model> =` |

## Uninstall (only when asked)

1. Remove the line containing `baton shell-init` from the shell profile(s) listed in step 2.
2. In `~/.claude/settings.json`, set `statusLine` back to the command in `~/.baton/statusline-inner.txt`, or remove it,
   and remove the `baton budget --hook` (`UserPromptSubmit`), `baton context --hook` (`SessionStart`) and `baton notify --hook` (`Notification`) entries under `hooks`.
3. Delete `~/.claude/commands/usage-all.md`, `~/.claude/commands/fanout.md` and `~/.claude/skills/baton-setup/`.
   If baton was installed as a Claude Code plugin, remove it too: `claude plugin uninstall baton`.
4. Run `baton vscode off` so the VS Code extension goes back to `~/.claude` (if it says it cannot edit the settings file, remove the `CLAUDE_CONFIG_DIR` entry from `claudeCode.environmentVariables` by hand).
5. Remove extra accounts with `baton accounts remove <name> --yes` first (unlinks shared folders safely), then delete `~/.baton`.
