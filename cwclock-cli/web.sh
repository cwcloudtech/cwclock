#!/bin/sh
# Builds the cwclock CLI to WebAssembly for the Web CLI terminal of the
# interface: web.sh <output-directory> [version].
#
# It writes <dir>/cwclock.wasm.gz (the gzipped program the browser worker
# fetches and inflates) and <dir>/wasm_exec.js (the Go runtime glue, copied
# from the toolchain). The cwclock CLI runs as the signed-in user with a
# short-lived API key the terminal passes in through CWCLOCK_API_KEY.
set -e
to="$(mkdir -p "$1" && cd "$1" && pwd)"
cd "$(dirname "$0")"
export GOOS=js GOARCH=wasm CGO_ENABLED=0
go build -trimpath -ldflags "-s -w -X main.Version=${2:-dev}" -o "$to/cwclock.wasm" .
gzip -9 -n -f "$to/cwclock.wasm"
cp "$(go env GOROOT)/lib/wasm/wasm_exec.js" "$to/"
chmod 644 "$to"/*
