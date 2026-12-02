# Claude account commands, loaded from profile.ps1 (Windows PowerShell 5.1 and PowerShell 7).
#   baton (or cc)    pick an account and a chat, then start Claude (see baton.ps1)
#   claude-<name>    start one account directly; one command per account in accounts.json
function baton { & "$HOME\.baton\baton.ps1" @args }
function cc { & "$HOME\.baton\baton.ps1" @args }      # short alias

$ccAccountsFile = Join-Path $HOME '.baton\accounts.json'
if (Test-Path $ccAccountsFile) {
    $ccText = Get-Content -Raw $ccAccountsFile
    foreach ($ccMatch in [regex]::Matches($ccText, '"name"\s*:\s*"([a-z0-9_-]+)"\s*,\s*"dir"\s*:\s*"((?:[^"\\]|\\.)*)"')) {
        $ccDir = ($ccMatch.Groups[2].Value -replace '\\\\', '\') -replace "'", "''"
        $ccSet = if ($ccDir) { "`$env:CLAUDE_CONFIG_DIR = '$ccDir'" } else { 'Remove-Item Env:CLAUDE_CONFIG_DIR -ErrorAction SilentlyContinue' }
        $ccBody = "`$old = `$env:CLAUDE_CONFIG_DIR; try { $ccSet; claude @args } finally { if (`$old) { `$env:CLAUDE_CONFIG_DIR = `$old } else { Remove-Item Env:CLAUDE_CONFIG_DIR -ErrorAction SilentlyContinue } }"
        Set-Item -Path "function:global:claude-$($ccMatch.Groups[1].Value)" -Value ([scriptblock]::Create($ccBody))
    }
    Remove-Variable ccText, ccMatch, ccDir, ccSet, ccBody -ErrorAction SilentlyContinue
}
Remove-Variable ccAccountsFile -ErrorAction SilentlyContinue
