# Build verification

2026-12-25, Linux x86_64, Go 1.26.11, CGO_ENABLED=0.
Official Go archive SHA-256:
`9849f4e04ee35303714e34fbc3ac8ab44ea3e448a95aa182f91e3b9b79c710ec`.

## Reference portable build

```
0f267e76774a41771f5f587cb2a125ceebba76dc3ae931865e68953dc9fe1809  build/tevrad
```

Two separate checkout paths, same pinned dependencies and `-trimpath`, same
binary bytes. Both module verification runs passed. Historical pre-release
binary was separately reproduced byte-for-byte before redacting the help
example value and adding attribution comments and the test.

## Tests

```
ok tevra/app
ok tevra/x/continuity
ok tevra/x/continuity/state
ok tevra/labcontinuity
PASS TestEvidenceWindowReview
```

The proposed 28-day duration prevented evidence from expiring inside the
21-day unbonding interval in the targeted CometBFT unit test. The active
consensus parameters remain unchanged. No independent audit claimed.

The source-build observer setup initialized a separate non-voting home,
copied the executable, verified the immutable public genesis digest
`736a968a56cab67d98e3fdda0a9f33d066cd019af692962c566cbfd9d6f6bb2c`,
and passed tevrad genesis validate-genesis. No funds, no wallet keys,
no live network reconfiguration.

A source-built node started locally and attempted the documented P2P bootstrap,
but the review workspace cannot route to the remote TCP peer (network
unreachable). Live synchronization from an external operator remains to be
verified; the local setup result does not prove a successful remote sync.
