# baton commands, loaded from profile.ps1 (Windows PowerShell 5.1 and PowerShell 7).
#   baton (or cc)    pick an account and a chat, then start Claude (see baton.ps1)
#   claude-<name>    start one account directly; one command per account in accounts.json
function baton { & "$HOME\.baton\baton.ps1" @args }
function cc { & "$HOME\.baton\baton.ps1" @args }      # short alias

$batonAccountsFile = Join-Path $HOME '.baton\accounts.json'
if (Test-Path $batonAccountsFile) {
    try {
        # Parse as JSON (decodes ' etc. that PowerShell 5.1 writes); foreach also unrolls 5.1's single array object.
        foreach ($batonAcc in (Get-Content -Raw $batonAccountsFile | ConvertFrom-Json)) {
            foreach ($a in @($batonAcc)) {
                if (-not $a.PSObject.Properties['name'] -or [string]$a.name -notmatch '^[a-z0-9_-]+$') { continue }
                if ($a.PSObject.Properties['agent'] -and $a.agent -and $a.agent -ne 'claude') { continue }   # Claude accounts only
                $d = ([string]$a.dir) -replace "'", "''"
                $set = if ($d) { "`$env:CLAUDE_CONFIG_DIR = '$d'" } else { 'Remove-Item Env:CLAUDE_CONFIG_DIR -ErrorAction SilentlyContinue' }
                $body = "`$old = `$env:CLAUDE_CONFIG_DIR; try { $set; claude @args } finally { if (`$old) { `$env:CLAUDE_CONFIG_DIR = `$old } else { Remove-Item Env:CLAUDE_CONFIG_DIR -ErrorAction SilentlyContinue } }"
                Set-Item -Path "function:global:claude-$($a.name)" -Value ([scriptblock]::Create($body))
            }
        }
    } catch { }   # a damaged list is repaired the next time baton runs
    Remove-Variable batonAcc, a, d, set, body -ErrorAction SilentlyContinue
}
Remove-Variable batonAccountsFile -ErrorAction SilentlyContinue
