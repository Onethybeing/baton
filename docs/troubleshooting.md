# Troubleshooting

Start with `baton doctor`; `baton doctor --fix` repairs what `baton install` can.

| Problem | Fix |
|---|---|
| `baton` is not recognized | Open a new terminal (the profile line loads it). Still missing: run `~/.baton/bin/baton install`. |
| No account tag in Claude's status bar | `baton doctor --fix`, then restart Claude. |
| A new account logs in as the wrong person | In Claude type `/login`, close the page that opens, and open the printed link in a private/incognito window. |
| "Continue this chat" is missing after a switch | Only Claude → Claude switches between sharing accounts keep the same chat. Other switches use a [handoff](handoff-and-memory.md). |
| Chats or memory disappeared after `claude purge` or short retention | Sharing Claude accounts link `projects/` to `~/.claude/projects/`, so `claude purge` or a lower `cleanupPeriodDays` in any sharing account's `settings.json` can remove shared history for all of them. Keep [`cleanupPeriodDays`](https://code.claude.com/docs/en/settings-reference#cleanupperioddays) at least as high as your main account's (`baton doctor` warns if one is lower), or isolate an account with `baton accounts separate <name> on`. |
| An MCP server comes back after `claude mcp remove` | Servers are shared across accounts; remove it with **M → Remove a shared MCP server**. |
| `/fanout` or `/usage-all` missing | `baton doctor --fix`. Installed as a plugin, they are `/baton:fanout` and `/baton:usage-all`. |
| A fan-out worker seems stuck | `baton fan` shows it; `baton fan open <run> <id>` moves it to a visible terminal, `baton fan stop <run> <id>` stops it. |
| Gemini worker: "does not trust this folder" | Run `gemini` once in `~/.baton/fanout` and choose to trust it, or use visible terminals. |
| Gemini CLI won't log in with a Google account | Google no longer accepts personal Google logins for Gemini CLI; use an API key (`GEMINI_API_KEY`) or Vertex AI. |
| `baton find` doesn't list some OpenCode chats | OpenCode lists one folder at a time; run `baton find` in that project folder. |
| No alert when Claude waits for you | Run `baton notify on`, then `baton notify test`; `baton install` adds the `Notification` hook (`baton notify --hook`) |
| Don't want the project memory loaded at start | Remove the `baton context --hook` entry under `hooks` → `SessionStart` in `~/.claude/settings.json`. |
| Don't want Claude to see its usage | Remove the `baton budget --hook` entry under `hooks` → `UserPromptSubmit` in `~/.claude/settings.json` (`baton doctor` will then show a warning you can ignore). |
| Colors or animation unwanted | `NO_COLOR=1`, `BATON_NO_ANIMATION=1`, `BATON_NO_SPINNER=1` (see [Configuration](configuration.md)). |

Still stuck? Open an issue with the output of `baton doctor` (it shows no secrets):
https://github.com/Onethybeing/baton/issues
