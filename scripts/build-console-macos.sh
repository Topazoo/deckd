#!/bin/sh
# Build the console release locally. No install, launch or permission request.
set -eu
cd "$(dirname "$0")/.."
if [ "$(uname -s)" != Darwin ]; then
    echo 'This build needs macOS and the Apple SDK.' >&2
    exit 1
fi
plist=scripts/console-macos.plist
out=bin/deckd-console
plutil -lint "$plist"
mkdir -p bin
CGO_ENABLED=1 go build -trimpath \
    -ldflags="-linkmode=external -extldflags=-Wl,-sectcreate,__TEXT,__info_plist,$plist" \
    -o "$out" ./cmd/deckd
otool -l "$out" | grep -q 'sectname __info_plist'
printf 'Built %s\n' "$out"
