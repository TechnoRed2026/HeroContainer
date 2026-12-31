# HeroContainer one-line installer / updater (Windows PowerShell)
#
#   install:  irm https://raw.githubusercontent.com/TechnoRed2026/HeroContainer/main/scripts/get.ps1 | iex
#   update:   run the same line again
#
# Keeps a clone of the source in %LOCALAPPDATA%\HeroContainer\src and builds from it.
# Git and Go are installed with winget when they are missing.
# Environment: HEROCONTAINER_REPO (git url), HEROCONTAINER_SRC (source folder).
function Install-HeroContainer {
  $ErrorActionPreference = 'Stop'
  $repo = if ($env:HEROCONTAINER_REPO) { $env:HEROCONTAINER_REPO } else { 'https://github.com/TechnoRed2026/HeroContainer.git' }
  $src  = if ($env:HEROCONTAINER_SRC)  { $env:HEROCONTAINER_SRC }  else { Join-Path $env:LOCALAPPDATA 'HeroContainer\src' }

  Write-Host "`n  HeroContainer" -ForegroundColor Magenta
  foreach ($need in @{ Tool = 'git'; Id = 'Git.Git' }, @{ Tool = 'go'; Id = 'GoLang.Go' }) {
    if (Get-Command $need.Tool -ErrorAction SilentlyContinue) { continue }
    if (Get-Command winget -ErrorAction SilentlyContinue) {
      Write-Host "  [*] installing $($need.Tool) with winget"
      winget install -e --id $need.Id
      # a new install is not on this window's PATH yet
      $env:Path += ';' + [Environment]::GetEnvironmentVariable('Path', 'Machine') + ';' + [Environment]::GetEnvironmentVariable('Path', 'User')
    }
    if (-not (Get-Command $need.Tool -ErrorAction SilentlyContinue)) {
      Write-Host "  [x] $($need.Tool) not found - install it and run this again" -ForegroundColor Red
      return
    }
  }
  $env:HEROCONTAINER_NOPAUSE = '1'   # the scripts only wait for a key when double-clicked
  if (Test-Path (Join-Path $src 'scripts\update.bat')) {
    Write-Host "  [*] found $src - updating"
    & cmd.exe /c "`"$(Join-Path $src 'scripts\update.bat')`""
  } else {
    Write-Host "  [*] cloning $repo"
    New-Item -ItemType Directory -Force -Path (Split-Path $src) | Out-Null
    git clone --depth 1 $repo $src
    if ($LASTEXITCODE -ne 0) { Write-Host '  [x] git clone failed' -ForegroundColor Red; return }
    & cmd.exe /c "`"$(Join-Path $src 'scripts\install.bat')`""
  }
}
Install-HeroContainer
