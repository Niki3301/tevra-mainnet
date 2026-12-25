# Validator enrollment verification report
25 December 2026 — isolated laboratory.

- Source daemon SHA256: 0f267e76774a41771f5f587cb2a125ceebba76dc3ae931865e68953dc9fe1809
- Four local node processes; separate generated test-only ML-DSA-65 wallet
  and consensus keys. Three native create-validator transactions and three
  self-delegation increases succeeded. Actual voting powers 1000/1000/1000/1000.
- Three surviving local nodes continued finalizing blocks after the bootstrap
  process stopped. Restoring bootstrap matched the history. Two processes
  down: halted. Restoring quorum: same history and new blocks.
- Review-testnet coordinator made a separate, valid four-gentx genesis
  (4800 synthetic test TEV, 28-day evidence / 21-day unbonding); a repeated
  operator gentx was rejected before output. No external operator enrolled.
- Off-chain wallet proof verified from a real encrypted local file keyring.
  Changed request/height, changed nonce, wrong chain and expiration rejected.
  All temporary synthetic keys removed. The proof does not establish
  independent operator identity or control of a node.
- Active network genesis and real user reserve were not accessed or changed.
