<img src="assets/icon.png" width="96" alt="">

# HeroContainer 0.6.0

Runs Minecraft Java, with its mods, inside a Windows AppContainer. Modrinth App still signs
you in and prepares the game. HeroContainer takes over at Modrinth's **Wrapper** hook, so
Java is inside the sandbox from its first instruction.

**Status:** on Windows 10 the sandbox passed its self-test (0.3.0: 35 passed, 0 failed) and a
real game started through it (0.5.0). The **window and the installer, new in 0.6.0, have not
been run on a real Windows PC yet**: the install and uninstall steps were tried under Wine,
and the window's pages in a browser with made-up data.

![The window](docs/screenshots/home.png)

## Install

Paste this one line into **PowerShell** on Windows:

```powershell
& { $ErrorActionPreference='Stop'; if (!(Get-Command git -EA 0)) { winget install -e --id Git.Git }; if (!(Get-Command go -EA 0)) { winget install -e --id GoLang.Go }; $env:Path += ';' + [Environment]::GetEnvironmentVariable('Path','Machine') + ';' + [Environment]::GetEnvironmentVariable('Path','User'); $h = "$env:TEMP\HeroContainer-$(Get-Random)"; git clone --depth 1 https://github.com/TechnoRed2026/HeroContainer.git $h; if ($LASTEXITCODE) { throw 'Download failed' }; powershell -NoProfile -ExecutionPolicy Bypass -File "$h\scripts\build.ps1"; if ($LASTEXITCODE) { throw 'Build failed' }; if ((Start-Process "$h\dist\HeroContainer-Setup.exe" /S -Wait -PassThru).ExitCode) { throw 'Install failed' }; Remove-Item $h -Recurse -Force; Start-Process "$env:LOCALAPPDATA\Programs\HeroContainer\HeroContainerApp.exe" }
```

It installs Git and Go with `winget` if they are missing (Windows may ask you to approve),
downloads the source, builds it, installs HeroContainer for your user and opens it. Run the
same line again to update. While this repository is private, Git asks you to sign in to GitHub
the first time.

HeroContainer goes to `%LOCALAPPDATA%\Programs\HeroContainer`, with a Start menu entry and an
entry under Windows' "Installed apps". HeroContainer itself needs no admin rights. Windows 10
or 11, NTFS drives. Open the **Self-test** page once to check that the sandbox works on your PC.

The window uses the Microsoft Edge WebView2 Runtime, which Windows 10 and 11 normally have.
Without it, games are still protected.

## One step in Modrinth

HeroContainer does not change Modrinth's settings or read its database, so you do this once:

1. Copy the line the installer or the window shows, for example:

       "C:/Users/you/AppData/Local/Programs/HeroContainer/herocontainerw.exe" wrap

2. In Modrinth App: **Settings > Instance defaults > Wrapper hook**. Paste it. It now covers
   every instance.
3. Press **Play**. The window shows the launch as "Confirmed inside the sandbox".

An instance with its **own custom launch hooks** ignores the global one: put the line in that
instance too, or turn its custom hooks off. That includes a line left from an older install,
for example `C:/HeroContainer/herocontainerw.exe`: remove or replace it. Leave Modrinth's own
sandbox off, because it refuses wrappers.

**If the Wrapper hook is empty, the game starts with no sandbox.** While the window is open it
warns you when a game starts like that.

## The window

| Page | What it does |
| --- | --- |
| Home | the Wrapper line and recent launches |
| an instance | versions, its permissions, the rules of its sandbox (dry run), stop, open folder |
| Running | sandboxed games now and earlier, and cleanup after a killed one |
| Self-test | tries to break out of the sandbox and shows each result |
| Settings | default permissions and where Modrinth keeps its instances |
| Diagnostics | a report to copy when something fails |

The window is only a view. `herocontainerw.exe`, which Modrinth runs, has none of its code,
and games are protected whether the window is open or not.

![An instance](docs/screenshots/instance.png)

## Commands

The same features in a terminal, in `%LOCALAPPDATA%\Programs\HeroContainer`:

```
herocontainer.exe                                  menu
herocontainer.exe list                             your Modrinth instances
herocontainer.exe setup                            the Wrapper line and the steps
herocontainer.exe run --instance "Vanilla"         wait for that game and watch it
herocontainer.exe run --instance "Vanilla" --dry-run
herocontainer.exe status                           running and ended games
herocontainer.exe stop [--instance "Vanilla"]      end a sandboxed game
herocontainer.exe cleanup                          remove what a killed run left behind
herocontainer.exe cleanup --all                    also remove all sandbox identities
herocontainer.exe selftest [--dry-run]             check the sandbox on this PC
herocontainer.exe version
```

Names must match exactly (letter case aside). Put names with spaces in quotes.

`--dry-run` starts and changes nothing. After an instance has been launched once, it shows
the rules of that launch. Before that it needs `--java <javaw.exe>` and says it is an
estimate. You can also put `--dry-run` after `wrap` in Modrinth's hook; the rules then appear
in Modrinth's log and the game is not started.

In the list, "unknown" means HeroContainer could not tell. Versions marked "unverified" come
from the game's last log; after one sandboxed launch they come from the launch itself.

## What the game can use

| Folder | Access |
| --- | --- |
| the instance folder (saves, config, mods, screenshots, logs) | read and write |
| a private home: AppData, Temp, a copy of the native libraries | read and write |
| `meta\assets\skins` | read and write |
| the Java runtime, `meta\libraries`, `meta\launcher-files`, this version's folder, `meta\assets`, its log settings | read only |

Nothing else of yours. Modrinth's `app.db`, where your login is stored, is never shared.
While the game runs, each folder has a temporary drive letter (Z:, Y:, ...), and the game
sees its instance folder as a drive. The letters also show up in crash reports.

Saves and settings are your real instance files, so they stay after you quit. Nothing is
copied out of the sandbox, and nothing is deleted from your instance.

**Shared settings.** If Modrinth links shared files (options, server list) into an instance,
HeroContainer replaces each link with a private copy before the first launch. Changes you
make in that instance then may not reach your other instances. Shared *folders* and any other
link or hard link stop the launch with a message naming the file.

## Settings

Change permissions in the window or the menu, or in
`%LOCALAPPDATA%\HeroContainer\settings.toml`:

```toml
# profiles = 'D:\Modrinth\profiles'   # only if you moved Modrinth's folder

[defaults]
internet  = true    # multiplayer, skins, online services
lan       = false   # games and devices on your home network
clipboard = false   # copy and paste in game
mouse     = true    # mouse look

[instance."Fabric 1.21.4"]
lan = true
# java = 'C:\...\bin\javaw.exe'
# read_only = ['D:\Music']
# read_write = ['D:\Recordings']
```

A misspelled setting stops the launch. Extra folders are refused if they would open up
Modrinth's folder, browser profiles, Discord data, SSH keys or cloud credentials.

**Microphone and screen capture have no switch: Windows AppContainer cannot block them.**
Unplug or mute the microphone if that matters. The camera was not tested.

## What may not work

| Feature | Why |
| --- | --- |
| mods that sign in through your web browser (account switchers) | the sandbox blocks connections from other programs on this PC |
| Discord Rich Presence | the sandbox cannot reach Discord |
| copy and paste | off until you set `clipboard = true` |
| "Open to LAN" and LAN servers | off until you set `lan = true` |
| mods that expect a normal folder path | the instance folder appears as a drive |

HeroContainer never loosens a rule by itself to make something work.

## What this does NOT protect against

- **Your Minecraft session.** Mods run in the same Java program as the game, so they can read
  your session token and username, and send them over the internet. A stolen token lets
  someone act as you on servers until it expires. Only install mods you trust.
- Passwords or tokens you type in game, or that a mod saves in the instance folder.
- Microphone recording and pictures of your screen.
- Damage inside the instance folder: a mod can destroy that instance's worlds, or leave
  changed mods behind. **Starting the same instance later without the Wrapper runs them
  unprotected.** Back up worlds you care about.
- Uploading anything the game can read, or using your CPU and GPU.
- Flaws in Windows, the GPU driver, Java or Modrinth itself.
- Anything every AppContainer may read, such as most of `C:\Windows` and Program Files.
- Mouse capture is allowed, so a mod can move and hold the pointer.

A sandbox limits damage. It does not make an unknown mod safe.

## If something fails

The game is never started outside the sandbox. A message box says why, the same text is in
Modrinth's log. The Diagnostics page shows your setup and the last launches.

| Message or symptom | What to do |
| --- | --- |
| "herocontainerw.exe is missing" | run the installer again |
| "Java from your settings is missing" | fix or remove `java` in the settings |
| "... a link that leads elsewhere", "... hard link" | replace the named item with a normal file or folder |
| "refusing ... protected place" | remove that extra folder |
| "Modrinth's working folder ...", "unexpected ... from Modrinth" | Modrinth may have changed; report the message |
| access denied while adding permissions | the folder belongs to another user or an admin; use Modrinth's own Java |
| game crashes before the window opens | check the log in Modrinth; run `selftest` |
| the command to start Java is too long | fewer mods or shorter Java arguments |

## First run

Use a **new instance with no mods** and a world you do not care about, then check: main menu,
a new world, keyboard, mouse look, sound, fullscreen (F11), F2 screenshot and a server. Quit
from the game menu; the Running page should say "closed normally" and the extra drive letters
should be gone from Explorer.

To check the isolation itself, use the self-test: it tries to read and write forbidden files,
also through links.

## Uninstall

Windows Settings > Apps > Installed apps > HeroContainer > Uninstall. It removes the sandbox
identities and permissions, the programs, shortcuts and its entry. Your instances and worlds
are not touched. Settings and private game homes stay unless you switch on "Also delete".

Then **clear the Wrapper hook in Modrinth**, or games will not start.

Permissions are added only to the folders above, only for this sandbox's own identity, and
removed when the game ends. If HeroContainer is killed, a small watcher removes them; after a
power cut, use Cleanup. Existing permissions and file owners are not changed.

## Without Modrinth

`init <folder>` writes a config file (Java path, instance folder, launch arguments, extra
folders); `run <config> [--dry-run]` runs it in the sandbox. You supply all Java arguments
yourself, and HeroContainer does not sign you in.

## Build and test from source

Go 1.26 or newer:

    powershell -ExecutionPolicy Bypass -File scripts\build.ps1    # or scripts/build.sh
    go test ./...

The build writes `dist\HeroContainer-Setup.exe`, with the three programs inside it.

| Folder | What is in it |
| --- | --- |
| `.` | `herocontainer.exe` (commands, menu) and `herocontainerw.exe` (the wrapper) |
| `cmd/herocontainer-app`, `cmd/setup` | the window and the installer |
| `internal/sandbox` | the AppContainer and its rules |
| `internal/launcher`, `internal/modrinth` | turning a Modrinth launch into a sandboxed one |
| `internal/gui`, `internal/window`, `internal/install` | the pages, the Windows window, install and uninstall |
| `internal/selftest` | the break-out checks |

The automated tests use made-up files and a fake Modrinth. The symlink tests need Developer
Mode on Windows and are skipped without it. The sandbox tests need Windows.

## Not done yet

- Direct launching without pressing Play in Modrinth.
- Fake access token and local proxy, so that mods never see the real one.
- A signed installer.
