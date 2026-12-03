#!/usr/bin/env bash
# Installs baton for macOS / Linux: downloads the release binary to ~/.baton/bin, checks its SHA-256,
# then runs `baton install` (shell profile line, status line, slash commands). Safe to run again.
set -euo pipefail
repo=Onethybeing/baton
case "$(uname -s)" in Darwin) os=darwin ;; Linux) os=linux ;; *) echo "Unsupported OS: $(uname -s)"; exit 1 ;; esac
case "$(uname -m)" in x86_64 | amd64) arch=amd64 ;; arm64 | aarch64) arch=arm64 ;; *) echo "Unsupported CPU: $(uname -m)"; exit 1 ;; esac
asset="baton_${os}_${arch}.tar.gz"
command -v claude >/dev/null || echo "Note: Claude Code (claude) is not on PATH yet; install it too."

bin="${BATON_USER_HOME:-$HOME}/.baton/bin"; mkdir -p "$bin"   # BATON_USER_HOME: test / sandbox home
tmp=$(mktemp -d); trap 'rm -rf "$tmp"' EXIT
base="${BATON_RELEASE_URL:-https://github.com/$repo/releases/latest/download}"   # override: tests
if ! { curl -fsSL "$base/$asset" -o "$tmp/$asset" && curl -fsSL "$base/checksums.txt" -o "$tmp/checksums.txt"; }; then
  # private repository: download through the GitHub CLI's login
  command -v gh >/dev/null || { echo "Download failed. While the repository is private, install the GitHub CLI and run: gh auth login"; exit 1; }
  gh release download --repo "$repo" --pattern "$asset" --pattern checksums.txt --dir "$tmp" --clobber
fi
want=$(awk -v a="$asset" '$2 == a { print $1 }' "$tmp/checksums.txt")
if command -v sha256sum >/dev/null; then got=$(sha256sum "$tmp/$asset" | awk '{print $1}'); else got=$(shasum -a 256 "$tmp/$asset" | awk '{print $1}'); fi
[ -n "$want" ] && [ "$want" = "$got" ] || { echo "Checksum mismatch for $asset; not installing."; exit 1; }
tar -xzf "$tmp/$asset" -C "$tmp"
install -m 755 "$tmp/baton" "$bin/baton"
"$bin/baton" install
