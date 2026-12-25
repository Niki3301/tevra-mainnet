package continuity

import (
	"crypto/rand"
	"github.com/cloudflare/circl/sign/mldsa/mldsa65"
	"github.com/cloudflare/circl/sign/slhdsa"
	"testing"
	"time"
)

type signer struct {
	key  Key
	sign func([]byte) []byte
}

func ml(t *testing.T) signer {
	pk, sk, e := mldsa65.GenerateKey(rand.Reader)
	if e != nil {
		t.Fatal(e)
	}
	return signer{Key{MLDSA65, pk.Bytes()}, func(b []byte) []byte {
		s := make([]byte, mldsa65.SignatureSize)
		if e := mldsa65.SignTo(sk, b, []byte("TEVRA-CONTINUITY"), true, s); e != nil {
			t.Fatal(e)
		}
		return s
	}}
}
func cold(t *testing.T) signer {
	pk, sk, e := slhdsa.GenerateKey(rand.Reader, slhdsa.SHA2_192s)
	if e != nil {
		t.Fatal(e)
	}
	p, e := pk.MarshalBinary()
	if e != nil {
		t.Fatal(e)
	}
	return signer{Key{SLH192, p}, func(b []byte) []byte {
		s, e := slhdsa.SignRandomized(&sk, rand.Reader, slhdsa.NewMessage(b), []byte("TEVRA-CONTINUITY"))
		if e != nil {
			t.Fatal(e)
		}
		return s
	}}
}
func coldSig(s signer, j int, b []byte) Approval { return Approval{uint8(j), s.sign(b)} }

type wallet struct {
	id  ID
	hot signer
	rec [3]signer
}

func register(t *testing.T, l *Ledger, funds uint64) wallet {
	w := wallet{hot: ml(t), rec: [3]signer{cold(t), cold(t), cold(t)}}
	keys := [3]Key{w.rec[0].key, w.rec[1].key, w.rec[2].key}
	b := RegistrationBytes(w.hot.key, keys)
	auth := Auth{Hot: w.hot.sign(b), Cold: []Approval{coldSig(w.rec[0], 0, b), coldSig(w.rec[1], 1, b), coldSig(w.rec[2], 2, b)}}
	id, e := l.GenesisAccount(w.hot.key, keys, funds, auth)
	if e != nil {
		t.Fatal(e)
	}
	w.id = id
	return w
}
func intent(l *Ledger, w wallet, action Action) Intent {
	v, _ := l.View(w.id)
	n := v.RecoveryNonce
	if action == Fast || action == Reserve {
		n = v.HotNonce
	}
	return Intent{Chain: Chain, Account: w.id, Epoch: v.Epoch, Nonce: n, Expires: l.Height() + 100, Action: action}
}
func view(t *testing.T, l *Ledger, w wallet, balance, reserved uint64, frozen bool) {
	v, e := l.View(w.id)
	if e != nil || v.Balance != balance || v.Reserved != reserved || v.Frozen != frozen || !l.Conservation() {
		t.Fatalf("balance, frozen or conservation mismatch: %+v %v", v, e)
	}
}
func accept(t *testing.T, l *Ledger, i Intent, a Auth) ID {
	t.Helper()
	id, e := l.Apply(i, a)
	if e != nil {
		t.Fatalf("expected success %v: %v", i.Action, e)
	}
	if !l.Conservation() {
		t.Fatal("supply changed")
	}
	return id
}
func reject(t *testing.T, l *Ledger, i Intent, a Auth) {
	t.Helper()
	before, _ := l.View(i.Account)
	if _, e := l.Apply(i, a); e == nil {
		t.Fatalf("expected rejection %v", i.Action)
	}
	after, _ := l.View(i.Account)
	if before != after || !l.Conservation() {
		t.Fatal("rejected operation mutated state")
	}
}
func TestContinuityActualCryptography(t *testing.T) {
	start := time.Now()
	l := New()
	alice := register(t, l, 1000*Unit)
	bob := register(t, l, 0)
	t.Log("registered independent keys", time.Since(start))
	// Normal payment: actual ML-DSA signature, tampering and replay rejected.
	i := intent(l, alice, Fast)
	i.Recipient = bob.id
	i.Amount = 60 * Unit
	a := Auth{Hot: alice.hot.sign(Bytes(i))}
	tampered := i
	tampered.Amount = 61 * Unit
	reject(t, l, tampered, a)
	wrong := i
	wrong.Chain = "other-testnet"
	reject(t, l, wrong, a)
	accept(t, l, i, a)
	reject(t, l, i, a)
	view(t, l, alice, 940*Unit, 0, false)
	view(t, l, bob, 60*Unit, 0, false)
	// Rolling rather than calendar buckets: crossing adjacent blocks doesn't reset.
	l.Advance(2)
	split := intent(l, alice, Fast)
	split.Recipient = bob.id
	split.Amount = 41 * Unit
	reject(t, l, split, Auth{Hot: alice.hot.sign(Bytes(split))})
	// A compromised hot key cannot authorize a larger payment on its own.
	big := intent(l, alice, Reserve)
	big.Recipient = bob.id
	big.Amount = 200 * Unit
	sig := Auth{Hot: alice.hot.sign(Bytes(big))}
	reject(t, l, big, sig)
	sig.Cold = []Approval{coldSig(alice.rec[0], 0, Bytes(big))}
	reserveID := accept(t, l, big, sig)
	raw, snapshotHash, e := l.Snapshot()
	if e != nil {
		t.Fatal(e)
	}
	raw2, hash2, e := l.Snapshot()
	if e != nil || snapshotHash != hash2 || string(raw) != string(raw2) {
		t.Fatal("snapshot nondeterministic")
	}
	corrupted := append([]byte(nil), raw...)
	corrupted[0] ^= 1
	if _, e = Restore(corrupted, snapshotHash); e == nil {
		t.Fatal("tampered snapshot restored")
	}
	l, e = Restore(raw, snapshotHash)
	if e != nil {
		t.Fatal(e)
	}
	reject(t, l, big, sig) // reservation cannot be replayed after restart
	t.Log("deterministic checkpoint restored; corrupted snapshot and replay rejected")

	view(t, l, alice, 740*Unit, 200*Unit, false)
	if l.Finalize(alice.id, reserveID) == nil {
		t.Fatal("early settlement")
	}
	// Recovery key cancels while reserved; no funds left the sender.
	cancel := intent(l, alice, Cancel)
	cancel.Target = reserveID
	ca := Auth{Cold: []Approval{coldSig(alice.rec[1], 1, Bytes(cancel))}}
	accept(t, l, cancel, ca)
	reject(t, l, cancel, ca)
	view(t, l, alice, 940*Unit, 0, false)
	if l.Finalize(alice.id, reserveID) == nil {
		t.Fatal("cancelled payment settled")
	}
	// Mature properly signed payment executes once.
	big = intent(l, alice, Reserve)
	big.Recipient = bob.id
	big.Amount = 120 * Unit
	sig = Auth{Hot: alice.hot.sign(Bytes(big)), Cold: []Approval{coldSig(alice.rec[0], 0, Bytes(big))}}
	rid := accept(t, l, big, sig)
	l.Advance(7)
	if e := l.Finalize(alice.id, rid); e != nil {
		t.Fatal(e)
	}
	if l.Finalize(alice.id, rid) == nil {
		t.Fatal("duplicate finalization")
	}
	view(t, l, alice, 820*Unit, 0, false)
	view(t, l, bob, 180*Unit, 0, false)
	// Prepare recovery before another hot spend; their nonces are independent.
	freeze := intent(l, alice, Freeze)
	f0 := coldSig(alice.rec[0], 0, Bytes(freeze))
	f1 := coldSig(alice.rec[1], 1, Bytes(freeze))
	reject(t, l, freeze, Auth{Cold: []Approval{f0, f0}})
	reject(t, l, freeze, Auth{Cold: []Approval{f0}})
	// Hot-key attacker changes hot nonce and tries to reserve more with one authorized cold approval.
	queued := intent(l, alice, Reserve)
	queued.Recipient = bob.id
	queued.Amount = 110 * Unit
	qid := accept(t, l, queued, Auth{Hot: alice.hot.sign(Bytes(queued)), Cold: []Approval{coldSig(alice.rec[0], 0, Bytes(queued))}})
	accept(t, l, freeze, Auth{Cold: []Approval{f0, f1}})
	if l.Finalize(alice.id, qid) == nil {
		t.Fatal("frozen reserve settled")
	}
	view(t, l, alice, 820*Unit, 0, true)
	// Replace vulnerable working algorithm entirely without spending or address change.
	fallback := cold(t)
	rotate := intent(l, alice, Rotate)
	rotate.NewHot = fallback.key
	r0 := coldSig(alice.rec[0], 0, Bytes(rotate))
	r2 := coldSig(alice.rec[2], 2, Bytes(rotate))
	reject(t, l, rotate, Auth{Cold: []Approval{r0, r2}})
	rotAuth := Auth{Cold: []Approval{r0, r2}, NewHotProof: fallback.sign(Bytes(rotate))}
	accept(t, l, rotate, rotAuth)
	raw, snapshotHash, e = l.Snapshot()
	if e != nil {
		t.Fatal(e)
	}
	l, e = Restore(raw, snapshotHash)
	if e != nil {
		t.Fatal(e)
	}

	reject(t, l, rotate, rotAuth)
	v, _ := l.View(alice.id)
	if v.HotAlg != SLH192 || v.Epoch != 1 || v.HotNonce != 0 || v.Balance != 820*Unit || v.Frozen {
		t.Fatal(v)
	}
	// Original hot signature, old epoch, and a new intent signed using old algorithm fail.
	reject(t, l, queued, Auth{Hot: alice.hot.sign(Bytes(queued))})
	next := intent(l, alice, Fast)
	next.Recipient = bob.id
	next.Amount = 41 * Unit
	reject(t, l, next, Auth{Hot: alice.hot.sign(Bytes(next))})
	reject(t, l, next, Auth{Hot: fallback.sign(Bytes(next))}) // rolling cap did not reset after recovery
	l.Advance(21)
	next = intent(l, alice, Fast)
	next.Recipient = bob.id
	next.Amount = 41 * Unit
	accept(t, l, next, Auth{Hot: fallback.sign(Bytes(next))})
	view(t, l, alice, 779*Unit, 0, false)
	view(t, l, bob, 221*Unit, 0, false)
	t.Logf("PASSED: real ML-DSA-65 and SLH-DSA-SHA2-192s; rolling anti-splitting, reserves, cancellation, quorum freeze, stable-ID algorithm change, old signatures rejected, final total 1000 TEV in %s", time.Since(start))
}
func TestRegistrationProofRequired(t *testing.T) {
	l := New()
	h := ml(t)
	r := cold(t)
	keys := [3]Key{r.key, r.key, r.key}
	if _, err := l.GenesisAccount(h.key, keys, 1, Auth{}); err == nil {
		t.Fatal("duplicate recovery keys accepted")
	}
	keys = [3]Key{cold(t).key, cold(t).key, cold(t).key}
	if _, err := l.GenesisAccount(h.key, keys, 1, Auth{}); err == nil {
		t.Fatal("registration without proofs accepted")
	}
	if !l.Conservation() {
		t.Fatal("supply changed")
	}
}
func BenchmarkFastSignature(b *testing.B) {
	p, s, _ := mldsa65.GenerateKey(rand.Reader)
	msg := []byte("TEVRA benchmark")
	sig := make([]byte, mldsa65.SignatureSize)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if mldsa65.SignTo(s, msg, nil, true, sig) != nil || !mldsa65.Verify(p, msg, nil, sig) {
			b.Fatal("signature")
		}
	}
}
func BenchmarkRecoverySignature(b *testing.B) {
	p, s, _ := slhdsa.GenerateKey(rand.Reader, slhdsa.SHA2_192s)
	msg := slhdsa.NewMessage([]byte("TEVRA benchmark"))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		sig, e := slhdsa.SignRandomized(&s, rand.Reader, msg, nil)
		if e != nil || !slhdsa.Verify(&p, msg, sig, nil) {
			b.Fatal("signature")
		}
	}
}

// Demonstrate the global testnet capacity design limit using synthetic full state.
// No external chain or real accounts are involved.
func TestAuditRegistrationCapacity(t *testing.T) {
	l := New()
	w := register(t, l, 1)
	// The actual admission limit is a simple global account count, independent
	// of balances. Empty accounts remain indefinitely.
	for i := 1; len(l.accounts) < 128; i++ {
		var id ID
		id[0] = byte(i)
		if id == w.id {
			continue
		}
		l.accounts[id] = &account{rolling: map[uint64]uint64{}, pending: map[ID]pending{}}
	}
	hot := ml(t)
	c := [3]signer{cold(t), cold(t), cold(t)}
	keys := [3]Key{c[0].key, c[1].key, c[2].key}
	msg := RegistrationBytes(hot.key, keys)
	auth := Auth{Hot: hot.sign(msg), Cold: []Approval{coldSig(c[0], 0, msg), coldSig(c[1], 1, msg), coldSig(c[2], 2, msg)}}
	if _, e := l.GenesisAccount(hot.key, keys, 1, auth); e == nil {
		t.Fatal("capacity guard unexpected behavior")
	}
	if l.Total() != 1 || !l.Conservation() {
		t.Fatal("failed admission altered supply")
	}
	t.Log("Confirmed: otherwise valid account rejected at global capacity; public launch needs scalable state, not just a larger cap")
}
