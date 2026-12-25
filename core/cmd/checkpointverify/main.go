// Testnet checkpoint verifier using CometBFT's own signature and voting-power checks.
// Trust anchor must be obtained independently; a single trusted validator is not
// decentralization. Static checkpoint only, no validator-set rotation light client.
package main

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"github.com/cometbft/cometbft/crypto/mldsa65"
	cmtjson "github.com/cometbft/cometbft/libs/json"
	coretypes "github.com/cometbft/cometbft/rpc/core/types"
	cmttypes "github.com/cometbft/cometbft/types"
	"os"
)

func fail(e any) { fmt.Fprintln(os.Stderr, e); os.Exit(1) }
func read(path string, v any) error {
	b, e := os.ReadFile(path)
	if e != nil {
		return e
	}
	if len(b) > 4*1024*1024 {
		return fmt.Errorf("proof exceeds local limit")
	}
	var envelope struct {
		Result json.RawMessage `json:"result"`
	}
	if e = json.Unmarshal(b, &envelope); e != nil {
		return e
	}
	if len(envelope.Result) == 0 {
		return fmt.Errorf("missing result")
	}
	return cmtjson.Unmarshal(envelope.Result, v)
}
func main() {
	chain := flag.String("chain", "tevra-public-testnet-1", "trusted test chain")
	height := flag.Int64("height", 0, "trusted block height")
	hash := flag.String("hash", "", "independently trusted block hash hex")
	commitPath := flag.String("commit", "", "Comet RPC commit JSON")
	validatorsPath := flag.String("validators", "", "Comet RPC validators JSON")
	flag.Parse()
	if *chain != "tevra-public-testnet-1" && *chain != "tevra-pq-testnet-1" && *chain != "tevra-operators-testnet-1" {
		fail("testnet only")
	}
	anchor, e := hex.DecodeString(*hash)
	if e != nil || len(anchor) != 32 || *height < 1 {
		fail("trusted height and SHA-256 hash required")
	}
	var c coretypes.ResultCommit
	var v coretypes.ResultValidators
	if e = read(*commitPath, &c); e != nil {
		fail(e)
	}
	if e = read(*validatorsPath, &v); e != nil {
		fail(e)
	}
	if !c.CanonicalCommit || c.Header == nil || c.Commit == nil || c.Height != *height || v.BlockHeight != *height || !bytes.Equal(c.Header.Hash(), anchor) {
		fail("checkpoint mismatch or noncanonical commit")
	}
	if e = c.SignedHeader.ValidateBasic(*chain); e != nil {
		fail(e)
	}
	if v.Count != v.Total || v.Count != len(v.Validators) || v.Count < 1 || v.Count > 100 {
		fail("incomplete or oversized validator set")
	}
	seen := map[string]bool{}
	for _, r := range v.Validators {
		if r == nil || r.VotingPower <= 0 {
			fail("invalid validator")
		}
		if e = r.ValidateBasic(); e != nil {
			fail(e)
		}
		if _, ok := r.PubKey.(mldsa65.PubKey); !ok {
			fail("non-ML-DSA-65 validator")
		}
		key := string(r.Address)
		if seen[key] {
			fail("duplicate validator")
		}
		seen[key] = true
	}
	set := cmttypes.NewValidatorSet(v.Validators)
	if e = set.ValidateBasic(); e != nil {
		fail(e)
	}
	if !bytes.Equal(set.Hash(), c.Header.ValidatorsHash) {
		fail("validator set hash mismatch")
	}
	if e = set.VerifyCommit(*chain, c.Commit.BlockID, *height, c.Commit); e != nil {
		fail(e)
	}
	out := map[string]any{"verified": true, "chain": *chain, "height": *height, "block_hash": fmt.Sprintf("%X", anchor), "validator_set_hash": fmt.Sprintf("%X", set.Hash()), "validators": v.Total, "total_voting_power": set.TotalVotingPower(), "signature_policy": "ML-DSA-65; CometBFT >2/3 verification", "anchor": "externally trusted block hash", "testnet": true}
	b, _ := json.MarshalIndent(out, "", "  ")
	fmt.Println(string(b))
}
