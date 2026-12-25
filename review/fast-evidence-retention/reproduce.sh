#!/usr/bin/env bash
set -euo pipefail
# No mainnet files, keys, or network endpoints. Go 1.26.11 + Python 3.11+.
# Usage: bash reproduce.sh /path/to/TEVRA-source-checkout
here="$(cd "$(dirname "$0")" && pwd)"
src="$(realpath "$1")"
export CGO_ENABLED=0 GOTOOLCHAIN=local
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
cd "$src/core"
go mod download github.com/cometbft/cometbft
module="$(go env GOMODCACHE)/github.com/cometbft/cometbft@v0.40.0"
cp -a "$module" "$work/cometbft"
chmod -R u+w "$work/cometbft"
cd "$work/cometbft"
for f in "$here"/tevra_*_test.go.txt; do cp "$f" "evidence/$(basename "$f" .txt)"; done
# Prove regression first. Only the expected assertion counts as a baseline failure.
if go test -mod=readonly ./evidence -run '^TestTEVRAFastEvidenceP2P$' -count=1 >"$work/baseline.log" 2>&1; then
  echo 'Unexpected baseline success'; exit 1
fi
grep -q 'valid older PQ proof never arrived at peer' "$work/baseline.log"
echo "Original relay regression reproduced"
patch -p1 < "$here/cometbft-v0.40.0-fast-evidence.patch"
go test -mod=readonly ./evidence -run '^(TestTEVRAFastEvidenceRelay|TestTEVRAFastEvidenceP2P|TestTEVRAPrunedBodyEvidenceHistory|TestReactorBroadcastEvidence|TestReactorSelectiveBroadcast|TestReactorsGossipNoCommittedEvidence|TestReactorBroadcastEvidenceMemoryLeak)$' -count=1
cd "$here"
PYTHONDONTWRITEBYTECODE=1 python3 -m unittest -v test_history_guard.py
