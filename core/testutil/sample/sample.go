// SPDX-License-Identifier: Apache-2.0
// Adapted from the Cosmos SDK simulation application; modified for TEVRA in 2026.
// See LICENSE and NOTICE in the repository root.

package sample

import (
	"github.com/cosmos/cosmos-sdk/crypto/keys/ed25519"
	sdk "github.com/cosmos/cosmos-sdk/types"
)

// AccAddress returns a sample account address
func AccAddress() string {
	pk := ed25519.GenPrivKey().PubKey()
	addr := pk.Address()
	return sdk.AccAddress(addr).String()
}
