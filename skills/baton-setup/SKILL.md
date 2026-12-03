---
name: baton-setup
description: Install, configure, check or repair baton (switch between several Claude Code accounts and keep the same chat; hand work to Codex or Copilot CLI; fan out tasks). Use when the user asks to set up baton, add or log in another Claude/Codex/Copilot account, fix "baton not recognized", a missing status bar tag, /usage-all or /fanout, or to uninstall baton.
---

# Set up baton for the user

baton lives in `~/.baton` (the git repo itself). It adds the commands `baton` (Windows also `cc` and
`claude-<account>`), a status bar tag showing the active account, and the slash commands `/usage-all` and `/fanout`.

## Rules (always)

- Never open, print, copy or commit credential files: `.credentials.json`, `auth.json`, tokens, keys.
  Logging in is done by the user in their browser; you only tell them how.
- Never delete `~/.claude`, `~/.codex` or `~/.copilot`, and never delete an account folder by hand
  (they contain links into the main account; use baton's own Delete, which unlinks first).
- Say what you will change before changing it: the installer edits shell profiles and Claude's `settings.json`.
- Keep answers short. Show the user the exact command when they must type something themselves.

## 1. Check what is there

| Check | Command | Need |
|---|---|---|
| OS and shell | Windows: PowerShell 5.1 or 7; macOS/Linux: bash or zsh | |
| git | `git --version` | any |
| Node.js | `node --version` | 18+ (22.15+ to read Codex's compressed chat logs) |
| Claude Code | `claude --version` | installed and logged in once |
| Already installed? | `~/.baton/accounts.json` exists, or `baton` runs | then skip to step 4 |
| Other agents (optional) | `codex --version`, `copilot --version` | only if the user wants them |

If Node.js or Claude Code is missing, tell the user how to install it and stop until it is there.

## 2. Get baton into `~/.baton`

The folder must be exactly `~/.baton` (`$HOME\.baton` on Windows).

- New: `git clone https://github.com/Onethybeing/baton.git ~/.baton`
  (private repository: the user needs access; `gh auth status` shows whether `gh repo clone Onethybeing/baton ~/.baton` will work).
- Update an existing install: `git -C ~/.baton pull --ff-only`.
- Never overwrite a `~/.baton` that has uncommitted changes; show `git -C ~/.baton status --short` and ask.

## 3. Run the installer

- Windows: `powershell -NoProfile -ExecutionPolicy Bypass -File "$HOME\.baton\install.ps1"`
- macOS / Linux: `bash ~/.baton/install.sh`

It is safe to run again. It:
1. adds one line to the shell profile(s) (Windows: both PowerShell `profile.ps1` files; macOS/Linux: `~/.bashrc`,
   `~/.zshrc` and on macOS `~/.bash_profile`),
2. copies `/usage-all` and `/fanout` to `~/.claude/commands/` and this skill to `~/.claude/skills/baton-setup/`,
3. points Claude Code's status line to baton and keeps the old status line after the account tag
   (backup: `settings.json.bak`).

## 4. Verify

- The user opens a **new** terminal and runs `baton`: an account menu appears. (Old terminals don't have the command.)
- `~/.claude/settings.json` has `"statusLine"` with a command containing `.baton/statusline.js`.
- `~/.claude/commands/usage-all.md` and `fanout.md` exist.

## 5. Accounts

The default account is `~/.claude` (named `main` until renamed). Extra accounts each get their own login folder
and share chat history, memory, skills, plugins, commands and agents with the main one.

- Add (the user can also use `baton` -> **M** -> Add an account):
  `node ~/.baton/accounts.js add <name> [claude|codex|copilot]`
  - Names: lowercase letters, digits, `-`, `_`.
  - The first Codex / Copilot account uses that tool's existing login (`~/.codex`, `~/.copilot`); later ones get a new folder.
- Log in (the user does this, you can't): run `baton`, pick the new account, start a new chat, type `/login`.
  Tell them: don't use the browser tab that opens automatically (it is signed in to the other account); copy the
  link Claude prints into a **Private/Incognito** window and sign in to the new account there. Other accounts stay logged in.
- Optional, on request:
  - default model/effort per account: `node ~/.baton/accounts.js defaults <name> <model|=|-> <effort|=|->`
  - folder rule (this folder and below preselect an account): `node ~/.baton/accounts.js bind <name> <folder>`
  - list: `node ~/.baton/accounts.js list` (fields separated by the `\x1f` character)

## 6. Show the user how to use it (one short table)

| Command | What it does |
|---|---|
| `baton` | pick an account, then a chat |
| `/exit`, then **S** | pass the baton: switch account (same chat) or tool (handoff notes) |
| `/usage-all` (in Claude) | 5-hour and 7-day usage of every account |
| `/fanout <task>` (in Claude) | split a task across accounts/tools in parallel worktrees; `baton fan` shows the dashboard |

## Troubleshooting

| Problem | Fix |
|---|---|
| `baton` not recognized | open a new terminal; else check the profile line from step 3 is present |
| Windows: "running scripts is disabled" | `Set-ExecutionPolicy -Scope CurrentUser RemoteSigned` (ask the user first) |
| no account tag in the status bar | `node ~/.baton/setup-statusline.js`, then restart Claude |
| account shows "(not logged in)" | the user logs in as in step 5 |
| `accounts.json` damaged | run `baton` once: it keeps a copy (`accounts.broken-*.json`) and recovers the accounts |
| Codex worker fails in `/fanout` with a model error | set a model Codex accepts on that account (`defaults`), or in `~/.codex/config.toml` |

## Uninstall (only when asked)

1. Remove the baton line from the shell profile(s) listed in step 3.
2. In `~/.claude/settings.json` (and each extra account's `settings.json`), set `statusLine` back to the old
   command from `~/.baton/statusline-inner.txt`, or remove it.
3. Delete `~/.claude/commands/usage-all.md`, `~/.claude/commands/fanout.md` and `~/.claude/skills/baton-setup/`.
4. Extra accounts: delete them in `baton` -> **M** first (it unlinks the shared folders safely), then `~/.baton`.
