# TEVRA 1.0 — initial mainnet participant kit

TEVRA is an experimental independent Cosmos SDK / CometBFT network. The first public mainnet is running with **one voting validator**, not a decentralized or independently audited network. TEV has no established monetary value. Do not send real funds, buy tokens, or rely on it for financial services. This kit is for verification and network participation, not investment.

- Chain ID: `tevra-mainnet-1`
- Total genesis supply: 27,890,458 TEV (6 decimals)
- Initial validator self-delegation: 1,000 TEV; remaining 27,889,458 TEV in founder-controlled reserve (public genesis). No claim of fair or dispersed distribution yet.
- Genesis: [download](https://columbia-copal30387.my-vm.work:38446/genesis.json)
- [Live status](https://columbia-copal30387.my-vm.work:38446/api/health) · [Bootstrap](https://columbia-copal30387.my-vm.work:38446/node-bootstrap.json)
- ML-DSA-65 signing is included; comprehensive post-quantum resistance has not been independently established.

## Download

Release packages: [GitHub Releases](https://github.com/Niki3301/tevra-mainnet/releases). Verify SHA-256 before installation. Android ARM64 wallet is a locally verifying nonvoting node. Install only the release signed with the documented certificate; never share your recovery data.

## Linux x86_64 observer (no staking, no administrator privileges)
Verify the supplied archive/checksums; obtain the expected hashes through a trusted independent channel. The binary is a preview release, not verified by an external auditor. Review it in an isolated non-root account.
```sh
sha256sum -c SHA256SUMS
python3 setup-observer.py
~/.tevra-mainnet-observer/tevrad start --home ~/.tevra-mainnet-observer/node
```
In another terminal:
```sh
python3 verify-observer.py
```

The observer independently verifies consensus and synchronizes using P2P on port 37856. RPC is loopback-only. For optional inbound P2P, start a fresh setup using `--inbound` and allow only TCP 37856 on your firewall; do not expose RPC. Keep existing data; do not delete/reinitialize if synchronization is slow.

Joining as observer does not give voting power or rewards. A separate verified validator onboarding, security audit and agreed governance process are required before moving voting power. Report only public node ID, synchronized block/hash, and public wallet address. Never disclose seeds, encrypted vaults, passwords, private validator keys or host credentials.

## Community pilot (proposed; no payouts yet)
A small initial group of up to 100 verified participants may receive 10 TEV each from the reserve for useful participation after a safe distribution process is approved. No paid purchases, no airdrop for mere address creation, no investment promise; reward only independently verified work, one participant per pilot allocation, no automatic payments. The owner signs individual transfers. Real-money use should wait for external review.  

## Open-source release — experimental preview

The complete node application and build instructions are now available in [BUILD.md](BUILD.md) and [core/](core/). Use the immutable source release `v1.0.0-source-preview`. The Linux reference build was reproduced byte-for-byte in two checkout paths; see [BUILD-VERIFICATION.md](BUILD-VERIFICATION.md). The existing genesis and live network remain unchanged. See [SECURITY.md](SECURITY.md) and the [evidence retention review](review/evidence-window.md). The active chain remains an experimental single-operator preview; independent validators and audit are pending.

## Independent validator onboarding

See [operator guide](operator/VALIDATOR-ONBOARDING.md) and [verification report](operator/PROOF-VERIFICATION.md). Source-built node setup and a four-process native validator admission/failover rehearsal passed; an off-chain wallet control proof and four-operator review-testnet genesis coordinator are available. The current network remains a single-validator preview. No actual independent validator or new review-testnet deployment is claimed.
