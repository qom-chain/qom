package evmd

import (
	"math/big"
	"testing"

	gethvm "github.com/ethereum/go-ethereum/core/vm"
	"github.com/stretchr/testify/require"

	cmtproto "github.com/cometbft/cometbft/proto/tendermint/types"

	testconstants "github.com/cosmos/evm/testutil/constants"
	pqauthtypes "github.com/cosmos/evm/x/pqauth/types"
	evmtypes "github.com/cosmos/evm/x/vm/types"

	sdk "github.com/cosmos/cosmos-sdk/types"
	feegrantkeeper "github.com/cosmos/cosmos-sdk/x/feegrant/keeper"
	"github.com/cosmos/cosmos-sdk/x/gov"
	slashingkeeper "github.com/cosmos/cosmos-sdk/x/slashing/keeper"
	slashingtypes "github.com/cosmos/cosmos-sdk/x/slashing/types"
	stakingkeeper "github.com/cosmos/cosmos-sdk/x/staking/keeper"
)

// R1 boundary for the SDK fork hooks wired in NewExampleApp: each one is the
// upstream behaviour at H3-1 and the QOM rule at H3 and H3+1. The behaviour
// behind each hook (hook false = upstream, hook true = QOM rule) is covered by
// the SDK fork's own tests; this pins the wiring to the shared H3 gate.
func TestQOMSDKHooksH3Boundary(t *testing.T) {
	// an earlier test in this package may leave the global EVM config set
	evmtypes.NewEVMConfigurator().ResetTestConfig()
	t.Cleanup(func() { evmtypes.NewEVMConfigurator().ResetTestConfig() })
	const h3 = 500
	t.Cleanup(pqauthtypes.SetHardeningV3ActivationHeightForTesting(h3))
	chain := testconstants.ExampleChainID
	app := Setup(t, chain.ChainID, chain.EVMChainID)

	tomb := sdk.ConsAddress([]byte("tombstoned_cons_addr"))
	fresh := sdk.ConsAddress([]byte("fresh_cons_addr_____"))
	ctx0 := app.NewContextLegacy(false, cmtproto.Header{ChainID: chain.ChainID, Height: h3 - 1})
	require.NoError(t, app.SlashingKeeper.SetValidatorSigningInfo(ctx0, tomb, slashingtypes.ValidatorSigningInfo{Address: tomb.String(), Tombstoned: true}))

	for _, c := range []struct {
		h    int64
		want bool
	}{{h3 - 1, false}, {h3, true}, {h3 + 1, true}} {
		ctx := ctx0.WithBlockHeight(c.h)
		require.Equal(t, c.want, feegrantkeeper.GranterIndexActive(ctx), "GranterIndexActive at %d", c.h)
		require.Equal(t, c.want, gov.ExpeditedVetoRejects(ctx), "ExpeditedVetoRejects at %d", c.h)
		require.Equal(t, c.want, slashingkeeper.KeepStartHeightWhenOverMissed(ctx), "KeepStartHeightWhenOverMissed at %d", c.h)
		require.Equal(t, c.want, stakingkeeper.ConsKeyReuseForbidden(ctx, tomb), "ConsKeyReuseForbidden(tombstoned) at %d", c.h)
		require.False(t, stakingkeeper.ConsKeyReuseForbidden(ctx, fresh), "ConsKeyReuseForbidden(fresh) at %d", c.h)
		evm := &gethvm.EVM{Context: gethvm.BlockContext{BlockNumber: big.NewInt(c.h)}}
		require.Equal(t, c.want, gethvm.PrecompileCopyGasActive(evm), "PrecompileCopyGasActive at %d", c.h)
	}
}
