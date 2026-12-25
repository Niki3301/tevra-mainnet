package continuity

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"github.com/cloudflare/circl/sign/mldsa/mldsa65"
	"github.com/cloudflare/circl/sign/slhdsa"
	dbm "github.com/cosmos/cosmos-db"
	"testing"
	s "tevra/x/continuity/state"
)

func commitFixture(t *testing.T, r kvRows, p s.ShardPlan) {
	t.Helper()
	for k, b := range p.Writes {
		if e := r.kv.Set(rowKey(k), b); e != nil {
			t.Fatal(e)
		}
	}
	var v [8]byte
	binary.BigEndian.PutUint64(v[:], p.Total)
	if e := r.kv.Set(aggregateKey, v[:]); e != nil {
		t.Fatal(e)
	}
}
func TestCheckpointPreservesReserveAndRejectsTamper(t *testing.T) {
	r := kvRows{dbm.NewMemDB()}
	if e := GuardGenesisExport(r.kv, true); e != nil {
		t.Fatal(e)
	}
	if GuardGenesisExport(r.kv, false) == nil {
		t.Fatal("nonzero external escrow accepted")
	}
	h, c, a, sk, sks := signedRegWithKeys(t)
	p, alice, e := s.PlanOpen(r, 1, h, c, 100*s.Unit, a)
	if e != nil {
		t.Fatal(e)
	}
	commitFixture(t, r, p)
	h, c, a = signedReg(t)
	p, bob, e := s.PlanOpen(r, 1, h, c, 1, a)
	if e != nil {
		t.Fatal(e)
	}
	commitFixture(t, r, p)
	i := s.Intent{Chain: s.Chain, Account: alice, Recipient: bob, Action: s.Reserve, Amount: 15 * s.Unit, Expires: 30}
	msg := s.Bytes(i)
	auth := s.Auth{Hot: make([]byte, mldsa65.SignatureSize)}
	if e = mldsa65.SignTo(sk, msg, []byte("TEVRA-CONTINUITY"), true, auth.Hot); e != nil {
		t.Fatal(e)
	}
	sig, e := slhdsa.SignRandomized(&sks[0], rand.Reader, slhdsa.NewMessage(msg), []byte("TEVRA-CONTINUITY"))
	if e != nil {
		t.Fatal(e)
	}
	auth.Cold = []s.Approval{{Index: 0, Signature: sig}}
	p, e = s.PlanApply(r, 2, i, auth)
	if e != nil {
		t.Fatal(e)
	}
	commitFixture(t, r, p)
	if GuardGenesisExport(r.kv, true) == nil {
		t.Fatal("zero-escrow override lost account state")
	}
	raw, d, e := exportCheckpoint(r, 3, 100*s.Unit+1)
	if e != nil {
		t.Fatal(e)
	}
	again, d2, e := exportCheckpoint(r, 3, 100*s.Unit+1)
	if e != nil || d != d2 || !bytes.Equal(raw, again) {
		t.Fatal("nondeterministic export")
	}
	cp, e := verifyCheckpoint(raw, d, 3, 100*s.Unit+1)
	if e != nil {
		t.Fatal(e)
	}
	restored := kvRows{dbm.NewMemDB()}
	for _, row := range cp.Rows {
		restored.kv.Set(rowKey(row.ID), row.Data)
	}
	var total [8]byte
	binary.BigEndian.PutUint64(total[:], cp.Total)
	restored.kv.Set(aggregateKey, total[:])
	if e = auditRows(restored, 3); e != nil {
		t.Fatal(e)
	}
	identical, d3, e := exportCheckpoint(restored, 3, cp.Total)
	if e != nil || d != d3 || !bytes.Equal(raw, identical) {
		t.Fatal("restored checkpoint differs")
	}
	if _, _, _, e = s.PlanFinalize(restored, 6, alice, s.IntentID(i), false); e == nil {
		t.Fatal("reserve became prematurely mature")
	}
	p, _, _, e = s.PlanFinalize(restored, 7, alice, s.IntentID(i), false)
	if e != nil {
		t.Fatal(e)
	}
	commitFixture(t, restored, p)
	if _, _, _, e = s.PlanFinalize(restored, 7, alice, s.IntentID(i), false); e == nil {
		t.Fatal("restored settlement replay accepted")
	}
	b, e := restored.ReadAccount(bob)
	if e != nil {
		t.Fatal(e)
	}
	v, e := s.ReadShardView(bob, b, 7)
	if e != nil || v.Balance != 15*s.Unit+1 {
		t.Fatal(v, e)
	}
	if _, e = verifyCheckpoint(raw, d, 2, cp.Total); e == nil {
		t.Fatal("height reset accepted")
	}
	if _, e = verifyCheckpoint(raw, d, 3, cp.Total+1); e == nil {
		t.Fatal("wrong escrow accepted")
	}
	bad := append([]byte(nil), raw...)
	bad[0] ^= 1
	if _, e = verifyCheckpoint(bad, d, 3, cp.Total); e == nil {
		t.Fatal("tampering accepted")
	}
	// Delete actual Bob row and change aggregate to match Alice only. This avoids merely catching an aggregate mismatch; dangling reserve itself must be detected.
	r.kv.Delete(rowKey(bob))
	binary.BigEndian.PutUint64(total[:], 100*s.Unit)
	r.kv.Set(aggregateKey, total[:])
	if e = auditRows(r, 3); e == nil {
		t.Fatal("dangling reserve accepted by full audit")
	}
	for j, row := range cp.Rows {
		if row.ID == bob {
			cp.Rows = append(cp.Rows[:j], cp.Rows[j+1:]...)
			break
		}
	}
	cp.Total = 100 * s.Unit
	raw, e = json.Marshal(cp)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = verifyCheckpoint(raw, sha256.Sum256(raw), 3, cp.Total); e == nil {
		t.Fatal("canonical orphan checkpoint accepted")
	}
	t.Log("actual signed reserve checkpoint round trip; exact height, digest, escrow; early settlement/replay protection and orphan reserve detection; genesis export fails closed")
}
