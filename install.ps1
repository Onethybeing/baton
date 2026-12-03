# Installs baton for the current Windows user. Run from the cloned folder:
#   git clone <repo> "$HOME\.baton"; & "$HOME\.baton\install.ps1"
$ErrorActionPreference = 'Stop'
$here = Split-Path -Parent $MyInvocation.MyCommand.Path
if ((Resolve-Path $here).Path -ne (Join-Path $HOME '.baton')) {
    throw "Clone this repo to $HOME\.baton first (it is currently at $here)."
}

# 1. Load the baton commands in every PowerShell (5.1 and 7, all hosts incl. VS Code/Cursor terminals)
$docs = [Environment]::GetFolderPath('MyDocuments')
$line = '. "$HOME\.baton\shell.ps1"   # baton: Claude account switcher'
foreach ($sub in 'WindowsPowerShell', 'PowerShell') {
    $dir = Join-Path $docs $sub; New-Item -ItemType Directory -Force $dir | Out-Null
    $prof = Join-Path $dir 'profile.ps1'
    if (-not (Test-Path $prof) -or -not (Select-String -Path $prof -SimpleMatch '.baton\shell.ps1' -Quiet)) {
        Add-Content $prof "`r`n$line"; Write-Host "Added baton to $prof"
    }
}

# 2. /usage-all and /fanout slash commands
$cmds = Join-Path $HOME '.claude\commands'; New-Item -ItemType Directory -Force $cmds | Out-Null
Copy-Item (Join-Path $here 'commands\usage-all.md'), (Join-Path $here 'commands\fanout.md') $cmds -Force
Write-Host "Installed /usage-all and /fanout"
$skill = Join-Path $HOME '.claude\skills\baton-setup'; New-Item -ItemType Directory -Force $skill | Out-Null
Copy-Item (Join-Path $here 'skills\baton-setup\SKILL.md') $skill -Force
Write-Host "Installed the baton-setup skill (lets a coding agent set up or repair baton)"

# 3. Status line: show the active account (your existing status line is kept after it)
node (Join-Path $here 'setup-statusline.js')

Write-Host ""
Write-Host "Done. Open a new terminal and run: baton (or cc)" -ForegroundColor Green
