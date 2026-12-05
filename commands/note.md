---
description: Record a decision, todo or gotcha in baton's shared project memory (seen by every account and tool)
argument-hint: [decision|todo|gotcha|done <n>] <text>
allowed-tools: Bash(~/.baton/bin/baton:*)
---

The project's shared memory right now:

!`~/.baton/bin/baton context`

If arguments were given ($ARGUMENTS), record them with `~/.baton/bin/baton note $ARGUMENTS` and confirm in one line.
If not, look at this chat: record each decision we made, open todo and gotcha that is not already listed above, one
`~/.baton/bin/baton note <kind> <text>` per fact (short, specific, no secrets), close finished todos with
`~/.baton/bin/baton note done <n>`, then list what you recorded.
