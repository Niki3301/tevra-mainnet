package continuity

import (
	"bytes"
	"crypto/rand"
	"encoding/binary"
	"encoding/json"
	"github.com/cloudflare/circl/sign/mldsa/mldsa65"
	"github.com/cloudflare/circl/sign/slhdsa"
	dbm "github.com/cosmos/cosmos-db"
	"testing"
	s "tevra/x/continuity/state"
)

func signedRegWithKeys(t *testing.T) (s.Key, [3]s.Key, s.Auth, *mldsa65.PrivateKey, [3]slhdsa.PrivateKey) {
	t.Helper()
	pk, sk, e := mldsa65.GenerateKey(rand.Reader)
	if e != nil {
		t.Fatal(e)
	}
	hot := s.Key{Alg: s.MLDSA65, Pub: pk.Bytes()}
	var cold [3]s.Key
	var sks [3]slhdsa.PrivateKey
	for i := range cold {
		p, k, e := slhdsa.GenerateKey(rand.Reader, slhdsa.SHA2_192s)
		if e != nil {
			t.Fatal(e)
		}
		pub, e := p.MarshalBinary()
		if e != nil {
			t.Fatal(e)
		}
		cold[i] = s.Key{Alg: s.SLH192, Pub: pub}
		sks[i] = k
	}
	msg := s.RegistrationBytes(hot, cold)
	auth := s.Auth{Hot: make([]byte, mldsa65.SignatureSize)}
	if e = mldsa65.SignTo(sk, msg, []byte("TEVRA-CONTINUITY"), true, auth.Hot); e != nil {
		t.Fatal(e)
	}
	for i, k := range sks {
		sig, e := slhdsa.SignRandomized(&k, rand.Reader, slhdsa.NewMessage(msg), []byte("TEVRA-CONTINUITY"))
		if e != nil {
			t.Fatal(e)
		}
		auth.Cold = append(auth.Cold, s.Approval{Index: uint8(i), Signature: sig})
	}
	return hot, cold, auth, sk, sks
}
func signedReg(t *testing.T) (s.Key, [3]s.Key, s.Auth) {
	h, c, a, _, _ := signedRegWithKeys(t)
	return h, c, a
}
func TestFullRowAudit(t *testing.T) {
	r := kvRows{dbm.NewMemDB()}
	if e := auditRows(r, 1); e != nil {
		t.Fatal(e)
	}
	var ids []s.ID
	for i := uint64(1); i <= 2; i++ {
		h, c, a := signedReg(t)
		p, id, e := s.PlanOpen(r, 1, h, c, i, a)
		if e != nil {
			t.Fatal(e)
		}
		ids = append(ids, id)
		for key, value := range p.Writes {
			if e = r.kv.Set(rowKey(key), value); e != nil {
				t.Fatal(e)
			}
		}
		var v [8]byte
		binary.BigEndian.PutUint64(v[:], p.Total)
		if e = r.kv.Set(aggregateKey, v[:]); e != nil {
			t.Fatal(e)
		}
	}
	if e := auditRows(r, 2); e != nil {
		t.Fatal(e)
	}
	var wrong [8]byte
	binary.BigEndian.PutUint64(wrong[:], 4)
	r.kv.Set(aggregateKey, wrong[:])
	if auditRows(r, 2) == nil {
		t.Fatal("wrong aggregate accepted")
	}
	binary.BigEndian.PutUint64(wrong[:], 3)
	r.kv.Set(aggregateKey, wrong[:])
	b, _ := r.ReadAccount(ids[0])
	r.kv.Set(rowKey(ids[0]), []byte("{}"))
	if auditRows(r, 2) == nil {
		t.Fatal("malformed row accepted")
	}
	r.kv.Set(rowKey(ids[0]), b)
	if e := auditRows(r, 2); e != nil {
		t.Fatal(e)
	}
	t.Log("two genuinely signed registrations; full independent audit refuses aggregate mismatch and altered account")
}

// Native wire forms must have one interpretation under both the signer and
// external inspection. The protocol is a new isolated chain, not a migration.
func TestCanonicalWirePayload(t *testing.T) {
	h, c, a := signedReg(t)
	r := Registration{Hot: h, Cold: c, Proofs: a}
	canonical, e := json.Marshal(r)
	if e != nil {
		t.Fatal(e)
	}
	var reg Registration
	if e = decode(canonical, &reg); e != nil {
		t.Fatal(e)
	}
	cases := map[string][]byte{
		"duplicate nested Alg": bytes.Replace(canonical, []byte(`"Alg":1`), []byte(`"Alg":0,"Alg":1`), 1),
		"case-aliased field":   bytes.Replace(canonical, []byte(`"Hot":`), []byte(`"hot":`), 1),
		"leading whitespace":   append([]byte(" "), canonical...),
		"duplicate proof":      bytes.Replace(canonical, []byte(`"Proofs":`), []byte(`"Proofs":null,"Proofs":`), 1),
	}
	for name, raw := range cases {
		t.Run(name, func(t *testing.T) {
			if bytes.Equal(raw, canonical) {
				t.Fatal("mutation failed")
			}
			var v Registration
			if decode(raw, &v) == nil {
				t.Fatal("ambiguous registration accepted")
			}
		})
	}
	var q Envelope
	canonical, e = json.Marshal(Envelope{Settle: &Settlement{}})
	if e != nil {
		t.Fatal(e)
	}
	if e = decode(canonical, &q); e != nil {
		t.Fatal(e)
	}
	oversized := bytes.Replace(canonical, []byte(`"Account":[`), []byte(`"Account":[0,`), 1)
	short := bytes.Replace(canonical, []byte(`"Account":[0,`), []byte(`"Account":[`), 1)
	for name, raw := range map[string][]byte{"33 byte ID": oversized, "31 byte ID": short} {
		t.Run(name, func(t *testing.T) {
			var v Envelope
			if decode(raw, &v) == nil {
				t.Fatal("noncanonical ID accepted")
			}
		})
	}
}
