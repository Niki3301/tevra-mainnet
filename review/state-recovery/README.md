# TEVRA archive-to-state recovery rehearsal

This is a local, review-only recovery command for the synthetic chain
`tevra-archive-lab-1` (initial height 1). It does not open a network connection,
change a running service, load a validator key, or transfer funds.

## Design

The input is the original exact genesis and the normalized archival history
collected by `review/distributed-archive`. The user independently pins the
genesis SHA-256, first block hash, and a final committed header at H+1.
The H+1 header authenticates the **post-state of H**; merely comparing
`/status.latest_app_hash` with that value is incorrect because the status
field refers to the previous application's state.

The command creates new staged LevelDBs for the Cosmos SDK application,
CometBFT state and blockstore. It performs the standard empty-store genesis
handshake/InitChain, checks the first block anchor, validates each block's
internal hashes and protobuf part-set commitment, verifies canonical ML-DSA-65
commits with the **replayed** active validator set, and uses the original
CometBFT BlockExecutor to validate and execute blocks from height 1 through H.
All state, consensus parameters, transaction execution results and validator
updates come from the original application, not an archive's balances or
claimed validator sets. Each following signed header must match the preceding
executed state; the final checkpoint is verified but not executed.

When the entire range succeeds and application, state and block DB heights
agree, it publishes the new directory. No existing directory is overwritten.
Failed checks delete the staging directory during normal process exit.
This is not a guarantee of filesystem crash durability.

The lab refuses vote-extension-enabled or evidence-containing blocks rather
than claiming unsupported replay coverage. Inputs are limited to 256 heights,
16 MiB genesis and 4 MiB per archived response.

## Test

```sh
bash review/state-recovery/reproduce.sh .
```

With Go 1.26.11 and Python 3.11+, the script builds the original pinned core and
the two separate review utilities, then creates four local test nodes with
unique disposable keys. Three join through real staking transactions; all four
have equal voting power. A signed 3 TEV bank transfer is committed. A historical
range is collected from all four nodes' actual RPCs, then the original nodes are
stopped. Three HTTP replicas supply disjoint sections; a fourth is corrupt,
and then unavailable. The verified archive is replayed without any original
node home, signer or application database.

The test initializes one separate **non-voting** observer with its own fresh
key and copies only the restored public-chain databases and genesis into its
temporary home. It checks the native RPC block ID, ABCI post-state hash, all
four actual account balances, supply, historical validators and zero voting
power, then confirms it does not produce blocks alone. Forged signatures,
modified transaction bodies, a missing block, wrong genesis and wrong final
checkpoint are rejected without publishing a usable restore. The test stops
every process and removes the temporary homes. All funds are synthetic.

## Limitations and production next steps

The replay recovers the application, consensus state and blockstore, not the
historical transaction index or private wallet/validator keys. It has not been
run against the live mainnet. Production needs more comprehensive review,
real chain archival availability, verified independent checkpoints, storage and
resource measurements, transaction index rebuilding if required, unsupported
evidence/extension handling, and safe separate backup of operator signing
state. Never start a second active signer with the same validator key. Recovery
of public state does not create independent validators or prove a monetary value.
