# TEVRA historical archive recovery experiment

This is a review-only command, not part of the production daemon or wallet. It
runs only against the synthetic chain `tevra-archive-lab-1` and explicit HTTP
loopback endpoints; no changes to the existing mainnet or genesis.

## Problem and guarantee

A body-pruned validator may still retain headers/evidence, but cannot supply
full historical blocks indefinitely. Archive replicas may hold different ranges.
The client recovers an explicitly bounded historical range from multiple
replicas, without treating any replica's response or claimed height as trusted.

* The caller supplies two **independently trusted** header hashes at exact
  start/end heights, on the pinned lab chain. Never take both pins from the
  same untrusted archive. Adjacent headers link by the previous block ID and
  next validator-set hash, and timestamps must increase.
* Check complete, unique ML-DSA-65 validator sets including derived addresses,
  bounded voting power and the committed validator-set hash. Use the existing
  CometBFT `VerifyCommit` (strictly greater than two thirds of voting power),
  not homemade signature logic.
* Validate the block's internal hashes, the committed header hash, and the
  protobuf block part-set commitment. Thus transaction bytes, evidence and
  last commits are covered; it is not merely comparing reported hashes.
* Reject an invalid, missing, oversized or unavailable replica and try another at
  the same height. A single replica must supply the complete tuple at a given
  height; no mixing unauthenticated partial RPC responses.
* Normalize the verified typed JSON and stage the result. Publish the entire
  archive directory only after every requested height and both pins pass.
  Failures remove staging; existing output directories are refused. This is
  atomic directory publication for a normal process exit, not a crash-durable
  filesystem transaction.
* Limits: 2–8 local endpoints, 256 heights, 100 validators, 4 MiB per RPC
  response, 128 MiB total output, 2 s per HTTP request, no redirects.
  These are conservative lab resource bounds, not production network tuning.

This does **not** execute the application or verify account balances against
its state root; it does not reconstruct a node database, prove an archive is
independently operated, establish a fresh trusted tip, or guarantee historical
data availability. A missing range is unrecoverable unless some replica has
it. A real network also needs independently operated archival replicas,
retention agreements, secure checkpoint distribution, transport security,
production resource limits, backup/restore drills and audit. Archives need
not hold consensus signing keys.

## Reproduce

From the repository checkout, with Go 1.26.11 and Python 3.11+:

```sh
bash review/distributed-archive/reproduce.sh .
```

The script compiles the unchanged pinned core in a disposable directory and
builds the review verifier separately. It starts four local node processes
with newly generated disposable test keys and synthetic funds, adds three
validators via actual staking transactions and reaches four equal voting
powers. It fetches canonical historical commits, validator sets and full
blocks from their real RPC endpoints. Local HTTP test replicas then simulate
disjoint archive ranges, one corrupted archive and a down archive; the
verifier recovers the complete range from three different sources, rejects
forged signatures, modified block bodies, altered validator sets, incorrect
pins, and a missing range. The normalized archive is served again and
reverified in the baseline run. The test stops all node processes and deletes their disposable
homes; no actual user wallet/key or live VPS is touched.

The baseline JSON result contains the exact binary digests, the synthetic block
anchors and observed outcomes; fresh keys and timestamps make future fixture
hashes different. The patched-node result uses the previous local
reclamation/relay binary, and the baseline result uses the original pinned
core. All nodes are local processes, not new independent public validators.

## Next production prerequisites

1. Independently operated archives and a genuine checkpoint publication process
   with multiple independent trusted sources.
2. Availability and storage measurement over sustained real workloads, backup
   restoration and a review of the resource cost of large ML-DSA commits.
3. Full state restoration/application replay, not just verified historical bodies.
4. Coordinated and reviewed changes before any production enabling.
