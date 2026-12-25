# Security and deployment status

This is experimental software. The existing public chain has one voting
validator, and the founder reserve concentration could control future staking.
Treat it as a preview network, not a decentralized financial system; no token
monetary value or independent audit is established.

Please report technical weaknesses without sending private keys, recovery
phrases, host credentials, wallet vaults, or sensitive exploit details in public
issues. Contact the project owner privately before publishing a vulnerability
that would put an active network at risk.

Known review priorities:
- independent operators, voting power concentration, separate failure domains;
- evidence expiration versus the 21-day unbonding period (see review/evidence-window.md);
- consensus app upgrades, resource pressure, replay and fee behavior;
- IBC is disabled in the active genesis; interoperability must not be assumed;
- ML-DSA-65 signatures do not make P2P, dependencies, recovery or the entire
  stack quantum-secure. No production-grade audit is claimed.

Do not modify or replace the active network genesis, use testnet helper commands
on production state, or expose administrative RPC. No live keys or user vaults
are part of this source release.
