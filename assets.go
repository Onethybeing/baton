// Package baton holds the files the installer writes into Claude Code's folders, embedded in the
// binary so a binary-only install needs no repository checkout.
package baton

import "embed"

// Commands are the slash commands (/usage-all, /fanout) copied to ~/.claude/commands.
//
//go:embed commands/*.md
var Commands embed.FS
