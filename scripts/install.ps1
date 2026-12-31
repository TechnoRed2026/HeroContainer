# Builds HeroContainer from this folder and installs it for your Windows user.
# Needs Go. Run it through scripts\install.bat.
$ErrorActionPreference = 'Stop'
$root = Split-Path $PSScriptRoot
$arch = if ($env:PROCESSOR_ARCHITECTURE -eq 'ARM64' -or $env:PROCESSOR_ARCHITEW6432 -eq 'ARM64') { 'arm64' } else { 'amd64' }

Write-Host '  [*] building (the first build downloads modules, this can take a minute)...'
& (Join-Path $PSScriptRoot 'build.ps1') -Arch $arch

Write-Host '  [*] installing'
$setup = Start-Process -FilePath (Join-Path $root 'dist\HeroContainer-Setup.exe') -ArgumentList '/S' -PassThru
$null = $setup.Handle   # without this Windows PowerShell loses the exit code
$setup.WaitForExit()
if ($setup.ExitCode -ne 0) { throw "The installer ended with code $($setup.ExitCode)." }

Start-Process (Join-Path $env:LOCALAPPDATA 'Programs\HeroContainer\HeroContainerApp.exe')
Write-Host '  [ok] installed. HeroContainer is in the Start menu.' -ForegroundColor Green
