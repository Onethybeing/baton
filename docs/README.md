# baton documentation

| Page | For |
|---|---|
| [README](../README.md) | What baton is, install, the main commands, how it works |
| [Command reference](commands.md) | Every command and option |
| [Handoff and shared memory](handoff-and-memory.md) | Switching accounts and tools without losing context; `baton note` and `baton context` |
| [Configuration](configuration.md) | Environment variables and the files in `~/.baton` |
| [Troubleshooting](troubleshooting.md) | Common problems and fixes |
| [Contributing](../CONTRIBUTING.md) | Building, testing and sending changes |

These pages are checked by `go test ./tests/repo`: every `baton` command, setting and link they mention must exist,
and every setting baton reads must be documented.
