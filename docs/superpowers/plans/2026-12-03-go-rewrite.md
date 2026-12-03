# baton Go Rewrite Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Replace `baton.ps1` + `baton.sh` + the Node helpers with one Go binary (`baton` / `baton.exe`) that behaves the same and reads/writes the same files.

**Architecture:** One `cmd/baton` entry point dispatching subcommands to small `internal/*` packages, one per responsibility (accounts store, shared folders, readers, status line, agents, launcher, TUI, fan-out). Every package takes its paths from one `paths.Paths` value, so tests run in temp folders. The Node/PowerShell versions stay in the repo until a parity suite proves the Go binary gives the same output on the same fixtures; the last task removes them.

**Tech Stack:** Go 1.23+, Bubble Tea + Bubbles + Lip Gloss (TUI), `github.com/charmbracelet/x/exp/teatest` (TUI tests), `github.com/klauspost/compress/zstd` (Codex logs), stdlib for everything else (no CLI framework). GoReleaser for release binaries.

**Spec:** the current behavior: `README.md` (features, commands, fan-out, limits) and `CONTEXT.md` (decisions log, file formats, fan-out design). Where this plan says "port X", the old file is the reference and the parity test is the judge.

## Global Constraints

- Same data folder and formats: `~/.baton/accounts.json`, `last.txt`, `usage/<name>.json`, `runs/<id>.txt`, `handoffs/<folder>.md`, `fanout/<run>/...`, `statusline-inner.txt`, `mcp-state.json`. An existing install keeps working with no migration step.
- `accounts.json` record: `{"name", "dir" ('' = ~/.claude), "model", "effort", "folders": [paths], "agent": "claude"|"codex"|"copilot"}`, written in that key order, one record per line, UTF-8 without BOM; reads must accept a BOM, `\u0027`-style escapes and a single object instead of an array (written by Windows PowerShell 5.1).
- Paths come from `BATON_HOME` (default `~/.baton`) and `BATON_USER_HOME` (default the OS home). Tests set both; nothing else reads the home folder.
- Never read, print or copy credential files (`.credentials.json`, `auth.json`, tokens). Never delete a tool's own home (`~/.claude`, `~/.codex`, `~/.copilot`).
- Windows 10+, macOS 12+, Linux; `windows/amd64`, `windows/arm64`, `darwin/arm64`, `darwin/amd64`, `linux/amd64`, `linux/arm64`.
- Repo stays private and free of personal data; commits authored by Onethybeing (noreply); no AI attribution lines in commits or PRs.
- User-facing text stays as it is now (menu labels, keys `S`, `M`, `t`, `k`, `m`, messages) unless a task says otherwise.
- Keep `CONTEXT.md` updated in the same commit as each change.

## Review Focus

- **Windows npm `.cmd` shims with awkward arguments:** a typed prompt like `fix the 100% "quoted" bug & more` must reach `claude` unchanged. Test in Task 6.
- **Files written by the old PowerShell version:** BOM, `\u0027`, single-object array, missing `agent`/`folders` keys must load and re-save cleanly. Test in Task 1.
- **Ctrl+C while Claude runs:** the child gets it, baton survives and returns to the "pass the baton" prompt, and the terminal is not left in raw mode. Test in Task 6.
- **Home paths with spaces, apostrophes or non-ASCII (`C:\Users\O'Brien Ö\...`):** all launches, junctions and handoff file names work. Tests in Tasks 2 and 5.
- **Concurrent writers:** the status line runs several times a second and two baton windows can save accounts at once; files are never half-written (write temp + rename). Tests in Tasks 1 and 4.

---

## File Structure

```
cmd/baton/main.go                 subcommand dispatch only
internal/paths/paths.go           Paths{BatonHome, UserHome, ClaudeMain}; FromEnv()
internal/fsx/fsx.go               WriteAtomic, ReadJSONLoose (BOM, escapes), Exists
internal/accounts/                store.go (load/save/repair), ops.go (add/rename/remove/bind/defaults), last.go
internal/share/share.go           link shared dirs (junction/symlink), newest-wins file copy, safe unlink
internal/claude/                  sessions.go (recent chats), usage.go (snapshots + table), mcp.go (MCP sync)
internal/statusline/statusline.go account tag, snapshot, runs file, inner command, limit warning
internal/agents/                  table.go (codex/copilot), installed.go (cached lookup), exec.go (command resolution),
                                  handoff.go, readers.go (claude/codex/copilot chat readers)
internal/launch/                  args.go (flag handling), run.go (child process, env, signals), loop.go (switch state machine)
internal/tui/                     theme.go, list.go (generic picker), menus.go (account/chat/agent/manage/add), prompt.go
internal/shell/                   init.go (shell-init output), install.go (profile lines, status line setup, commands)
internal/fanout/                  store.go, plan.go, worktree.go, worker.go, collect.go, terminals.go, dashboard.go
tests/e2e/                        fake agents + pty scripts moved from the old ad-hoc harness
.github/workflows/go.yml          go vet + go test on windows/ubuntu/macos
.goreleaser.yaml                  release binaries
```

---

### Task 0: Scaffold, paths and CI

**Files:**
- Create: `go.mod` (`module github.com/Onethybeing/baton`, `go 1.23`), `cmd/baton/main.go`, `internal/paths/paths.go`, `internal/fsx/fsx.go`, `internal/paths/paths_test.go`, `internal/fsx/fsx_test.go`, `.github/workflows/go.yml`
- Modify: `.gitignore` (add `/dist/`, `/baton`, `/baton.exe`)

**Interfaces:**
- Produces: `paths.Paths{BatonHome, UserHome, ClaudeMain string}` (ClaudeMain = `UserHome/.claude`); `paths.FromEnv() Paths`; `fsx.WriteAtomic(path string, data []byte) error`; `fsx.ReadJSONLoose(path string, v any) error` (strips BOM, accepts a single object where an array is expected when `v` is a slice); `fsx.Exists(path string) bool`.

- [ ] **Step 1:** Install Go if missing (`winget install GoLang.Go`), `go mod init`.
- [ ] **Step 2: Failing tests:** `TestFromEnvOverrides` (BATON_HOME / BATON_USER_HOME win over the OS home), `TestReadJSONLooseBOMAndSingleObject` (BOM + `{"name":"a"}` into `[]map[string]any` gives 1 item), `TestWriteAtomicNoPartialFile` (20 goroutines write 1 MB each to one path; every read parses as one complete write).
- [ ] **Step 3:** Run `go test ./...`: FAIL (undefined).
- [ ] **Step 4:** Implement. `WriteAtomic` writes `path.<pid>.<rand>.tmp` then `os.Rename` (retry up to 5x on Windows sharing errors, 20 ms apart).
- [ ] **Step 5:** `main.go`: `switch os.Args[1]` with `version` only for now; unknown → usage, exit 2. CI matrix `windows-latest, ubuntu-latest, macos-latest`: `go vet ./... && go test ./...`.
- [ ] **Step 6:** `go test ./...` PASS; commit `Go scaffold: paths, atomic files, CI`.

### Task 1: Accounts store

**Files:**
- Create: `internal/accounts/store.go`, `ops.go`, `last.go`, `store_test.go`, `ops_test.go`, `testdata/ps51.json` (BOM, `\u0027`, single object, missing keys)

**Interfaces:**
- Consumes: `paths.Paths`, `fsx.*`
- Produces: `type Account struct{ Name, Dir, Model, Effort string; Folders []string; Agent string }`; `Load(p paths.Paths) ([]Account, error)` (damaged file → copy to `accounts.broken-<unix>.json`, recover names it can parse, save immediately); `Save(p, []Account) error` (key order and one-line-per-record as in Global Constraints); `Add(p, name, agent string) (Account, error)`; `Rename(p, old, new string) error`; `Remove(p, name string) (kept string, err error)`; `Bind(p, name, folder string) error`; `Unbind(p, folder string) error`; `SetDefaults(p, name, model, effort string) error`; `FolderAccount(accs []Account, cwd string) (Account, bool)` (deepest bound folder containing cwd, case-insensitive on Windows); `Label(a Account) string`; `ConfigDir(p, a) string`; `ReadLast/WriteLast(p, name)`.

- [ ] **Step 1: Failing tests:** `TestLoadPS51File` (testdata loads: names `O'Brien`, agent defaults to `claude`, folders `[]`); `TestSaveFormat` (byte-exact against a golden file); `TestAddDirRules` (first `codex` account → `UserHome/.codex`; second → `UserHome/.codex-<name>`; claude → `.claude-<name>`, `-2` suffix if the folder exists, even after a rename freed the name); `TestRemoveKeepsToolHome` (removing the first codex account returns kept=`.codex` and the folder still exists); `TestFolderAccountDeepest`; `TestConcurrentSave` (two goroutines × 50 saves; final file always parses); `TestNameValidation` (`^[a-z0-9_-]+$`, max 32).
- [ ] **Step 2:** Run: FAIL.
- [ ] **Step 3:** Implement; port rules from `accounts.js` and `Add-Account`/`Remove-Account` in `baton.ps1`.
- [ ] **Step 4:** PASS; `main.go` gets `baton accounts list` printing the same `\x1f`-separated lines as `node accounts.js list` (used by the parity suite).
- [ ] **Step 5:** Commit `Go: accounts store`.

### Task 2: Shared folders

**Files:**
- Create: `internal/share/share.go`, `link_windows.go`, `link_unix.go`, `share_test.go`

**Interfaces:**
- Consumes: `paths.Paths`, `accounts.Account`
- Produces: `Sync(p paths.Paths, dir string) error` (for a non-main account folder: each of `projects, file-history, skills, plugins, commands, agents` becomes a junction (Windows) / symlink (Unix) to `ClaudeMain/<x>`, merging an existing real folder into main first; `settings.json` and `CLAUDE.md` copied newest-wins both ways); `Unlink(dir string) error` (removes only links, never follows them).

- [ ] **Step 1: Failing tests:** `TestSyncCreatesLinks` (a file written through the account folder appears in main); `TestSyncMergesExistingFolder`; `TestNewestWins` (both directions, mtime-based); `TestUnlinkNeverTouchesTarget` (after Unlink, main's files are intact); `TestPathsWithApostropheAndUnicode` (UserHome = `tmp/O'Brien Ö`).
- [ ] **Step 2:** Run: FAIL.
- [ ] **Step 3:** Implement. Windows junction: `exec.Command("cmd", "/d", "/c", "mklink", "/J", link, target)` (no admin needed); detect links with `os.Lstat` + `fs.ModeSymlink|fs.ModeIrregular`.
- [ ] **Step 4:** PASS; commit `Go: shared folders`.

### Task 3: Claude data readers (sessions, usage, MCP)

**Files:**
- Create: `internal/claude/sessions.go`, `usage.go`, `mcp.go` + `_test.go` each, `testdata/projects/...`

**Interfaces:**
- Consumes: `paths.Paths`, `accounts.*`, `fsx.*`
- Produces: `type Chat struct{ ID, Title string; Modified time.Time; Prompt string }`; `RecentChats(p, cwd string, n int) ([]Chat, error)` (port `sessions.js`, same folder-key rule `[^a-zA-Z0-9]` → `-`); `type Snapshot struct{ FiveHour, SevenDay *Window; UpdatedAt int64 }`; `ReadSnapshot(p, name) (Snapshot, bool)`; `UsageTable(p, current string) string` (byte-identical to `node usage.js`); `SyncMCP(p, accs) error`, `ListMCP(p) []string`, `RemoveMCP(p, name string) []error` (port `mcp-sync.js`, re-read before each write).
- [ ] **Step 1: Failing tests:** `TestRecentChatsTitlesAndOrder`; `TestUsageTableGolden` (fixture snapshots incl. an expired window → `0% (reset)`); `TestMCPUnionAndRemove`; `TestMCPRemoveRequiresName`.
- [ ] **Step 2:** FAIL → implement → PASS. Subcommands: `baton usage`, `baton sessions --tsv`.
- [ ] **Step 3:** Commit `Go: sessions, usage, MCP sync`.

### Task 4: Status line

**Files:**
- Create: `internal/statusline/statusline.go`, `inner.go`, `statusline_test.go`

**Interfaces:**
- Consumes: `accounts.*`, `claude.ReadSnapshot`, `fsx.WriteAtomic`
- Produces: `Run(p paths.Paths, stdin io.Reader, env []string, out io.Writer) error`: reads the status JSON; prints `[<account>]` tag + inner command output; saves a usage snapshot for known accounts only; writes `runs/<BATON_RUN_ID>.txt` = session_id; prints the limit warning when 5h ≥ `BATON_WARN` (default 90) naming the account with most room. Inner command from `statusline-inner.txt`, run with Git Bash on Windows (never WSL's `bash.exe`), 2 s timeout.
- [ ] **Step 1: Failing tests:** `TestTagAndRunsFile`; `TestUnknownAccountNoSnapshot`; `TestWarningSuggestsMostRoom`; `TestInnerTimeout` (a sleeping inner command is cut at 2 s, tag still printed); `TestParallelRuns` (50 concurrent `Run` calls, snapshot file always valid).
- [ ] **Step 2:** FAIL → implement → PASS; subcommand `baton statusline`; measure: `baton statusline` without inner command < 30 ms (record the number in CONTEXT.md).
- [ ] **Step 3:** Commit `Go: status line`.

### Task 5: Agents (table, lookup, handoff)

**Files:**
- Create: `internal/agents/table.go`, `installed.go`, `exec.go`, `exec_windows.go`, `handoff.go`, `readers.go` + tests, `testdata/codex/sessions/2026/12/03/rollout-...jsonl.zst`, `testdata/copilot/session-state/<id>/events.jsonl`

**Interfaces:**
- Consumes: `paths.Paths`, `accounts.*`
- Produces: `type Agent struct{ Cmd, HomeEnv, Home string; New func(prompt string) []string; Last, Pick func() []string; Model, Effort func(string) []string }`; `Table map[string]Agent` (codex, copilot: flags exactly as `agents.js`); `Installed(p) []string` (cached in `BATON_HOME/agents-cache.json` for 24 h, refreshed when a cached entry fails to start); `Command(name string, args []string) *exec.Cmd` (see Task 6 for shim handling); `type ChatSummary struct{ ID, Title string; Asks []string; Reply string }`; `ClaudeChat(p, folder, id)`, `CodexChat(home, folder)`, `CopilotChat(home, folder)`, `LastChat(agent, home, folder) (ChatSummary, bool)`; `Handoff(p, folder, fromAgent, fromAccount, chatID, fromDir string) (prompt string, err error)` (note text identical to `agents.js`).
- [ ] **Step 1: Failing tests:** `TestCodexReaderZst` (title from `session_index.jsonl`, asks from `UserMessage` items, last reply); `TestCopilotReader`; `TestHandoffNoteGolden` (byte-equal to the Node output for the same fixture, timestamp line masked); `TestHandoffFileNameUnicode`; `TestInstalledCache` (second call does not run `where`/`which`; measured via an injected lookup func).
- [ ] **Step 2:** FAIL → implement → PASS; subcommands `baton handoff ...`, `baton agents installed`.
- [ ] **Step 3:** Commit `Go: agents and handoff`.

### Task 6: Launcher core (no UI)

**Files:**
- Create: `internal/launch/args.go`, `run.go`, `signals_windows.go`, `signals_unix.go`, `loop.go` + tests, `internal/agents/exec_windows.go` (shim resolution)

**Interfaces:**
- Consumes: `accounts.*`, `share.Sync`, `claude.SyncMCP`, `agents.*`
- Produces: `type ChatChoice struct{ Args []string; ID, Mode string }` (Mode: new | continue | pick | handoff); `WithDefaults(acc, args []string) []string` (adds `--model`/`--effort` unless typed, incl. `--model=x`); `HasSessionArg(args) bool` (`-c --continue -r --resume --session-id --fork-session --from-pr --teleport`); `StripSession(args) []string`; `StripPrompt(args) []string` (value flags list from `baton.ps1` `$ValueFlags`); `RunClaude(p, acc, args []string, runID string) (exit int, err error)`; `RunAgent(p, acc, mode, prompt string) (int, error)`; `type Step struct{...}` + `Next(state, choice) Step` (pure switch state machine: Claude→Claude continues by session id from `runs/<id>.txt`, anything else builds a handoff; Claude-only flags never passed to other tools, a Note is returned instead).
- [ ] **Step 1: Failing tests:** `TestWithDefaultsTypedWins`; `TestStripPromptKeepsFlagValues`; `TestLoopClaudeToClaudeKeepsID`; `TestLoopClaudeToCodexHandoffNoClaudeFlags`; `TestShimArgsVerbatim` (fake `claude.cmd` echoing its args receives `fix the 100% "quoted" bug & more` byte-equal); `TestCtrlCReachesChild` (Unix: SIGINT to the process group, child exits 130, `RunClaude` returns normally; Windows: CTRL_BREAK via `GenerateConsoleCtrlEvent` in a new process group).
- [ ] **Step 2:** FAIL.
- [ ] **Step 3:** Implement. Shims: if `LookPath` returns `.cmd`/`.bat` and the file is an npm shim, parse its target (`"%dp0%\node_modules\...\x.js"`) and run `node <target> args...` directly; otherwise (a non-npm `.cmd`) run `cmd.exe /d /s /c` with every argument double-quoted, and refuse arguments containing `%`, `!`, `"` or a newline with the message "This argument can't be passed safely to <name>.cmd; leave it out and type it inside the tool." (`TestShimFallbackRefusesPercent`). Parent ignores SIGINT / Ctrl+C while a child runs.
- [ ] **Step 4:** PASS; commit `Go: launcher core`.

### Task 7: Menus (TUI)

**Files:**
- Create: `internal/tui/theme.go`, `list.go`, `menus.go`, `prompt.go`, `menus_test.go`, `testdata/*.golden`
- Modify: `cmd/baton/main.go` (no subcommand / Claude flags → menus + loop)

**Interfaces:**
- Consumes: `launch.*`, `accounts.*`, `claude.RecentChats`, `agents.Installed`
- Produces: `PickAccount(title string, accs []Account, preselect string) (Account, bool)` (number keys, arrows, Enter, `M` manage, Esc); `PickChat(p, cwd, continueID string, guess bool, handoffFrom string) (launch.ChatChoice, bool)`; `PickAgentChat(acc, handoffFrom string) (mode string, ok bool)`; `Manage(p)` (the 8 items of `Show-Manage`, same order and labels); `AddFlow(p) (Account, bool)` (asks the agent only when more than one is installed); `PassPrompt() rune` (`S` or quit).
- [ ] **Step 1: Failing tests (teatest golden):** account menu with folder rule (`<- this folder`), chat menu with titles/times, manage menu, add flow choosing codex, delete confirm `y`.
- [ ] **Step 2:** FAIL → implement → PASS (`go test ./internal/tui -update` only when a label change is intended).
- [ ] **Step 3:** Commit `Go: menus`.

### Task 8: Shell integration and install

**Files:**
- Create: `internal/shell/init.go`, `install.go` + tests; `install.ps1` and `install.sh` rewritten to download the release binary to `~/.baton/bin/` (checksum verified) and run `baton install`
- Modify: `commands/usage-all.md` (`baton usage`), `commands/fanout.md` (`baton fan <cmd>` instead of `node ~/.baton/fanout.js <cmd>`)

**Interfaces:**
- Produces: `ShellInit(p, shell string) string` for `powershell|bash|zsh`: defines `cc` and `claude-<name>` per Claude account (names `^[a-z0-9_-]+$` only); `Install(p) error`: adds `~/.baton/bin` to PATH (Windows: user PATH via registry; Unix: rc line), adds one profile line (`baton shell-init powershell | Out-String | Invoke-Expression` / `eval "$(baton shell-init bash)"`) to both PowerShell profiles or `.bashrc`/`.zshrc`/`.bash_profile` (same rules as `install.sh`), points every Claude account's `statusLine` to `baton statusline` keeping the old one as inner (backup `settings.json.bak`), copies the commands. Idempotent.
- [ ] **Step 1: Failing tests:** `TestShellInitPowerShellGolden`, `TestShellInitSkipsBadNames`, `TestInstallIdempotent` (twice → one profile line, one backup), `TestStatusLineKeepsOldAsInner`.
- [ ] **Step 2:** FAIL → implement → PASS; commit `Go: shell integration and install`.

### Task 9: Fan-out core

**Files:**
- Create: `internal/fanout/store.go`, `plan.go`, `worktree.go`, `worker.go`, `collect.go` + tests

**Interfaces:**
- Consumes: `accounts.*`, `agents.Command`, `agents.LastChat`, `claude.ReadSnapshot`
- Produces: subcommands `baton fan new|accounts|plan|start|status|wait|open|stop|collect|cleanup|list|run` with the same arguments, outputs, branch names (`fan/<run>/w<id>`, `fan/<run>/all`), run files and worker flags as `fanout.js`; `WorkerCommand(run, task, interactive, resume bool, sid string) *exec.Cmd`; `CheckPlan(run) (errs, warns []string)`; `Collect(run, out io.Writer) error`; `Cleanup(run, out io.Writer) error`.
- [ ] **Step 1: Failing tests (ported from `fan_test.sh`, fake agents from `tests/e2e/fake`):** plan errors (unknown account, duplicate id, missing card), overlap warning, background start survives the starting process, status/wait, per-agent flags and homes (`CLAUDE_CONFIG_DIR` unset for codex/copilot), collect merges + detects and aborts a conflict, cleanup keeps dirty worktrees and unmerged branches, failed worker shows its last log line.
- [ ] **Step 2:** FAIL → implement → PASS; commit `Go: fan-out core`.

### Task 10: Fan-out dashboard and terminals

**Files:**
- Create: `internal/fanout/dashboard.go`, `terminals.go`, `dashboard_test.go`

**Interfaces:**
- Consumes: Task 9 store and worker functions
- Produces: `baton fan` / `baton fan watch [run]` (Bubble Tea: same columns, keys `↑↓ Enter t k(twice) m q`, details panel, non-TTY → status); `OpenTerminals(run, ids []string, dashboard, resume bool) string` (Windows Terminal layout from `fanout.js`, tmux, else printed commands; `BATON_FANOUT_DRY=1` prints instead of opening).
- [ ] **Step 1: Failing tests:** teatest: select, details, `k` asks again, `t` → state `in terminal` with `pid` cleared (no false "failed"); `TestWTArgsDry` golden; terminal worker without result → `b` → resumed in background.
- [ ] **Step 2:** FAIL → implement → PASS; commit `Go: fan-out dashboard`.

### Task 11: Parity suite and end-to-end tests

**Files:**
- Create: `tests/parity/parity_test.go`, `tests/e2e/fake/{fake.js,claude.cmd,codex.cmd,copilot.cmd,claude,codex,copilot}`, `tests/e2e/pty_test.py` (from the old harness, pointed at the binary)

**Interfaces:**
- Consumes: the built binary and the old Node/PowerShell files (still present).
- [ ] **Step 1:** Parity tests (skip if `node` missing): same fixture home, compare old vs new output for `accounts list`, `sessions --tsv`, `usage`, `statusline` (stdin fixture), `handoff` note (timestamp masked), `mcp` result files, `fan plan` table, `fan collect` output.
- [ ] **Step 2:** PTY flows on Windows (PowerShell 7 and 5.1 shells launching `baton`) and Linux: pick, new chat, switch + continue same chat, flags kept, `baton -c`, add/rename/delete, folder rule, defaults, Claude↔Codex handoff, fan-out bg + dashboard.
- [ ] **Step 3:** All green on the CI matrix; commit `Go: parity and end-to-end tests`.

### Task 12: Cutover and release

**Files:**
- Create: `.goreleaser.yaml` (targets from Global Constraints, checksums, archive per OS)
- Delete: `baton.ps1`, `baton.sh`, `shell.ps1`, `accounts.js`, `agents.js`, `sessions.js`, `mcp-sync.js`, `statusline.js`, `usage.js`, `setup-statusline.js`, `fanout.js`, `tests/parity/` (old side gone)
- Modify: `README.md` (install = one binary; wiring diagram names), `CONTEXT.md` (Go layout, decisions, measured timings), `docs/*.svg` only if labels changed

- [ ] **Step 1:** On this PC: run `baton install` over the existing install; check `baton`, `cc`, `claude-<name>`, status bar tag, `/usage-all`, `/fanout --plan`, `baton fan` all work with the existing `accounts.json` untouched (diff before/after = none).
- [ ] **Step 2:** Measure and record: menu first paint, `baton statusline`, `baton usage`, `baton fan accounts` (old vs new).
- [ ] **Step 3:** Delete the old files, update docs, tag `v1.0.0`, `goreleaser release` (private repo: releases are private; winget/brew need the repo public, noted in Limits).
- [ ] **Step 4:** PR, review, merge only after the user approves.
