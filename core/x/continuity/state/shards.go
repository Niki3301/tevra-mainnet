// Experimental per-account storage planner; not wired into the live SDK keeper.
package continuity

import (
	"bytes"
	"encoding/json"
	"errors"
	"math"
	"sort"
)

// Read must come from one consistent transaction snapshot. Missing row returns nil.
// A caller must commit all Writes and Total together, compare Reads and OldTotal,
// and apply the corresponding native bank changes atomically in the SDK cache.
type ShardReader interface {
	ReadAccount(ID) ([]byte, error)
	ReadTotal() (uint64, error)
}
type ShardPlan struct {
	Reads, Writes   map[ID][]byte
	OldTotal, Total uint64
}
type singleRow struct {
	Height  uint64
	Account snapshotAccount
}

func marshalRow(id ID, a *account, h uint64) ([]byte, error) {
	row := snapshotAccount{ID: id, Hot: a.hot, Cold: a.cold, Epoch: a.epoch, HotNonce: a.hotNonce, RecoveryNonce: a.recoveryNonce, Balance: a.balance, Frozen: a.frozen}
	for h, v := range a.rolling {
		row.Usage = append(row.Usage, usageEntry{h, v})
	}
	for id, p := range a.pending {
		row.Reserved = append(row.Reserved, reservedEntry{id, p.Recipient, p.Amount, p.Matures, p.External})
	}
	sort.Slice(row.Usage, func(i, j int) bool { return row.Usage[i].Height < row.Usage[j].Height })
	sort.Slice(row.Reserved, func(i, j int) bool { return bytes.Compare(row.Reserved[i].ID[:], row.Reserved[j].ID[:]) < 0 })
	return json.Marshal(singleRow{h, row})
}
func readRow(id ID, b []byte, height uint64) (*account, uint64, error) {
	if len(b) == 0 || len(b) > 32768 {
		return nil, 0, errors.New("row size")
	}
	var d singleRow
	if e := json.Unmarshal(b, &d); e != nil {
		return nil, 0, e
	}
	r := d.Account
	if d.Height == 0 || d.Height > height || r.ID != id || id == (ID{}) || !valid(r.Hot) || len(r.Reserved) > MaxPending || len(r.Usage) > int(RollingBlocks) || r.Frozen && len(r.Reserved) > 0 {
		return nil, 0, errors.New("row metadata")
	}
	if r.Epoch == 0 && AccountID(r.Hot, r.Cold) != id {
		return nil, 0, errors.New("initial account ID mismatch")
	}
	a := &account{hot: copyKey(r.Hot), epoch: r.Epoch, hotNonce: r.HotNonce, recoveryNonce: r.RecoveryNonce, balance: r.Balance, frozen: r.Frozen, rolling: map[uint64]uint64{}, pending: map[ID]pending{}}
	for i, k := range r.Cold {
		if k.Alg != SLH192 || !valid(k) || sameKey(k, a.hot) {
			return nil, 0, errors.New("cold key")
		}
		for j := 0; j < i; j++ {
			if sameKey(k, r.Cold[j]) {
				return nil, 0, errors.New("duplicate cold")
			}
		}
		a.cold[i] = copyKey(k)
	}
	for _, u := range r.Usage {
		if u.Height == 0 || u.Height > d.Height || u.Amount == 0 || u.Amount > FastLimit || a.rolling[u.Height] != 0 {
			return nil, 0, errors.New("usage")
		}
		a.rolling[u.Height] = u.Amount
	}
	if a.used(d.Height) > FastLimit {
		return nil, 0, errors.New("usage cap")
	}
	total := a.balance
	for _, p := range r.Reserved {
		if p.ID == (ID{}) || p.Amount == 0 || p.Matures < DelayBlocks || math.MaxUint64-total < p.Amount || (p.External == "" && (p.Recipient == (ID{}) || p.Recipient == id)) || (p.External != "" && (p.Recipient != (ID{}) || len(p.External) < 4 || len(p.External) > 100)) {
			return nil, 0, errors.New("invalid reserve")
		}
		if _, ok := a.pending[p.ID]; ok {
			return nil, 0, errors.New("duplicate reserve")
		}
		a.pending[p.ID] = pending{p.Recipient, p.Amount, p.Matures, p.External}
		total += p.Amount
	}
	canonical, e := marshalRow(id, a, d.Height)
	if e != nil || !bytes.Equal(b, canonical) {
		return nil, 0, errors.New("noncanonical row")
	}
	return a, total, nil
}

type shardWork struct {
	r      ShardReader
	l      *Ledger
	plan   ShardPlan
	before uint64
}

func beginShard(r ShardReader, height uint64) (*shardWork, error) {
	if height == 0 {
		return nil, errors.New("height")
	}
	total, e := r.ReadTotal()
	if e != nil {
		return nil, e
	}
	l := New()
	l.Advance(height)
	return &shardWork{r: r, l: l, plan: ShardPlan{Reads: map[ID][]byte{}, Writes: map[ID][]byte{}, OldTotal: total, Total: total}}, nil
}
func (w *shardWork) load(id ID, required bool) error {
	if _, ok := w.plan.Reads[id]; ok {
		if required && w.l.accounts[id] == nil {
			return errors.New("unknown account")
		}
		return nil
	}
	b, e := w.r.ReadAccount(id)
	if e != nil {
		return e
	}
	w.plan.Reads[id] = bytes.Clone(b)
	if len(b) == 0 {
		if required {
			return errors.New("unknown account")
		}
		return nil
	}
	a, n, e := readRow(id, b, w.l.height)
	if e != nil {
		return e
	}
	if math.MaxUint64-w.l.total < n || w.l.total+n > w.plan.OldTotal {
		return errors.New("aggregate mismatch")
	}
	w.l.accounts[id] = a
	w.l.total += n
	w.before += n
	return nil
}
func (w *shardWork) finish() (ShardPlan, error) {
	if !w.l.Conservation() || w.before > w.plan.OldTotal {
		return ShardPlan{}, errors.New("account conservation")
	}
	remaining := w.plan.OldTotal - w.before
	if math.MaxUint64-remaining < w.l.total {
		return ShardPlan{}, errors.New("aggregate overflow")
	}
	w.plan.Total = remaining + w.l.total
	for id, a := range w.l.accounts {
		b, e := marshalRow(id, a, w.l.height)
		if e != nil || len(b) > 32768 {
			return ShardPlan{}, errors.New("row capacity")
		}
		w.plan.Writes[id] = b
	}
	return w.plan, nil
}
func PlanOpen(r ShardReader, h uint64, hot Key, cold [3]Key, n uint64, auth Auth) (ShardPlan, ID, error) {
	w, e := beginShard(r, h)
	if e != nil {
		return ShardPlan{}, ID{}, e
	}
	id := AccountID(hot, cold)
	if e = w.load(id, false); e != nil {
		return ShardPlan{}, ID{}, e
	}
	if n == 0 || w.l.accounts[id] != nil {
		return ShardPlan{}, ID{}, errors.New("zero or duplicate registration")
	}
	id, e = w.l.GenesisAccount(hot, cold, n, auth)
	if e != nil {
		return ShardPlan{}, ID{}, e
	}
	p, e := w.finish()
	return p, id, e
}
func PlanDeposit(r ShardReader, h uint64, id ID, n uint64) (ShardPlan, error) {
	w, e := beginShard(r, h)
	if e != nil {
		return ShardPlan{}, e
	}
	if e = w.load(id, true); e != nil {
		return ShardPlan{}, e
	}
	if e = w.l.Deposit(id, n); e != nil {
		return ShardPlan{}, e
	}
	return w.finish()
}
func PlanApply(r ShardReader, h uint64, i Intent, a Auth) (ShardPlan, error) {
	w, e := beginShard(r, h)
	if e != nil {
		return ShardPlan{}, e
	}
	if e = w.load(i.Account, true); e != nil {
		return ShardPlan{}, e
	}
	if i.Action == Fast || i.Action == Reserve {
		if e = w.load(i.Recipient, true); e != nil {
			return ShardPlan{}, e
		}
	}
	if _, e = w.l.Apply(i, a); e != nil {
		return ShardPlan{}, e
	}
	return w.finish()
}
func PlanFinalize(r ShardReader, h uint64, id, target ID, external bool) (ShardPlan, string, uint64, error) {
	w, e := beginShard(r, h)
	if e != nil {
		return ShardPlan{}, "", 0, e
	}
	if e = w.load(id, true); e != nil {
		return ShardPlan{}, "", 0, e
	}
	if external {
		dst, n, e := w.l.FinalizeExternal(id, target)
		if e != nil {
			return ShardPlan{}, "", 0, e
		}
		p, e := w.finish()
		return p, dst, n, e
	}
	p, ok := w.l.accounts[id].pending[target]
	if !ok {
		return ShardPlan{}, "", 0, errors.New("no reserve")
	}
	if e = w.load(p.Recipient, true); e != nil {
		return ShardPlan{}, "", 0, e
	}
	if e = w.l.Finalize(id, target); e != nil {
		return ShardPlan{}, "", 0, e
	}
	plan, e := w.finish()
	return plan, "", 0, e
}

// ReadShardView is bounded to one strict canonical row.
func ReadShardView(id ID, raw []byte, h uint64) (View, error) {
	a, n, e := readRow(id, raw, h)
	if e != nil {
		return View{}, e
	}
	l := New()
	l.height = h
	l.accounts[id] = a
	l.total = n
	return l.View(id)
}

// ShardRowTotal is used by offline full-store invariant checks, not public RPC.
func ShardRowTotal(id ID, raw []byte, h uint64) (uint64, error) {
	_, n, e := readRow(id, raw, h)
	return n, e
}

// AuditShardRow validates canonical data and returns public references to internal reserves.
func AuditShardRow(id ID, raw []byte, h uint64) (uint64, []ID, error) {
	a, n, e := readRow(id, raw, h)
	if e != nil {
		return 0, nil, e
	}
	refs := []ID{}
	for _, p := range a.pending {
		if p.External == "" {
			refs = append(refs, p.Recipient)
		}
	}
	sort.Slice(refs, func(i, j int) bool { return bytes.Compare(refs[i][:], refs[j][:]) < 0 })
	return n, refs, nil
}
