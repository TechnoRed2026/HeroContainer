#!/usr/bin/env bash
# Installs or updates HeroContainer on Windows, from Git Bash.
# It builds the installer from this source and runs it. No administrator rights
# are needed for HeroContainer itself.
#
#   git clone https://github.com/TechnoRed2026/HeroContainer.git
#   bash HeroContainer/install.sh
#
# Options:
#   --update      get the newest version first (git pull)
#   --silent      install without the installer window
#   --build-only  build dist/HeroContainer-Setup.exe and stop
#   --yes         do not ask before installing Go with winget
set -euo pipefail

say() { printf '==> %s\n' "$*"; }
die() {
  printf 'install.sh: %s\n' "$*" >&2
  exit 1
}

# Everything runs inside main, so that "git pull" replacing this file cannot
# change the script while bash is still reading it.
main() {
  local update=0 silent=0 build_only=0 yes=0 arg
  for arg in "$@"; do
    case "$arg" in
      --update) update=1 ;;
      --silent) silent=1 ;;
      --build-only) build_only=1 ;;
      --yes) yes=1 ;;
      -h | --help)
        sed -n '2,13s/^# \{0,1\}//p' "${BASH_SOURCE[0]}"
        return 0
        ;;
      *) die "unknown option: $arg (see --help)" ;;
    esac
  done

  case "$(uname -s)" in
    MINGW* | MSYS*) ;;
    *) die "HeroContainer is for Windows: run this in Git Bash (not WSL, Linux or macOS)" ;;
  esac

  local arch
  # In an emulated shell the second variable holds the real processor.
  case "${PROCESSOR_ARCHITEW6432:-${PROCESSOR_ARCHITECTURE:-}}" in
    AMD64) arch=amd64 ;;
    ARM64) arch=arm64 ;;
    *) die "only 64-bit Windows (x64 or ARM64) is supported" ;;
  esac

  cd "$(dirname "${BASH_SOURCE[0]}")"
  if [ ! -f go.mod ] || [ ! -f scripts/build.sh ]; then
    die "run this from a full copy of the repository"
  fi

  if [ "$update" = 1 ]; then
    command -v git >/dev/null || die "git was not found"
    say "Getting the newest version"
    git pull --ff-only || die "could not update; you may have local changes"
    local rest=()
    for arg in "$@"; do [ "$arg" = --update ] || rest+=("$arg"); done
    exec bash ./install.sh ${rest[@]+"${rest[@]}"}
  fi

  find_go "$yes"
  say "Building ($arch); the first time downloads some libraries"
  bash scripts/build.sh "$arch"

  if [ "$build_only" = 1 ]; then
    return 0
  fi
  say "Running the installer"
  if [ "$silent" = 1 ]; then
    # Without this, Git Bash turns /S into a folder name.
    MSYS_NO_PATHCONV=1 ./dist/HeroContainer-Setup.exe /S ||
      die "the installer failed (its message box says why)"
    say "Installed. In Modrinth, Settings > Instance defaults > Wrapper hook:"
    printf '\n    "%s/Programs/HeroContainer/herocontainerw.exe" wrap\n\n' "${LOCALAPPDATA//\\//}"
  else
    ./dist/HeroContainer-Setup.exe ||
      die "the installer failed (its message box says why)"
  fi
}

# find_go puts Go on PATH, installing it with winget if you agree.
find_go() {
  local yes=$1 answer=""
  add_go_to_path
  if ! command -v go >/dev/null; then
    command -v winget >/dev/null || die "Go is needed: install it from https://go.dev/dl/ and run this again"
    if [ "$yes" != 1 ]; then
      printf 'Go is needed to build HeroContainer. Install it now with winget? [y/N] '
      read -r answer || true
      case "$answer" in
        y | Y | yes) ;;
        *) die "Go was not installed" ;;
      esac
    fi
    winget install --exact --id GoLang.Go --source winget || die "winget could not install Go"
    add_go_to_path
    command -v go >/dev/null || die "Go was installed; open a new Git Bash window and run this again"
  fi
  # Go 1.21 and newer fetches the exact version go.mod asks for by itself.
  local version major minor
  version=$(go env GOVERSION)
  version=${version#go}
  major=${version%%.*}
  minor=${version#*.}
  minor=${minor%%[!0-9]*}
  if [ "$major" -eq 1 ] && [ "${minor:-0}" -lt 21 ]; then
    die "Go $version is too old; install a newer one from https://go.dev/dl/"
  fi
}

add_go_to_path() {
  command -v go >/dev/null && return 0
  local dir
  for dir in "/c/Program Files/Go/bin" "$HOME/go/bin"; do
    if [ -x "$dir/go.exe" ]; then
      PATH="$PATH:$dir"
    fi
  done
}

main "$@"
