# Build and review tevrad from source

This release contains the complete Go node application, CLI, generated protobuf
bindings, tests, and pinned go.mod/go.sum. It is not a new genesis or a live
network upgrade. Treat the current single-validator chain as a preview network.

Prerequisites: Linux x86_64, Go 1.26.11 (official download and hash at
https://go.dev/dl/), Python 3.11+, an ordinary user account, available disk
for Go modules/build cache (allow at least 8 GB) and network access to the
Go module proxy/checksum database. No root privileges or private credentials.

From the immutable source release checkout:

```sh
./build.sh
cd core
CGO_ENABLED=0 GOTOOLCHAIN=local go test -buildvcs=false -mod=readonly -trimpath ./app ./x/continuity/... ./labcontinuity/...
cd ..
```

The build pins module versions, verifies downloaded modules, uses no local
replace directives and disables VCS stamping; path information is stripped.
The Go module checksum database remains enabled. Do not ignore checksum
errors. See [BUILD-VERIFICATION.md](BUILD-VERIFICATION.md) for the Linux reference
build. Different toolchains/platforms can yield different executable hashes.

The historical prebuilt Linux binary SHA-256 is
`4cdfd75b4ae23386c77e58f07293733a34d66d597ee34f3f8f43e7fe2e20a2c3`.
It was rebuilt byte-for-byte from the recovered historical source on the
original build paths with Go 1.26.11, CGO_ENABLED=0, `-mod=readonly
-buildvcs=false -ldflags '-s -w'`. The published checkout has a non-functional
CLI help example key replaced by a placeholder, and adds a review-only test;
its portable build uses `-trimpath`, so its hash differs. Upstream attribution comments were added to adapted files. Consensus
implementation is unchanged. This check is not an independent audit.

## Connect a non-voting observer

Obtain the source release from the public GitHub repository. Build it as above,
compare the binary hash for the matching platform, and verify genesis.json
SHA-256 before use. For a test with no staking or funds:

```sh
python3 setup-observer-source.py --binary ./build/tevrad
~/.tevra-mainnet-source-observer/tevrad start --home ~/.tevra-mainnet-source-observer/node
```

In another terminal, with the canonical public endpoint reachable:

```sh
python3 verify-observer.py
```

Genesis digest:
`736a968a56cab67d98e3fdda0a9f33d066cd019af692962c566cbfd9d6f6bb2c`.
Network ID `tevra-mainnet-1`. Observe without signing transactions or staking.
The setup refuses to overwrite an existing home. RPC binds only to localhost.
P2P is outbound by default; optional `--inbound` binds TCP 37856. Review
SECURITY.md and review/evidence-window.md. Do not run in-place-testnet or
multi-node developer helpers against the active network's node home.

To become a voting validator, first coordinate independent ownership,
allocations, power limits, failure rehearsal and a supported state migration.
The existing chain's genesis must never be edited after launch; validators are
not created by installing the observer.
