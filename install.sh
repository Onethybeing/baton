#!/usr/bin/env bash
# Installs baton (Claude Code account switcher) for macOS / Linux. Run from the cloned folder:
#   git clone <repo> ~/.baton && ~/.baton/install.sh
set -e
here=$(cd "$(dirname "$0")" && pwd)
[ "$here" = "$HOME/.baton" ] || { echo "Clone this repo to ~/.baton first (it is at $here)."; exit 1; }
command -v node >/dev/null || { echo "Node.js is required (https://nodejs.org)."; exit 1; }
chmod +x "$here/baton.sh"

line='baton() { bash "$HOME/.baton/baton.sh" "$@"; }   # Claude account switcher'
for rc in "$HOME/.bashrc" "$HOME/.zshrc"; do
  if [ -f "$rc" ] || [ "$(basename "$rc")" = ".bashrc" ]; then
    grep -qF '.baton/baton.sh' "$rc" 2>/dev/null || { printf '\n%s\n' "$line" >> "$rc"; echo "Added baton to $rc"; }
  fi
done

mkdir -p "$HOME/.claude/commands"
cp "$here/commands/usage-all.md" "$HOME/.claude/commands/"
echo "Installed /usage-all"
node "$here/setup-statusline.js"
echo
echo "Done. Open a new terminal and run: baton"
