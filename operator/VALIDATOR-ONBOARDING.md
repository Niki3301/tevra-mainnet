# TEVRA independent operator onboarding (technical preview)

**No funds or monetary value are promised.** The current chain
`tevra-mainnet-1` is a single-operator preview. The exact public genesis and
network are unchanged. The source-built Linux daemon is reproducible; an
independent audit, public validators and final governance remain outstanding.

## 1. Start an independently controlled observer

Use the tagged [source release](https://github.com/Niki3301/tevra-mainnet/releases/tag/v1.0.0-source-preview)
and [build procedure](../BUILD.md). From a separate non-root host:
```sh
./build.sh
python3 setup-observer-source.py --binary ./build/tevrad
~/.tevra-mainnet-source-observer/tevrad start --home ~/.tevra-mainnet-source-observer/node
```

RPC stays on loopback. Keep the node's private consensus and P2P keys local,
and use firewall protection and one host per operator/failure domain.
Run `python3 verify-observer.py` against the sampled public block and check
that the node has caught up. Share only public node ID, synchronized block
height/hash, public address, raw consensus public-key digest, and whether an
independent host is available. The project will verify the live P2P identity
and block hash independently; a copied screenshot is not enough.
The workspace used for the previous source review could not route to the public
P2P port, so independent external synchronization has not yet been established.

## 2. Prove control of a fresh operator wallet (off-chain, no transaction)

As an optional handshake, create a NEW dedicated operator wallet on the
operator's own computer using their encrypted file keyring:

```sh
NODE="$HOME/.tevra-mainnet-source-observer/node"
BIN="$HOME/.tevra-mainnet-source-observer/tevrad"
"$BIN" keys add operator --keyring-backend file --key-type ml_dsa_65 --home "$NODE"
"$BIN" keys show operator -a --keyring-backend file --home "$NODE"
"$BIN" comet show-node-id --home "$NODE"
"$BIN" comet show-validator --home "$NODE" | python3 -c 'import json,base64,hashlib,sys; p=json.load(sys.stdin); assert p["@type"]=="/cosmos.crypto.mldsa65.PubKey"; print(hashlib.sha256(base64.b64decode(p["key"],validate=True)).hexdigest())'
```

Keep the mnemonic, password, keyring, node/validator key files and signing
state offline/local. Never use an existing personal or reserve wallet.
Never provide any private key to the project. Operator wallet address and
consensus-key material must be distinct; validator signing keys must never
be run simultaneously in two processes.

The `enrollproof` utility (source in `core/cmd/enrollproof`) signs a
domain-separated, short-lived ML-DSA-65 challenge that cannot be a TEVRA
payment transaction. Build it from this checkout:

```sh
(cd core && CGO_ENABLED=0 GOTOOLCHAIN=local go build -buildvcs=false -mod=readonly -trimpath -o ../build/enrollproof ./cmd/enrollproof)
```

The reviewer creates a fresh challenge from a public block sampled
independently, as follows (replace the uppercase placeholders with verified
public data; no real user wallet is specified in this guide):

```sh
./build/enrollproof issue --wallet WALLET --node-id NODE_ID --consensus-key-sha256 CONSENSUS_PUBKEY_SHA256 --height HEIGHT --block-hash BLOCK_HASH --out challenge.json
```

The operator checks the entire challenge, verifies the block/hash and node ID
on their own node, then runs locally:

```sh
./build/enrollproof sign --home "$NODE" --key operator --challenge challenge.json --out proof.json
```

Share ONLY proof.json (public request, public key and signature). The reviewer
uses the original challenge, not a challenge supplied by the candidate:
```sh
./build/enrollproof verify --challenge challenge.json --proof proof.json
```
The nonce is single use and expires in 30 minutes. Record it as consumed after
successful verification. A valid wallet proof is not proof of node ownership,
independent operation, unique identity or entitlement to rewards. The reviewer
must separately confirm node identity, actual P2P interaction, service
uptime and independent control of infrastructure; do not request credentials.

## 3. Cooperative review testnet before real validator activation

We will coordinate **four independently controlled operators** with equal
starting voting power (25% each). A clean separate network has chain ID
`tevra-open-review-1`, 28-day evidence duration, 21-day unbonding, fixed
test supply 4800 TEV, 1200 test TEV per operator and 1000 test TEV
self-delegation per validator. All test tokens are synthetic with no value;
do not send any mainnet funds. There is NO active testnet genesis or
operator set until four operators explicitly agree.

Each operator independently prepares a NEW review node home, new encrypted
wallet, new validator and P2P keys; do not reuse mainnet keys:

```sh
NODE="$HOME/.tevra-open-review-1"
./build/tevrad init MY_MONIKER --chain-id tevra-open-review-1 --consensus-key-algo ml_dsa_65 --home "$NODE"
./build/tevrad keys add operator --keyring-backend file --key-type ml_dsa_65 --home "$NODE"
./build/tevrad keys show operator -a --keyring-backend file --home "$NODE"
```

The coordinator accepts exactly four distinct public review addresses in a
JSON array `operators.json`. Build a fresh common skeleton (do not reuse
existing mainnet state):

```sh
python3 operator/review-genesis.py --binary ./build/tevrad --operators operators.json --output review-base.json
sha256sum review-base.json
```

Each operator verifies the same base digest and allocation, places that exact
file in their **new review home only**, and creates an independently signed
genesis transaction. Replace PUBLIC_IP with that operator's own public IP.
Choose separate hosts and coordinate port 37856:

```sh
cp review-base.json "$NODE/config/genesis.json"
./build/tevrad genesis gentx operator 1000000000utev --chain-id tevra-open-review-1 --keyring-backend file --ip PUBLIC_IP --p2p-port 37856 --home "$NODE"
```

Each operator returns only the generated signed gentx JSON, which contains no
private keys. Coordinator:
```sh
python3 operator/review-genesis.py --binary ./build/tevrad --operators operators.json --base review-base.json --gentx op1.json op2.json op3.json op4.json --output review-final.json
sha256sum review-final.json
```

This tool checks all four wallets, staking amounts, ML-DSA-65 key types,
distinct keys and node IDs, supply, evidence window and SDK genesis validation.
It has no SSH, transfer, deployment or server-start action.

All operators must independently inspect and validate the **final digest**,
agree on a start time, and configure their review node P2P listeners and
persistent peers from the four public signed gentx memos. Keep RPC loopback,
API disabled, monitor storage and evidence retention. Start only after every
operator has agreed on the exact final genesis and is ready. Test quorums,
one operator offline, two disconnected, state catchup, transaction checks and
evidence/retention. Report confirmed independent node IDs and block hashes.

## 4. Existing preview network transition (not yet executed)

Current mainnet supports native validator registration. We tested on a separate
four-process network: one initial 1000-TEV validator, three 100-TEV new validators,
then individual self-delegation increases to 1000 TEV each. The four equal
voting powers were 25% each. Disconnecting the initial validator did not halt
production; disconnecting two safely stalled; restoring them recovered.
See [lab result](validator-admission-lab.json). The balances are synthetic.

Before any actual activation, verify the live validator set, source hash,
host availability, operator wallets, security review and evidence retention.
During admission, intermediate power concentrations may temporarily block
consensus if a high-power validator fails. Coordinate each change only after
all peers have caught up; no simultaneous unsupervised changes. An existing
founder-held liquid reserve still allows future concentration of stake;
equal observed bonded powers alone are NOT a guarantee of decentralized control.
A separate governance/treasury plan and an audited consensual evidence-parameter
upgrade are required. No funds, reward allocation, staking order or wallet
transaction is authorized by this guide.

The immutable live genesis cannot be edited or replaced. No production
parameters were modified by this release.
