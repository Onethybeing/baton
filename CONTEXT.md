# CONTEXT: baton (Claude Code account switcher)

Living context for any agent (Claude, Codex, Gemini, Cursor). Read first, update with every change.

## Goal
Run several Claude Code accounts on one computer and switch between them fast, without
`/logout` + `/login`, keeping the same chat when switching.

## Hard constraints
- Windows: must work in Windows PowerShell 5.1 **and** PowerShell 7, in every host (console, VS Code, Cursor).
- macOS/Linux: `baton.sh` must run on bash 3.2 (macOS default).
- Command is `baton` everywhere; on Windows `cc` is a short alias (not on Unix: `cc` is the C compiler there).
- Never read, print or commit credentials or personal data. Per-user files are git-ignored:
  `accounts.json`, `last.txt`, `usage/`, `mcp-state.json`, `statusline-inner.txt`.
- One account per Claude process: the login is fixed when Claude starts (`CLAUDE_CONFIG_DIR`).
- Repo is private; no personal names, emails, paths or account names in tracked files (examples use
  `main`, `work`, `personal`, `@example.com`).

## Files
| File | Role |
|---|---|
| `baton.ps1` | Windows launcher: account menu (folder rule > last used), chat menu, manage menu (M), switch loop (S) |
| `baton.sh` | macOS/Linux launcher with the same flow; uses `accounts.js` for the account list |
| `shell.ps1` | Defines `baton`, `cc` and one `claude-<name>` per account (generated from `accounts.json`); dot-sourced from both `profile.ps1` files |
| `accounts.js` | Account list CLI for `baton.sh` (list / add / rename / remove / bind / unbind / defaults); list fields split by `\x1f` |
| `sessions.js` | Recent chats of a folder from `~/.claude/projects/<slug>/*.jsonl` (slug = path with non-alphanumerics as `-`); JSON or `--tsv` |
| `mcp-sync.js` | Shares user-level `mcpServers` across accounts' `.claude.json` (union; changed copy wins); `--list`, `--remove` |
| `statusline.js` | `● <account>` tag + your own status line (`statusline-inner.txt`) + limit warning; saves usage snapshots to `usage/` |
| `usage.js` + `commands/usage-all.md` | `/usage-all` table from the snapshots |
| `install.ps1`, `install.sh`, `setup-statusline.js` | Installers; status line is set automatically, old one kept as inner |
| `docs/*.svg` | README screenshots (drawn, example data only) |

## Account record (`accounts.json`)
`{"name", "dir" ('' = ~/.claude), "model", "effort", "folders": [paths]}`

## Decisions log
- Name: **baton** ("pass the baton" between accounts, later agents). Install folder `~/.baton`; repo renamed from `cc-account-switcher`.
- Separate config dir per account (official approach), not `setup-token` tokens: tokens are inference-only (no Remote Control).
- Share `projects`, `file-history`, `skills`, `plugins`, `commands`, `agents` with links (junctions on Windows, no admin; symlinks on Unix); settings and `CLAUDE.md` are copied newest-wins at each launch (Claude writes them atomically, which would break links).
- Windows account JSON is written by hand: `ConvertTo-Json` on arrays is broken in PowerShell 5.1. The loader repairs the old `{"value":[...]}` shape and recovers damaged files (backup kept).
- Switching resumes by exact session ID (`--session-id` for new chats, `--resume <id>` for chosen ones), never `--continue`, which can pick another terminal's chat. Non-chat flags survive a switch.
- MCP sharing is union-only so nothing is lost when a running Claude rewrites its `.claude.json`; removal is an explicit menu action.
- Folder rules preselect (never auto-start) the account; the most specific folder wins.
- Per-account `--model`/`--effort` are added at launch unless the user typed them.
- Limit warning threshold: `BATON_WARN` (default 90); suggests the account with the most room (5h and 7d, reset windows count as free).
- `baton.sh` reads the account list with `IFS=$'\x1f'`: with tabs, bash merges empty fields and shifts later ones.
- New-account login: the browser is usually signed in to another account, so the user opens the login link in a private window.
- Deleting an account unlinks links first, then deletes the folder, so shared data is never followed.
- winget/scoop need a public repo: not possible while private.

## Status
- Tested with simulated keypresses in a pseudo-terminal and a stand-in `claude`:
  - Windows PowerShell 5.1 and 7: pick, new chat, switch + continue same chat, flags kept, `baton -c`, add/rename/delete, damaged-file recovery, folder rule, defaults, typed flag wins, rule removal.
  - Linux (WSL Ubuntu, bash 5): add, new chat, switch + continue, folder rule, defaults, `baton -c`, rename, delete.
  - `mcp-sync.js`, `statusline.js` warning, `setup-statusline.js`: sandbox tests with a fake home folder.
- Not tested: real browser `/login`, macOS (bash 3.2 syntax used but not run on a Mac).

## Ideas / next
- Other coding agents (Codex, OpenCode, Gemini CLI) with shared project context: proposed, not built.

## Maintenance contract
Update this file in the same commit as any change to behaviour, files, decisions or status.
