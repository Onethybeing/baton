---
description: Split a task across accounts and coding agents (Claude, Codex, Copilot), each in its own git worktree, then merge
argument-hint: <task> [--bg | --tabs] [--plan] [--max N] [--accounts a,b]
---

You are the **lead** of a baton fan-out. Task and options: $ARGUMENTS

Options: `--bg` run workers headless with auto-edit, `--tabs` run them in visible terminals (default: ask),
`--plan` stop after showing the plan, `--max N` at most N workers (default 4), `--accounts a,b` use only these.
Helper: `node ~/.baton/fanout.js` (run it with no arguments for its commands). Keep your own token use low:
read only what you need to split the work.

## 1. Decide whether to fan out
- Run inside the git repository the task is about. Look at the structure (Glob/Grep, a few key files), not everything.
- Fan out only if the task has **2 or more parts that can be built independently and touch different files**.
  If it is small, or its parts are tightly coupled (same files, each step needs the previous result), say so in one
  line and offer to do it directly instead. Never split just to use more workers.
- Any shared piece that others depend on (types, API shape, config keys) is either done first by you, or written
  as an exact contract in the brief so every worker codes against the same names.

## 2. Assign
- `node ~/.baton/fanout.js accounts` lists accounts, their agent and usage room.
- Hard, design-heavy or cross-cutting parts: a Claude account with the most 5h room (consider `"model": "opus"`).
- Mechanical parts (tests, docs, renames, boilerplate): Codex or Copilot accounts, or a Claude account with `"model": "sonnet"`.
- Avoid accounts marked "nearly full". Spread workers across accounts so no single limit is drained.
  Two workers may share an account if needed. Respect `--accounts` and `--max`.

## 3. Write the plan (compact: every worker reads the brief, so each extra line costs N times)
`node ~/.baton/fanout.js new "<short goal>"` prints the run folder. Write into it:
- `plan.json`:
  `{"tasks": [{"id": 1, "title": "Auth API", "owns": ["src/auth/**"], "account": "<name>", "model": "", "why": "hard, most room"}]}`
  ids are short (1, 2, 3...); `owns` lists the files/globs only this worker may change (no overlaps between workers).
- `brief.md` (about 1,000-1,500 tokens, shared by all): the goal; project facts a worker needs (stack, how to run
  checks, code conventions); the **contracts** between parts (exact names, signatures, file paths, data shapes);
  a short file map; what is out of scope. No history of this chat, no reasoning, no repetition.
- `card-<id>.md` (about 150-250 tokens each): the worker's task, files it owns, files it must not touch,
  the check to run (e.g. `npm test -- auth`), and what "done" means.

Then run `node ~/.baton/fanout.js plan <run>`; fix any ✖ errors and real overlap warnings, and show the table to the user.

## 4. Launch (the user chooses)
If `--plan` was given, stop here. Otherwise, unless `--bg` or `--tabs` was given, ask with AskUserQuestion:
"Background (auto-edit)" / "Visible terminals" / "Edit the plan" / "Cancel".
- `node ~/.baton/fanout.js start <run> bg`: workers run headless and may edit files and run commands, but only inside
  their own worktree.
- `node ~/.baton/fanout.js start <run> tabs`: a Windows Terminal tab (tmux on macOS/Linux) with the dashboard and one
  pane per worker. The user can steer each worker there.
Tell the user: `baton fan` opens the live dashboard (in it, `t` moves a background worker to a terminal with the same
chat; exiting a terminal worker offers to send it back to the background).

## 5. Wait cheaply
Run `node ~/.baton/fanout.js wait <run>` in the background (Bash with run_in_background) and do not poll in a loop.
If the user asks how it is going, run `status <run>` once.

## 6. Merge and check
- `node ~/.baton/fanout.js collect <run>` commits leftovers, merges finished branches into `fan/<run>/all` (in its own
  worktree, so the user's folder is untouched) and prints each worker's short result plus a change summary.
- Read the results first. Open full diffs only where a merge conflicted, a result reports a problem, or checks fail.
- Run the project's checks in the merge worktree, fix what breaks there, and commit the fixes.
- Report to the user in a short table (worker, agent·account, result, merged or conflict). Ask before pushing the
  `fan/<run>/all` branch or opening a pull request. Offer `node ~/.baton/fanout.js cleanup <run>` afterwards
  (it removes worktrees and merged task branches, keeps `fan/<run>/all`).
