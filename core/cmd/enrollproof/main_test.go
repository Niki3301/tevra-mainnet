package main

import (
	"github.com/cosmos/cosmos-sdk/crypto/keys/mldsa65"
	"strings"
	"testing"
	"time"
)

func TestProof(t *testing.T) {
	k, e := mldsa65.GenPrivKey()
	if e != nil {
		t.Fatal(e)
	}
	pub := k.PubKey().Bytes()
	addr, e := wallet(pub)
	if e != nil {
		t.Fatal(e)
	}
	now := time.Unix(1_800_000_000, 0)
	r := Request{"tevra-validator-enrollment-v1", chain, genesis, strings.Repeat("a", 64), now.Unix(), now.Add(time.Minute).Unix(), addr, strings.Repeat("b", 40), strings.Repeat("c", 64), 100, strings.Repeat("d", 64)}
	sig, e := k.Sign(r.payload())
	if e != nil {
		t.Fatal(e)
	}
	p := Proof{r, pub, sig}
	if e = verify(r, p, now); e != nil {
		t.Fatal(e)
	}
	altered := r
	altered.Nonce = strings.Repeat("e", 64)
	if verify(altered, p, now) == nil {
		t.Fatal("wrong challenge accepted")
	}
	p.Request = altered
	if verify(altered, p, now) == nil {
		t.Fatal("signature accepted after tamper")
	}
	p.Request = r
	if verify(r, p, now.Add(time.Hour)) == nil {
		t.Fatal("expired challenge accepted")
	}
	r.Chain = "other"
	if verify(r, p, now) == nil {
		t.Fatal("wrong chain accepted")
	}
}
