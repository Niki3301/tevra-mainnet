#!/usr/bin/env bash
set -euo pipefail
root="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
export CGO_ENABLED=0 GOTOOLCHAIN=local
if [ "$(go version | awk '{print $3}')" != "go1.26.11" ]; then
  echo 'Install Go 1.26.11 from https://go.dev/dl/ and verify its checksum.' >&2
  exit 2
fi
mkdir -p "$root/build"
cd "$root/core"
go mod verify
go build -buildvcs=false -mod=readonly -trimpath -ldflags '-s -w' -o "$root/build/tevrad" ./cmd/tevrad
sha256sum "$root/build/tevrad"
