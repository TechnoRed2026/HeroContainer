#!/usr/bin/env bash
# Publishes the version in internal/version to everyone: it builds the installer
# and replaces the "dist" branch with it. Running copies find it within hours.
# Usage: scripts/release.sh "What is new, in one line"
set -euo pipefail
cd "$(dirname "$0")/.."
notes="${1:?say what is new}"
[ -z "$(git status --porcelain)" ] || { echo "commit your changes first" >&2; exit 1; }
version=$(sed -n 's/^const Number = "\(.*\)"$/\1/p' internal/version/version.go)
remote=$(git remote get-url origin)
published=$(git fetch -q origin dist 2>/dev/null && git show FETCH_HEAD:update.json | sed -n 's/.*"version": *"\([^"]*\)".*/\1/p' || true)
if [ -n "$published" ] && [ "$(printf '%s\n' "$published" "$version" | sort -V | tail -1)" = "$published" ]; then
  echo "$published is already published; raise internal/version first" >&2; exit 1
fi
go test ./...
scripts/build.sh amd64
work=$(mktemp -d); trap 'rm -rf "$work"' EXIT
cp dist/HeroContainer-Setup.exe "$work/"
VERSION="$version" NOTES="$notes" python3 - "$work" <<'PY'
import hashlib, json, os, sys
d = open(sys.argv[1] + "/HeroContainer-Setup.exe", "rb").read()
json.dump({"version": os.environ["VERSION"], "notes": os.environ["NOTES"], "arch": "amd64",
           "size": len(d), "sha256": hashlib.sha256(d).hexdigest()}, open(sys.argv[1] + "/update.json", "w"), indent=2)
PY
printf '%s\n' "Made by scripts/release.sh from commit $(git rev-parse HEAD). HeroContainer updates itself from this branch." > "$work/README.md"
git -C "$work" init -q -b dist
git -C "$work" -c core.autocrlf=false add -A
git -C "$work" -c user.name="$(git config user.name)" -c user.email="$(git config user.email)" commit -q -m "HeroContainer $version"
git -C "$work" push -q --force "$remote" dist:dist
echo "Published HeroContainer $version"
