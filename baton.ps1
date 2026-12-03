# baton - Claude Code account switcher for Windows (PowerShell 5.1 and 7). Also available as 'cc'.
#   baton          pick an account (folder rule, else last used), then a chat, and start Claude
#   baton <args>   same, passing <args> to claude (e.g. baton -c, baton --resume)
# Menu: up/down or number + Enter, M = manage accounts, Esc = cancel.
#   Manage: add / rename / delete, folder rules (this folder -> account),
#           default model + effort per account, remove a shared MCP server.
# After Claude exits: press S to switch account and keep the same chat.

$ClaudeArgs = @($args)
# baton fan [run]: fan-out dashboard (see fanout.js)
if ($ClaudeArgs.Count -gt 0 -and $ClaudeArgs[0] -eq 'fan') { node (Join-Path $HOME '.baton\fanout.js') watch @($ClaudeArgs | Select-Object -Skip 1); return }

$Root         = Join-Path $HOME '.baton'
$AccountsFile = Join-Path $Root 'accounts.json'
$LastFile     = Join-Path $Root 'last.txt'
$UsageDir     = Join-Path $Root 'usage'
$MainDir      = Join-Path $HOME '.claude'          # the default account's config folder
$SharedDirs   = 'projects', 'file-history', 'skills', 'plugins', 'commands', 'agents'
$SharedFiles  = 'settings.json', 'CLAUDE.md'
$McpJs        = Join-Path $Root 'mcp-sync.js'
$AgentsJs     = Join-Path $Root 'agents.js'

# ---------------------------------------------------------------- account list

# An account: name, config folder ('' = ~\.claude), default model/effort ('' = none), folders it is used for,
# and the coding agent it runs (claude, codex, copilot).
function New-Account([string] $Name, [string] $Dir, [string] $Model = '', [string] $Effort = '', $Folders = @(), [string] $Agent = 'claude') {
    if (-not $Agent) { $Agent = 'claude' }
    [pscustomobject]@{ name = $Name; dir = $Dir; model = $Model; effort = $Effort; folders = @($Folders | Where-Object { $_ } | ForEach-Object { [string]$_ }); agent = $Agent }
}

function ConvertTo-JsonString([string] $s) { ConvertTo-Json $s }

# Writes JSON by hand: ConvertTo-Json on arrays is broken in Windows PowerShell 5.1.
function Save-Accounts($List) {
    $items = foreach ($a in @($List)) {
        $folders = '[' + ((@($a.folders) | Where-Object { $_ } | ForEach-Object { ConvertTo-JsonString $_ }) -join ', ') + ']'
        '  {"name": ' + (ConvertTo-JsonString $a.name) + ', "dir": ' + (ConvertTo-JsonString $a.dir) +
            ', "model": ' + (ConvertTo-JsonString $a.model) + ', "effort": ' + (ConvertTo-JsonString $a.effort) +
            ', "folders": ' + $folders + ', "agent": ' + (ConvertTo-JsonString $(if ($a.agent) { $a.agent } else { 'claude' })) + '}'
    }
    Set-Content -Path $AccountsFile -Encoding UTF8 -Value ("[`r`n" + ($items -join ",`r`n") + "`r`n]")
}

# Reads the list and repairs it (flattens the old 5.1 {"value": [...]} shape, drops nameless or duplicate entries).
function Get-Accounts {
    $raw = @(); $recovered = $false
    if (Test-Path $AccountsFile) {
        $text = Get-Content -Raw $AccountsFile
        try { $raw = @($text | ConvertFrom-Json) }
        catch {
            # Unreadable file: keep a copy, then recover every account entry still readable in it
            # (whole entries with folders/model/effort when possible, else just name + dir).
            Copy-Item $AccountsFile (Join-Path $Root ("accounts.broken-{0:yyyyMMdd-HHmmss}.json" -f (Get-Date))) -Force
            Write-Host "  accounts.json was damaged; a copy was saved and the accounts were recovered." -ForegroundColor Yellow
            $recovered = $true
            foreach ($m in [regex]::Matches([string]$text, '\{[^{}]*\}')) {
                try { $raw += @($m.Value | ConvertFrom-Json) }
                catch {
                    $nd = [regex]::Match($m.Value, '"name"\s*:\s*"([^"]+)"\s*,\s*"dir"\s*:\s*"((?:[^"\\]|\\.)*)"')
                    if ($nd.Success) { $raw += New-Account $nd.Groups[1].Value ($nd.Groups[2].Value -replace '\\\\', '\') }
                }
            }
        }
    }
    $flat = New-Object System.Collections.ArrayList
    $queue = New-Object System.Collections.Queue
    foreach ($r in $raw) { $queue.Enqueue($r) }
    while ($queue.Count) {
        $x = $queue.Dequeue()
        if ($null -eq $x) { continue }
        if ($x -is [array]) { foreach ($y in $x) { $queue.Enqueue($y) }; continue }
        if ($x.PSObject.Properties['value'] -and -not $x.PSObject.Properties['name']) { foreach ($y in @($x.value)) { $queue.Enqueue($y) }; continue }
        if ($x.PSObject.Properties['name'] -and ([string]$x.name).Trim()) {
            $folders = if ($x.PSObject.Properties['folders']) { @($x.folders) } else { @() }
            [void]$flat.Add((New-Account ([string]$x.name).Trim() ([string]$x.dir) ([string]$x.model) ([string]$x.effort) $folders ([string]$x.agent)))
        }
    }
    $seen = @{}; $clean = @()
    foreach ($a in $flat) {
        $key = $a.name.ToLower()
        if ($seen.ContainsKey($key)) { continue }
        $seen[$key] = $true; $clean += $a
    }
    if (-not ($clean | Where-Object { -not $_.dir -and $_.agent -eq 'claude' })) {   # the default (~\.claude) account must exist
        $clean = @(New-Account 'main' '') + $clean
    }
    if ($recovered -or -not (Test-Path $AccountsFile) -or (Get-Content -Raw $AccountsFile) -match '"value"' -or (Get-Content -Raw $AccountsFile) -notmatch '"agent"' -or $clean.Count -ne $flat.Count) {
        Save-Accounts $clean                                      # write back the repaired list
    }
    $clean
}

function Get-ConfigDir($Acc) { if ($Acc.dir) { $Acc.dir } else { $MainDir } }

# Email of the account logged in to this folder, or $null if not logged in.
function Get-LoginEmail($Acc) {
    $cfg  = Get-ConfigDir $Acc
    $cred = Join-Path $cfg '.credentials.json'
    $json = if ($Acc.dir) { Join-Path $Acc.dir '.claude.json' } else { Join-Path $HOME '.claude.json' }
    if (-not (Test-Path $cred)) { return $null }
    $m = Select-String -Path $json -Pattern '"emailAddress"\s*:\s*"([^"]+)"' -ErrorAction SilentlyContinue | Select-Object -First 1
    if ($m) { $m.Matches[0].Groups[1].Value } else { 'logged in' }
}

function Get-Label($Acc, [string] $Tag = '') {
    if ($Acc.agent -and $Acc.agent -ne 'claude') {               # other coding agents: show which tool it is
        $d = @($Acc.model, $Acc.effort) | Where-Object { $_ }
        return ('{0,-12} [{1}]{2}{3}' -f $Acc.name, $Acc.agent, $(if ($d) { "  [$($d -join ' / ')]" } else { '' }), $Tag)
    }
    $email = Get-LoginEmail $Acc
    $who = if ($email) { $email } else { '(not logged in)' }
    $defaults = @($Acc.model, $Acc.effort) | Where-Object { $_ }
    $extra = if ($defaults) { "  [$($defaults -join ' / ')]" } else { '' }
    '{0,-12} {1}{2}{3}' -f $Acc.name, $who, $extra, $Tag
}

# ---------------------------------------------------------------- folder rules

function Get-Cwd { (Get-Location).ProviderPath.TrimEnd('\') }

function Test-UnderFolder([string] $Path, [string] $Folder) {
    $p = $Path.TrimEnd('\').ToLower(); $f = $Folder.TrimEnd('\').ToLower()
    $p -eq $f -or $p.StartsWith($f + '\')
}

# The account whose folder rule covers the current folder (most specific rule wins), or $null.
function Get-FolderAccount($Accounts) {
    $cwd = Get-Cwd; $best = $null; $len = -1
    foreach ($a in @($Accounts)) {
        foreach ($f in @($a.folders)) {
            if ($f -and (Test-UnderFolder $cwd $f) -and $f.Length -gt $len) { $best = $a; $len = $f.Length }
        }
    }
    $best
}

function Get-SafeName([string] $Name) { ($Name.Trim().ToLower() -replace '[^a-z0-9_-]', '') }

# ---------------------------------------------------------------- shared setup

# Make an extra account share history, memory, skills and plugins with the main one.
function Sync-Shared([string] $Dir) {
    if (-not $Dir) { return }
    New-Item -ItemType Directory -Force $Dir | Out-Null
    foreach ($name in $SharedDirs) {
        $src = Join-Path $MainDir $name
        $dst = Join-Path $Dir $name
        if (-not (Test-Path $src)) { New-Item -ItemType Directory -Force $src | Out-Null }
        $item = Get-Item -Force $dst -ErrorAction SilentlyContinue
        if ($item -and $item.LinkType) { continue }                       # already linked
        if ($item -and (Get-ChildItem -Force $dst | Select-Object -First 1)) {
            Write-Host "  note: $dst has its own files, not linking it" -ForegroundColor DarkYellow
            continue
        }
        if ($item) { Remove-Item -Force $dst }
        New-Item -ItemType Junction -Path $dst -Target $src | Out-Null
    }
    foreach ($name in $SharedFiles) {                                     # newest copy wins
        $a = Join-Path $MainDir $name; $b = Join-Path $Dir $name
        if (-not (Test-Path $a) -and -not (Test-Path $b)) { continue }
        if (-not (Test-Path $b)) { Copy-Item $a $b; continue }
        if (-not (Test-Path $a)) { Copy-Item $b $a; continue }
        $ta = (Get-Item $a).LastWriteTimeUtc; $tb = (Get-Item $b).LastWriteTimeUtc
        if ($ta -gt $tb) { Copy-Item $a $b -Force } elseif ($tb -gt $ta) { Copy-Item $b $a -Force }
    }
}

# Deletes an account folder without touching the shared folders it links to.
function Remove-AccountDir([string] $Dir) {
    if (-not $Dir -or -not (Test-Path $Dir)) { return }
    if ((Resolve-Path $Dir).Path -eq (Resolve-Path $MainDir).Path) { return }
    Get-ChildItem -Force $Dir | Where-Object { $_.LinkType } | ForEach-Object { [System.IO.Directory]::Delete($_.FullName) }
    if (Get-ChildItem -Force $Dir | Where-Object { $_.LinkType }) {
        Write-Host "  Could not unlink shared folders; kept $Dir" -ForegroundColor Red; return
    }
    Remove-Item -Recurse -Force $Dir
}

# ---------------------------------------------------------------- menus

# Arrow-key menu. Returns the chosen index, -1 on Esc, or the extra key's letter (e.g. 'M').
function Show-Menu([string] $Title, [string[]] $Items, [int] $Selected = 0, [string] $Hint = '', [string[]] $ExtraKeys = @()) {
    Write-Host ""
    Write-Host " $Title" -ForegroundColor Cyan
    Write-Host " Up/Down or number, Enter = pick, Esc = cancel$Hint" -ForegroundColor DarkGray
    $width = [Math]::Max(40, (($Items | Measure-Object -Property Length -Maximum).Maximum + 6))
    1..$Items.Count | ForEach-Object { Write-Host "" }                  # reserve lines (safe at window bottom)
    $top = [Console]::CursorTop - $Items.Count
    while ($true) {
        [Console]::SetCursorPosition(0, $top)
        for ($i = 0; $i -lt $Items.Count; $i++) {
            if ($i -eq $Selected) { Write-Host ("  > {0}. {1}" -f ($i + 1), $Items[$i]).PadRight($width) -ForegroundColor Black -BackgroundColor Cyan }
            else { Write-Host ("    {0}. {1}" -f ($i + 1), $Items[$i]).PadRight($width) }
        }
        $key = [Console]::ReadKey($true)
        $letter = ([string]$key.KeyChar).ToUpper()
        if ($ExtraKeys -contains $letter) { return $letter }
        switch ($key.Key) {
            'UpArrow'   { $Selected = ($Selected - 1 + $Items.Count) % $Items.Count; continue }
            'DownArrow' { $Selected = ($Selected + 1) % $Items.Count; continue }
            'Enter'     { return $Selected }
            'Escape'    { return -1 }
        }
        $num = 0
        if ([int]::TryParse([string]$key.KeyChar, [ref]$num) -and $num -ge 1 -and $num -le $Items.Count) { return $num - 1 }
    }
}

function Read-NewName([string] $Prompt, $Accounts, [string] $Except = '') {
    while ($true) {
        $raw = Read-Host " $Prompt (letters, numbers, - or _; empty = cancel)"
        if (-not $raw -or -not $raw.Trim()) { return $null }
        $name = Get-SafeName $raw
        if (-not $name) { Write-Host "  Use letters or numbers." -ForegroundColor Red; continue }
        if ($name -ne $Except -and ($Accounts | Where-Object { $_.name -eq $name })) { Write-Host "  '$name' already exists." -ForegroundColor Red; continue }
        return $name
    }
}

function Add-Account {
    $accounts = @(Get-Accounts)
    $name = Read-NewName 'New account name' $accounts
    if (-not $name) { return $null }
    $agent = 'claude'
    $installed = @(node $AgentsJs installed 2>$null | Where-Object { $_ })
    if ($installed.Count -gt 1) {
        $k = Show-Menu "Which coding agent is '$name' for?" $installed 0
        if ($k -isnot [int] -or $k -lt 0) { return $null }
        $agent = $installed[$k]
    }
    if ($agent -ne 'claude' -and -not ($accounts | Where-Object { $_.agent -eq $agent })) {
        $dir = (node $AgentsJs defaulthome $agent).Trim()           # first account of a tool uses its existing login
    } else {
        # A folder no other account uses (a renamed account keeps its old folder name) and that isn't on disk yet.
        $base = Join-Path $HOME $(if ($agent -eq 'claude') { ".claude-$name" } else { ".$agent-$name" }); $dir = $base; $n = 1
        while (($accounts | Where-Object { $_.dir -and $_.dir.TrimEnd('\').ToLower() -eq $dir.ToLower() }) -or (Test-Path $dir)) { $n++; $dir = "$base-$n" }
    }
    $acc = New-Account $name $dir '' '' @() $agent
    Save-Accounts (@($accounts) + $acc)
    if ($agent -eq 'claude') { Sync-Shared $acc.dir }
    Write-Host "  Added '$name'." -ForegroundColor Green
    $acc
}

function Rename-Account {
    $accounts = @(Get-Accounts)
    $i = Show-Menu 'Rename which account?' @($accounts | ForEach-Object { Get-Label $_ })
    if ($i -isnot [int] -or $i -lt 0) { return }
    $old = $accounts[$i].name
    $new = Read-NewName "New name for '$old'" $accounts $old
    if (-not $new -or $new -eq $old) { return }
    $accounts[$i].name = $new
    Save-Accounts $accounts
    $snapOld = Join-Path $UsageDir "$old.json"; $snapNew = Join-Path $UsageDir "$new.json"
    if (Test-Path $snapOld) { Move-Item -Force $snapOld $snapNew }
    if ((Test-Path $LastFile) -and (Get-Content -Raw $LastFile).Trim() -eq $old) { Set-Content $LastFile $new }
    Write-Host "  Renamed '$old' to '$new' (login and folder unchanged)." -ForegroundColor Green
}

function Remove-Account {
    $accounts = @(Get-Accounts)
    $i = Show-Menu 'Delete which account?' @($accounts | ForEach-Object { Get-Label $_ })
    if ($i -isnot [int] -or $i -lt 0) { return }
    $acc = $accounts[$i]
    if (-not $acc.dir) { Write-Host "  '$($acc.name)' is the main account (~\.claude) and can't be deleted. You can rename it." -ForegroundColor Yellow; return }
    $ok = Read-Host " Delete '$($acc.name)' and log it out on this PC? Shared history/memory are kept. (y/N)"
    if ($ok -notmatch '^(y|yes)$') { return }
    Save-Accounts @($accounts | Where-Object { $_.name -ne $acc.name })
    $toolHome = if ($acc.agent -ne 'claude') { (node $AgentsJs defaulthome $acc.agent).Trim() } else { '' }
    if ($toolHome -and $acc.dir.TrimEnd('\').ToLower() -eq $toolHome.TrimEnd('\').ToLower()) {
        Write-Host "  Kept $($acc.dir): it is $($acc.agent)'s own folder." -ForegroundColor Yellow
    } else { Remove-AccountDir $acc.dir }
    Remove-Item -Force (Join-Path $UsageDir "$($acc.name).json") -ErrorAction SilentlyContinue
    Write-Host "  Deleted '$($acc.name)'." -ForegroundColor Green
}

function Set-FolderRule {
    $accounts = @(Get-Accounts); $cwd = Get-Cwd
    $i = Show-Menu "Which account should $cwd use?" @($accounts | ForEach-Object { Get-Label $_ })
    if ($i -isnot [int] -or $i -lt 0) { return }
    foreach ($a in $accounts) { $a.folders = @($a.folders | Where-Object { $_ -and $_.TrimEnd('\').ToLower() -ne $cwd.ToLower() }) }
    $accounts[$i].folders = @($accounts[$i].folders) + $cwd
    Save-Accounts $accounts
    Write-Host "  $cwd (and its subfolders) will pick '$($accounts[$i].name)' first." -ForegroundColor Green
}

function Remove-FolderRule {
    $accounts = @(Get-Accounts); $cwd = Get-Cwd
    $removed = @()
    foreach ($a in $accounts) {
        $keep = @(); foreach ($f in @($a.folders)) { if ($f -and (Test-UnderFolder $cwd $f)) { $removed += "$f -> $($a.name)" } elseif ($f) { $keep += $f } }
        $a.folders = $keep
    }
    if (-not $removed) { Write-Host "  No folder rule applies here." -ForegroundColor Yellow; return }
    Save-Accounts $accounts
    $removed | ForEach-Object { Write-Host "  Removed rule: $_" -ForegroundColor Green }
}

function Set-AccountDefaults {
    $accounts = @(Get-Accounts)
    $i = Show-Menu 'Default model / effort for which account?' @($accounts | ForEach-Object { Get-Label $_ })
    if ($i -isnot [int] -or $i -lt 0) { return }
    $acc = $accounts[$i]
    $cur = if ($acc.model) { $acc.model } else { 'none' }
    while ($true) {
        $m = Read-Host " Default model for '$($acc.name)' (opus, sonnet, fable, haiku or a model id; '-' = none; Enter = keep '$cur')"
        if (-not $m -or -not $m.Trim()) { break }
        if ($m.Trim() -eq '-') { $acc.model = ''; break }
        if ($m.Trim() -match '^[A-Za-z0-9._\[\]-]+$') { $acc.model = $m.Trim(); break }
        Write-Host "  Use a model name like opus or claude-opus-5-5 (no spaces)." -ForegroundColor Red
    }
    $levels = 'none', 'low', 'medium', 'high', 'xhigh', 'max'
    $sel = [Math]::Max(0, [Array]::IndexOf($levels, $(if ($acc.effort) { $acc.effort } else { 'none' })))
    $e = Show-Menu "Default effort for '$($acc.name)'" $levels $sel
    if ($e -is [int] -and $e -ge 0) { $acc.effort = if ($e -eq 0) { '' } else { $levels[$e] } }
    Save-Accounts $accounts
    Write-Host ("  '{0}' starts with model={1}, effort={2} (flags you type still win)." -f $acc.name, $(if ($acc.model) { $acc.model } else { 'default' }), $(if ($acc.effort) { $acc.effort } else { 'default' })) -ForegroundColor Green
}

function Remove-SharedMcp {
    $lines = @(node $McpJs --list 2>$null | Where-Object { $_ })
    if (-not $lines -or $lines[0] -like 'No user-level*') { Write-Host "  No shared MCP servers." -ForegroundColor Yellow; return }
    $i = Show-Menu 'Remove which MCP server from ALL accounts?' $lines
    if ($i -isnot [int] -or $i -lt 0) { return }
    $name = ($lines[$i] -split '  \(')[0]
    $ok = Read-Host " Remove MCP server '$name' from every account? (y/N)"
    if ($ok -match '^(y|yes)$') { node $McpJs --remove $name | ForEach-Object { Write-Host "  $_" -ForegroundColor Green } }
}

function Show-Manage {
    $menu = 'Add account', 'Rename account', 'Delete account', 'Use an account for this folder',
            "Remove this folder's rule", 'Default model / effort', 'Remove a shared MCP server', 'Back'
    while ($true) {
        $i = Show-Menu 'Manage accounts' $menu
        if ($i -isnot [int] -or $i -lt 0 -or $i -eq 7) { return }
        switch ($i) {
            0 { $acc = Add-Account; if ($acc) { return $acc } }
            1 { Rename-Account }
            2 { Remove-Account }
            3 { Set-FolderRule }
            4 { Remove-FolderRule }
            5 { Set-AccountDefaults }
            6 { Remove-SharedMcp }
        }
    }
}

# Returns an account object, or $null if cancelled.
#   -UseFolderRule: a folder rule for the current folder beats the last-used account.
function Select-Account([string] $Title, [string] $Preselect, [switch] $UseFolderRule) {
    while ($true) {
        $accounts = @(Get-Accounts)
        $ruleAcc = Get-FolderAccount $accounts
        $pre = if ($UseFolderRule -and $ruleAcc) { $ruleAcc.name } else { $Preselect }
        $labels = @($accounts | ForEach-Object { Get-Label $_ $(if ($ruleAcc -and $_.name -eq $ruleAcc.name) { '  <- this folder' } else { '' }) }) + '+ add account'
        $sel = [Math]::Max(0, [Array]::IndexOf(@($accounts | ForEach-Object { $_.name }), $pre))
        $i = Show-Menu $Title $labels $sel ', M = manage accounts' @('M')
        if ($i -is [string]) { $acc = Show-Manage; if ($acc) { return $acc }; continue }
        if ($i -lt 0) { return $null }
        if ($i -eq $accounts.Count) { $acc = Add-Account; if ($acc) { return $acc }; continue }
        return $accounts[$i]
    }
}

# ---------------------------------------------------------------- launch

# Puts the account's default --model / --effort in front, unless the user already passed them.
function Add-AccountDefaults($Acc, [string[]] $ArgList) {
    $out = @($ArgList | Where-Object { $_ })
    if ($Acc.effort -and -not ($out | Where-Object { $_ -eq '--effort' -or $_ -like '--effort=*' })) { $out = @('--effort', $Acc.effort) + $out }
    if ($Acc.model -and -not ($out | Where-Object { $_ -eq '--model' -or $_ -like '--model=*' })) { $out = @('--model', $Acc.model) + $out }
    $out
}

#   $RunId: the status line writes this run's exact chat ID to ~/.baton/runs/<RunId>.txt
# Starts a non-Claude agent (codex, copilot) through agents.js. $Mode: new | last | pick.
function Start-AgentAs($Acc, [string] $Mode, [string] $Prompt = '', [string[]] $ExtraArgs = @()) {
    Set-Content $LastFile $Acc.name
    $e = { param($v) if ($v) { $v } else { '-' } }               # '-' = empty (PowerShell 5.1 drops empty args)
    $lines = @(node $AgentsJs launch $Acc.agent (& $e $Acc.dir) (& $e $Acc.model) (& $e $Acc.effort) $Mode (& $e $Prompt))
    $cmd = ''; $envs = @{}; $argv = @()
    foreach ($l in $lines) {
        $f = $l -split "`t", 3
        switch ($f[0]) { 'CMD' { $cmd = $f[1] } 'ENV' { $envs[$f[1]] = $f[2] } 'ARG' { $argv += $f[1] } }
    }
    if (-not $cmd) { Write-Host "  Could not start $($Acc.agent)." -ForegroundColor Red; return }
    $argv += @($ExtraArgs | Where-Object { $_ })
    $saved = @{}; foreach ($k in $envs.Keys) { $saved[$k] = [Environment]::GetEnvironmentVariable($k, 'Process') }
    $oldTitle = $Host.UI.RawUI.WindowTitle
    try {
        foreach ($k in $envs.Keys) { Set-Item -Path "env:$k" -Value $envs[$k] }
        $Host.UI.RawUI.WindowTitle = "$($Acc.agent) - $($Acc.name)"
        Write-Host " Starting $($Acc.agent) as '$($Acc.name)'..." -ForegroundColor Green
        & $cmd @argv
    } finally {
        foreach ($k in $envs.Keys) { if ($null -ne $saved[$k]) { Set-Item -Path "env:$k" -Value $saved[$k] } else { Remove-Item "env:$k" -ErrorAction SilentlyContinue } }
        $Host.UI.RawUI.WindowTitle = $oldTitle
    }
}

#   $RunId: the status line writes this run's exact chat ID to ~/.baton/runs/<RunId>.txt
function Start-ClaudeAs($Acc, [string[]] $ArgList, [string] $RunId = '') {
    Sync-Shared $Acc.dir
    node $McpJs 2>$null | ForEach-Object { Write-Host $_ -ForegroundColor DarkGray }   # share MCP servers
    $ArgList = Add-AccountDefaults $Acc $ArgList
    Set-Content $LastFile $Acc.name
    if (-not (Get-LoginEmail $Acc)) {
        Write-Host ""
        Write-Host " '$($Acc.name)' is not logged in yet. In Claude, type /login and choose your subscription." -ForegroundColor Yellow
        Write-Host " Your browser is probably signed in to another Claude account, so:" -ForegroundColor Yellow
        Write-Host "   1. Do NOT use the page that opens automatically (close it)." -ForegroundColor Yellow
        Write-Host "   2. Copy the login link Claude prints, open a Private/Incognito window" -ForegroundColor Yellow
        Write-Host "      (Ctrl+Shift+N in Chrome/Edge), paste it, and sign in to the NEW account." -ForegroundColor Yellow
        Write-Host "   3. If Claude asks for a code, paste it back here." -ForegroundColor Yellow
        Write-Host " Your other accounts stay logged in." -ForegroundColor Yellow
        Write-Host ""
    }
    $oldDir = $env:CLAUDE_CONFIG_DIR; $oldRun = $env:BATON_RUN_ID; $oldTitle = $Host.UI.RawUI.WindowTitle
    try {
        if ($Acc.dir) { $env:CLAUDE_CONFIG_DIR = $Acc.dir } else { Remove-Item Env:CLAUDE_CONFIG_DIR -ErrorAction SilentlyContinue }
        if ($RunId) { $env:BATON_RUN_ID = $RunId }
        $Host.UI.RawUI.WindowTitle = "Claude - $($Acc.name)"
        Write-Host " Starting Claude as '$($Acc.name)'..." -ForegroundColor Green
        claude @ArgList
    } finally {
        if ($oldDir) { $env:CLAUDE_CONFIG_DIR = $oldDir } else { Remove-Item Env:CLAUDE_CONFIG_DIR -ErrorAction SilentlyContinue }
        if ($oldRun) { $env:BATON_RUN_ID = $oldRun } else { Remove-Item Env:BATON_RUN_ID -ErrorAction SilentlyContinue }
        $Host.UI.RawUI.WindowTitle = $oldTitle
    }
}

# ---------------------------------------------------------------- chats

$SessionsJs  = Join-Path $Root 'sessions.js'
$SessionArgs = '-c', '--continue', '-r', '--resume', '--session-id', '--fork-session', '--from-pr', '--teleport'

function Get-NowMs { [DateTimeOffset]::UtcNow.ToUnixTimeMilliseconds() }

# Recent chats in the current folder: objects with id, mtime (ms), title.
function Get-RecentChats([int] $Limit = 6, [long] $Since = 0) {
    $json = node $SessionsJs (Get-Location).ProviderPath $Limit $Since 2>$null
    $list = @()
    if ($json) { foreach ($c in ($json | ConvertFrom-Json)) { $list += $c } }   # foreach also unrolls 5.1's single array object
    $list
}

function Format-Ago([long] $Ms) {
    $m = [int][Math]::Round(((Get-NowMs) - $Ms) / 60000)
    if ($m -lt 1) { 'just now' } elseif ($m -lt 60) { "${m}m ago" } elseif ($m -lt 1440) { "$([int][Math]::Floor($m / 60))h ago" } else { "$([int][Math]::Floor($m / 1440))d ago" }
}

function Get-Short([string] $Text, [int] $Max = 48) { if ($Text.Length -le $Max) { $Text } else { $Text.Substring(0, $Max - 1) + [char]0x2026 } }

# Removes chat-choosing flags (-c, --resume <id>, ...) so the others (e.g. --model) survive a switch.
function Remove-SessionArgs([string[]] $List) {
    $out = @(); $skipValue = $false
    foreach ($a in $List) {
        if ($skipValue) { $skipValue = $false; if (-not $a.StartsWith('-')) { continue } }
        if ($SessionArgs -contains $a) { $skipValue = $a -in '-r', '--resume', '--session-id', '--from-pr', '--teleport'; continue }
        $out += $a
    }
    $out
}

# Flags that take a value, so a word after them is that value and not a prompt.
$ValueFlags = '--model', '--effort', '--permission-mode', '--agent', '--add-dir', '--allowedTools', '--allowed-tools',
              '--disallowedTools', '--disallowed-tools', '--tools', '--system-prompt', '--append-system-prompt', '--settings',
              '--setting-sources', '--mcp-config', '-n', '--name', '--fallback-model', '--output-format', '--input-format',
              '--plugin-dir', '--plugin-url', '--max-turns', '--betas', '--json-schema', '--max-budget-usd', '-w', '--worktree', '--debug'

# Removes a typed prompt (the last word that isn't a flag or a flag's value), so a switch doesn't send it again.
function Remove-Prompt([string[]] $List) {
    $l = @($List | Where-Object { $_ })
    if (-not $l.Count -or $l[-1].StartsWith('-')) { return $l }
    if ($l.Count -ge 2 -and ($ValueFlags -contains $l[-2])) { return $l }
    if ($l.Count -eq 1) { return @() }
    $l[0..($l.Count - 2)]
}

# Chat menu. Returns @{ args; id; mode } or $null if cancelled.
#   $ContinueId: the chat just used; offered first ("continue this chat") after a switch.
#   -Guess: that chat was worked out from file times (no status line report), so say so.
function Select-Chat([string] $ContinueId = '', [switch] $Guess, [string] $HandoffFrom = '') {
    $chats = @(Get-RecentChats 7)
    $items = @(); $acts = @()
    if ($HandoffFrom) { $items += "Continue with handoff from $HandoffFrom (new chat)"; $acts += , @('handoff', '') }
    $cur = $chats | Where-Object { $_.id -eq $ContinueId } | Select-Object -First 1
    if ($cur) { $items += "Continue this chat$(if ($Guess) { ' (best guess)' }):  $(Get-Short $cur.title 60)"; $acts += , @('resume', $cur.id) }
    $items += 'New chat'; $acts += , @('new', '')
    foreach ($c in $chats) {
        if ($c.id -eq $ContinueId) { continue }
        $active = if (((Get-NowMs) - $c.mtime) -lt 120000) { '  (active now?)' } else { '' }
        $items += ('{0,-50} {1}{2}' -f (Get-Short $c.title), (Format-Ago $c.mtime), $active)
        $acts += , @('resume', $c.id)
    }
    $items += "Older chats... (Claude's full list)"; $acts += , @('picker', '')
    $i = Show-Menu "Chat  ($((Get-Location).ProviderPath))" $items 0
    if ($i -isnot [int] -or $i -lt 0) { return $null }
    $act = $acts[$i]
    switch ($act[0]) {
        'new'    { $id = [guid]::NewGuid().ToString(); @{ args = @('--session-id', $id); id = $id; mode = 'new' } }
        'resume' { @{ args = @('--resume', $act[1]); id = $act[1]; mode = 'resume' } }
        'handoff' { $id = [guid]::NewGuid().ToString(); @{ args = @('--session-id', $id); id = $id; mode = 'handoff' } }
        default  { @{ args = @('--resume'); id = ''; mode = 'picker' } }
    }
}

# Chat menu for a non-Claude agent. Returns @{ mode = new | last | pick | handoff } or $null.
function Select-AgentChat($Acc, [string] $HandoffFrom = '') {
    $items = @(); $modes = @()
    if ($HandoffFrom) { $items += "Continue with handoff from $HandoffFrom"; $modes += 'handoff' }
    $items += 'New chat', "Continue last $($Acc.agent) chat", "Pick from $($Acc.agent)'s list"; $modes += 'new', 'last', 'pick'
    $i = Show-Menu "$($Acc.agent) chat  ($((Get-Location).ProviderPath))" $items 0
    if ($i -isnot [int] -or $i -lt 0) { return $null }
    @{ mode = $modes[$i] }
}

# ---------------------------------------------------------------- main

if ($env:BATON_NO_MAIN) { return }                                        # lets tests load the functions only
New-Item -ItemType Directory -Force $Root | Out-Null
$last = if (Test-Path $LastFile) { (Get-Content -Raw $LastFile).Trim() } else { '' }
$acc = Select-Account 'Claude account' $last -UseFolderRule
if (-not $acc) { return }

$userArgs = @($ClaudeArgs | Where-Object { $_ })
$baseArgs = @(Remove-SessionArgs $userArgs)
$switchArgs = @(Remove-Prompt $baseArgs)                                # a typed prompt is sent on the first launch only
if ($acc.agent -ne 'claude') {
    $chat = Select-AgentChat $acc
    if (-not $chat) { return }
} elseif ($userArgs | Where-Object { $SessionArgs -contains $_ }) {
    $chat = @{ args = $userArgs; id = ''; mode = 'user' }                # e.g. baton -c / baton --resume: no chat menu
    $launchArgs = $userArgs
} else {
    $chat = Select-Chat
    if (-not $chat) { return }
    $launchArgs = @($baseArgs) + $chat.args
}
$RunsDir = Join-Path $Root 'runs'
$handoffPrompt = ''; $first = $true

while ($true) {
    $usedId = ''; $guess = $false
    if ($acc.agent -eq 'claude') {
        $startedMs = Get-NowMs
        $runId = [guid]::NewGuid().ToString('N')
        $runArgs = if ($chat.mode -eq 'handoff') { @($launchArgs) + $handoffPrompt } else { $launchArgs }
        Start-ClaudeAs $acc $runArgs $runId
        # Which chat was just used? 1) exact ID reported by the status line (also right after /resume inside Claude),
        # 2) the ID baton chose, 3) a guess: the chat in this folder that changed during the run.
        $runFile = Join-Path $RunsDir "$runId.txt"
        if (Test-Path $runFile) { $usedId = (Get-Content -Raw $runFile).Trim(); Remove-Item -Force $runFile -ErrorAction SilentlyContinue }
        if (-not $usedId) { $usedId = $chat.id }
        if (-not $usedId) {
            $changed = @(Get-RecentChats 1 ($startedMs - 2000))
            if ($changed.Count) { $usedId = $changed[0].id; $guess = $true }
        }
    } else {
        $mode = if ($chat.mode -eq 'handoff') { 'new' } else { $chat.mode }
        $prompt = if ($chat.mode -eq 'handoff') { $handoffPrompt } else { '' }
        # Flags typed after 'baton' are Claude flags (-c, --resume, --model opus ...): never pass them to another tool.
        if ($first -and $userArgs.Count) { Write-Host "  Note: '$($userArgs -join ' ')' are Claude flags, not passed to $($acc.agent)." -ForegroundColor DarkYellow }
        Start-AgentAs $acc $mode $prompt
    }
    $first = $false
    Write-Host ""
    Write-Host " [S] pass the baton (switch account or agent)   [Enter] quit" -ForegroundColor Cyan
    if ([Console]::ReadKey($true).Key -ne 'S') { break }
    $prev = $acc
    $other = @(Get-Accounts) | Where-Object { $_.name -ne $acc.name } | Select-Object -First 1
    $next = Select-Account 'Pass the baton to' $(if ($other) { $other.name } else { '' })
    if (-not $next) { break }
    $acc = $next
    if ($prev.agent -eq 'claude' -and $acc.agent -eq 'claude') {
        $chat = Select-Chat $usedId -Guess:$guess                        # same chat continues by its ID
        if (-not $chat) { break }
        $launchArgs = @($switchArgs) + $chat.args
    } else {
        # Different tool (or a tool without shared history): hand over with a notes file.
        $from = "$($prev.agent) ($($prev.name))"
        $handoffPrompt = (node $AgentsJs handoff (Get-Location).ProviderPath $prev.agent $prev.name $(if ($usedId) { $usedId } else { '-' }) $(if ($prev.dir) { $prev.dir } else { '-' })) -join ' '
        if ($acc.agent -eq 'claude') {
            $chat = Select-Chat '' -HandoffFrom $from
            if (-not $chat) { break }
            $launchArgs = @($chat.args)
        } else {
            $chat = Select-AgentChat $acc $from
            if (-not $chat) { break }
        }
    }
}
