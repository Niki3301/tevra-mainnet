# Fast-block evidence relay and archive retention review

**Laboratory candidate only.** No production genesis, balances, consensus
rules, staking, keys, or running node are changed. This does not constitute
an independent audit. The public source-preview binary is unchanged.

## 1. Confirmed relay defect and candidate fix

CometBFT v0.40.0 validates evidence age using BOTH thresholds: block age
and committed time age must exceed their limits for expiry. Its evidence
reactor previously sent proofs only within the block-age limit. On a
faster chain, a proof could be valid for weeks of unbonding but never
propagate to another validator.

The narrowly scoped patch changes the old-proof gossip decision:
* still holds evidence for peers behind the infraction;
* when the peer is synchronized or behind the sender, relies on locally
  committed time and the existing dual-threshold expiry predicate;
* when the peer is ahead and its committed time is unknown, defers old
  evidence instead of risking an invalid-evidence disconnect;
* does not change validation, slashing, signing, proposal validity or the
  network protocol, and does not rely on peer-supplied time or wall clock.

At a moving expiry boundary, network delay and different peer states still
require further adversarial testing; no guarantee of instantaneous delivery.

The two connected CometBFT reactors test uses a genuine freshly generated
ML-DSA-65 conflicting-vote proof and scaled synthetic historical state.
Against the original reactor it fails (the second node never receives it).
Against the candidate it passes within the test deadline, and a duplicate
does not create another pending entry. Eight direct reactor cases cover
fast height, exact time boundary, expiry, ahead/behind peers and ordinary
relay. Four original CometBFT gossip regression tests also passed.

## 2. Important correction: pruning block bodies is distinct from evidence history

Direct examination and an actual in-memory CometBFT block/state-store test
show that the pinned version already retains headers and commits across
the dual expiry rule even when full block bodies are pruned. It also kept
the historic validator set. A fresh genuine ML-DSA-65 proof was verified
from these stores after pruning twice; the full old block body was gone.
This is more specific than assuming block-count-only pruning always deletes
evidence data.

However, the repeated-pruning test also reproduced a storage issue: a
previously retained old header/commit remains in the store after its
evidence period expires, because the next pruning pass begins at the
full-block base. No deletion patch is proposed here. Validator-set history,
light-client proof requirements, crash/restart/compaction, and reclamation
of previously retained metadata need review. A full history archive is
the conservative configuration for the upcoming operator review.

## 3. Read-only archive preflight and capacity planning

The included guard queries only loopback RPC, pins a chain and committed
block hash, derives the older of the block and time retention boundaries
from committed header timestamps, samples required historical headers
and validator sets, checks for a history change during the read, and refuses
a positive or unknown SDK pruning setting. It never writes, signs,
deletes or approves pruning. For a body-pruned node the guard deliberately
holds because it cannot prove the evidence-only history hidden below the
RPC's full-block base. Run it on *full archive review nodes*, not to certify
a pruned node. A passing result is a sampled preflight, NOT a complete
archival integrity proof, independent verification, or proof against all
other external pruning.

Example, using the local review node's actual ID, initial height, and
app.toml (read only; do not expose RPC to the internet):

```sh
python3 history_guard.py --chain tevra-open-review-1 --initial-height 1 \
  --rpc http://127.0.0.1:37857 --app-toml /path/to/review-node/config/app.toml
```

16 automated guard tests passed, including a real localhost HTTP fixture,
wrong chain, missing historical validator state and concurrent pruning.
The fixture is not the public production node.

Raw signatures alone, assuming one full 3309-byte signature from every
validator per block and a fixed cadence, for the proposed 28 days/806400
blocks:

| validators | 1-second blocks | 3-second blocks | 6-second blocks |
|--:|--:|--:|--:|
| 1 | 8.005 GB | 2.668 GB | 2.668 GB |
| 4 | 32.021 GB | 10.674 GB | 10.674 GB |
| 7 | 56.036 GB | 18.679 GB | 18.679 GB |

These are scenario calculations, not actual measured disk usage or upper
bounds. They exclude headers, transaction data, index/DB write amplification,
duplicate commit copies, retained-but-expired metadata and application state.
With 6-second blocks the block-count window spans about 56 days.
On a 20 GB VPS, four validators' 1-second full-sequence signatures alone
would exceed capacity. Use measured peak and sustained block throughput,
growth monitoring, archival peers and independent storage. Never trade away
the evidence/unbonding window for lower disk usage.

## 4. Full TEVRA binary integration

The entire TEVRA application was built against the patched pinned CometBFT
module in an isolated checkout. Linux candidate SHA256:
`90cccb7214c16e746872c6ea6701afde09cb624cf0f30b1255e58996f3b4b45d`.
The application and continuity-package Go tests passed. Four full local
`tevrad` processes using fresh test keys then created a synthetic 28-day
evidence/21-day unbonding network, admitted three additional validators
by real signed staking transactions, achieved four equal voting powers,
and all four passed the archive preflight using their real local RPC and
node-generated app.toml. Three nodes finalized new blocks without the
bootstrap node, loss of a two-of-four quorum stopped finalization, and
restoration resumed with matching block history. These are local processes,
not independent operators, and this is not a production migration.
See full-node-result.json. Use reproduce-full-node.sh to build and run the
same fresh full-node laboratory.

## Reproduce

From the exact source-preview Go module, with Go 1.26.11 and Python 3.11+,
run `bash reproduce.sh /path/to/TEVRA-source-checkout`.
The script copies the pinned upstream module, demonstrates the failing
baseline, applies the patch to an isolated copy, runs all the tests,
and cleans up. It does not modify the ordinary node source tree or start
a production node. Go module integrity checks remain enabled.

Upstream references (pinned source):
- https://github.com/cometbft/cometbft/blob/v0.40.0/evidence/reactor.go
- https://github.com/cometbft/cometbft/blob/v0.40.0/evidence/verify.go
- https://github.com/cometbft/cometbft/blob/v0.40.0/store/store.go
- https://github.com/cometbft/cometbft/blob/v0.40.0/state/store.go

Staged deployment of the combined migration and gossip fix remains gated:
independent review, reproducible node build, mixed-version and restart tests,
historical-data retention, measured storage and operator coordination.
