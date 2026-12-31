# Builds dist\HeroContainer-Setup.exe (and the programs inside it). Needs Go.
# Usage: powershell -ExecutionPolicy Bypass -File scripts\build.ps1 [-Arch arm64]
param([ValidateSet('amd64', 'arm64')][string]$Arch = 'amd64')
$ErrorActionPreference = 'Stop'
Set-Location (Join-Path $PSScriptRoot '..')
$env:GOOS = 'windows'; $env:GOARCH = $Arch; $env:CGO_ENABLED = '0'
$payload = 'cmd\setup\payload'
New-Item -ItemType Directory -Force dist | Out-Null
Remove-Item "$payload\*.exe", "$payload\*.md", "$payload\inter-LICENSE.txt" -ErrorAction SilentlyContinue

function Build($out, $flags, $package) {
    go build -trimpath "-ldflags=-s -w $flags" -o $out $package
    if ($LASTEXITCODE -ne 0) { throw "go build failed for $out" }
}
Build "$payload\herocontainer.exe" '' '.'
Build "$payload\herocontainerw.exe" '-H=windowsgui' '.'
Build "$payload\HeroContainerApp.exe" '-H=windowsgui' './cmd/herocontainer-app'
Copy-Item README.md, internal\gui\ui\inter-LICENSE.txt $payload
Build 'dist\HeroContainer-Setup.exe' '-H=windowsgui' './cmd/setup'
Write-Host "Built dist\HeroContainer-Setup.exe ($Arch)"
