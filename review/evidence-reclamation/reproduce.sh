#!/usr/bin/env bash
set -euo pipefail
# Usage: bash reproduce.sh /path/to/TEVRA-source-checkout [--full]
# Requires Go 1.26.11 + Python 3.11+, no production data.
here="$(cd "$(dirname "$0")" && pwd)"
prior="$(cd "$here/../fast-evidence-retention" && pwd)"
src="$(realpath "$1")"
export CGO_ENABLED=0 GOTOOLCHAIN=local
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
cd "$src/core"
go mod download github.com/cometbft/cometbft
mkdir -p "$work/upstream" "$work/full-node-lab"
cp -a "$(go env GOMODCACHE)/github.com/cometbft/cometbft@v0.40.0" "$work/upstream/cometbft"
chmod -R u+w "$work/upstream/cometbft"
cd "$work/upstream/cometbft"
patch -p1 < "$prior/cometbft-v0.40.0-fast-evidence.patch"
patch -p1 < "$here/cometbft-v0.40.0-reclaim-hooks.patch"
for f in "$prior"/tevra_*_test.go.txt; do cp "$f" "evidence/$(basename "$f" .txt)"; done
for f in tevra_evidence_reclaim.go tevra_evidence_reclaim_test.go; do cp "$here/$f.txt" "store/$f"; done
cp "$here/tevra_reclaimed_pq_proof_test.go.txt" evidence/tevra_reclaimed_pq_proof_test.go
cp "$here/tevra_reclaim_hook_test.go.txt" state/tevra_reclaim_hook_test.go
go test -mod=readonly ./store ./evidence ./state -run '^(TestTEVRA.*|TestPruneBlocks|TestPruneStates|TestApplyBlock|TestReactorBroadcastEvidence|TestReactorSelectiveBroadcast|TestReactorsGossipNoCommittedEvidence|TestReactorBroadcastEvidenceMemoryLeak)$' -count=1
if [ "${2:-}" = "--full" ]; then
 mkdir -p cmd/tevra-reclaim-inspect
 cp "$here/inspect-lab-history.go.txt" cmd/tevra-reclaim-inspect/main.go
 go build -buildvcs=false -mod=readonly -trimpath -o "$work/inspect-lab-history" ./cmd/tevra-reclaim-inspect
 cp -a "$src/core" "$work/combined-core"
 cd "$work/combined-core"
 go mod edit -replace=github.com/cometbft/cometbft=../upstream/cometbft
 go build -buildvcs=false -mod=readonly -trimpath -ldflags '-s -w' -o "$work/tevrad-reclaim-lab" ./cmd/tevrad
 sha256sum "$work/tevrad-reclaim-lab"
 go test -buildvcs=false -mod=readonly -trimpath ./app ./x/continuity/...
 cp "$here/reclaim-full-node-lab.py" "$work/full-node-lab/"
 python3 -u "$work/full-node-lab/reclaim-full-node-lab.py" "$work/tevrad-reclaim-lab"
 cat "$work/full-node-lab/lab-result.json"
fi
