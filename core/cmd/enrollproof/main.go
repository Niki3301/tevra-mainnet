// SPDX-License-Identifier: Apache-2.0
// Standalone, off-chain validator enrollment proof. Never broadcasts a tx.
package main

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/cosmos/cosmos-sdk/codec"
	codectypes "github.com/cosmos/cosmos-sdk/codec/types"
	cryptocodec "github.com/cosmos/cosmos-sdk/crypto/codec"
	"github.com/cosmos/cosmos-sdk/crypto/keyring"
	"github.com/cosmos/cosmos-sdk/crypto/keys/mldsa65"
	"github.com/cosmos/cosmos-sdk/types/bech32"
	"github.com/cosmos/cosmos-sdk/types/tx/signing"
)

const chain = "tevra-mainnet-1"
const genesis = "736a968a56cab67d98e3fdda0a9f33d066cd019af692962c566cbfd9d6f6bb2c"
const prefix = "TEVRA-VALIDATOR-ENROLLMENT-V1\n"

type Request struct {
	Domain                string `json:"domain"`
	Chain                 string `json:"chain"`
	Genesis               string `json:"genesis_sha256"`
	Nonce                 string `json:"nonce"`
	Issued                int64  `json:"issued_unix"`
	Expires               int64  `json:"expires_unix"`
	Wallet                string `json:"wallet"`
	NodeID                string `json:"node_id"`
	ConsensusPubkeySHA256 string `json:"consensus_pubkey_sha256"`
	Height                int64  `json:"height"`
	BlockHash             string `json:"block_hash"`
}

type Proof struct {
	Request   Request `json:"request"`
	PublicKey []byte  `json:"public_key_ml_dsa_65"`
	Signature []byte  `json:"signature_ml_dsa_65"`
}

func validHex(s string, n int) bool {
	if len(s) != 2*n || s != strings.ToLower(s) {
		return false
	}
	_, e := hex.DecodeString(s)
	return e == nil
}
func (r Request) validate(now time.Time) error {
	if r.Domain != "tevra-validator-enrollment-v1" || r.Chain != chain || r.Genesis != genesis {
		return errors.New("wrong enrollment domain or genesis")
	}
	if !validHex(r.Nonce, 32) || !validHex(r.NodeID, 20) || !validHex(r.ConsensusPubkeySHA256, 32) || !validHex(r.BlockHash, 32) || r.Height < 1 {
		return errors.New("invalid request identifiers")
	}
	hrp, dat, e := bech32.DecodeAndConvert(r.Wallet)
	if e != nil || hrp != "tev" || len(dat) != 20 {
		return errors.New("invalid wallet address")
	}
	if r.Issued <= 0 || r.Expires <= r.Issued || r.Expires-r.Issued > 3600 || now.Unix() < r.Issued-60 || now.Unix() > r.Expires {
		return errors.New("challenge expired or invalid time window")
	}
	return nil
}
func (r Request) payload() []byte { b, _ := json.Marshal(r); return append([]byte(prefix), b...) }
func wallet(pk []byte) (string, error) {
	if len(pk) != 1952 {
		return "", errors.New("invalid ML-DSA-65 public key length")
	}
	p := mldsa65.PubKey{Key: pk}
	return bech32.ConvertAndEncode("tev", p.Address())
}
func verify(want Request, p Proof, now time.Time) error {
	if e := want.validate(now); e != nil {
		return e
	}
	if p.Request != want {
		return errors.New("proof does not match the reviewer-issued challenge")
	}
	addr, e := wallet(p.PublicKey)
	if e != nil || addr != want.Wallet {
		return errors.New("signature public key does not match requested wallet")
	}
	pk := mldsa65.PubKey{Key: p.PublicKey}
	if !pk.VerifySignature(want.payload(), p.Signature) {
		return errors.New("proof signature invalid")
	}
	return nil
}
func readJSON(path string, dst any) error {
	f, e := os.Open(path)
	if e != nil {
		return e
	}
	defer f.Close()
	b, e := io.ReadAll(io.LimitReader(f, 32769))
	if e != nil || len(b) > 32768 {
		return errors.New("invalid JSON file size")
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if e = dec.Decode(dst); e != nil {
		return e
	}
	var extra any
	if e = dec.Decode(&extra); e != io.EOF {
		return errors.New("unexpected trailing data")
	}
	return nil
}
func writeJSON(path string, v any) error {
	f, e := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		return e
	}
	defer f.Close()
	enc := json.NewEncoder(f)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}
func main() {
	if e := run(os.Args[1:]); e != nil {
		fmt.Fprintln(os.Stderr, e)
		os.Exit(1)
	}
}
func run(a []string) error {
	if len(a) == 0 {
		return errors.New("usage: enrollproof issue|sign|verify [flags]")
	}
	f := flag.NewFlagSet(a[0], flag.ContinueOnError)
	switch a[0] {
	case "issue":
		addr := f.String("wallet", "", "candidate public wallet")
		id := f.String("node-id", "", "candidate P2P node ID")
		pk := f.String("consensus-key-sha256", "", "SHA256 of raw candidate consensus pubkey")
		height := f.Int64("height", 0, "reviewer-sampled confirmed block height")
		hash := f.String("block-hash", "", "reviewer-sampled block hash")
		out := f.String("out", "challenge.json", "new challenge file")
		if e := f.Parse(a[1:]); e != nil {
			return e
		}
		nonce := make([]byte, 32)
		if _, e := rand.Read(nonce); e != nil {
			return e
		}
		now := time.Now()
		r := Request{"tevra-validator-enrollment-v1", chain, genesis, hex.EncodeToString(nonce), now.Unix(), now.Add(30 * time.Minute).Unix(), *addr, strings.ToLower(*id), strings.ToLower(*pk), *height, strings.ToLower(*hash)}
		if e := r.validate(now); e != nil {
			return e
		}
		return writeJSON(*out, r)
	case "sign":
		home := f.String("home", "", "existing local encrypted tevrad node/keyring home")
		name := f.String("key", "", "local operator key name")
		in := f.String("challenge", "challenge.json", "reviewer-issued challenge")
		out := f.String("out", "proof.json", "new output proof (public data only)")
		if e := f.Parse(a[1:]); e != nil {
			return e
		}
		if *home == "" || *name == "" {
			return errors.New("--home and --key required")
		}
		var r Request
		if e := readJSON(*in, &r); e != nil {
			return e
		}
		if e := r.validate(time.Now()); e != nil {
			return e
		}
		reg := codectypes.NewInterfaceRegistry()
		cryptocodec.RegisterInterfaces(reg)
		kr, e := keyring.New("tevra", keyring.BackendFile, *home, os.Stdin, codec.NewProtoCodec(reg))
		if e != nil {
			return e
		}
		rec, e := kr.Key(*name)
		if e != nil {
			return e
		}
		pub, e := rec.GetPubKey()
		if e != nil {
			return e
		}
		pk, ok := pub.(*mldsa65.PubKey)
		if !ok {
			return errors.New("operator key is not ML-DSA-65")
		}
		addr, e := wallet(pk.Key)
		if e != nil || addr != r.Wallet {
			return errors.New("challenge wallet does not match local operator key")
		}
		sig, p, e := kr.Sign(*name, r.payload(), signing.SignMode_SIGN_MODE_DIRECT)
		if e != nil {
			return e
		}
		if !p.Equals(pk) {
			return errors.New("unexpected signing key")
		}
		proof := Proof{r, pk.Key, sig}
		if e = verify(r, proof, time.Now()); e != nil {
			return e
		}
		return writeJSON(*out, proof)
	case "verify":
		in := f.String("challenge", "challenge.json", "reviewer's original challenge")
		pin := f.String("proof", "proof.json", "candidate proof")
		if e := f.Parse(a[1:]); e != nil {
			return e
		}
		var r Request
		var p Proof
		if e := readJSON(*in, &r); e != nil {
			return e
		}
		if e := readJSON(*pin, &p); e != nil {
			return e
		}
		if e := verify(r, p, time.Now()); e != nil {
			return e
		}
		fmt.Println("VALID WALLET CONTROL PROOF (not proof of independence or node control; consume nonce once)")
		return nil
	default:
		return errors.New("usage: enrollproof issue|sign|verify [flags]")
	}
}
