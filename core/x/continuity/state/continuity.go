// Package continuity implements an experimental deterministic test-only account
// protection state machine. It is not connected to Cosmos SDK, not audited,
// and cannot control live TEVRA balances. Standard crypto only.
package continuity

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"github.com/cloudflare/circl/sign/mldsa/mldsa65"
	"github.com/cloudflare/circl/sign/slhdsa"
	"math"
)

const Chain = "tevra-mainnet-1"
const Unit = 1000000
const FastLimit uint64 = 100 * Unit
const RollingBlocks uint64 = 20
const DelayBlocks uint64 = 5
const MaxPending = 16

type KeyAlg byte

const (
	MLDSA65 KeyAlg = 1
	SLH192  KeyAlg = 2
)

type Action byte

const (
	Fast     Action = 1
	Reserve  Action = 2
	Cancel   Action = 3
	Freeze   Action = 4
	Rotate   Action = 5
	Withdraw Action = 6
)

type ID [32]byte
type Key struct {
	Alg KeyAlg
	Pub []byte
}
type Intent struct {
	Chain                 string
	Account               ID
	Epoch, Nonce, Expires uint64
	Action                Action
	Recipient             ID
	Amount                uint64
	Target                ID
	NewHot                Key
	ExternalRecipient     string
}
type Approval struct {
	Index     uint8
	Signature []byte
}
type Auth struct {
	Hot         []byte
	Cold        []Approval
	NewHotProof []byte
}
type pending struct {
	Recipient       ID
	Amount, Matures uint64
	External        string
}
type account struct {
	hot                                     Key
	cold                                    [3]Key
	epoch, hotNonce, recoveryNonce, balance uint64
	frozen                                  bool
	rolling                                 map[uint64]uint64
	pending                                 map[ID]pending
}
type View struct {
	ID                                                ID
	Epoch, HotNonce, RecoveryNonce, Balance, Reserved uint64
	Frozen                                            bool
	HotAlg                                            KeyAlg
}
type Ledger struct {
	height   uint64
	accounts map[ID]*account
	total    uint64
}

func New() *Ledger               { return &Ledger{height: 1, accounts: make(map[ID]*account)} }
func (l *Ledger) Height() uint64 { return l.height }
func (l *Ledger) Advance(h uint64) error {
	if h < l.height {
		return errors.New("height regression")
	}
	l.height = h
	return nil
}
func valid(k Key) bool {
	switch k.Alg {
	case MLDSA65:
		if len(k.Pub) != mldsa65.PublicKeySize {
			return false
		}
		var p mldsa65.PublicKey
		return p.UnmarshalBinary(k.Pub) == nil
	case SLH192:
		if len(k.Pub) != slhdsa.SHA2_192s.Scheme().PublicKeySize() {
			return false
		}
		p := slhdsa.PublicKey{ID: slhdsa.SHA2_192s}
		return p.UnmarshalBinary(k.Pub) == nil
	}
	return false
}
func verify(k Key, msg, sig []byte) bool {
	if !valid(k) {
		return false
	}
	switch k.Alg {
	case MLDSA65:
		if len(sig) != mldsa65.SignatureSize {
			return false
		}
		var p mldsa65.PublicKey
		if p.UnmarshalBinary(k.Pub) != nil {
			return false
		}
		return mldsa65.Verify(&p, msg, []byte("TEVRA-CONTINUITY"), sig)
	case SLH192:
		if len(sig) != slhdsa.SHA2_192s.Scheme().SignatureSize() {
			return false
		}
		p := slhdsa.PublicKey{ID: slhdsa.SHA2_192s}
		if p.UnmarshalBinary(k.Pub) != nil {
			return false
		}
		return slhdsa.Verify(&p, slhdsa.NewMessage(msg), sig, []byte("TEVRA-CONTINUITY"))
	}
	return false
}
func copyKey(k Key) Key     { return Key{k.Alg, append([]byte(nil), k.Pub...)} }
func sameKey(a, b Key) bool { return a.Alg == b.Alg && bytes.Equal(a.Pub, b.Pub) }
func writeU64(b *bytes.Buffer, u uint64) {
	var v [8]byte
	binary.BigEndian.PutUint64(v[:], u)
	b.Write(v[:])
}
func writeKey(b *bytes.Buffer, k Key) {
	b.WriteByte(byte(k.Alg))
	writeU64(b, uint64(len(k.Pub)))
	b.Write(k.Pub)
}
func AccountID(hot Key, cold [3]Key) ID {
	var b bytes.Buffer
	b.WriteString("TEVRA-CONTINUITY-ACCOUNT-V1\x00")
	b.WriteString(Chain)
	writeKey(&b, hot)
	for _, k := range cold {
		writeKey(&b, k)
	}
	return sha256.Sum256(b.Bytes())
}
func Bytes(i Intent) []byte {
	var b bytes.Buffer
	b.WriteString("TEVRA-CONTINUITY-INTENT-V1\x00")
	writeU64(&b, uint64(len(i.Chain)))
	b.WriteString(i.Chain)
	b.Write(i.Account[:])
	writeU64(&b, i.Epoch)
	writeU64(&b, i.Nonce)
	writeU64(&b, i.Expires)
	b.WriteByte(byte(i.Action))
	b.Write(i.Recipient[:])
	writeU64(&b, i.Amount)
	b.Write(i.Target[:])
	writeKey(&b, i.NewHot)
	writeU64(&b, uint64(len(i.ExternalRecipient)))
	b.WriteString(i.ExternalRecipient)
	return b.Bytes()
}
func IntentID(i Intent) ID { return sha256.Sum256(Bytes(i)) }
func RegistrationBytes(hot Key, cold [3]Key) []byte {
	id := AccountID(hot, cold)
	return append([]byte("TEVRA-CONTINUITY-REGISTER-V1\x00"+Chain+"\x00"), id[:]...)
}

// GenesisAccount is for the isolated laboratory only. All four keys prove
// possession to avoid registering a mistyped or inaccessible recovery key.
func (l *Ledger) GenesisAccount(hot Key, cold [3]Key, funds uint64, proofs Auth) (ID, error) {
	if !valid(hot) || hot.Alg != MLDSA65 {
		return ID{}, errors.New("initial hot key must be ML-DSA-65")
	}
	for i, k := range cold {
		if k.Alg != SLH192 || !valid(k) {
			return ID{}, errors.New("bad recovery key")
		}
		for j := 0; j < i; j++ {
			if sameKey(cold[j], k) {
				return ID{}, errors.New("duplicate recovery key")
			}
		}
	}
	a := &account{hot: copyKey(hot), balance: funds, rolling: map[uint64]uint64{}, pending: map[ID]pending{}}
	for i, k := range cold {
		a.cold[i] = copyKey(k)
	}
	msg := RegistrationBytes(hot, cold)
	if !verify(hot, msg, proofs.Hot) || !a.coldApproved(msg, proofs.Cold, 3) {
		return ID{}, errors.New("registration proofs required")
	}
	id := AccountID(hot, cold)
	if _, exists := l.accounts[id]; exists || len(l.accounts) >= 128 || math.MaxUint64-l.total < funds {
		return ID{}, errors.New("duplicate account or overflow")
	}
	l.accounts[id] = a
	l.total += funds
	return id, nil
}
func (a *account) coldApproved(msg []byte, sigs []Approval, need int) bool {
	if len(sigs) != need || need < 1 || need > 3 {
		return false
	}
	var seen [3]bool
	for _, s := range sigs {
		if s.Index >= 3 || seen[s.Index] || !verify(a.cold[s.Index], msg, s.Signature) {
			return false
		}
		seen[s.Index] = true
	}
	return true
}
func (l *Ledger) View(id ID) (View, error) {
	a := l.accounts[id]
	if a == nil {
		return View{}, errors.New("unknown account")
	}
	var r uint64
	for _, p := range a.pending {
		r += p.Amount
	}
	return View{id, a.epoch, a.hotNonce, a.recoveryNonce, a.balance, r, a.frozen, a.hot.Alg}, nil
}
func (l *Ledger) Conservation() bool {
	var sum uint64
	for _, a := range l.accounts {
		if math.MaxUint64-sum < a.balance {
			return false
		}
		sum += a.balance
		for _, p := range a.pending {
			if math.MaxUint64-sum < p.Amount {
				return false
			}
			sum += p.Amount
		}
	}
	return sum == l.total
}
func (a *account) used(h uint64) uint64 {
	var u uint64
	for t, v := range a.rolling {
		if h >= t && h-t < RollingBlocks {
			u += v
		}
	}
	return u
}
func (a *account) prune(h uint64) {
	for t := range a.rolling {
		if h >= t && h-t >= RollingBlocks {
			delete(a.rolling, t)
		}
	}
}
func emptyKey(k Key) bool { return k.Alg == 0 && len(k.Pub) == 0 }
func (l *Ledger) Apply(i Intent, auth Auth) (ID, error) {
	if i.Chain != Chain {
		return ID{}, errors.New("wrong test chain")
	}
	a := l.accounts[i.Account]
	if a == nil || i.Epoch != a.epoch || i.Expires < l.height || i.Expires-l.height > 1000 {
		return ID{}, errors.New("account, epoch or expiry")
	}
	if len(i.NewHot.Pub) > mldsa65.PublicKeySize || len(auth.Cold) > 3 {
		return ID{}, errors.New("oversize authorization")
	}
	msg := Bytes(i)
	id := IntentID(i)
	zero := ID{}
	if i.Action != Withdraw && i.ExternalRecipient != "" {
		return ID{}, errors.New("unexpected external recipient")
	}
	isHot := i.Action == Fast || i.Action == Reserve || i.Action == Withdraw
	if isHot {
		if a.frozen || i.Nonce != a.hotNonce || a.hotNonce == math.MaxUint64 {
			return ID{}, errors.New("frozen or hot nonce")
		}
	} else {
		if i.Nonce != a.recoveryNonce || a.recoveryNonce == math.MaxUint64 {
			return ID{}, errors.New("recovery nonce")
		}
	}
	// Reject unused fields, avoiding ambiguity and future alternate interpretations.
	switch i.Action {
	case Fast, Reserve:
		dst := l.accounts[i.Recipient]
		if i.Amount == 0 || dst == nil || i.Recipient == i.Account || i.Target != zero || !emptyKey(i.NewHot) || len(auth.NewHotProof) != 0 || i.Amount > a.balance {
			return ID{}, errors.New("invalid payment")
		}
		if !verify(a.hot, msg, auth.Hot) {
			return ID{}, errors.New("hot signature")
		}
		if i.Action == Fast {
			if len(auth.Cold) != 0 || i.Amount >= FastLimit || a.used(l.height) > FastLimit-i.Amount || math.MaxUint64-dst.balance < i.Amount {
				return ID{}, errors.New("rolling fast limit or invalid recipient balance")
			}
			// Only mutate after all checks. Freeze uses a different nonce, so a hot
			// compromise cannot keep recovery invalidated by advancing the hot nonce.
			a.prune(l.height)
			a.rolling[l.height] += i.Amount
			a.balance -= i.Amount
			dst.balance += i.Amount
		} else {
			if len(a.pending) >= MaxPending || math.MaxUint64-l.height < DelayBlocks || !a.coldApproved(msg, auth.Cold, 1) {
				return ID{}, errors.New("cold signature, pending limit, or height")
			}
			a.balance -= i.Amount
			a.pending[id] = pending{Recipient: i.Recipient, Amount: i.Amount, Matures: l.height + DelayBlocks}
		}
		a.hotNonce++
	case Withdraw:
		if i.Recipient != zero || i.Target != zero || !emptyKey(i.NewHot) || i.Amount == 0 || i.Amount > a.balance || len(i.ExternalRecipient) < 4 || len(i.ExternalRecipient) > 100 || len(auth.NewHotProof) != 0 || len(a.pending) >= MaxPending || math.MaxUint64-l.height < DelayBlocks {
			return ID{}, errors.New("invalid external withdrawal")
		}
		if !verify(a.hot, msg, auth.Hot) || !a.coldApproved(msg, auth.Cold, 1) {
			return ID{}, errors.New("dual signatures required")
		}
		a.balance -= i.Amount
		a.pending[id] = pending{Amount: i.Amount, Matures: l.height + DelayBlocks, External: i.ExternalRecipient}
		a.hotNonce++
	case Cancel:
		p, ok := a.pending[i.Target]
		if !ok || i.Amount != 0 || i.Recipient != zero || !emptyKey(i.NewHot) || len(auth.Hot) != 0 || len(auth.NewHotProof) != 0 || !a.coldApproved(msg, auth.Cold, 1) {
			return ID{}, errors.New("invalid cancellation")
		}
		a.balance += p.Amount
		delete(a.pending, i.Target)
		a.recoveryNonce++
	case Freeze:
		if a.frozen || i.Amount != 0 || i.Recipient != zero || i.Target != zero || !emptyKey(i.NewHot) || len(auth.Hot) != 0 || len(auth.NewHotProof) != 0 || !a.coldApproved(msg, auth.Cold, 2) {
			return ID{}, errors.New("two independent recovery signatures required")
		}
		for k, p := range a.pending {
			a.balance += p.Amount
			delete(a.pending, k)
		}
		a.frozen = true
		a.recoveryNonce++
	case Rotate:
		if !a.frozen || i.Amount != 0 || i.Recipient != zero || i.Target != zero || !valid(i.NewHot) || sameKey(a.hot, i.NewHot) || a.epoch == math.MaxUint64 || len(auth.Hot) != 0 || !a.coldApproved(msg, auth.Cold, 2) || !verify(i.NewHot, msg, auth.NewHotProof) {
			return ID{}, errors.New("rotation requires frozen account, quorum and possession")
		}
		// Fallback SLH can use an independent key, never a recovery key itself.
		for _, k := range a.cold {
			if sameKey(k, i.NewHot) {
				return ID{}, errors.New("hot key cannot equal recovery key")
			}
		}
		a.hot = copyKey(i.NewHot)
		a.epoch++
		a.hotNonce = 0
		a.recoveryNonce = 0
		a.frozen = false
		// Rolling usage is retained across rotation; rotation cannot reset the limit.
	default:
		return ID{}, fmt.Errorf("unknown action %d", i.Action)
	}
	return id, nil
}

// Finalize executes a previously dual-signed, reserved intent after the delay.
// It is permissionless and idempotent by deletion, cannot modify recipient or amount.
func (l *Ledger) Finalize(accountID, intentID ID) error {
	a := l.accounts[accountID]
	if a == nil || a.frozen {
		return errors.New("unknown or frozen")
	}
	p, ok := a.pending[intentID]
	if !ok || p.External != "" || l.height < p.Matures {
		return errors.New("not reserved or not mature")
	}
	b := l.accounts[p.Recipient]
	if b == nil || math.MaxUint64-b.balance < p.Amount {
		return errors.New("recipient overflow")
	}
	b.balance += p.Amount
	delete(a.pending, intentID)
	return nil
}

// Deposit is called only after an atomic bank escrow transfer in the native keeper.
func (l *Ledger) Deposit(id ID, amount uint64) error {
	a := l.accounts[id]
	if a == nil || a.frozen || amount == 0 || math.MaxUint64-l.total < amount || math.MaxUint64-a.balance < amount {
		return errors.New("invalid deposit")
	}
	a.balance += amount
	l.total += amount
	return nil
}
func (l *Ledger) Total() uint64 { return l.total }

// FinalizeExternal releases a fixed, signed external destination. The native
// keeper must atomically send the same amount from the module bank balance.
func (l *Ledger) FinalizeExternal(id, target ID) (string, uint64, error) {
	a := l.accounts[id]
	if a == nil || a.frozen {
		return "", 0, errors.New("unknown or frozen")
	}
	p, ok := a.pending[target]
	if !ok || p.External == "" || p.Recipient != (ID{}) || l.height < p.Matures || p.Amount > l.total {
		return "", 0, errors.New("not reserved or not mature")
	}
	delete(a.pending, target)
	l.total -= p.Amount
	return p.External, p.Amount, nil
}
