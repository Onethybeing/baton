// Package baton holds the files the installer writes into Claude Code's folders, embedded in the
// binary so a binary-only install needs no repository checkout.
package baton

import "embed"

// Commands are the slash commands (/usage-all, /fanout, /note) copied to ~/.claude/commands.
//
//go:embed commands/*.md
var Commands embed.FS

// SetupSkill lets a coding agent install, check or repair baton (copied to ~/.claude/skills/baton-setup).
//
//go:embed skills/baton-setup/SKILL.md
var SetupSkill []byte
