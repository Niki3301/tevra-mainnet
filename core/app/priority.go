package app

import (
	"bytes"
	"container/heap"
	"container/list"
	"context"
	"fmt"
	abci "github.com/cometbft/cometbft/abci/types"
	sdkerrors "github.com/cosmos/cosmos-sdk/types/errors"
	"sync"

	"github.com/cosmos/cosmos-sdk/baseapp"
	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/cosmos/cosmos-sdk/types/mempool"
	"github.com/cosmos/cosmos-sdk/x/auth/signing"
	banktypes "github.com/cosmos/cosmos-sdk/x/bank/types"
)

// Priority is deliberately a proposer-local policy, not a consensus validity rule.
// Never change authentication, spendability, fees or finality. We prioritize only
// simple native sends and never reorder operations with a shared account.
// Threshold is 100 whole test TEV. No user-controlled priority field.
const priorityThreshold = 100_000_000
const maxBypass = 8

type candidate struct {
	raw      []byte
	from, to string
	high     bool
}
type minIndex []int

func (h minIndex) Len() int           { return len(h) }
func (h minIndex) Less(i, j int) bool { return h[i] < h[j] }
func (h minIndex) Swap(i, j int)      { h[i], h[j] = h[j], h[i] }
func (h *minIndex) Push(x any)        { *h = append(*h, x.(int)) }
func (h *minIndex) Pop() any          { a := *h; x := a[len(a)-1]; *h = a[:len(a)-1]; return x }

func classify(decode sdk.TxDecoder, raw []byte) (candidate, bool) {
	tx, err := decode(raw)
	if err != nil || len(tx.GetMsgs()) != 1 {
		return candidate{}, false
	}
	m, ok := tx.GetMsgs()[0].(*banktypes.MsgSend)
	if !ok || len(m.Amount) != 1 || m.Amount[0].Denom != "utev" || !m.Amount[0].Amount.IsPositive() || m.FromAddress == m.ToAddress {
		return candidate{}, false
	}
	// A fee grant or alternative signer can also touch another account. Only
	// prioritize the canonical single-owner, self-funded bank transfer.
	fee, ok := tx.(sdk.FeeTx)
	if !ok || len(fee.FeeGranter()) != 0 {
		return candidate{}, false
	}
	st, ok := tx.(signing.SigVerifiableTx)
	if !ok {
		return candidate{}, false
	}
	ss, err := st.GetSigners()
	if err != nil || len(ss) != 1 {
		return candidate{}, false
	}
	from, err := sdk.AccAddressFromBech32(m.FromAddress)
	if err != nil || !from.Equals(sdk.AccAddress(ss[0])) || !from.Equals(sdk.AccAddress(fee.FeePayer())) {
		return candidate{}, false
	}
	to, err := sdk.AccAddressFromBech32(m.ToAddress)
	if err != nil || from.Equals(to) {
		return candidate{}, false
	}
	// Compare arbitrary precision integers; avoid conversion overflow.
	return candidate{raw, from.String(), to.String(), m.Amount[0].Amount.GTE(sdk.NewInt64Coin("utev", priorityThreshold).Amount)}, true
}

// scheduleSegment is a stable topological scheduler. Edges connect successive
// touches of either balance (both sender and recipient). Unknown operations
// form barriers outside this function. Independent transactions only may pass.
func scheduleSegment(cs []candidate) [][]byte {
	n := len(cs)
	if n == 0 {
		return nil
	}
	next := make([][]int, n)
	indeg := make([]int, n)
	last := map[string]int{}
	for i, c := range cs {
		a, oka := last[c.from]
		b, okb := last[c.to]
		if oka {
			next[a] = append(next[a], i)
			indeg[i]++
		}
		if okb && (!oka || a != b) {
			next[b] = append(next[b], i)
			indeg[i]++
		}
		last[c.from] = i
		last[c.to] = i
	}
	hi, lo := &minIndex{}, &minIndex{}
	ready := func(i int) {
		if cs[i].high {
			heap.Push(hi, i)
		} else {
			heap.Push(lo, i)
		}
	}
	for i, d := range indeg {
		if d == 0 {
			ready(i)
		}
	}
	out := make([][]byte, 0, n)
	highRun := 0
	for len(out) < n {
		// At most two high-priority picks before an eligible ordinary pick.
		// Promotion after eight earlier scheduling positions is a local aging rule.
		// The relative position is a proxy for age, not wall-clock waiting time.
		chooseHi := hi.Len() > 0
		if lo.Len() > 0 {
			if hi.Len() == 0 || highRun >= 2 || len(out)-(*lo)[0] >= maxBypass {
				chooseHi = false
			}
		}
		if hi.Len() == 0 && lo.Len() == 0 {
			panic("TEVRA dependency cycle")
		}
		var i int
		if chooseHi {
			i = heap.Pop(hi).(int)
			highRun++
		} else {
			i = heap.Pop(lo).(int)
			highRun = 0
		}
		out = append(out, cs[i].raw)
		for _, j := range next[i] {
			indeg[j]--
			if indeg[j] == 0 {
				ready(j)
			}
		}
	}
	return out
}
func orderPriority(decode sdk.TxDecoder, txs [][]byte) [][]byte {
	// Cap work at a conservative candidate count; default FIFO beyond it.
	if len(txs) < 2 || len(txs) > 10000 {
		return txs
	}
	out := make([][]byte, 0, len(txs))
	var run []candidate
	flush := func() { out = append(out, scheduleSegment(run)...); run = nil }
	for _, raw := range txs {
		c, ok := classify(decode, raw)
		if !ok {
			flush()
			out = append(out, raw)
			continue
		}
		run = append(run, c)
	}
	flush()
	return out
}

// fullQueue is a bounded laboratory app-side mempool. It retains CheckTx-
// accepted entries in arrival order, then applies the existing dependency-safe
// scheduling policy across the entire local snapshot, not just the gas-limited
// list reaped by CometBFT. This is local proposer policy, not a consensus claim.
const queueMaxTx = 1024
const queueMaxBytes = 8 * 1024 * 1024

type queueEntry struct {
	raw    []byte
	pooled mempool.PooledTx
}
type fullQueue struct {
	mu              sync.Mutex
	admissionMu     sync.Mutex
	enc             sdk.TxEncoder
	dec             sdk.TxDecoder
	fifo            *list.List
	index           map[string]*list.Element
	size            int
	maxTx, maxBytes int
}

var _ mempool.ExtMempool = (*fullQueue)(nil)

func newFullQueue(enc sdk.TxEncoder, dec sdk.TxDecoder, maxTx, maxBytes int) *fullQueue {
	return &fullQueue{enc: enc, dec: dec, fifo: list.New(), index: map[string]*list.Element{}, maxTx: maxTx, maxBytes: maxBytes}
}
func (p *fullQueue) Insert(_ context.Context, tx sdk.Tx, opt mempool.InsertOption) error {
	raw, err := p.enc(tx)
	if err != nil {
		return err
	}
	if len(raw) == 0 {
		return fmt.Errorf("empty tx")
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	k := string(raw)
	if _, ok := p.index[k]; ok {
		return nil
	}
	if p.fifo.Len() >= p.maxTx || len(raw) > p.maxBytes-p.size {
		return mempool.ErrMempoolTxMaxCapacity
	}
	p.index[k] = p.fifo.PushBack(queueEntry{raw: append([]byte(nil), raw...), pooled: mempool.NewPooledTx(tx, opt.GasWanted)})
	p.size += len(raw)
	return nil
}
func (p *fullQueue) CountTx() int { p.mu.Lock(); defer p.mu.Unlock(); return p.fifo.Len() }
func (p *fullQueue) Remove(tx sdk.Tx) error {
	return p.RemoveWithReason(context.Background(), tx, mempool.RemoveReason{})
}
func (p *fullQueue) RemoveWithReason(_ context.Context, tx sdk.Tx, _ mempool.RemoveReason) error {
	raw, err := p.enc(tx)
	if err != nil {
		return err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	k := string(raw)
	elem, ok := p.index[k]
	if !ok {
		return mempool.ErrTxNotFound
	}
	p.size -= len(elem.Value.(queueEntry).raw)
	p.fifo.Remove(elem)
	delete(p.index, k)
	return nil
}
func (p *fullQueue) snapshot(extra [][]byte) []mempool.PooledTx {
	// Copy bounded metadata and immutable decoded transactions while locked;
	// never call SDK verification/callback under the pool lock.
	p.mu.Lock()
	entries := make(map[string]mempool.PooledTx, p.fifo.Len())
	raw := make([][]byte, 0, p.fifo.Len())
	size := p.size
	for elem := p.fifo.Front(); elem != nil; elem = elem.Next() {
		item := elem.Value.(queueEntry)
		raw = append(raw, item.raw)
		entries[string(item.raw)] = item.pooled
	}
	p.mu.Unlock()
	ordered := orderPriority(p.dec, raw)
	out := make([]mempool.PooledTx, 0, len(ordered))
	for _, b := range ordered {
		out = append(out, entries[string(b)])
	}
	// Comet may supply a candidate not present in the local CheckTx snapshot.
	// Append it conservatively after known entries, do not prioritize it, and
	// let the SDK's default proposal verification perform the ante checks.
	for _, b := range extra {
		if len(out) >= p.maxTx || len(b) > p.maxBytes-size {
			break
		}
		tx, err := p.dec(b)
		if err != nil {
			continue
		}
		canonical, err := p.enc(tx)
		if err != nil {
			continue
		}
		k := string(canonical)
		if _, ok := entries[k]; ok {
			continue
		}
		if len(canonical) > p.maxBytes-size {
			continue
		}
		gas, ok := tx.(sdk.GasTx)
		if !ok {
			continue
		}
		item := mempool.NewPooledTx(tx, gas.GetGas())
		entries[k] = item
		out = append(out, item)
		size += len(canonical)
	}
	return out
}

type queueIter struct {
	rows []mempool.PooledTx
	i    int
}

func (i *queueIter) Tx() mempool.PooledTx { return i.rows[i.i] }
func (i *queueIter) Next() mempool.Iterator {
	if i.i+1 >= len(i.rows) {
		return nil
	}
	i.i++
	return i
}
func (p *fullQueue) Select(_ context.Context, extra [][]byte) mempool.Iterator {
	rows := p.snapshot(extra)
	if len(rows) == 0 {
		return nil
	}
	return &queueIter{rows: rows}
}
func (p *fullQueue) SelectBy(_ context.Context, extra [][]byte, callback func(mempool.PooledTx) bool) {
	for _, r := range p.snapshot(extra) {
		if !callback(r) {
			return
		}
	}
}

// CheckTx admission must precede ante mutations. SDK writes the ante cache
// before invoking Mempool.Insert; a capacity failure there otherwise leaves
// a rejected sender's local checked nonce/fee changed until block commit.
// Serializing checks prevents another new CheckTx from filling the pool
// between preflight and insertion; Remove can only free space.
func (p *fullQueue) preflight(tx sdk.Tx) error {
	raw, err := p.enc(tx)
	if err != nil || len(raw) == 0 {
		return sdkerrors.ErrTxDecode
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if _, ok := p.index[string(raw)]; ok {
		return nil
	}
	if p.fifo.Len() >= p.maxTx || len(raw) > p.maxBytes-p.size {
		return sdkerrors.ErrMempoolIsFull
	}
	return nil
}
func (p *fullQueue) checkAdmission(run sdk.RunTx, req *abci.RequestCheckTx) (*abci.ResponseCheckTx, error) {
	p.admissionMu.Lock()
	defer p.admissionMu.Unlock()
	var tx sdk.Tx
	if req.Type == abci.CheckTxType_New {
		// Don't decode arbitrarily oversized request bytes before a cheap bound.
		if len(req.Tx) == 0 || len(req.Tx) > p.maxBytes {
			return sdkerrors.ResponseCheckTxWithEvents(sdkerrors.ErrTxDecode, 0, 0, nil, false), nil
		}
		decoded, err := p.dec(req.Tx)
		if err != nil {
			return sdkerrors.ResponseCheckTxWithEvents(sdkerrors.ErrTxDecode, 0, 0, nil, false), nil
		}
		// Do not admit alternate encodings that change the Comet tx hash after
		// SDK re-encoding. This is local admission only, not a consensus wire rule.
		raw, err := p.enc(decoded)
		if err != nil || !bytes.Equal(raw, req.Tx) {
			return sdkerrors.ResponseCheckTxWithEvents(sdkerrors.ErrTxDecode, 0, 0, nil, false), nil
		}
		if err = p.preflight(decoded); err != nil {
			return sdkerrors.ResponseCheckTxWithEvents(err, 0, 0, nil, false), nil
		}
		tx = decoded
	}
	// Recheck intentionally bypasses the capacity gate; existing pending
	// transactions must still be revalidated and invalid entries removed.
	gas, result, events, err := run(req.Tx, tx)
	if err != nil {
		return sdkerrors.ResponseCheckTxWithEvents(err, gas.GasWanted, gas.GasUsed, events, false), nil
	}
	return &abci.ResponseCheckTx{GasWanted: int64(gas.GasWanted), GasUsed: int64(gas.GasUsed),
		Log: result.Log, Data: result.Data, Events: sdk.MarkEventsToIndex(result.Events, nil)}, nil
}

func (app *App) installPriorityPolicy() {
	// Opt-in lab overlay only. Leave any configured custom pool untouched.
	if _, ok := app.Mempool().(mempool.NoOpMempool); !ok {
		return
	}
	pool := newFullQueue(app.txConfig.TxEncoder(), app.txConfig.TxDecoder(), queueMaxTx, queueMaxBytes)
	app.SetMempool(pool)
	app.SetCheckTxHandler(pool.checkAdmission)
	handler := baseapp.NewDefaultProposalHandler(pool, app.BaseApp)
	app.SetPrepareProposal(handler.PrepareProposalHandler())
	// Use real SDK verification, not the NoOp pool's permissive ProcessProposal.
	app.SetProcessProposal(handler.ProcessProposalHandler())
}
