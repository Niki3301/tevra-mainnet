# Bounded reclamation of expired evidence metadata (LAB ONLY)

The prior review reproduced an upstream storage problem: after normal
full-block pruning, still-valid headers and commit signatures are retained,
but a later pruning pass begins at the new body base. Expired retired
metadata from previous passes may therefore remain indefinitely. This
candidate introduces a bounded, crash-resumable follow-up sweep. It does
**not** change evidence validity, consensus state, account balances, staking,
wallets, cryptography, validator voting or a production genesis.

## Safety envelope

The actual ordinary network (tevra-mainnet-1) and all other IDs are
disabled. The code only enables automatic reclamation for two freshly
created lab networks and exact expected evidence settings: 28 days/806400
blocks for the proposed review window, or 28 days/20 blocks for a scaled
test. The retired-metadata sweep adds a protective margin: **both** 35
days and 1008000 blocks (25 blocks in the scaled fixture) must be strictly
exceeded. This margin is only for the new sweep of already body-pruned
records; it does not change the standard upstream body's separate pruning
rule, nor certify that all previous full bodies are kept 35 days.

The serial executor invokes the optional hook only after normal block and
state pruning complete successfully. It confirms the current committed
block hash, height, time and chain against the block store, and records the
prior committed anchor in a versioned durable cursor. Missing/altered
anchors, wrong policies, regressed state, invalid cursors, orphaned
commitments, remaining block parts or indexes, and storage errors stop
further deletion. No prior anchor is assumed trustworthy if it cannot be
read back. The limit is 256 numeric heights per successful pass. Each
candidate is individually checked; local wall-clock time and peer clocks
are not used. Missing headers without orphaned commitments may be skipped,
never used to justify deletion. It only removes expired retired headers,
ordinary, extended and seen commits. It never removes validator-set
records/checkpoints, live block parts, application data, or signing state.

Deletion and cursor update are synchronously batched. Cache access is
serialized against reclamation. If a batch reports failure, the hook
returns no success, invalidates the affected caches, and the next pass
re-reads the durable cursor. A simulated lost acknowledgement after a
successful write also resumes correctly. Reclamation failure is logged and
cannot fail a committed block. A backend with partial writes may leak
expired data or leave an orphan that needs operator investigation; it is
not claimed that all database backends provide atomic recovery. Fresh
LevelDB is tested. The cleanup must never be treated as a reason to roll a
real chain or signing state backward: deleted historical data could not
be recovered from that local copy.

A live validating node still needs validated history throughout its
evidence and client trust windows; archives must preserve permanent history.
The sweep deliberately leaves historical validator records and application
state untouched, so this is not a complete bounded-disk guarantee.

## Verified results

- Real ephemeral ML-DSA-65 votes were used in synthetic store fixtures.
  Exact time and block boundaries stayed protected; 299 eligible heights
  were reclaimed in two passes (256 + 43), with **3,166,557 logical bytes**
  of serialized data removed. A protected proof at height 11 still passed
  the actual upstream evidence pool after older retired headers were
  reclaimed. An expired proof was rejected.
- Persistent LevelDB close/reopen resumed at the durable cursor. Injected
  write failure, lost acknowledgement, altered prior anchor, wrong state
  or chain, missing-header orphan, retained block part, and invalid cursor
  were exercised. Concurrent commitment cache reads were exercised by
  eight goroutines (ordinary Go test, not a race-detector claim).
- One separately measured disposable LevelDB fixture decreased from
  **7,803,941 to 3,287,661 file bytes** after the sweep and explicit manual
  compaction in the test. This is measured in one synthetic fixture,
  not a production savings percentage or automatic compaction guarantee.
  The candidate never forces on-line compaction; doing so could cause
  latency and disk spikes.
- Actual BlockExecutor integration test finalized a block successfully
  despite an injected cleanup hold. Original upstream block/state-pruning
  and evidence-gossip tests also passed.
- Full TEVRA node built using the pinned SDK and both review patches.
  Candidate Linux SHA256:
  a5e099a24b197b8984ab27b8f18e483e22371d3303a246689ecc81565c293470.
  Application and continuity Go tests passed.
- Four actual local tevrad processes on the scaled fresh chain admitted
  genuine signed staking transactions, reached equal voting power, kept
  finalizing with one node offline, stopped with half offline, and
  recovered. With positive min-retain-blocks, all reached block 35, full
  body base 19. After shutdown, all four actual stores still held block 1's
  header and commitment although the body was pruned; none advanced the
  sweep cursor while the time window was protected. No cleanup hold logged.
  Neither this short process test nor the time-scaled fixtures represent
  35 days of mainnet operation or independent external validators.

## Capacity / release gates

The preceding 28-day, 1-second-block scenario needs about 32 GB of raw
ML-DSA-65 signatures alone at four validators; the new additional lab
reclamation margin can keep some retired metadata longer. At 35 days of
1-second blocks the corresponding all-four-signature scenario is about
40 GB before any overhead. At nominal 3-second blocks, 1008000 blocks
are about 13.34 GB of raw signatures. This does not fit every 20 GB VPS
once application and database storage are counted. The sweep addresses
accumulation of expired retired metadata, not the irreducible valid
evidence or archive history. Measure sustained real usage and ensure
independent archival availability, storage headroom and compaction plan.
Do not reduce the evidence window or make a sole tiny VPS the archive.

Before enabling on a real review network, independent review is needed
for all pruning and proof paths including light-client evidence, altered
validator sets, state-sync snapshots, retention parameter increases,
rollback/recovery, corruption, and all database backends. New cleanup is
disabled on the existing public chain. Original genesis and ordinary
build remain untouched. No change to public binary is implied by these
files; all source here remains in the review directory.

## Reproduce

From the exact TEVRA source preview core, with Go 1.26.11, Python 3.11+,
and this review and the preceding fast-evidence review directory:

    bash reproduce.sh /path/to/TEVRA-source-checkout
    bash reproduce.sh /path/to/TEVRA-source-checkout --full

The script copies the pinned module to an isolated temporary directory and
applies the preceding evidence relay patch and this candidate storage hook.
The optional full lab builds the node, runs application tests, starts only
localhost synthetic validators, stops them, and checks their disposable
blockstores. It never opens a production node home. All test keys are
synthetic, ephemeral, and not included in the repository.
