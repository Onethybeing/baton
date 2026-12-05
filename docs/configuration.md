# Configuration

baton needs no config file. Behavior is set per account (menu **M**, or `baton accounts ...`) and with a few
environment variables.

## Environment variables you may set

| Variable | Effect |
|---|---|
| `NO_COLOR=1` | No colors anywhere (bold and the selected menu row stay). `FORCE_COLOR=0` does the same for the status line. |
| `BATON_WARN=80` | Usage percentage at which the status bar warns (default 90). |
| `BATON_NO_ANIMATION=1` | No start screen or relay-handoff animation. |
| `BATON_NO_SPINNER=1` | No loading spinner on slow steps. |
| `BATON_HOME`, `BATON_USER_HOME` | Use another data folder / home folder (sandboxes and tests). The installers honor `BATON_USER_HOME` too. |
| `BATON_RELEASE_URL` | Installers only: download from another release URL. |

## Set by baton (you don't need these)

| Variable | Why |
|---|---|
| `CLAUDE_CONFIG_DIR`, `CODEX_HOME`, `COPILOT_HOME`, `GEMINI_CLI_HOME`, `XDG_DATA_HOME` | Point each tool at the chosen account's folder. |
| `BATON_RUN_ID` | Lets the status line report which chat a run used, so a switch continues the right one. |
| `BATON_FANOUT_DRY`, `BATON_NOTIFY_LOG` | Tests: plan terminals without opening them / log notifications instead of showing them. |

baton also reads `TMUX` (fan-out opens tmux windows inside tmux) and Claude Code's `CLAUDE_CODE_GIT_BASH_PATH`
(to run your previous status line command on Windows).

## Files

Everything lives in `~/.baton` (your user folder), never in your projects:

| Path | What it holds |
|---|---|
| `bin/baton` | The binary. |
| `accounts.json`, `last.txt` | Accounts, folder rules, defaults; the last account used. |
| `usage/` | Usage snapshots and 14-day history per account (from the status line). |
| `context/` | Shared project memory (`baton note`, `baton context`), one file per repository. |
| `handoffs/` | The latest handoff note per folder. |
| `fanout/` | Fan-out runs: plan, briefs, worker state, worktrees. |
| `runs/`, `statusline-inner.txt`, `mcp-state.json`, `agents-cache.json`, `notify.on` | Small state files. |

Logins stay in each tool's own folder (`~/.claude`, `~/.claude-<name>`, `~/.codex`, ...); baton only checks that they
exist and never reads them.
