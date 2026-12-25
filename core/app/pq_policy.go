package app

import (
	"fmt"
	"github.com/cosmos/cosmos-sdk/crypto/keys/mldsa65"
	sdk "github.com/cosmos/cosmos-sdk/types"
	sdkerrors "github.com/cosmos/cosmos-sdk/types/errors"
	"github.com/cosmos/cosmos-sdk/x/auth/signing"
	"strings"
)

// strictPQAnte preserves all SDK fee, sequence and signature checks and then
// enforces our testnet consensus rule: every transaction signer has an ML-DSA-65
// account key. Legacy key types and legacy multisig wrappers are not accepted.
// This does not make the entire network post-quantum: P2P authentication, light
// clients, key derivation and address size need separate review.
func (app *App) strictPQAnte(base sdk.AnteHandler) sdk.AnteHandler {
	if base == nil {
		panic("TEVRA PQ policy requires the SDK ante handler")
	}
	return func(ctx sdk.Context, tx sdk.Tx, simulate bool) (sdk.Context, error) {
		// SDK CheckTx may expose a height-zero context immediately after an
		// existing node is restarted, before it processes a fresh block.
		// Authentication would use genesis account number zero and misleadingly
		// report a valid pending signature invalid. Fail closed and instruct
		// the client to retry the same bytes after a fresh committed header.
		// No change to consensus, genesis, simulation, or signature verification.
		if !simulate && ctx.IsCheckTx() && ctx.BlockHeight() == 0 && app.LastBlockHeight() > 0 {
			return ctx, sdkerrors.ErrInvalidRequest.Wrap("node recovering; wait for next committed block and retry the same signed bytes")
		}
		next, err := base(ctx, tx, simulate)
		if err != nil || simulate {
			return next, err
		}
		stx, ok := tx.(signing.SigVerifiableTx)
		if !ok {
			return next, fmt.Errorf("TEVRA requires a signed transaction")
		}
		signers, err := stx.GetSigners()
		if err != nil {
			return next, err
		}
		keys, err := stx.GetPubKeys()
		if err != nil {
			return next, err
		}
		if len(signers) == 0 || len(signers) != len(keys) {
			return next, fmt.Errorf("TEVRA invalid signer list")
		}
		for i, signer := range signers {
			key := keys[i]
			if key == nil {
				account := app.AuthKeeper.GetAccount(next, sdk.AccAddress(signer))
				if account == nil {
					return next, fmt.Errorf("TEVRA signer account missing")
				}
				key = account.GetPubKey()
			}
			if _, ok := key.(*mldsa65.PubKey); !ok {
				return next, fmt.Errorf("TEVRA requires ML-DSA-65 account signatures")
			}
		}
		// Until audited civic identity/governance is wired in, disable coin-weighted
		// governance writes. Also reject delegated execution as a potential bypass.
		// This is a conservative testnet gate, not a fully audited all-module policy.
		for _, msg := range tx.GetMsgs() {
			url := sdk.MsgTypeURL(msg)
			if strings.HasPrefix(url, "/cosmos.gov.") || url == "/cosmos.authz.v1beta1.MsgExec" {
				return next, fmt.Errorf("TEVRA civic governance is not yet active; token-weighted governance disabled")
			}
		}
		return next, nil
	}
}
