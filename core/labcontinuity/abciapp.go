package continuity

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"

	abci "github.com/cometbft/cometbft/abci/types"
)

const MaxTxBytes = 100 * 1024
const MaxBlockTxs = 16
const MaxBlockBytes = 512 * 1024

// Envelope contains a bounded signed payment/recovery intent or a permissionless
// settlement reference. No unsigned client-provided balances, keys or minting.
type Envelope struct {
	Intent        *Intent     `json:"intent,omitempty"`
	Authorization *Auth       `json:"authorization,omitempty"`
	Settle        *Settlement `json:"settle,omitempty"`
}
type Settlement struct{ Account, Target ID }
type GenesisState struct {
	Snapshot []byte
	Hash     ID
}
type diskState struct {
	Height   int64
	Snapshot []byte
	Hash     ID
}
type LabApp struct {
	*abci.BaseApplication
	mu                    sync.Mutex
	state, pending        *Ledger
	height, pendingHeight int64
	hash, pendingHash     ID
	pendingBytes          []byte
	path                  string
}

func NewLabApp(path string) (*LabApp, error) {
	a := &LabApp{BaseApplication: abci.NewBaseApplication(), path: path}
	f, e := os.Open(path)
	if errors.Is(e, os.ErrNotExist) {
		return a, nil
	}
	if e != nil {
		return nil, e
	}
	defer f.Close()
	raw, e := io.ReadAll(io.LimitReader(f, 50*1024*1024))
	if e != nil {
		return nil, e
	}
	var d diskState
	if e = json.Unmarshal(raw, &d); e != nil {
		return nil, e
	}
	if d.Height <= 0 {
		return nil, errors.New("invalid persisted height")
	}
	l, e := Restore(d.Snapshot, d.Hash)
	if e != nil || l.Height() != uint64(d.Height) {
		return nil, errors.New("persisted state mismatch")
	}
	a.state, a.height, a.hash = l, d.Height, d.Hash
	return a, nil
}
func decode(raw []byte) (Envelope, error) {
	if len(raw) == 0 || len(raw) > MaxTxBytes {
		return Envelope{}, errors.New("invalid tx size")
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	var t Envelope
	if e := d.Decode(&t); e != nil {
		return t, e
	}
	if d.Decode(new(any)) != io.EOF {
		return t, errors.New("trailing data")
	}
	if t.Settle != nil {
		if t.Intent != nil || t.Authorization != nil {
			return t, errors.New("ambiguous settlement")
		}
	} else if t.Intent == nil || t.Authorization == nil {
		return t, errors.New("intent and signatures required")
	}
	return t, nil
}
func execute(l *Ledger, raw []byte) (ID, error) {
	t, e := decode(raw)
	if e != nil {
		return ID{}, e
	}
	if t.Settle != nil {
		return t.Settle.Target, l.Finalize(t.Settle.Account, t.Settle.Target)
	}
	return l.Apply(*t.Intent, *t.Authorization)
}
func clone(l *Ledger, h int64) (*Ledger, error) {
	if l == nil || h <= 0 {
		return nil, errors.New("state not initialized")
	}
	b, hash, e := l.Snapshot()
	if e != nil {
		return nil, e
	}
	copy, e := Restore(b, hash)
	if e != nil {
		return nil, e
	}
	if e = copy.Advance(uint64(h)); e != nil {
		return nil, e
	}
	return copy, nil
}
func (a *LabApp) Info(context.Context, *abci.RequestInfo) (*abci.ResponseInfo, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	var hash []byte
	if a.state != nil {
		hash = append([]byte(nil), a.hash[:]...)
	}
	return &abci.ResponseInfo{Data: "TEVRA Continuity isolated consensus lab", Version: "0.6-consensus-lab", AppVersion: 1, LastBlockHeight: a.height, LastBlockAppHash: hash}, nil
}
func (a *LabApp) InitChain(_ context.Context, r *abci.RequestInitChain) (*abci.ResponseInitChain, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if r.ChainId != Chain || r.InitialHeight != 1 || a.height != 0 {
		return nil, errors.New("wrong lab genesis")
	}
	var g GenesisState
	if e := json.Unmarshal(r.AppStateBytes, &g); e != nil {
		return nil, e
	}
	l, e := Restore(g.Snapshot, g.Hash)
	if e != nil || l.Height() != 1 {
		return nil, errors.New("invalid genesis snapshot")
	}
	a.state, a.hash = l, g.Hash
	return &abci.ResponseInitChain{AppHash: append([]byte(nil), a.hash[:]...)}, nil
}
func (a *LabApp) CheckTx(_ context.Context, r *abci.RequestCheckTx) (*abci.ResponseCheckTx, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	l, e := clone(a.state, a.height+1)
	if e != nil {
		return &abci.ResponseCheckTx{Code: 1, Log: "state unavailable"}, nil
	}
	if _, e = execute(l, r.Tx); e != nil {
		return &abci.ResponseCheckTx{Code: 1, Log: e.Error()}, nil
	}
	return &abci.ResponseCheckTx{Code: 0, GasWanted: 1}, nil
}
func (a *LabApp) PrepareProposal(_ context.Context, r *abci.RequestPrepareProposal) (*abci.ResponsePrepareProposal, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	l, e := clone(a.state, r.Height)
	if e != nil {
		return nil, e
	}
	if len(r.Txs) > 1024 {
		return &abci.ResponsePrepareProposal{}, nil
	}
	var out [][]byte
	var size int64
	for _, tx := range r.Txs {
		if len(out) >= MaxBlockTxs {
			break
		}
		if size+int64(len(tx)) > r.MaxTxBytes || size+int64(len(tx)) > MaxBlockBytes {
			continue
		}
		if _, e = execute(l, tx); e != nil {
			continue
		}
		out = append(out, tx)
		size += int64(len(tx))
	}
	return &abci.ResponsePrepareProposal{Txs: out}, nil
}
func (a *LabApp) ProcessProposal(_ context.Context, r *abci.RequestProcessProposal) (*abci.ResponseProcessProposal, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	l, e := clone(a.state, r.Height)
	if e != nil {
		return nil, e
	}
	deny := &abci.ResponseProcessProposal{Status: abci.ResponseProcessProposal_REJECT}
	if len(r.Txs) > MaxBlockTxs {
		return deny, nil
	}
	size := 0
	for _, tx := range r.Txs {
		size += len(tx)
		if size > MaxBlockBytes {
			return deny, nil
		}
		if _, e = execute(l, tx); e != nil {
			return deny, nil
		}
	}
	return &abci.ResponseProcessProposal{Status: abci.ResponseProcessProposal_ACCEPT}, nil
}
func (a *LabApp) FinalizeBlock(_ context.Context, r *abci.RequestFinalizeBlock) (*abci.ResponseFinalizeBlock, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if r.Height != a.height+1 || len(r.Txs) > MaxBlockTxs {
		return nil, errors.New("unexpected block height/size")
	}
	l, e := clone(a.state, r.Height)
	if e != nil {
		return nil, e
	}
	results := make([]*abci.ExecTxResult, len(r.Txs))
	size := 0
	for i, tx := range r.Txs {
		size += len(tx)
		if size > MaxBlockBytes {
			return nil, errors.New("block execution byte limit")
		}
		id, e := execute(l, tx)
		if e != nil {
			results[i] = &abci.ExecTxResult{Code: 1, Log: e.Error(), GasWanted: 1, GasUsed: 1}
			continue
		}
		results[i] = &abci.ExecTxResult{Code: 0, Data: id[:], GasWanted: 1, GasUsed: 1}
	}
	raw, hash, e := l.Snapshot()
	if e != nil {
		return nil, e
	}
	a.pending, a.pendingHeight, a.pendingHash, a.pendingBytes = l, r.Height, hash, raw
	return &abci.ResponseFinalizeBlock{TxResults: results, AppHash: append([]byte(nil), hash[:]...)}, nil
}

// Atomic persisted state. Commit changes the visible state only after fsync and
// rename. Comet's normal replay handles a crash before Commit; no manual reset.
func (a *LabApp) Commit(context.Context, *abci.RequestCommit) (*abci.ResponseCommit, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.pending == nil {
		return nil, errors.New("no finalized block")
	}
	b, e := json.Marshal(diskState{a.pendingHeight, a.pendingBytes, a.pendingHash})
	if e != nil {
		return nil, e
	}
	dir := filepath.Dir(a.path)
	tmp, e := os.CreateTemp(dir, ".continuity-state-")
	if e != nil {
		return nil, e
	}
	name := tmp.Name()
	defer os.Remove(name)
	if _, e = tmp.Write(b); e == nil {
		e = tmp.Sync()
	}
	ce := tmp.Close()
	if e != nil {
		return nil, e
	}
	if ce != nil {
		return nil, ce
	}
	if e = os.Rename(name, a.path); e != nil {
		return nil, e
	}
	f, e := os.Open(dir)
	if e != nil {
		return nil, e
	}
	e = f.Sync()
	f.Close()
	if e != nil {
		return nil, e
	}
	a.state, a.height, a.hash = a.pending, a.pendingHeight, a.pendingHash
	a.pending = nil
	a.pendingBytes = nil
	return &abci.ResponseCommit{}, nil
}
func (a *LabApp) Query(_ context.Context, r *abci.RequestQuery) (*abci.ResponseQuery, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.state == nil {
		return &abci.ResponseQuery{Code: 1, Log: "uninitialized"}, nil
	}
	if r.Height != 0 && r.Height != a.height {
		return &abci.ResponseQuery{Code: 1, Log: "historical state not supported"}, nil
	}
	var v any
	switch r.Path {
	case "/state":
		v = map[string]any{"chain": Chain, "height": a.height, "app_hash": fmt.Sprintf("%X", a.hash), "conservation": a.state.Conservation(), "testnet": true, "value": "none"}
	case "/account":
		raw, e := hex.DecodeString(string(r.Data))
		if e != nil || len(raw) != 32 {
			return &abci.ResponseQuery{Code: 1, Log: "invalid account ID"}, nil
		}
		var id ID
		copy(id[:], raw)
		v, e = a.state.View(id)
		if e != nil {
			return &abci.ResponseQuery{Code: 1, Log: e.Error()}, nil
		}
	default:
		return &abci.ResponseQuery{Code: 1, Log: "unsupported query"}, nil
	}
	b, e := json.Marshal(v)
	if e != nil {
		return nil, e
	}
	return &abci.ResponseQuery{Code: 0, Value: b, Height: a.height}, nil
}
