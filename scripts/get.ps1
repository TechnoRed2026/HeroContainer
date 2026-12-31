# HeroContainer one-line installer / updater (Windows PowerShell)
#
#   irm https://raw.githubusercontent.com/TechnoRed2026/HeroContainer/main/scripts/get.ps1 | iex
#
# Run the same line again to update. Keeps a clone of the source in
# %LOCALAPPDATA%\HeroContainer\src and builds from it, so it needs git and Go.
# Environment: HEROCONTAINER_REPO (git url), HEROCONTAINER_SRC (source folder).
function Install-HeroContainer {
  $ErrorActionPreference = 'Stop'
  $repo = if ($env:HEROCONTAINER_REPO) { $env:HEROCONTAINER_REPO } else { 'https://github.com/TechnoRed2026/HeroContainer.git' }
  $src  = if ($env:HEROCONTAINER_SRC)  { $env:HEROCONTAINER_SRC }  else { Join-Path $env:LOCALAPPDATA 'HeroContainer\src' }

  Write-Host "`n  HeroContainer" -ForegroundColor Magenta
  foreach ($t in 'git', 'go') {
    if (-not (Get-Command $t -ErrorAction SilentlyContinue)) {
      Write-Host "  [x] $t not found - install it and run this again (Git: https://git-scm.com, Go: https://go.dev/dl/)" -ForegroundColor Red
      return
    }
  }
  if (Test-Path (Join-Path $src '.git')) {
    Write-Host "  [*] found $src - updating"
    $script = 'scripts\update.bat'
  } else {
    Write-Host "  [*] cloning $repo"
    New-Item -ItemType Directory -Force -Path (Split-Path $src) | Out-Null
    git clone --depth 1 $repo $src
    if ($LASTEXITCODE -ne 0) { Write-Host '  [x] git clone failed' -ForegroundColor Red; return }
    $script = 'scripts\install.bat'
  }
  $env:HEROCONTAINER_NOPAUSE = '1'   # the scripts only wait for a key when double-clicked
  try { & cmd.exe /c "`"$(Join-Path $src $script)`"" }
  finally { Remove-Item Env:HEROCONTAINER_NOPAUSE }
}
Install-HeroContainer
