package app

import (
	"bytes"
	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/cosmos/cosmos-sdk/x/auth/signing"
	banktypes "github.com/cosmos/cosmos-sdk/x/bank/types"
	"strings"
	"testing"
)

type auditPriorityTx struct {
	signing.Tx
	msg    *banktypes.MsgSend
	signer sdk.AccAddress
}

func (x auditPriorityTx) GetMsgs() []sdk.Msg            { return []sdk.Msg{x.msg} }
func (x auditPriorityTx) GetSigners() ([][]byte, error) { return [][]byte{x.signer}, nil }
func (x auditPriorityTx) FeePayer() []byte              { return x.signer }
func (x auditPriorityTx) FeeGranter() []byte            { return nil }

func TestPriorityCanonicalAddress(t *testing.T) {
	a := sdk.AccAddress(bytes.Repeat([]byte{1}, 20))
	b := sdk.AccAddress(bytes.Repeat([]byte{2}, 20))
	c := sdk.AccAddress(bytes.Repeat([]byte{3}, 20))
	upper := strings.ToUpper(b.String())
	decoded, e := sdk.AccAddressFromBech32(upper)
	if e != nil || !decoded.Equals(b) {
		t.Skip("SDK does not accept uppercase alias")
	}
	mk := func(from, to string, signer sdk.AccAddress, n int64, raw string) candidate {
		tx := auditPriorityTx{msg: &banktypes.MsgSend{FromAddress: from, ToAddress: to, Amount: sdk.NewCoins(sdk.NewInt64Coin("utev", n))}, signer: signer}
		v, ok := classify(func([]byte) (sdk.Tx, error) { return tx, nil }, []byte(raw))
		if !ok {
			t.Fatal("not classified")
		}
		return v
	}
	fund := mk(a.String(), upper, a, 1, "fund")
	spend := mk(b.String(), c.String(), b, 200000000, "spend")
	if got := ids([]candidate{fund, spend}); got != "fund,spend" {
		t.Fatalf("shared-account ordering violated: %s", got)
	}
}
