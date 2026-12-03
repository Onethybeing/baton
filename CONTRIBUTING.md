# Contributing to baton

Thanks for helping. baton is one Go binary; everything runs from `cmd/baton` and `internal/*`.

## Build and test

```bash
go build ./cmd/baton          # the binary
go vet ./... && go test ./... # everything (Windows, macOS, Linux)
```

- `tests/perf` fails when baton gets slow or heavy (startup, status line, memory, size): keep it green.
- `tests/e2e/pty_test.py` drives the real binary in a terminal with stand-in agents (Windows, needs
  `pip install pywinpty`, node, git): `python tests/e2e/pty_test.py path/to/baton.exe`.
- Tests use `BATON_HOME` and `BATON_USER_HOME` to run in a temp folder; never point them at your real home.

## Rules

- Write the test first and watch it fail; then the code.
- Never read, print or commit credentials (`.credentials.json`, `auth.json`, tokens). Logins only check that a file exists.
- Never delete `~/.claude`, `~/.codex`, `~/.copilot` or account folders by hand (`share.RemoveAccountDir` refuses).
- No personal names, emails, paths or account names in tracked files; examples use `main`, `work`, `personal`.
- Keep `CONTEXT.md` (design notes for people and agents) and `skills/baton-setup/SKILL.md` in step with changes.
- Small PRs, one topic each, with what changed and how it was tested.

## Where things live

`CONTEXT.md` has the file map and the decisions log. Good starting points are issues labelled `good first issue`.
