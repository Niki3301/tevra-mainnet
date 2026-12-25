package continuity

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"math"
	"sort"
)

type usageEntry struct{ Height, Amount uint64 }
type reservedEntry struct {
	ID, Recipient   ID
	Amount, Matures uint64
	External        string
}
type snapshotAccount struct {
	ID                                      ID
	Hot                                     Key
	Cold                                    [3]Key
	Epoch, HotNonce, RecoveryNonce, Balance uint64
	Frozen                                  bool
	Usage                                   []usageEntry
	Reserved                                []reservedEntry
}
type snapshot struct {
	Chain         string
	Version       uint64
	Height, Total uint64
	Accounts      []snapshotAccount
}

// Snapshot creates a deterministic canonical checkpoint. Checksum is a data
// integrity anchor, not proof of consensus. In the future the application
// Merkle root authenticates persisted state. No private keys are ever stored.
func (l *Ledger) Snapshot() ([]byte, ID, error) {
	if !l.Conservation() {
		return nil, ID{}, errors.New("conservation failed")
	}
	s := snapshot{Chain: Chain, Version: 1, Height: l.height, Total: l.total}
	for id, a := range l.accounts {
		row := snapshotAccount{ID: id, Hot: a.hot, Cold: a.cold, Epoch: a.epoch, HotNonce: a.hotNonce, RecoveryNonce: a.recoveryNonce, Balance: a.balance, Frozen: a.frozen}
		for h, value := range a.rolling {
			row.Usage = append(row.Usage, usageEntry{h, value})
		}
		for key, p := range a.pending {
			row.Reserved = append(row.Reserved, reservedEntry{key, p.Recipient, p.Amount, p.Matures, p.External})
		}
		sort.Slice(row.Usage, func(i, j int) bool { return row.Usage[i].Height < row.Usage[j].Height })
		sort.Slice(row.Reserved, func(i, j int) bool { return bytes.Compare(row.Reserved[i].ID[:], row.Reserved[j].ID[:]) < 0 })
		s.Accounts = append(s.Accounts, row)
	}
	sort.Slice(s.Accounts, func(i, j int) bool { return bytes.Compare(s.Accounts[i].ID[:], s.Accounts[j].ID[:]) < 0 })
	b, e := json.Marshal(s)
	if e != nil {
		return nil, ID{}, e
	}
	return b, sha256.Sum256(b), nil
}

// Restore accepts only a checkpoint matching an independently trusted hash.
// Reject malformed state and supply mismatch; don't trust a hash delivered
// with an untrusted snapshot. It is not a network state sync protocol.
func Restore(raw []byte, expected ID) (*Ledger, error) {
	if len(raw) == 0 || len(raw) > 32*1024*1024 || sha256.Sum256(raw) != expected {
		return nil, errors.New("snapshot integrity/size")
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	var s snapshot
	if e := d.Decode(&s); e != nil {
		return nil, e
	}
	if d.Decode(new(any)) != io.EOF {
		return nil, errors.New("trailing data")
	}
	if s.Chain != Chain || s.Version != 1 || s.Height == 0 || len(s.Accounts) > 128 {
		return nil, errors.New("snapshot header")
	}
	l := &Ledger{height: s.Height, total: s.Total, accounts: make(map[ID]*account, len(s.Accounts))}
	zero := ID{}
	for _, row := range s.Accounts {
		if row.ID == zero || !valid(row.Hot) || len(row.Reserved) > MaxPending || len(row.Usage) > int(RollingBlocks) || row.Frozen && len(row.Reserved) > 0 {
			return nil, errors.New("invalid account state")
		}
		if l.accounts[row.ID] != nil {
			return nil, errors.New("duplicate account")
		}
		for i, k := range row.Cold {
			if k.Alg != SLH192 || !valid(k) || sameKey(k, row.Hot) {
				return nil, errors.New("recovery key invalid")
			}
			for j := 0; j < i; j++ {
				if sameKey(k, row.Cold[j]) {
					return nil, errors.New("duplicate recovery key")
				}
			}
		}
		a := &account{hot: copyKey(row.Hot), epoch: row.Epoch, hotNonce: row.HotNonce, recoveryNonce: row.RecoveryNonce, balance: row.Balance, frozen: row.Frozen, rolling: map[uint64]uint64{}, pending: map[ID]pending{}}
		for i, k := range row.Cold {
			a.cold[i] = copyKey(k)
		}
		for _, u := range row.Usage {
			if u.Height == 0 || u.Height > s.Height || u.Amount == 0 || u.Amount > FastLimit || a.rolling[u.Height] != 0 {
				return nil, errors.New("invalid usage")
			}
			a.rolling[u.Height] = u.Amount
		}
		if a.used(l.height) > FastLimit {
			return nil, errors.New("rolling cap exceeded")
		}
		var reserved uint64
		for _, p := range row.Reserved {
			if p.ID == zero || (p.External == "" && (p.Recipient == zero || p.Recipient == row.ID)) || (p.External != "" && (p.Recipient != zero || len(p.External) < 4 || len(p.External) > 100)) || p.Amount == 0 || p.Matures < DelayBlocks || math.MaxUint64-reserved < p.Amount {
				return nil, errors.New("invalid reserve")
			}
			if _, ok := a.pending[p.ID]; ok {
				return nil, errors.New("duplicate reserve")
			}
			a.pending[p.ID] = pending{Recipient: p.Recipient, Amount: p.Amount, Matures: p.Matures, External: p.External}
			reserved += p.Amount
		}
		if math.MaxUint64-a.balance < reserved {
			return nil, errors.New("account total overflow")
		}
		l.accounts[row.ID] = a
	}
	for _, a := range l.accounts {
		for _, p := range a.pending {
			if p.External == "" && l.accounts[p.Recipient] == nil {
				return nil, errors.New("reserve target missing")
			}
		}
	}
	if !l.Conservation() {
		return nil, errors.New("supply mismatch")
	}
	// Round-trip must match canonical representation, preventing multiple encodings.
	canonical, _, e := l.Snapshot()
	if e != nil || !bytes.Equal(canonical, raw) {
		return nil, errors.New("noncanonical snapshot")
	}
	return l, nil
}
