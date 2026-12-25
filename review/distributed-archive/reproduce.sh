#!/usr/bin/env bash
set -euo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
src="$(realpath "$1")"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
export GOTOOLCHAIN=local CGO_ENABLED=0
cp -a "$src/core" "$work/core"
mkdir -p "$work/core/cmd/archiveverify" "$work/lab"
cp "$here/archiveverify.go.txt" "$work/core/cmd/archiveverify/main.go"
cd "$work/core"
go mod verify
go build -buildvcs=false -mod=readonly -trimpath -ldflags '-s -w' -o "$work/tevrad" ./cmd/tevrad
go build -buildvcs=false -mod=readonly -trimpath -o "$work/archiveverify" ./cmd/archiveverify
cp "$here/archive-lab.py" "$work/lab/"
python3 -u "$work/lab/archive-lab.py" "$work/tevrad" "$work/archiveverify" "$(sha256sum "$work/tevrad" | cut -d' ' -f1)"
cat "$work/lab/lab-result.json"
