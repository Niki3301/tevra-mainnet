package app

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/cosmos/cosmos-sdk/types/mempool"
	banktypes "github.com/cosmos/cosmos-sdk/x/bank/types"
	"testing"
)

type fullQueueTestTx struct {
	auditPriorityTx
	name string
	gas  uint64
}

func (tx fullQueueTestTx) GetGas() uint64 { return tx.gas }
func fixtureQueue(maxTx, maxBytes int) (*fullQueue, func(string, byte, byte, int64) sdk.Tx) {
	fixtures := map[string]sdk.Tx{}
	mk := func(name string, a, b byte, amount int64) sdk.Tx {
		from := sdk.AccAddress(bytes.Repeat([]byte{a}, 20))
		to := sdk.AccAddress(bytes.Repeat([]byte{b}, 20))
		tx := fullQueueTestTx{auditPriorityTx: auditPriorityTx{signer: from, msg: &banktypes.MsgSend{FromAddress: from.String(), ToAddress: to.String(), Amount: sdk.NewCoins(sdk.NewInt64Coin("utev", amount))}}, name: name, gas: 2000000}
		fixtures[name] = tx
		return tx
	}
	enc := func(tx sdk.Tx) ([]byte, error) {
		v, ok := tx.(fullQueueTestTx)
		if !ok {
			return nil, fmt.Errorf("unknown tx")
		}
		return []byte(v.name), nil
	}
	dec := func(b []byte) (sdk.Tx, error) {
		tx, ok := fixtures[string(b)]
		if !ok {
			return nil, fmt.Errorf("unknown bytes")
		}
		return tx, nil
	}
	return newFullQueue(enc, dec, maxTx, maxBytes), mk
}
func TestFullQueueReverseCap(t *testing.T) {
	p, mk := fixtureQueue(30, 4096)
	ctx := context.Background()
	for j := 0; j < 18; j++ {
		amount := int64(150000000)
		if j >= 12 {
			amount = 1000000
		}
		tx := mk(fmt.Sprintf("tx%02d", j), byte(j+1), byte(j+30), amount)
		if e := p.Insert(ctx, tx, mempool.InsertOption{GasWanted: 2000000}); e != nil {
			t.Fatal(e)
		}
	}
	var extras [][]byte
	for i := 0; i < 9; i++ {
		extras = append(extras, []byte(fmt.Sprintf("tx%02d", i)))
	}
	rows := p.snapshot(extras)
	if len(rows) != 18 {
		t.Fatalf("expected full pool 18, got %d", len(rows))
	}
	small := 0
	for i, r := range rows {
		tx := r.Tx.(fullQueueTestTx)
		if r.GasWanted != 2000000 {
			t.Fatal("ante gas lost")
		}
		if i < 9 && tx.msg.Amount[0].Amount.Int64() == 1000000 {
			small++
		}
	}
	if small < 3 {
		t.Fatalf("ordinary lane did not reach first 9: %d", small)
	}
	if p.CountTx() != 18 {
		t.Fatal("select modified mempool")
	}
}
func TestFullQueueBoundsDedupRemove(t *testing.T) {
	p, mk := fixtureQueue(2, 8)
	ctx := context.Background()
	a := mk("aaaa", 1, 2, 1)
	b := mk("bbbb", 3, 4, 150000000)
	c := mk("c", 5, 6, 1)
	for _, tx := range []sdk.Tx{a, a, b} {
		if e := p.Insert(ctx, tx, mempool.InsertOption{GasWanted: 99}); e != nil {
			t.Fatal(e)
		}
	}
	if p.CountTx() != 2 || p.size != 8 {
		t.Fatal("duplicate grew queue")
	}
	if e := p.Insert(ctx, c, mempool.InsertOption{}); !errors.Is(e, mempool.ErrMempoolTxMaxCapacity) {
		t.Fatalf("capacity: %v", e)
	}
	if e := p.Remove(a); e != nil {
		t.Fatal(e)
	}
	if e := p.Remove(a); !errors.Is(e, mempool.ErrTxNotFound) {
		t.Fatalf("missing removal: %v", e)
	}
	if e := p.Insert(ctx, c, mempool.InsertOption{GasWanted: 23}); e != nil {
		t.Fatal(e)
	}
	if p.size != 5 || p.CountTx() != 2 {
		t.Fatal("capacity not reclaimed")
	}
	seen := 0
	p.SelectBy(ctx, nil, func(r mempool.PooledTx) bool { seen++; return false })
	if seen != 1 {
		t.Fatal("callback stop ignored")
	}
}
func TestFullQueueDependencyAndFallback(t *testing.T) {
	p, mk := fixtureQueue(10, 4096)
	ctx := context.Background()
	fund := mk("fund", 1, 2, 1)
	spend := mk("spend", 2, 3, 200000000)
	gap := mk("extra", 4, 5, 150000000)
	for _, tx := range []sdk.Tx{fund, spend} {
		if e := p.Insert(ctx, tx, mempool.InsertOption{GasWanted: 123}); e != nil {
			t.Fatal(e)
		}
	}
	rows := p.snapshot([][]byte{[]byte("spend"), []byte("extra"), []byte("extra"), []byte("invalid")})
	if len(rows) != 3 || rows[0].Tx.(fullQueueTestTx).name != "fund" || rows[1].Tx.(fullQueueTestTx).name != "spend" || rows[2].Tx.(fullQueueTestTx).name != "extra" {
		t.Fatal("dependency/fallback ordering")
	}
	if rows[2].GasWanted != gap.(fullQueueTestTx).gas || p.CountTx() != 2 {
		t.Fatal("fallback cached or missing gas")
	}
}
