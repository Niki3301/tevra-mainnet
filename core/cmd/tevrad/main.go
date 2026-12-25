// SPDX-License-Identifier: Apache-2.0
// Adapted from the Cosmos SDK simulation application; modified for TEVRA in 2026.
// See LICENSE and NOTICE in the repository root.

package main

import (
	"fmt"
	"os"

	clienthelpers "cosmossdk.io/client/v2/helpers"
	svrcmd "github.com/cosmos/cosmos-sdk/server/cmd"

	"tevra/app"
	"tevra/cmd/tevrad/cmd"
)

func main() {
	rootCmd := cmd.NewRootCmd()
	if err := svrcmd.Execute(rootCmd, clienthelpers.EnvPrefix, app.DefaultNodeHome); err != nil {
		fmt.Fprintln(rootCmd.OutOrStderr(), err)
		os.Exit(1)
	}
}
