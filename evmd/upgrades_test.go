package evmd

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/require"

	cmtproto "github.com/cometbft/cometbft/proto/tendermint/types"

	testconstants "github.com/cosmos/evm/testutil/constants"
	pqauthtypes "github.com/cosmos/evm/x/pqauth/types"
	evmtypes "github.com/cosmos/evm/x/vm/types"

	upgradetypes "github.com/cosmos/cosmos-sdk/x/upgrade/types"
)

// The v1.1.0-quantum-vault handler activates the pqauth
// precompile (0x0402) in sorted order, is idempotent when it is already
// active, leaves module versions unchanged (RunMigrations no-op), and the
// app wires the capped-window value meter into the EVM keeper.
func TestQuantumVaultUpgradeHandler(t *testing.T) {
	t.Cleanup(func() { evmtypes.NewEVMConfigurator().ResetTestConfig() })
	t.Cleanup(pqauthtypes.SetHardeningV2ActivationHeightForTesting(0))
	chain := testconstants.ExampleChainID
	app := Setup(t, chain.ChainID, chain.EVMChainID)
	ctx := app.NewContextLegacy(false, cmtproto.Header{ChainID: chain.ChainID, Height: 10})

	require.True(t, app.UpgradeKeeper.HasHandler(QuantumVaultUpgradeName))
	require.True(t, app.EVMKeeper.HasEVMWindowValueMeter(), "value meter must be wired")

	pq := evmtypes.PQAuthPrecompileAddress
	params := app.EVMKeeper.GetParams(ctx)
	// Simulate the v1.0.3 state: 0x0402 not active.
	params.ActiveStaticPrecompiles = slices.DeleteFunc(slices.Clone(params.ActiveStaticPrecompiles), func(a string) bool { return a == pq })
	require.NoError(t, app.EVMKeeper.SetParams(ctx, params))
	before := slices.Clone(params.ActiveStaticPrecompiles)
	vmBefore, err := app.UpgradeKeeper.GetModuleVersionMap(ctx)
	require.NoError(t, err)

	plan := upgradetypes.Plan{Name: QuantumVaultUpgradeName, Height: 10}
	require.NoError(t, app.UpgradeKeeper.ApplyUpgrade(ctx, plan))

	after := app.EVMKeeper.GetParams(ctx).ActiveStaticPrecompiles
	require.Contains(t, after, pq)
	require.True(t, slices.IsSorted(after))
	require.Len(t, after, len(before)+1)
	for _, a := range before {
		require.Contains(t, after, a)
	}
	vmAfter, err := app.UpgradeKeeper.GetModuleVersionMap(ctx)
	require.NoError(t, err)
	require.Equal(t, vmBefore, vmAfter, "no module migration")

	// Idempotent: running it again with 0x0402 already active changes nothing.
	plan2 := upgradetypes.Plan{Name: QuantumVaultUpgradeName, Height: 11}
	require.NoError(t, app.UpgradeKeeper.ApplyUpgrade(ctx.WithBlockHeight(11), plan2))
	require.Equal(t, after, app.EVMKeeper.GetParams(ctx).ActiveStaticPrecompiles)
}
