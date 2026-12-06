#!/usr/bin/env sh
# Klyro launcher for Linux / macOS. Extra arguments are passed to the server, e.g. ./run.sh -addr :3000
set -e
cd "$(dirname "$0")"
exec go run ./cmd/server "$@"
