package continuity

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"

	abci "github.com/cometbft/cometbft/abci/types"
)

func TestProposalRejectTamperAndDuplicate(t *testing.T) {
	ctx := context.Background()
	ledger := New()
	alice := register(t, ledger, 1000*Unit)
	bob := register(t, ledger, 0)
	raw, hash, e := ledger.Snapshot()
	if e != nil {
		t.Fatal(e)
	}
	g, e := json.Marshal(GenesisState{raw, hash})
	if e != nil {
		t.Fatal(e)
	}
	path := filepath.Join(t.TempDir(), "state.json")
	app, e := NewLabApp(path)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = app.InitChain(ctx, &abci.RequestInitChain{ChainId: Chain, InitialHeight: 1, AppStateBytes: g}); e != nil {
		t.Fatal(e)
	}
	i := intent(ledger, alice, Fast)
	i.Recipient = bob.id
	i.Amount = 10 * Unit
	auth := Auth{Hot: alice.hot.sign(Bytes(i))}
	good, _ := json.Marshal(Envelope{Intent: &i, Authorization: &auth})
	changed := i
	changed.Amount = 11 * Unit
	bad, _ := json.Marshal(Envelope{Intent: &changed, Authorization: &auth})
	ch, e := app.CheckTx(ctx, &abci.RequestCheckTx{Tx: bad})
	if e != nil || ch.Code == 0 {
		t.Fatal("altered operation accepted by mempool", e)
	}
	prop, e := app.ProcessProposal(ctx, &abci.RequestProcessProposal{Height: 1, Txs: [][]byte{bad}})
	if e != nil || prop.Status != abci.ResponseProcessProposal_REJECT {
		t.Fatal("forged proposal accepted", e)
	}
	prop, e = app.ProcessProposal(ctx, &abci.RequestProcessProposal{Height: 1, Txs: [][]byte{good, good}})
	if e != nil || prop.Status != abci.ResponseProcessProposal_REJECT {
		t.Fatal("duplicate inside block accepted", e)
	}
	prep, e := app.PrepareProposal(ctx, &abci.RequestPrepareProposal{Height: 1, MaxTxBytes: MaxBlockBytes, Txs: [][]byte{bad, good, good}})
	if e != nil || len(prep.Txs) != 1 {
		t.Fatal("invalid or duplicate selection", e)
	}
	prop, e = app.ProcessProposal(ctx, &abci.RequestProcessProposal{Height: 1, Txs: prep.Txs})
	if e != nil || prop.Status != abci.ResponseProcessProposal_ACCEPT {
		t.Fatal("valid proposal rejected", e)
	}
	finalized, e := app.FinalizeBlock(ctx, &abci.RequestFinalizeBlock{Height: 1, Txs: prep.Txs})
	if e != nil || finalized.TxResults[0].Code != 0 {
		t.Fatal("valid execution", e)
	}
	// Before Commit, readers must still see the previous state.
	old, _ := app.state.View(alice.id)
	if old.Balance != 1000*Unit {
		t.Fatal("uncommitted visible")
	}
	if _, e = app.Commit(ctx, &abci.RequestCommit{}); e != nil {
		t.Fatal(e)
	}
	restored, e := NewLabApp(path)
	if e != nil {
		t.Fatal(e)
	}
	v, _ := restored.state.View(alice.id)
	w, _ := restored.state.View(bob.id)
	if v.Balance != 990*Unit || w.Balance != 10*Unit || restored.height != 1 || !restored.state.Conservation() {
		t.Fatal("restart state mismatch")
	}
	again, e := restored.CheckTx(ctx, &abci.RequestCheckTx{Tx: good})
	if e != nil || again.Code == 0 {
		t.Fatal("post-restart replay accepted")
	}
	t.Log("PASS: malformed signature and repeated nonce rejected in proposal, deterministic selection, atomic commit/restart, uncommitted state hidden")
}
