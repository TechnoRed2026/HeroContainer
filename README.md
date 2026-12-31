# HeroContainer

A Minecraft Java launcher for Windows that runs the game and its mods inside an AppContainer sandbox.

## Install

Needs [Git](https://git-scm.com/download/win) and [Go](https://go.dev/dl/) 1.26 or newer. Paste into PowerShell:

```powershell
irm https://raw.githubusercontent.com/TechnoRed2026/HeroContainer/main/scripts/get.ps1 | iex
```

It builds HeroContainer on your PC and installs it for your Windows user, without admin rights.

## Update

Run the same line again.

## Uninstall

Windows Settings > Apps > Installed apps > HeroContainer. If you set the Wrapper hook in Modrinth App, clear it there.

## Limits

A sandbox limits damage, it does not make an unknown mod safe. Mods can read your Minecraft
session token, use the internet, record the microphone and capture the screen. Only install mods you trust.
