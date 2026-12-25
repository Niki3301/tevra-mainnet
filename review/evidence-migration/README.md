# Evidence retention migration rehearsal (LAB ONLY)

This is **not a production upgrade**, not an independent audit and not an
instruction to replace the live genesis. The current public preview has
48 hours/100000 blocks evidence age and 21 days unbonding. CometBFT expires
evidence when **both** age limits have been exceeded. At higher block rates
the original limits can permit expiry while funds are still unbonding.
The proposed limits are 28 days/806400 blocks, retaining 21 days unbonding.

## Actual four-process rehearsal

Using the reproducible source-preview Linux binary (SHA256
`0f267e76774a41771f5f587cb2a125ceebba76dc3ae931865e68953dc9fe1809`),
four synthetic validators first committed a 3 TEV transfer and a 10 TEV
unbonding entry. All processes stopped; the candidate binary resumed
the same chain, stores and signing state. It updated only the two age
fields at block 21; CometBFT's RPC confirmed the old values at height 20
and the new values at height 22. All four nodes preserved genesis bytes,
the earlier history, liquid balances and the pending unbonding entry.
Their post-upgrade block and application hash matched. A later real signed
payment committed at height 27, and after one node restarted agreement was
verified at 29. A second clean-copy run also passed, producing the exact
same Linux candidate SHA256
`216ea750cea5b30e57645eabab2e7cb9b9c8b0d7025973cf4aa4b1614e3673b7`.
The JSON result has synthetic public addresses and block
hashes, never private keys. The candidate activates **only** on the exact
synthetic chain `tevra-evidence-migration-lab-1` at height 21.

Also tested in memory: a fresh PQ key and the pinned CometBFT verifier
validate conflicting ML-DSA-65 votes; altered signatures, wrong chain ID
and wrong voting power are rejected. The expiration tests cover boundaries
of the block and time limits. This is signature/age validation, not a
full simulated 28-day on-chain slashing exercise.

## Reproduce from source

Use Go 1.26.11, Python 3.11+, an isolated Linux test computer, and at least
8 GB spare disk. No real wallet/validator keys or mainnet data.
Obtain the immutable tag `v1.0.0-source-preview` and this review directory.
The earlier node binary is built using the tag's build.sh.
Use the shell script here to copy the tagged core to a temporary directory,
insert the lab-only preblocker, build, run regression tests and launch
the four-process localhost test. The ports 48556–48620 must be free.
The candidate never takes a production genesis or a production activation height.
The published Go texts are intentionally outside core, so normal builds
keep the current chain behavior.

## Gates before any live activation

* Independent review of the proposed consensus transition, block retention,
  slashing and client trust assumptions. Review and test an explicit public
  activation height and chain ID; coordinate the exact reproducible binary
  with every voting operator. No unilateral environment-dependent rule.
* Verify archival block/validator history and disk growth. CometBFT requires
  historical header and validator data to verify evidence. The SDK's
  retention calculation uses the block window; a positive pruning setting
  is not proof of covering the time window at every block rate. Keep
  `min-retain-blocks=0` for lab/review nodes pending a verified time-aware
  retention policy. The 806400-block window alone is not sufficient proof
  of historical availability. The pinned evidence reactor also skips sending
  evidence once its block age exceeds the block window, even while the time
  test permits it. Fast block production needs a conservative, proven block
  cadence bound or an independently reviewed time-aware relay/retention
  improvement; do not activate this numeric proposal on that basis alone. At four ML-DSA-65 signatures (3309 bytes each)
  alone, 806400 blocks imply about 10.7 GB of raw commit signatures before
  headers, transactions, indexes, duplicated data and database overhead.
  This matters on the current small VPS. The lab does not measure real
  28-day storage usage or restore already-pruned history.
* Keep the existing genesis immutable. Take cold, verified backups of
  application and consensus stores and validator signing state; do not
  copy or reuse a live signing key on another running process. Establish
  a recovery procedure that never rolls signing state backward or runs two
  signers for one validator. If synchronization fails, stop and investigate;
  never reset to a new genesis or force rollback.
* Verify bank supply, account nonces, all staking/unbonding balances,
  slashing signing information, known historical block hashes, and correct
  RPC/client verification before and after the activation. Rehearse
  rollback decisions before consensus activation; after activation an old
  executable is not a safe fallback.
* No independent operator or actual live evidence-policy change is implied
  by this rehearsal. Real-value deployment remains review-gated.

Source release: https://github.com/Niki3301/tevra-mainnet/releases/tag/v1.0.0-source-preview
