#!/usr/bin/env bash
# Installs baton (Claude Code account switcher) for macOS / Linux. Run from the cloned folder:
#   git clone <repo> ~/.baton && ~/.baton/install.sh
set -e
here=$(cd "$(dirname "$0")" && pwd)
[ "$here" = "$HOME/.baton" ] || { echo "Clone this repo to ~/.baton first (it is at $here)."; exit 1; }
command -v node >/dev/null || { echo "Node.js is required (https://nodejs.org)."; exit 1; }
chmod +x "$here/baton.sh"

line='baton() { bash "$HOME/.baton/baton.sh" "$@"; }   # Claude account switcher'
# Shell startup files to update: ~/.bashrc always; ~/.zshrc if it exists, zsh is the login shell, or on macOS
# (zsh is the default there and a new Mac has no ~/.zshrc); ~/.bash_profile on macOS (Terminal opens login shells).
rcs="$HOME/.bashrc"
if [ -f "$HOME/.zshrc" ] || [ "$(basename "${SHELL:-}")" = zsh ] || [ "$(uname)" = Darwin ]; then rcs="$rcs $HOME/.zshrc"; fi
if [ "$(uname)" = Darwin ]; then rcs="$rcs $HOME/.bash_profile"; fi
for rc in $rcs; do
  grep -qF '.baton/baton.sh' "$rc" 2>/dev/null || { printf '\n%s\n' "$line" >> "$rc"; echo "Added baton to $rc"; }
done

mkdir -p "$HOME/.claude/commands"
cp "$here/commands/usage-all.md" "$here/commands/fanout.md" "$HOME/.claude/commands/"
echo "Installed /usage-all and /fanout"
mkdir -p "$HOME/.claude/skills/baton-setup"
cp "$here/skills/baton-setup/SKILL.md" "$HOME/.claude/skills/baton-setup/"
echo "Installed the baton-setup skill (lets a coding agent set up or repair baton)"
node "$here/setup-statusline.js"
echo
echo "Done. Open a new terminal and run: baton"
