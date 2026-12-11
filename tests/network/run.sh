#!/usr/bin/env sh
# Verify generated/firewall/hq.nft inside a throwaway privileged container.
set -eu
cd "$(dirname "$0")/../.."
go run ./tools/bentengctl cases > tests/network/lab.json
docker build -q -t benteng-fwtest tests/network
# Git Bash on Windows would rewrite /repo into a Windows path.
export MSYS_NO_PATHCONV=1
host_dir=$(pwd -W 2>/dev/null || pwd)
docker run --rm --privileged --sysctl net.ipv4.ip_forward=1 -v "$host_dir:/repo:ro" -w /repo benteng-fwtest \
  python3 tests/network/firewall_test.py tests/network/lab.json generated/firewall/hq.nft
