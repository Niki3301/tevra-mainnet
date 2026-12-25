package main

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	circlml "github.com/cloudflare/circl/sign/mldsa/mldsa65"
	"github.com/cloudflare/circl/sign/slhdsa"
	sdk "github.com/cosmos/cosmos-sdk/types"
	authtypes "github.com/cosmos/cosmos-sdk/x/auth/types"
	"os"
	mod "tevra/x/continuity"
	s "tevra/x/continuity/state"
)

type signer struct {
	key  s.Key
	sign func([]byte) []byte
}

func must(e error) {
	if e != nil {
		panic(e)
	}
}
func ml() signer {
	p, k, e := circlml.GenerateKey(rand.Reader)
	must(e)
	return signer{s.Key{Alg: s.MLDSA65, Pub: p.Bytes()}, func(b []byte) []byte {
		sig := make([]byte, circlml.SignatureSize)
		must(circlml.SignTo(k, b, []byte("TEVRA-CONTINUITY"), true, sig))
		return sig
	}}
}
func slh() signer {
	p, k, e := slhdsa.GenerateKey(rand.Reader, slhdsa.SHA2_192s)
	must(e)
	q, e := p.MarshalBinary()
	must(e)
	return signer{s.Key{Alg: s.SLH192, Pub: q}, func(b []byte) []byte {
		sig, e := slhdsa.SignRandomized(&k, rand.Reader, slhdsa.NewMessage(b), []byte("TEVRA-CONTINUITY"))
		must(e)
		return sig
	}}
}

type account struct {
	id   s.ID
	hot  signer
	cold [3]signer
	reg  mod.Registration
}

func cs(w account, i int, b []byte) s.Approval {
	return s.Approval{Index: uint8(i), Signature: w.cold[i].sign(b)}
}
func reg() account {
	w := account{hot: ml(), cold: [3]signer{slh(), slh(), slh()}}
	keys := [3]s.Key{w.cold[0].key, w.cold[1].key, w.cold[2].key}
	b := s.RegistrationBytes(w.hot.key, keys)
	w.id = s.AccountID(w.hot.key, keys)
	w.reg = mod.Registration{Hot: w.hot.key, Cold: keys, Proofs: s.Auth{Hot: w.hot.sign(b), Cold: []s.Approval{cs(w, 0, b), cs(w, 1, b), cs(w, 2, b)}}}
	return w
}
func enc(v any) string { b, e := json.Marshal(v); must(e); return base64.StdEncoding.EncodeToString(b) }
func it(w account, a s.Action, n uint64) s.Intent {
	return s.Intent{Chain: s.Chain, Account: w.id, Nonce: n, Expires: 1000, Action: a}
}
func env(i s.Intent, a s.Auth) string { return enc(mod.Envelope{Intent: &i, Authorization: &a}) }
func main() {
	if len(os.Args) != 2 {
		panic("synthetic recipient required")
	}
	cfg := sdk.GetConfig()
	cfg.SetBech32PrefixForAccount("tev", "tevpub")
	alice, bob := reg(), reg()
	out := map[string]any{"alice": fmt.Sprintf("%X", alice.id), "bob": fmt.Sprintf("%X", bob.id), "alice_registration": enc(alice.reg), "bob_registration": enc(bob.reg), "escrow": authtypes.NewModuleAddress(mod.Name).String()}
	fast := it(alice, s.Fast, 0)
	fast.Amount = 20 * s.Unit
	fast.Recipient = bob.id
	out["fast"] = env(fast, s.Auth{Hot: alice.hot.sign(s.Bytes(fast))})
	altered := fast
	altered.Amount = 21 * s.Unit
	out["tampered"] = env(altered, s.Auth{Hot: alice.hot.sign(s.Bytes(fast))})
	reserve := it(alice, s.Reserve, 1)
	reserve.Recipient = bob.id
	reserve.Amount = 50 * s.Unit
	data := s.Bytes(reserve)
	out["reserve"] = env(reserve, s.Auth{Hot: alice.hot.sign(data), Cold: []s.Approval{cs(alice, 0, data)}})
	cancel := it(alice, s.Cancel, 0)
	cancel.Target = s.IntentID(reserve)
	data = s.Bytes(cancel)
	out["cancel"] = env(cancel, s.Auth{Cold: []s.Approval{cs(alice, 1, data)}})
	withdraw := it(alice, s.Withdraw, 2)
	withdraw.ExternalRecipient = os.Args[1]
	withdraw.Amount = 30 * s.Unit
	data = s.Bytes(withdraw)
	out["withdraw_no_cold"] = env(withdraw, s.Auth{Hot: alice.hot.sign(data)})
	out["withdraw"] = env(withdraw, s.Auth{Hot: alice.hot.sign(data), Cold: []s.Approval{cs(alice, 2, data)}})
	out["release"] = enc(mod.Envelope{Settle: &mod.Settlement{Account: alice.id, Target: s.IntentID(withdraw), External: true}})
	out["release_wrong_mode"] = enc(mod.Envelope{Settle: &mod.Settlement{Account: alice.id, Target: s.IntentID(withdraw), External: false}})
	freeze := it(alice, s.Freeze, 1)
	data = s.Bytes(freeze)
	out["freeze"] = env(freeze, s.Auth{Cold: []s.Approval{cs(alice, 0, data), cs(alice, 2, data)}})
	newHot := slh()
	rotate := it(alice, s.Rotate, 2)
	rotate.NewHot = newHot.key
	data = s.Bytes(rotate)
	out["rotate"] = env(rotate, s.Auth{Cold: []s.Approval{cs(alice, 1, data), cs(alice, 2, data)}, NewHotProof: newHot.sign(data)})
	post := it(alice, s.Fast, 0)
	post.Epoch = 1
	post.Amount = 1 * s.Unit
	post.Recipient = bob.id
	data = s.Bytes(post)
	out["post_bad"] = env(post, s.Auth{Hot: alice.hot.sign(data)})
	out["post"] = env(post, s.Auth{Hot: newHot.sign(data)})
	b, e := json.Marshal(out)
	must(e)
	fmt.Println(string(b))
}
