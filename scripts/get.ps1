# HeroContainer: gets the newest installer and opens it.
#
#   git clone or one line (see the README), then:  scripts\get.ps1 [-Silent] [-FromSource]
#
# -Silent installs without asking and opens HeroContainer. -FromSource updates and
# builds this clone with Go instead of using the ready-made installer.
# Nothing is kept: the installer goes to a temporary folder that is deleted again.
param([switch]$Silent, [switch]$FromSource)

function Get-HeroContainer([bool]$Silent, [bool]$FromSource, [string]$Root) {
  $ErrorActionPreference = 'Stop'
  $ProgressPreference = 'SilentlyContinue'   # Windows PowerShell downloads very slowly with it on
  [Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12
  $repo = 'https://github.com/TechnoRed2026/HeroContainer.git'
  $raw  = 'https://raw.githubusercontent.com/TechnoRed2026/HeroContainer/dist'
  if ($env:HEROCONTAINER_REPO) { $repo = $env:HEROCONTAINER_REPO; $raw = '' }   # for tests
  $temp = Join-Path ([IO.Path]::GetTempPath()) ('HeroContainer-' + [guid]::NewGuid().ToString('N'))
  function Step($text) { Write-Host '  > ' -ForegroundColor Cyan -NoNewline; Write-Host $text }

  Write-Host "`n  HeroContainer" -ForegroundColor Magenta
  Write-Host "  Minecraft and its mods, inside a sandbox`n" -ForegroundColor DarkGray
  try {
    New-Item -ItemType Directory -Path $temp | Out-Null
    $setup = Join-Path $temp 'HeroContainer-Setup.exe'
    $arch = if ($env:PROCESSOR_ARCHITECTURE -eq 'ARM64' -or $env:PROCESSOR_ARCHITEW6432 -eq 'ARM64') { 'arm64' } else { 'amd64' }

    if ($FromSource) {
      if (-not (Get-Command go -ErrorAction SilentlyContinue)) { throw 'Go is needed to build from source: https://go.dev/dl/' }
      if ((Test-Path (Join-Path $Root '.git')) -and (Get-Command git -ErrorAction SilentlyContinue)) {
        $branch = git -C $Root rev-parse --abbrev-ref HEAD
        Step "Getting the newest code ($branch)"
        git -C $Root pull --quiet --ff-only origin $branch
        if ($LASTEXITCODE -ne 0) { Write-Host '    That did not work, so the code you have now is built.' -ForegroundColor Yellow }
      }
      $code = Get-Content -Raw (Join-Path $Root 'internal/version/version.go')
      if ($code -match 'Number = "([^"]+)"') { Step "Version $($Matches[1])" }
      Step 'Building from source, which takes a minute the first time'
      & (Join-Path $Root 'scripts/build.ps1') -Arch $arch
      Copy-Item (Join-Path $Root 'dist/HeroContainer-Setup.exe') $setup
    } else {
      Step 'Looking for the newest version'
      $info = $null
      if ($raw) {
        try { $info = Invoke-RestMethod -UseBasicParsing "$raw/update.json" } catch { $info = $null }
      }
      if ($info) {
        Step "Downloading version $($info.version)"
        Invoke-WebRequest -UseBasicParsing "$raw/HeroContainer-Setup.exe" -OutFile $setup
      } else {
        # The repository is private: git knows how to sign in.
        if (-not (Get-Command git -ErrorAction SilentlyContinue)) {
          if (-not (Get-Command winget -ErrorAction SilentlyContinue)) { throw 'Git is needed: https://git-scm.com/download/win' }
          Step 'Installing Git'
          winget install -e --id Git.Git --source winget | Out-Host
          $env:Path += ';' + [Environment]::GetEnvironmentVariable('Path', 'Machine') + ';' + [Environment]::GetEnvironmentVariable('Path', 'User')
          if (-not (Get-Command git -ErrorAction SilentlyContinue)) { throw 'Git was not installed. Install it from https://git-scm.com/download/win and try again.' }
        }
        Step 'Downloading. GitHub may ask you to sign in'
        $clone = Join-Path $temp 'dist'
        git clone --quiet --depth 1 --branch dist $repo $clone
        if ($LASTEXITCODE -ne 0) { throw 'The download failed. Sign in to GitHub with the account that owns the repository, and check your connection.' }
        $info = Get-Content -Raw (Join-Path $clone 'update.json') | ConvertFrom-Json
        Move-Item (Join-Path $clone 'HeroContainer-Setup.exe') $setup
      }
      if ($info.arch -ne $arch) { throw "There is no ready-made installer for this kind of PC ($arch). In a clone, run: scripts\get.ps1 -FromSource" }
      if ((Get-FileHash -Algorithm SHA256 $setup).Hash -ne $info.sha256) { throw 'The downloaded installer is damaged. Try again.' }
    }

    if ($Silent) {
      Step 'Installing'
      $run = Start-Process -FilePath $setup -ArgumentList '/S', '/open' -Wait -PassThru
    } else {
      Step 'Continue in the setup window'
      $run = Start-Process -FilePath $setup -Wait -PassThru
    }
    if ($run.ExitCode -eq 2) { throw 'Setup was closed. Nothing was changed.' }
    if ($run.ExitCode -ne 0) { throw "The installer ended with code $($run.ExitCode)." }
    Write-Host "`n  Done. HeroContainer updates itself from now on.`n" -ForegroundColor Green
    $global:LASTEXITCODE = 0
  } catch {
    Write-Host "`n  Not installed: $($_.Exception.Message)`n" -ForegroundColor Red
    $global:LASTEXITCODE = 1
  } finally {
    Remove-Item -Recurse -Force $temp -ErrorAction SilentlyContinue
  }
}
$root = if ($PSScriptRoot) { Split-Path $PSScriptRoot } else { '' }
Get-HeroContainer $Silent.IsPresent $FromSource.IsPresent $root
if ($PSScriptRoot) { exit $global:LASTEXITCODE }
