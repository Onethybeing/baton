# CONTEXT: baton (Claude Code account switcher)

Living context for any agent (Claude, Codex, Gemini, Cursor). Read first, update with every change.

Subcommand help (#108): the dispatcher handles `--help` and `-h` immediately after a known command, before it reads input or changes files. Later arguments remain available to the command, including literal searches such as `baton find -- --help`.

Account listing: `baton accounts list --table` escapes control characters so each account takes one row. The unflagged field separator and `--json` output stay stable for scripts.

Menu width (#121): once a `tea.WindowSizeMsg` arrives, title, hint and item rows stay within the terminal width, cut with `…` by display width (`lipgloss.Width` / `ansi.Truncate`, so CJK and emoji are not split). The selected highlight fills `min(natural item width, terminal width)` and drops row colors as before; `Term` is unchanged.

`baton version --json` reports `version`, `go`, `os` and `arch` for scripts. It uses the same build version as plain `baton version`.

## Goal
Run several Claude Code accounts on one computer and switch between them fast, without
`/logout` + `/login`, keeping the same chat when switching.

## Hard constraints
- One Go binary (`~/.baton/bin/baton[.exe]`), no runtime needed. Windows 10+, macOS 12+, Linux; amd64 + arm64.
- Windows: the profile line works in Windows PowerShell 5.1 **and** PowerShell 7, in every host (console, VS Code, Cursor).
- Command is `baton` everywhere; `cc` is a short alias in PowerShell only (on macOS/Linux `cc` is the C compiler).
- Same data files and formats as the old PowerShell/Node version: an existing `~/.baton` keeps working with no migration.
- Never read, print or commit credentials or personal data (only check that a credentials file exists). Per-user files are
  git-ignored: `accounts.json`, `last.txt`, `usage/`, `runs/`, `handoffs/`, `fanout/`, `mcp-state.json`, `statusline-inner.txt`, `bin/`.
- Never delete `~/.claude`, `~/.codex`, `~/.copilot` or the home folder (`share.RemoveAccountDir` refuses them).
- One account per Claude process: the login is fixed when Claude starts (`CLAUDE_CONFIG_DIR`).
- Repo is private; no personal names, emails, paths or account names in tracked files (examples use
  `main`, `work`, `personal`, `@example.com`).

## Files
| File | Role |
|---|---|
| `cmd/baton` | Subcommand dispatch: no subcommand = menus + loop; `fan`, `install`, `shell-init`, `statusline`, `usage`, `sessions`, `handoff`, `agents`, `accounts`, `mcp`, `find`, `export`, `version` |
| `internal/paths` | `BATON_HOME` (default `~/.baton`) and `BATON_USER_HOME` (default the OS home); tests set both |
| `internal/fsx` | `WriteAtomic` (temp file + POSIX-semantics rename on Windows, so open readers never block it), `ReadFile` (shares delete on Windows), loose JSON |
| `internal/jsonobj` | Ordered JSON objects: edits `.claude.json` / `settings.json` keeping key order and other values byte-for-byte |
| `internal/accounts` | `accounts.json` load/repair/save (accepts PowerShell 5.1 files), add/rename/remove/bind/unbind/defaults, labels, last used |
| `internal/share` | Junctions (Windows API, no cmd.exe) / symlinks to `~/.claude`, newest-wins `settings.json`/`CLAUDE.md`, safe account delete |
| (separate accounts) | `Separate`, saved as `"separate": true` only when on): `share.Sync` and `SyncMCP` skip them, `share.Unlink` removes only their links (shared files stay in main), `share.ChatPaths` points chat readers at the folder Claude itself reads (own when separate or when its projects folder is a real folder), and the launch loop hands over with notes instead of resuming across them. main cannot be separate. |
| `internal/claude` | Recent chats of a folder, usage snapshots + `/usage-all` table, usage history (`usage/<name>.history.jsonl`, every 10 min, 14 days), MCP union sync / list / remove |
| `internal/statusline` | `● <account>` tag (includes `context_window.used_percentage` when supplied; suggests `/note` or handoff at ≥80%) + the user's own status line (5 s timeout), runs/<id>.txt, usage snapshots, limit warning |
| `internal/agents` | Codex / Copilot / Gemini / OpenCode table and launch args (Gemini: `GEMINI_CLI_HOME` is the folder holding `.gemini`, so extra accounts live in `~/.gemini-<name>/.gemini`; chats in `<home>/tmp/<id>/chats/*.jsonl|json`, id from `<home>/projects.json` or sha256(project root); `$rewindTo`/`$patch`/`$set` records replayed), installed agents (24 h cache), npm shim resolution, chat readers & single-chat transcript export (`ReadTranscript` / `Transcript.Markdown`: user/assistant turns, tool calls collapsed to one line of tool names without arguments, output or reasoning), handoff notes |
| `internal/launch` | Flag handling, starting tools as an account (Ctrl+C goes to the tool), the pass-the-baton loop (`Loop` with UI + Runner interfaces) |
| `internal/tui` | Bubble Tea menu / prompt / key primitives (`Term`), account / chat / manage menus (`App`, implements `launch.UI`) |
| `internal/fanout` | Fan-out: runs, plan check, worktrees, worker wrapper (`fan run`), terminals, dashboard, collect, cleanup |
| `internal/bundle` | `baton handoff --export/--import`: zip with bundle.json (base commit), NOTES.md, changes.patch (git diff --binary HEAD), files/ (untracked); import checks base + `git apply --check` + no overwrites + no paths outside the repo before writing |
| `internal/ledger` | Shared project memory (`baton note`, `baton context`, `/note`): JSONL in `~/.baton/context/<git root>.jsonl` (subfolders share it); kinds decision/todo/done/drop/gotcha/note/handoff. `baton note drop <n>` appends a reference to a live entry. Render, Sections and OpenTodos filter it out without renumbering the ledger; every handoff appends a one-line entry and the handoff note embeds `Render` (newest first, capped per section, long entries shortened). Read-modify-write: concurrent writers can drop an entry (shortcut noted in code) |
| `internal/memory` | `baton memory`: status of CLAUDE.md / AGENTS.md / GEMINI.md / .github/copilot-instructions.md at the repo root; `sync` copies the newest (or `--from`) to the others, dry run unless `--write` |
| `internal/search` | `baton find`: matches titles and requests across `agents.ClaudeChats` / `CodexChats` / `CopilotChats` / `GeminiChats` / `OpenCodeChats` (up to 400 newest chats per source), newest first. `baton find <text> --json` skips the picker and prints an array of metadata without request snippets (`[]` for no matches). `TitleFromPrompt` keeps Claude’s last-prompt fallback out of JSON. A leading `--` before query words ends flag parsing. A lone or trailing `--` stays literal. `Resolve` also checks separate Claude accounts for export. |
| `internal/mascot` | The relay runner: start screen (FIGlet slant "baton" logo, BSD-3, gradient; a runner sprints under it; "pass the baton vX") and the handoff when passing the baton (`UI.Passing`). Plain ASCII + 256 colours, redrawn in place; only on a terminal at least 62 columns wide; `BATON_NO_ANIMATION=1` turns it off, `NO_COLOR` removes colours |
| `internal/spin` | Loading animation on stderr for slow steps (find, handoff export/import, fan collect, preparing an account): only on a terminal, only after 300 ms, line cleared after; `BATON_NO_SPINNER` turns it off |
| `internal/nocolor` | `NO_COLOR`: wraps stdout/stderr (main, menus, dashboard, spinner) and drops only colour SGR codes; keeps bold/dim/reverse and the terminal handle (Bubble Tea needs it for the window size) |
| `internal/live` | `baton ps`: running Claude Code sessions from each account's `sessions/*.json` (never the `.key` files); permission = `waiting`, an unanswered `AskUserQuestion` in the chat tail = asked you |
| `internal/vscode` | `baton vscode`: sets/removes `CLAUDE_CONFIG_DIR` in the extension's `claudeCode.environmentVariables` (machine-scoped: user settings only), keeps other entries and the file's indentation, refuses JSON with comments |
| `internal/proc` | `Alive(pid)`, shared by fan-out and `baton ps` |
| `internal/notify` | Desktop notifications (off by default, `~/.baton/notify.on`): Windows toast via PowerShell 5.1 WinRT, macOS osascript, Linux notify-send; text only via env/args; `BATON_NOTIFY_LOG` for tests |
| `internal/doctor` | `baton doctor [--fix] [--json]`: profile line, status line, slash commands, skill, PATH, tools, accounts (login file exists, links), shared `cleanupPeriodDays` retention warning |
| `internal/shell` | `baton install` (profile line, status line, slash commands) and `baton shell-init` (PATH, `cc`, `claude-<name>`) | Also `Completion(shell)`: tab completion from one word table (`completionTree`); shell-init appends it, `baton completion <shell>` prints it. For fish, `shell-init` sets PATH and loads completions only. The installer leaves `config.fish` alone.
| `assets.go`, `commands/*.md` | `/usage-all` and `/fanout`, embedded in the binary |
| `skills/baton-setup/SKILL.md` | Agent skill (Claude Code skill format, readable by any agent): check, install, verify, accounts, troubleshooting, uninstall; embedded and written to `~/.claude/skills/baton-setup/` by `baton install` |
| `install.ps1`, `install.sh` | Download the release binary, check SHA-256, run `baton install` (`BATON_RELEASE_URL` overrides the URL for tests) |
| `.goreleaser.yaml`, `.github/workflows/go.yml` | Release binaries; CI (`go vet` + `go test` on Windows, Linux, macOS) |
| `tests/repo` | Every tracked top-level file, `internal/`, `tests/` and `cmd/` folder must be described in CONTEXT.md, README.md or CONTRIBUTING.md (catches redundant or undocumented files) |
| `tests/perf` | Performance budget (binary size, start-up, status line time, peak memory on Unix); CI fails when exceeded |
| `tests/e2e` | `pty_test.py` (pywinpty, Windows) + stand-in agents in `fake/`: menus, switch, handoff, delete, fan-out terminal worker |
| `CONTRIBUTING.md`, `.github/pull_request_template.md`, `.github/ISSUE_TEMPLATE/` | How to build/test, rules (tests first, no credentials or personal data, keep CONTEXT/skill in step); PR and issue templates |
| `docs/*.svg` | README screenshots (drawn, example data only) |

## Account record (`accounts.json`)
`{"name", "dir" ('' = ~/.claude), "model", "effort", "folders": [paths], "agent": "claude" | "codex" | "copilot"}`

## Decisions log
Entries before the Go rewrite name the old PowerShell/Node files; the Go packages keep the same behavior.
- Go rewrite decisions: npm .cmd shims are resolved to their real program (no cmd.exe re-parsing arguments); junctions are made
  with the Windows API; WriteAtomic uses POSIX-semantics renames so readers never block writers; the status line only reads
  accounts.json (never repairs it); MCP/settings edits keep key order (jsonobj); install changes no registry PATH (the profile
  line runs shell-init); the slash commands are embedded in the binary; Windows sandbox runs (BATON_USER_HOME) never touch
  the real PowerShell profiles. Full list of rulings: the plan ledger and the PR description.
- Name: **baton** ("pass the baton" between accounts, later agents). Install folder `~/.baton`; repo renamed from `cc-account-switcher`.
- Separate config dir per account (official approach), not `setup-token` tokens: tokens are inference-only (no Remote Control).
- Share `projects`, `file-history`, `skills`, `plugins`, `commands`, `agents`, `rules`, `output-styles` with links (junctions on Windows, no admin; symlinks on Unix); settings and `CLAUDE.md` are copied newest-wins at each launch (Claude writes them atomically, which would break links).
- Windows account JSON is written by hand: `ConvertTo-Json` on arrays is broken in PowerShell 5.1. The loader repairs the old `{"value":[...]}` shape and recovers damaged files (backup kept).
- Switching resumes by exact session ID (`--session-id` for new chats, `--resume <id>` for chosen ones), never `--continue`, which can pick another terminal's chat. Non-chat flags survive a switch.
- MCP sharing is union-only so nothing is lost when a running Claude rewrites its `.claude.json`; removal is an explicit menu action.
- Folder rules preselect (never auto-start) the account; the most specific folder wins.
- Account menu usage (#117): `App.usage` adds a 5h bar column after the longest label (`█░`, percentage, "resets in" or "limit in" from `claude.Predict`), green/yellow/red at 50/80%. A snapshot over an hour old is gray and says its age (no forecast); a window whose reset has passed shows 0%. `accounts` stays free of `claude`. `PickNext` preselects the other Claude account with the least 5h used (first other account when none has data); a folder rule still wins in `PickAccount`. The menu strips a row's colors when it is selected, so they don't cut the highlight.
- Per-account `--model`/`--effort` are added at launch unless the user typed them.
- Start on another tool's chat: Claude's and the other tools' start menus offer "Continue a chat from another tool..." (mode `other`, only when there is more than one account). `UI.PickOtherChat` lists the newest chats in this folder from every other account/tool (Claude accounts that share the current history are skipped as "own"); they are read only after that item is picked (OpenCode takes ~2 s). The loop then builds the handoff with `Runner.Handoff(src, id)` and starts a new chat on it.
- Session memory: `baton install` also adds `~/.baton/bin/baton context --hook` as a `SessionStart` hook (matcher `startup|clear|compact`; not `resume`, that chat already has it). It prints the ledger with a one-line header, or nothing for a project without notes. Both hooks go through `shell.addHook` (keeps other hooks and key order, idempotent by a marker). `doctor` checks both. Idea from claude-mem's session-start index and beads' `bd prime`.
- Usage awareness: `baton budget [--hook]` (`claude.Budget`). `baton install` adds `~/.baton/bin/baton budget --hook` as a `UserPromptSubmit` hook in the main settings.json (shared); plain stdout from that hook becomes context. Silent below 50% used, one line from 50%, advice to finish cleanly from 80%/95%; never suggests another account. Account from `CLAUDE_CONFIG_DIR` via `accountFor` (shared with `baton note`). `doctor` warns if the hook is missing. Based on BudgetThinker (arXiv:2508.17196): repeated reminders beat one stated budget.
- Usage warning: `BATON_WARN` (default 90); shows only `⚠ N% used · resets in …`. No "switch to another account" tip and no most-room line in `/usage-all` (decided 2026-12-05: Anthropic's Usage Policy bans bypassing usage restrictions; keep baton about separate accounts and handoff).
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
- Go rewrite (branch `plan/go-rewrite`, plan in `docs/superpowers/plans/2026-12-03-go-rewrite.md`): all packages built test-first.
  - `go test ./...` green on Windows and Linux (WSL); macOS runs in CI once the workflow can be pushed.
  - Parity with the old Node helpers before they were removed (identical, non-empty output): accounts list, sessions, usage, status line, MCP list and
    sync result files, fan plan table; handoff notes byte-identical (Claude and Codex sources).
  - PTY end-to-end (real binary, stand-in agents): switch keeps the chat and flags without repeating the prompt, add a Codex
    account, Claude -> Codex -> Claude handoff with Codex history, delete keeps `~/.codex`, fan-out terminal worker -> b -> resumed.
  - Real tools on this PC: `claude`, `codex`, `copilot` resolve through their npm shims and run (`--version`).
  - Cutover on the dev PC (2026-12-03): backup of profiles/settings/commands/accounts first; `baton install` replaced the old
    profile lines in both PowerShell profiles, moved the status line to `~/.baton/bin/baton statusline` (only that key changed,
    key order kept, usage monitor kept as inner), `accounts.json` byte-identical; `/usage-all` and the status line matched the
    Node version on real data; the real account menu shows both logins.
  - Status line ~34 ms per refresh (Node version ~150 ms), measured without an inner command.
- Not tested: macOS hardware, real browser `/login`, Windows Ctrl+C in a pseudo-terminal (ConPTY can't simulate it; Unix test in CI).

## Fan-out design
- Run data: `~/.baton/fanout/<run>/` (gitignored): `run.json` (goal, repo, base commit), `plan.json`, `brief.md`, `card-<id>.md`,
  `task-<id>.json` (one state file per worker, so wrappers never race), `logs/<id>.log`, `wt/<id>` worktrees, `wt/_merge`.
- Branches: workers `fan/<run>/w<id>`, merged result `fan/<run>/all` (git can't have `fan/<run>` and `fan/<run>/x` both).
- Workers get a plain prompt ("Read .fanout/WORKER.md and follow it."); the real instructions, brief and card are files in `<worktree>/.fanout/` (excluded via
  `info/exclude`; inside the worktree because Codex/Copilot sandboxes may not read outside it).
- Headless: Claude `-p --session-id <uuid> --output-format stream-json --verbose --permission-mode acceptEdits --allowedTools Bash`;
  Codex `exec --json -s workspace-write` (resume: `exec resume --json -c sandbox_mode=workspace-write <id>`);
  Copilot `-p --allow-all-tools --no-ask-user --output-format json`. Codex/Copilot session ids are found afterwards
  from their logs by worktree folder (`agents.LastChat`).
- `collect` commits leftovers first, then merges with `--no-ff`; a conflict is aborted and reported. `cleanup` removes only
  clean worktrees and only branches merged into `fan/<run>/all` (or without commits).

## Agent skill
- `skills/baton-setup/SKILL.md` must match the installers and commands: update it in the same change when install steps,
  file names, menus or commands change. It uses `baton accounts add|rename|remove --yes|bind|unbind|defaults` (scriptable
  versions of the menu actions).
- Its hard rules: never read or print credential files, never delete `~/.claude` / `~/.codex` / `~/.copilot` or account
  folders by hand, logins are done by the user in a private browser window.

- Prompts use a small line editor instead of bubbles/textinput: that package pulled in atotto/clipboard, whose start-up
  PATH scan made every baton start take 1.3 s under WSL (now 3 ms).

- OpenCode (checked with v2.4.4 installed): `XDG_DATA_HOME` moves its data and logins (first account `~/.local/share/opencode`, more in `~/.opencode-<name>/opencode`); non-default accounts add `--standalone` (`Agent.Private`) so they don't join the shared background server. Chats are read with `opencode session list/export --format json --standalone`, run inside the project folder because OpenCode lists one folder at a time; `baton find` therefore only sees OpenCode chats of the current folder. No model flag in its TUI (only `run -m`). If the user set `XDG_DATA_HOME`, that folder is the default account (`agents.DefaultHome`, `accounts.ToolDir`) and is never deleted (`accounts.IsToolDir`, used by `Remove` and `share.RemoveAccountDir`). A failed `session export` still returns the chat (id + title) so fan-out can resume it.
- Gemini CLI checked with v0.72.0 installed (2026-12-04): flags, `-r <uuid>`, `GEMINI_CLI_HOME` holding `.gemini`, `projects.json` keys (lowercased path → short id) and reading a real chat file all match. Headless mode refuses untrusted folders (exit 55). Fan-out workers do NOT pass `--skip-trust` (it would also trust the repo's own `.gemini` settings and MCP servers unasked); on exit 55 the worker note tells the user to trust `~/.baton/fanout` in Gemini once, or use visible terminals. Google no longer accepts personal Google logins for Gemini CLI ("migrate to Antigravity"): personal accounts need `GEMINI_API_KEY` or Vertex AI.
- Gemini CLI flags and storage come from its official docs and source (cli-reference.md, configuration.md `GEMINI_CLI_HOME`,
  chatRecording*.ts). OpenCode not added: CLI flags are documented, but separate logins (XDG data dir) and its SQLite
  session store were not verified (issue #9).

- README demo: `docs/demo.svg`, an animated SVG recorded by `tests/e2e/demo_record.py` in a sandbox (stand-in accounts personal/work/codex, fake agents, project under C:/Users/Public so no real names or paths). Re-record after menu changes.

- License: MIT (`LICENSE`, copyright line uses the GitHub handle). `.goreleaser.yaml` ships LICENSE and README.md inside every release archive.

- Package managers (#21): `.goreleaser.yaml` publishes a Homebrew cask (Onethybeing/homebrew-tap), a Scoop manifest (Onethybeing/scoop-bucket) and a winget PR (from the fork Onethybeing/winget-pkgs to microsoft/winget-pkgs), only when the release run has the `PACKAGES_TOKEN` secret (fine-grained token, Contents + Pull requests write on those 3 repos); otherwise skipped. CI job `release-config` proves the manifests still generate.

- Releases: push a tag `vX.Y.Z`; `.github/workflows/release.yml` runs the tests and `goreleaser release` (archives, checksums, installers; package managers stay `skip_upload` while private).

- `docs/social-preview.png` (1280x640): the image GitHub shows when the repo link is shared; upload it in Settings → Social preview (GitHub has no API for it).

- Sponsors: `.github/FUNDING.yml` (Buy Me a Coffee: onethybeing) gives the repo its Sponsor button; README has a badge and a Support section.

- Claude Code plugin: the repo is its own marketplace (`.claude-plugin/marketplace.json` → plugin `baton` at `./`, `.claude-plugin/plugin.json`, icon). It ships `commands/` and `skills/baton-setup`; install with `/plugin install baton --marketplace Onethybeing/baton`. Keep `version` in both files equal to the release; check with `claude plugin validate .`.
- Fan-out wording is neutral (no "most room" in /fanout or the README); `baton fan accounts` still shows each account's usage.

- Docs live in `docs/` (commands, handoff-and-memory, configuration, troubleshooting). `tests/repo/docs_test.go` keeps them honest: every `baton <cmd>`, `BATON_*` variable and relative link in README/docs must exist, every `BATON_*` the code reads must be documented, and every `~/.baton` data path the code writes must be git-ignored (~/.baton is also a repo checkout).

- `llms.txt`: the plain summary AI agents and crawlers read first (what baton is, install, docs links, how an agent uses `baton context` / `baton note`). Keep it in step with the README.

- CI job `race`: `go test -race ./internal/... ./cmd/...` on Linux (the race detector needs a C compiler, which this Windows PC lacks). Its first run found a race in `TestCtrlCReachesChild` (fixed: the child reports its PID through a file; the command is cancellable so a failed test never leaves it running).

- CI job `staticcheck`: all checks except package-comment and naming rules (ST1000, ST1003, ST1020-22). Error messages follow Go style (ST1005: start lowercase, no final period), since 2026-12-06.

## Ideas / next
- Go rewrite: built, tested and cut over on the dev PC (old Node/PowerShell files removed); first release still to do.
- More agents (Gemini CLI, OpenCode): not installed here, so not added; add them to `agents.Table` in `internal/agents/table.go` once their flags are verified (issue #9).

## Maintenance contract
Update this file in the same commit as any change to behaviour, files, decisions or status.
- 2026-12-20: Claude Code 2.1.333+ asks "This session belongs to another account" when a chat is resumed under another login, and from 2.1.341 `claude -p` stops there. baton sets `CLAUDE_CODE_DISABLE_ACCOUNT_DIALOG=1` for every Claude it starts (launch and fan-out). Since 2.1.339, `~/.claude/rules` no longer loads under `CLAUDE_CONFIG_DIR`, so `rules` and `output-styles` are shared links too.
- 2026-12-20: Usage snapshots now use recent history to show an informational burn rate and estimated time to 100% in `baton budget`, the warning status-line segment, and `/usage-all`; forecasts require a positive multi-point trend and never switch accounts.
- 2026-12-20: Fan-out git and taskkill child processes hide their Windows consoles; the git command builder has a Windows-only regression test.
- 2026-12-21: `baton context --json` (#67): every live entry by section with its number (`ledger.Sections`). Old entries are not folded on purpose: entry numbers are line positions that `done` and users refer to; ~150 B per entry.
- 2026-12-21: `baton ps` (#88): every running Claude Code session across accounts, the ones needing you first. Claude Code already records each session's status in `<config>/sessions/<pid>.json`, so no new hooks or files are needed. `alive` moved from fan-out to `internal/proc`.
- 2026-12-21: Background helpers in `internal/agents` (`opencode session list/export`, the handoff's `git`) start with no window (`hide`): inside a detached fan-out worker they made Windows open a Terminal window for ~3 s. `openCodeCmd` also keeps Command's cmd.exe line, which was dropped before.
- 2026-12-21: `baton export <id or search text> [--md] [-o file]` (#90): exports one chat (Claude including separate accounts, Codex `.jsonl`/`.jsonl.zst`, Copilot, Gemini `.jsonl`/`.json`, OpenCode in current folder) as deterministic Markdown with user/assistant turns and tool calls collapsed to one line of tool names only (omitting tool arguments, tool outputs and model reasoning). Lookup prefers exact IDs. OpenCode only exports the selected session. Ambiguous matches list candidate IDs on stderr. File output uses `O_EXCL` and mode `0600` and omits the local project folder from the header.
- 2026-12-21: `baton doctor` chat retention check (#91): warns when any sharing Claude account's `settings.json` sets `cleanupPeriodDays` lower than the main account's (or Claude Code's 30-day default when unset), since `projects/` is linked across sharing accounts; separate/unlinked accounts and missing or malformed settings are handled conservatively without printing config values. Documented in `docs/troubleshooting.md`.
- 2026-12-21: `baton vscode <account>|off` (#93). The extension's `claudeCode.environmentVariables` is `"scope": "machine"`, so VS Code ignores it in a folder's `.vscode/settings.json`: one account for all windows, written to the user settings.json. Settings with comments are never rewritten (snippet printed instead).
- 2026-12-21: `fsx.WriteAtomic` keeps an existing file's permissions (a 0600 settings or `.claude.json` stayed private only by luck before); `jsonobj.Parse` refuses any text after the object (a stray `}` was silently dropped on rewrite).
- 2026-12-21: `baton notify --hook` (#88 follow-up): Claude Code's `Notification` hook (added by `baton install`) shows a desktop alert "Claude needs you: <message> (<folder>)" when notifications are on; silent and exit 0 otherwise.
