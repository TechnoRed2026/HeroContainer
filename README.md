<img src="assets/icon.png" width="96" alt="">

# HeroContainer 0.10.0

A Minecraft Java launcher that runs the game and its mods inside a Windows AppContainer
sandbox. It downloads Minecraft, Java and the mod loader itself, and finds mods, modpacks,
resource packs and shaders on Modrinth's public site. Modrinth App is not needed.

**Status:** on Windows 10 the sandbox passed its self-test (0.3.0: 35 passed, 0 failed) and a
real game started through it from Modrinth App (0.5.0). **The launcher, new since 0.7.0, has not
run on a real Windows PC yet.** Its launch commands were checked against the real version files
of Minecraft 1.0 to 26.4.1, NeoForge and Forge; downloads, sign-in and the window were tested
with a made-up internet and a stand-in for the sandbox.

![The library](docs/screenshots/library.png)

## Install

Paste this into **PowerShell**. It downloads the ready-made installer and opens it; nothing is
built on your PC. It also updates an older version.

```powershell
$d = "$env:TEMP\hc-setup"; ri $d -r -fo -ea 0; git clone -q --depth 1 -b dist https://github.com/TechnoRed2026/HeroContainer.git $d; & "$d\HeroContainer-Setup.exe"
```

While the repository is private this needs [Git](https://git-scm.com/download/win), signed in to
GitHub (it asks the first time). Once it is public, this is enough, without Git:

```powershell
irm https://raw.githubusercontent.com/TechnoRed2026/HeroContainer/main/scripts/get.ps1 | iex
```

HeroContainer goes to `%LOCALAPPDATA%\Programs\HeroContainer`, with a Start menu entry, an entry
under Windows' "Installed apps" and the command `herocontainer` for terminals. It needs no admin
rights. Windows 10 or 11, NTFS drives. The installer is not signed, so SmartScreen may warn.
On an ARM PC, build it from a clone: `scripts\get.ps1 -FromSource`.

## Updates

HeroContainer looks for a new version when it opens and every six hours, downloads it in the
background, checks its checksum and installs it the next time it opens. **Restart to update**
does it at once. Never while a game is running. Turn it off under **Settings > Updates**.

While the repository is private, updates come through Git with the sign-in Git has stored;
HeroContainer does not see it. If GitHub needs you to sign in, **Check now** opens Git's own
sign-in window; the background check never does. `scripts\update.bat` in a clone does the same by hand.

The window uses the Microsoft Edge WebView2 Runtime, which Windows 10 and 11 normally have.
Without it, games are still protected.

## Play

1. **New instance**: choose Fabric, NeoForge, Forge, Quilt or Vanilla and a Minecraft version.
   Or open **Modpacks** and install a ready-made one.
2. Open the instance and press **Add mods**. Only what fits its version is shown, and mods it
   needs are added too. Mods can be switched off, updated and removed. Files you put into the
   mods folder yourself are listed as well.
3. Press **Play**.

![Adding mods](docs/screenshots/add-mods.png)

| Loader | How it is installed |
| --- | --- |
| Fabric, Quilt | downloaded |
| NeoForge | downloaded; its setup programs run in the sandbox. For Minecraft 1.20.1, use Forge |
| Forge | **you download the installer** from its site and leave it in Downloads; you do not open it. Forge asks launchers not to automate this. Versions with the old kind of installer (most before 1.12.2) are not supported |

The first start of a Minecraft version needs about 700 MB: Java, the game, its libraries and
some 480 MB of sounds and languages, which are not in the game's jar. What Modrinth App or
Minecraft's own launcher already has is copied from there instead. Instances share all of it.

Every download is checked against the checksum its publisher gives. An instance that was
downloaded once also starts without internet.

## Your Minecraft account

Until HeroContainer knows that you own Minecraft, it starts the game's own free **demo**.

**Play offline (no key needed).** Modrinth App is signed in already. Set its Wrapper hook (see
below) and press Play there once: HeroContainer asks Minecraft whose session that is, and
remembers the name if the account owns the game. From then on the full game starts from
HeroContainer, in singleplayer, with your own name and inventory. The session itself is not kept.
Online servers need a real sign-in: start those games from Modrinth App, also in the sandbox.

**Sign in here** also opens online servers, but needs an application ID that Mojang approved:

1. Register an application in Microsoft Entra (account type: personal Microsoft accounts only)
   and allow public client flows under Authentication.
2. Ask Mojang to approve it: <https://aka.ms/mce-reviewappid>. Until they do, Minecraft
   refuses the sign-in, and HeroContainer says so.
3. Paste the ID into HeroContainer, click your account at the bottom left, and sign in with the
   code on Microsoft's page. HeroContainer never sees your password.

The sign-in is stored encrypted for your Windows user, in a folder no sandbox may read.

## Import from Modrinth App

**Library > Import** lists the instances of Modrinth App. Choose some, and their worlds, mods,
settings and screenshots are copied; the originals stay as they are. Mods that are on Modrinth get
their names and pictures back and can be updated. HeroContainer reads the versions from earlier
launches and logs, never from Modrinth's database, where your login is. For an instance it does
not know, you choose the version. An instance with links to other places is not copied, and the
message names the link. Close the game first.

![Importing](docs/screenshots/import.png)

## Modrinth App's own launches (optional)

To keep playing instances from Modrinth App but inside the sandbox, turn on **Settings > Advanced >
Show its instances here**. Modrinth App then has to start games through HeroContainer:

1. Copy the line from Settings, for example:

       "C:/Users/you/AppData/Local/Programs/HeroContainer/herocontainerw.exe" wrap

2. In Modrinth App: **Settings > Instance defaults > Wrapper hook**. Paste it. An instance with
   its **own custom launch hooks** needs the line too. Leave Modrinth's own sandbox off.

**If the Wrapper hook is empty, Modrinth App starts the game with no sandbox.** While these
instances are shown and the window is open, it warns you about that.

## Commands

The same features in a terminal, in `%LOCALAPPDATA%\Programs\HeroContainer`:

```
herocontainer.exe                                  open the window
herocontainer.exe menu                             menu in the terminal
herocontainer.exe list                             your instances
herocontainer.exe play --instance "Vanilla"        download what is missing and start it
herocontainer.exe install --instance "Vanilla"     only download what is missing
herocontainer.exe setup                            the Wrapper line for Modrinth App
herocontainer.exe run --instance "Vanilla" --dry-run
herocontainer.exe status                           running and ended games
herocontainer.exe stop [--instance "Vanilla"]      end a sandboxed game
herocontainer.exe cleanup                          remove what a killed run left behind
herocontainer.exe cleanup --all                    also remove all sandbox identities
herocontainer.exe selftest [--dry-run]             check the sandbox on this PC
herocontainer.exe version
```

Names must match exactly (letter case aside). Put names with spaces in quotes.

`--dry-run` starts and changes nothing. An instance of Modrinth App that was never launched
needs `--java <javaw.exe>` and gives an estimate. You can also put `--dry-run` after `wrap` in
Modrinth App's hook; the rules then appear in its log and the game is not started.

## What the game can use

| Folder | Access |
| --- | --- |
| the instance folder (saves, config, mods, screenshots, logs) | read and write |
| a private home: AppData, Temp, a copy of the native libraries | read and write |
| `meta\assets\skins` | read and write |
| the Java runtime, `meta\libraries`, this version's folder, `meta\assets`, its log settings | read only |

Nothing else of yours. Where your login is stored (HeroContainer's `account` folder, Modrinth's
`app.db`) is never shared.
Instances are in `%APPDATA%\HeroContainer\instances`, downloads in `%LOCALAPPDATA%\HeroContainer\meta`.
While the game runs, each folder has a temporary drive letter (Z:, Y:, ...), and the game
sees its instance folder as a drive. The letters also show up in crash reports.

Saves and settings are your real instance files, so they stay after you quit. Nothing is
copied out of the sandbox, and nothing is deleted from your instance.

**Shared settings.** If Modrinth App links shared files (options, server list) into an instance,
HeroContainer replaces each link with a private copy before the first launch. Changes you
make in that instance then may not reach your other instances. Shared *folders* and any other
link or hard link stop the launch with a message naming the file.

## Settings

Change permissions in the window or the menu, or in
`%LOCALAPPDATA%\HeroContainer\settings.toml`:

```toml
# auto_update = false                  # do not install new versions by itself
# modrinth_app = true                  # also show Modrinth App's instances
# profiles = 'D:\Modrinth\profiles'   # only if you moved their folder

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
- Flaws in Windows, the GPU driver, Java or the launcher itself.
- Anything every AppContainer may read, such as most of `C:\Windows` and Program Files.
- Mouse capture is allowed, so a mod can move and hold the pointer.

A sandbox limits damage. It does not make an unknown mod safe.

## If something fails

The game is never started outside the sandbox. The instance's page says why, and shows the last
log under Settings. Settings > Advanced > Diagnostics shows your setup and the last launches.

| Message or symptom | What to do |
| --- | --- |
| "herocontainerw.exe is missing" | run the installer again |
| "Java from your settings is missing" | fix or remove `java` in the settings |
| "... a link that leads elsewhere", "... hard link" | replace the named item with a normal file or folder |
| "refusing ... protected place" | remove that extra folder |
| "Modrinth's working folder ...", "unexpected ... from Modrinth" | Modrinth may have changed; report the message |
| access denied while adding permissions | the folder belongs to another user or an admin; use Modrinth's own Java |
| "Forge has to be downloaded by you" | get the named file, leave it in Downloads, press Play again |
| "its checksum is wrong" | try again; if it stays, something on the way changes your downloads |
| the game ends with an error | **Show last log** on its page; switch off the mod it names |
| game crashes before the window opens | run the self-test |
| the command to start Java is too long | fewer mods or shorter Java arguments |

## First run

Start with a **new instance without mods**, then check: main menu, a new world, keyboard, mouse
look, sound, fullscreen (F11) and an F2 screenshot. Quit from the game menu; Settings > Advanced > Launches
should say "closed normally" and the extra drive letters should be gone from Explorer.

To check the isolation itself, use the self-test: it tries to read and write forbidden files,
also through links.

## Uninstall

Windows Settings > Apps > Installed apps > HeroContainer > Uninstall. It removes the sandbox
identities and permissions, the programs, shortcuts and its entry. Your instances and worlds
are not touched. Settings, sign-in and downloads stay unless you switch on "Also delete".

If you used Modrinth App's Wrapper hook, **clear it there**, or its games will not start.

Permissions are added only to the folders above, only for this sandbox's own identity, and
removed when the game ends. If HeroContainer is killed, a small watcher removes them; after a
power cut, use the cleanup under Settings > Advanced > Launches. Existing permissions and file owners are not changed.

## Other programs

`init <folder>` writes a config file (Java path, instance folder, launch arguments, extra
folders); `run <config> [--dry-run]` runs it in the sandbox. You supply all Java arguments
yourself, and HeroContainer does not sign you in.

## Build and test from source

Go 1.26 or newer:

    powershell -ExecutionPolicy Bypass -File scripts\build.ps1    # or scripts/build.sh
    go test ./...

The build writes `dist\HeroContainer-Setup.exe`, with the three programs inside it.

Plain `go build` makes only `herocontainer.exe`, the terminal program. For everything, with the
window, use `scripts\get.ps1 -FromSource` or the build script above.

To publish a version: raise `internal/version`, commit, and run `scripts/release.sh "What is new"`.
It tests, builds and replaces the `dist` branch, from which every copy updates itself.

| Folder | What is in it |
| --- | --- |
| `.` | `herocontainer.exe` (commands, menu) and `herocontainerw.exe` (the wrapper) |
| `cmd/herocontainer-app`, `cmd/setup` | the window and the installer |
| `internal/sandbox` | the AppContainer and its rules |
| `internal/launcher` | starting instances in the sandbox |
| `internal/minecraft`, `internal/download` | downloading Minecraft, Java and loaders; the launch command |
| `internal/content` | mods, modpacks, resource packs and shaders from Modrinth |
| `internal/account`, `internal/profile` | the sign-in; the instances |
| `internal/modrinth` | understanding games that Modrinth App starts |
| `internal/update` | looking for new versions and installing them |
| `internal/gui`, `internal/window`, `internal/install` | the pages, the Windows window, install and uninstall |
| `internal/selftest` | the break-out checks |

The automated tests use made-up files and a made-up internet. The symlink tests need Developer
Mode on Windows and are skipped without it. The sandbox tests need Windows.

## Not done yet

- An approved application ID, so that signing in works without setting one up.
- CurseForge, and importing a modpack file from disk.
- Fake access token and local proxy, so that mods never see the real one.
- A signed installer.
