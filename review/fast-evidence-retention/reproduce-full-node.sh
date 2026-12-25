#!/usr/bin/env bash
set -euo pipefail
# Separate isolated full-node laboratory; no production files or signing keys.
# Usage: bash reproduce-full-node.sh /path/to/TEVRA-source-checkout
here="$(cd "$(dirname "$0")" && pwd)"
src="$(realpath "$1")"
export CGO_ENABLED=0 GOTOOLCHAIN=local
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
cd "$src/core"
go mod download github.com/cometbft/cometbft
mkdir -p "$work/upstream" "$work/full-node-lab" "$work/publish"
cp -a "$(go env GOMODCACHE)/github.com/cometbft/cometbft@v0.40.0" "$work/upstream/cometbft"
chmod -R u+w "$work/upstream/cometbft"
( cd "$work/upstream/cometbft"; patch -p1 < "$here/cometbft-v0.40.0-fast-evidence.patch" )
cp -a "$src/core" "$work/combined-core"
cd "$work/combined-core"
go mod edit -replace=github.com/cometbft/cometbft=../upstream/cometbft
go build -buildvcs=false -mod=readonly -trimpath -ldflags '-s -w' -o "$work/tevrad-retention-lab" ./cmd/tevrad
sha256sum "$work/tevrad-retention-lab"
go test -buildvcs=false -mod=readonly -trimpath ./app ./x/continuity/...
cp "$here/history_guard.py" "$work/publish/"
cp "$here/relay-full-node-lab.py" "$work/full-node-lab/"
python3 -u "$work/full-node-lab/relay-full-node-lab.py" "$work/tevrad-retention-lab"
cat "$work/full-node-lab/lab-result.json"
