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
  `accounts.json`, `last.txt`, `usage/`, `runs/`, `mcp-state.json`, `statusline-inner.txt`.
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
| `statusline.js` | `● <account>` tag + your own status line (`statusline-inner.txt`, run with bash) + limit warning; saves usage snapshots to `usage/` and the current chat ID to `runs/` |
| `usage.js` + `commands/usage-all.md` | `/usage-all` table from the snapshots |
| `fanout.js` | Fan-out: `new/accounts/plan/start/watch/status/wait/open/stop/collect/cleanup/list`, worker wrapper `run` |
| `commands/fanout.md` | `/fanout` instructions for the lead Claude (decide, assign, compact brief + cards, launch, wait, merge) |
| `agents.js` | Codex / Copilot support: installed agents, default homes, launch lines (`CMD`/`ENV`/`ARG`), handoff notes |
| `install.ps1`, `install.sh`, `setup-statusline.js` | Installers; status line is set automatically, old one kept as inner |
| `skills/baton-setup/SKILL.md` | Agent skill (Claude Code skill format, readable by any agent): check, install, verify, accounts, troubleshooting, uninstall. Installers copy it to `~/.claude/skills/baton-setup/` (shared by all accounts) |
| `docs/*.svg` | README screenshots (drawn, example data only) |

## Account record (`accounts.json`)
`{"name", "dir" ('' = ~/.claude), "model", "effort", "folders": [paths], "agent": "claude" | "codex" | "copilot"}`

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
- Code review fixes (PR review, 10 findings):
  - Chat to continue after a switch comes from the status line: baton sets `BATON_RUN_ID`, `statusline.js` writes the
    session's `session_id` to `runs/<id>.txt`; fallback is the ID baton chose, then a file-time guess shown as "(best guess)".
  - A typed prompt (last word that isn't a flag or a value of a known value-flag) is sent on the first launch only.
  - New accounts get a folder no other account uses and that isn't on disk (`~/.claude-<name>-2` ...), because a renamed account keeps its folder.
  - Damaged `accounts.json`: whole entries (with folders/model/effort) are recovered and the list is saved at once (one backup, one warning).
  - Your own status line runs under bash (Git Bash on Windows, never WSL's bash.exe), like Claude Code runs it.
  - `shell.ps1` parses `accounts.json` as JSON (PowerShell 5.1 writes `'` as `'`).
  - `install.sh` also writes `~/.zshrc` when zsh is the shell or on macOS, and `~/.bash_profile` on macOS.
  - `mcp-sync.js` re-reads each `.claude.json` just before writing and changes only `mcpServers`; `--remove` reports locked files and needs a name.
  - `--model=x` / `--effort=x` count as typed flags.
  - Review of PR #2: `baton.sh` took a new account's name from its folder (`work-2` when `~/.claude-work` existed) and
    started the wrong account; it now uses the typed name, cleaned like `accounts.js` does.
- README explains the wiring with two Mermaid diagrams (GitHub renders them).
- Other agents (Codex via `CODEX_HOME`, Copilot via `COPILOT_HOME`; flags read from their `--help`): first account of a
  tool uses its own home (never deleted by baton), more accounts get `~/.<agent>-<name>`. Chats can't move between tools,
  so any switch except Claude to Claude offers a handoff: `agents.js handoff` writes `~/.baton/handoffs/<folder>.md`
  (chat title, last 5 requests, last reply, git status/diff stat/log; Claude: the exact chat; Codex: newest
  `<home>/sessions/**/rollout-*.jsonl[.zst]` whose `session_meta.cwd` is the folder, title from `session_index.jsonl`;
  Copilot: newest `<home>/session-state/*/events.jsonl` whose `session.start` cwd is the folder; the shells pass the
  previous account's folder as the 5th argument) and the next agent starts with a prompt to read it.
  Notes live outside the project so repos stay clean. Usage, status line, MCP sharing and `claude-<name>` are Claude-only.
  Flags typed after `baton` are Claude flags and are never passed to another tool (review of PR #3).
- Shell-to-node calls pass `-` for empty values: Windows PowerShell 5.1 drops empty-string arguments to native programs.

## Status
- Real test on Windows: a chat started on one account (`--session-id`) was resumed on the other (`--resume`) and remembered its content.
- Tested with simulated keypresses in a pseudo-terminal and a stand-in `claude` (which runs the real status line):
  - Windows PowerShell 5.1 and 7: pick, new chat, switch + continue same chat, flags kept, `baton -c` (exact chat via status line), typed prompt not repeated, add/rename/re-add gets its own folder, delete, damaged-file recovery, folder rule, defaults, typed flag wins, rule removal.
  - Linux (WSL Ubuntu, bash 5): the same flows for `baton.sh`, plus `install.sh` (idempotent, zsh without `~/.zshrc`).
  - Sandbox tests (fake home): `mcp-sync.js`, limit warning, `setup-statusline.js`, recovery keeps fields, `O'Brien` paths, `--model=`.
  - Other agents (sandbox, fake claude/codex/copilot, PowerShell 5.1 + 7 and Linux): add codex/copilot accounts, Claude to Codex
    handoff (note has title, requests, last reply), Codex to Claude handoff (note has the Codex chat's title, request, reply), deleting a tool account keeps the tool's own folder.
  - Two-way handoff on this PC's real Codex (.zst) and Copilot logs: title, requests and reply found (counts only checked).
  - Fan-out (sandbox, fake claude/codex/copilot .cmd shims): plan check, bg start (workers survive the starting process),
    status/wait, per-agent flags and homes, log parsing, collect (merge + conflict detection + abort), safe cleanup
    (keeps unmerged branches and dirty worktrees); PTY: dashboard keys (select, details, k twice, t), terminal worker
    with no result -> b -> resumed in background; tabs layout (dry run, `BATON_FANOUT_DRY=1`).
- Not tested: real browser `/login`, macOS (bash 3.2 syntax used but not run on a Mac), real codex/copilot sessions.

## Fan-out design
- Run data: `~/.baton/fanout/<run>/` (gitignored): `run.json` (goal, repo, base commit), `plan.json`, `brief.md`, `card-<id>.md`,
  `task-<id>.json` (one state file per worker, so wrappers never race), `logs/<id>.log`, `wt/<id>` worktrees, `wt/_merge`.
- Branches: workers `fan/<run>/w<id>`, merged result `fan/<run>/all` (git can't have `fan/<run>` and `fan/<run>/x` both).
- Workers get a plain prompt ("Read .fanout/WORKER.md and follow it.") because npm installs the agents as `.cmd` shims on
  Windows, which need a shell; the real instructions, brief and card are files in `<worktree>/.fanout/` (excluded via
  `info/exclude`; inside the worktree because Codex/Copilot sandboxes may not read outside it).
- Headless: Claude `-p --session-id <uuid> --output-format stream-json --verbose --permission-mode acceptEdits --allowedTools Bash`;
  Codex `exec --json -s workspace-write` (resume: `exec resume --json -c sandbox_mode=workspace-write <id>`);
  Copilot `-p --allow-all-tools --no-ask-user --output-format json`. Codex/Copilot session ids are found afterwards
  from their logs by worktree folder (`agents.js lastChat`).
- `collect` commits leftovers first, then merges with `--no-ff`; a conflict is aborted and reported. `cleanup` removes only
  clean worktrees and only branches merged into `fan/<run>/all` (or without commits).

## Agent skill
- `skills/baton-setup/SKILL.md` must match the installers and commands: update it in the same change when install steps,
  file names, menus or commands change (e.g. at the Go cutover: binary download instead of `git clone` + Node).
- Its hard rules: never read or print credential files, never delete `~/.claude` / `~/.codex` / `~/.copilot` or account
  folders by hand, logins are done by the user in a private browser window.

## Ideas / next
- More agents (Gemini CLI, OpenCode): not installed here, so not added; add them to `AGENTS` in `agents.js` once their flags are verified.

## Maintenance contract
Update this file in the same commit as any change to behaviour, files, decisions or status.
