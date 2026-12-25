# Evidence retention review — proposal only

The active tevra-mainnet-1 genesis specifies:
- staking.params.unbonding_time = 1814400s (21 days)
- consensus.params.evidence.max_age_duration = 172800000000000 ns (48 hours)
- max_age_num_blocks = 100000

CometBFT v0.40.0 regards an infraction as expired only when BOTH age thresholds
are exceeded. Its evidence reactor also uses the block limit when deciding
whether to send evidence to a peer. Under normal block production these
thresholds can let evidence expire while unbonding is still in progress.

Candidate parameters for a **separate test environment**:
- evidence.max_age_duration: 2419200000000000 ns (28 days)
- evidence.max_age_num_blocks: 806400 (28 days at a nominal 3-second interval)
- unbonding_time: unchanged, 21 days.

This is not a committed chain update. These values require retention and
resource-load verification; tune block history and storage for the actual
measured block cadence. A coordinated audited state migration would be needed
to apply changes to an existing chain. Do not edit the live genesis.

For the next independently operated test network, propose at least four
independent operators with equal initial bonded power (25% each) and different
failure domains. An operator has no more than one vote-share allocation in the
pilot, but Sybil-resistance and persistent identity governance remain unresolved.
A founder-held liquid reserve is not bonded voting power today but makes future
concentration possible. Publish the exact allocation, use independently
controlled reserves and approve distribution separately. No transfers are
authorized by this proposal.

Source references:
- https://github.com/cometbft/cometbft/blob/v0.40.0/evidence/verify.go
- https://github.com/cometbft/cometbft/blob/v0.40.0/evidence/reactor.go

## Rehearsal completed

See [the lab-only migration and two reproducible four-node test runs](evidence-migration/README.md). No live chain change has been made.

## Fast-block relay and history review

See [the tested candidate relay patch, real full-node lab, archive guard, and capacity scenarios](fast-evidence-retention/README.md). The pinned upstream body-pruning implementation preserves evidence headers and validator history in the tested scenarios; retained expired metadata still needs a reviewed reclamation solution. No production changes.

## Bounded retired metadata reclamation laboratory

See [the lab-only storage cleanup patch and verified tests](evidence-reclamation/README.md): actual LevelDB restart, bounded cleanup, preserved valid PQ evidence, and four full nodes with positive body pruning. No production reclamation is enabled.
