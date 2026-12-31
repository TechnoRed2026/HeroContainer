#!/usr/bin/env bash
# Builds dist/HeroContainer-Setup.exe (and the programs inside it).
# Usage: scripts/build.sh [amd64|arm64]
set -euo pipefail
cd "$(dirname "$0")/.."
export GOOS=windows GOARCH="${1:-amd64}" CGO_ENABLED=0
payload=cmd/setup/payload
mkdir -p dist
rm -f "$payload"/*.exe "$payload"/*.md "$payload"/inter-LICENSE.txt
build() { go build -trimpath -ldflags="-s -w $2" -o "$1" "$3"; }
build "$payload/herocontainer.exe" "" .
build "$payload/herocontainerw.exe" "-H=windowsgui" .
build "$payload/HeroContainerApp.exe" "-H=windowsgui" ./cmd/herocontainer-app
cp README.md internal/gui/ui/inter-LICENSE.txt "$payload/"
build dist/HeroContainer-Setup.exe "-H=windowsgui" ./cmd/setup
echo "Built dist/HeroContainer-Setup.exe ($GOARCH)"
