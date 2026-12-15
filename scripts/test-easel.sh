#!/bin/sh
# End-to-end test using a private socket and a simulated 5 by 3 device.
set -eu
cd "$(dirname "$0")/.."
mkdir -p bin
go build -trimpath -o bin/deckd-test ./cmd/deckd
DECKD_TEST_BIN="$PWD/bin/deckd-test" go test -count=1 -run '^TestEaselLanguageParity$' ./app
