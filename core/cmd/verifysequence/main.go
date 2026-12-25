package main

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"github.com/cometbft/cometbft/crypto/mldsa65"
	cmtjson "github.com/cometbft/cometbft/libs/json"
	core "github.com/cometbft/cometbft/rpc/core/types"
	types "github.com/cometbft/cometbft/types"
	"os"
	"path/filepath"
)

func fail(v any) { fmt.Fprintln(os.Stderr, v); os.Exit(1) }
func read(path string, v any) error {
	b, e := os.ReadFile(path)
	if e != nil {
		return e
	}
	if len(b) > 4*1024*1024 {
		return fmt.Errorf("oversize proof")
	}
	var obj struct {
		Result json.RawMessage `json:"result"`
	}
	if e = json.Unmarshal(b, &obj); e != nil {
		return e
	}
	if len(obj.Result) == 0 {
		return fmt.Errorf("missing result")
	}
	return cmtjson.Unmarshal(obj.Result, v)
}
func main() {
	chain := flag.String("chain", "tevra-operators-testnet-1", "test chain")
	first := flag.Int64("first", 0, "trusted header height")
	last := flag.Int64("last", 0, "end height")
	hash := flag.String("hash", "", "trusted header hash")
	dir := flag.String("dir", "", "directory of public commit and validator JSON")
	flag.Parse()
	if *chain != "tevra-operators-testnet-1" && *chain != "tevra-native-continuity-testnet-1" {
		fail("testnet only")
	}
	anchor, e := hex.DecodeString(*hash)
	if e != nil || len(anchor) != 32 || *first < 1 || *last < *first || *last-*first > 10000 {
		fail("invalid anchor or range")
	}
	var prev *types.SignedHeader
	transitions := []map[string]any{}
	previousCount := 0
	for h := *first; h <= *last; h++ {
		var c core.ResultCommit
		var v core.ResultValidators
		if e = read(filepath.Join(*dir, fmt.Sprintf("%06d-commit.json", h)), &c); e != nil {
			fail(e)
		}
		if e = read(filepath.Join(*dir, fmt.Sprintf("%06d-validators.json", h)), &v); e != nil {
			fail(e)
		}
		if !c.CanonicalCommit || c.Header == nil || c.Commit == nil || c.Height != h || v.BlockHeight != h {
			fail(fmt.Sprintf("noncanonical or wrong height %d", h))
		}
		if e = c.SignedHeader.ValidateBasic(*chain); e != nil {
			fail(e)
		}
		if h == *first && !bytes.Equal(c.Header.Hash(), anchor) {
			fail("wrong trusted anchor")
		}
		if v.Count != v.Total || v.Count != len(v.Validators) || v.Count < 1 || v.Count > 100 {
			fail("incomplete or oversized validator set")
		}
		seen := map[string]bool{}
		for _, r := range v.Validators {
			if r == nil || r.VotingPower <= 0 {
				fail("invalid voting power")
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
		set := types.NewValidatorSet(v.Validators)
		if e = set.ValidateBasic(); e != nil {
			fail(e)
		}
		if !bytes.Equal(set.Hash(), c.Header.ValidatorsHash) {
			fail(fmt.Sprintf("validator hash mismatch %d", h))
		}
		if prev != nil {
			if !c.Header.LastBlockID.Equals(prev.Commit.BlockID) || !bytes.Equal(prev.Header.NextValidatorsHash, c.Header.ValidatorsHash) || !c.Header.Time.After(prev.Header.Time) {
				fail(fmt.Sprintf("broken adjacent trust chain %d", h))
			}
		}
		if e = set.VerifyCommit(*chain, c.Commit.BlockID, h, c.Commit); e != nil {
			fail(fmt.Sprintf("commit %d: %v", h, e))
		}
		if previousCount != v.Count {
			transitions = append(transitions, map[string]any{"height": h, "validators": v.Count, "total_power": set.TotalVotingPower()})
			previousCount = v.Count
		}
		p := c.SignedHeader
		prev = &p
	}
	out := map[string]any{"verified": true, "chain": *chain, "trusted_height": *first, "verified_through": *last, "blocks_verified": *last - *first + 1, "final_hash": fmt.Sprintf("%X", prev.Header.Hash()), "validator_transitions": transitions, "method": "adjacent hash links, next validator set hash, ML-DSA-65 CometBFT commits; anchored offline proof, not full light client", "testnet": true}
	b, _ := json.MarshalIndent(out, "", "  ")
	fmt.Println(string(b))
}
