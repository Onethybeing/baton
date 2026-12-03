# Installs baton for the current Windows user: downloads the release binary to ~\.baton\bin,
# checks its SHA-256, then runs `baton install` (profile line, status line, slash commands).
# Safe to run again (also updates baton). Needs Claude Code; PowerShell 5.1 or 7.
$ErrorActionPreference = 'Stop'
$repo = 'Onethybeing/baton'
$arch = if ($env:PROCESSOR_ARCHITECTURE -eq 'ARM64' -or $env:PROCESSOR_ARCHITEW6432 -eq 'ARM64') { 'arm64' } else { 'amd64' }
$asset = "baton_windows_$arch.zip"
if (-not (Get-Command claude -ErrorAction SilentlyContinue)) { Write-Host "Note: Claude Code (claude) is not on PATH yet; install it too." -ForegroundColor Yellow }

$userHome = if ($env:BATON_USER_HOME) { $env:BATON_USER_HOME } else { $HOME }   # BATON_USER_HOME: test / sandbox home
$bin = Join-Path $userHome '.baton\bin'; New-Item -ItemType Directory -Force $bin | Out-Null
$tmp = Join-Path ([IO.Path]::GetTempPath()) ("baton-" + [guid]::NewGuid()); New-Item -ItemType Directory $tmp | Out-Null
try {
    $base = if ($env:BATON_RELEASE_URL) { $env:BATON_RELEASE_URL } else { "https://github.com/$repo/releases/latest/download" }   # override: tests
    try {
        Invoke-WebRequest "$base/$asset" -OutFile (Join-Path $tmp $asset) -UseBasicParsing
        Invoke-WebRequest "$base/checksums.txt" -OutFile (Join-Path $tmp 'checksums.txt') -UseBasicParsing
    } catch {
        # private repository: download through the GitHub CLI's login
        if (-not (Get-Command gh -ErrorAction SilentlyContinue)) { throw "Download failed. While the repository is private, install the GitHub CLI and run: gh auth login" }
        gh release download --repo $repo --pattern $asset --pattern checksums.txt --dir $tmp --clobber
        if ($LASTEXITCODE -ne 0) { throw "gh release download failed." }
    }
    $line = Get-Content (Join-Path $tmp 'checksums.txt') | Where-Object { $_ -match "\s$([regex]::Escape($asset))$" } | Select-Object -First 1
    $want = if ($line) { ($line -split '\s+')[0].ToLower() } else { '' }
    $got = (Get-FileHash (Join-Path $tmp $asset) -Algorithm SHA256).Hash.ToLower()
    if (-not $want -or $want -ne $got) { throw "Checksum mismatch for $asset; not installing." }
    Expand-Archive (Join-Path $tmp $asset) -DestinationPath (Join-Path $tmp 'x') -Force
    Copy-Item (Join-Path $tmp 'x\baton.exe') (Join-Path $bin 'baton.exe') -Force
} finally {
    Remove-Item -Recurse -Force $tmp -ErrorAction SilentlyContinue
}
& (Join-Path $bin 'baton.exe') install
