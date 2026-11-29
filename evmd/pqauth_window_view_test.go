package evmd

import (
	"math/big"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/stretchr/testify/require"

	cmtproto "github.com/cometbft/cometbft/proto/tendermint/types"

	"github.com/cosmos/evm/crypto/ethsecp256k1"
	pqauthprecompile "github.com/cosmos/evm/precompiles/pq/pqauth"
	testconstants "github.com/cosmos/evm/testutil/constants"
	pqauthtypes "github.com/cosmos/evm/x/pqauth/types"
	evmtypes "github.com/cosmos/evm/x/vm/types"

	sdk "github.com/cosmos/cosmos-sdk/types"
)

// The capped-window fix keeps an exhausted capped window's future expiry; the
// windowOpenUntil view must still report it as closed (current height), as
// it did before the fix, so wallets and dapps do not show it open.
func TestWindowOpenUntilExhaustedCappedWindow(t *testing.T) {
	t.Cleanup(func() { evmtypes.NewEVMConfigurator().ResetTestConfig() })
	t.Cleanup(pqauthtypes.SetHardeningV2ActivationHeightForTesting(0))
	chain := testconstants.ExampleChainID
	app := Setup(t, chain.ChainID, chain.EVMChainID)
	ctx := app.NewContextLegacy(false, cmtproto.Header{ChainID: chain.ChainID, Height: 10})

	priv, err := ethsecp256k1.GenerateKey()
	require.NoError(t, err)
	addr := sdk.AccAddress(priv.PubKey().Address())
	acc := app.AccountKeeper.NewAccountWithAddress(ctx, addr)
	require.NoError(t, acc.SetPubKey(priv.PubKey()))
	app.AccountKeeper.SetAccount(ctx, acc)

	p := pqauthprecompile.NewPrecompile(&app.PQAuthKeeper, app.AccountKeeper)
	m := p.Methods[pqauthprecompile.WindowOpenUntilMethod]
	until := func() uint64 {
		bz, err := p.WindowOpenUntil(ctx, &m, []interface{}{common.BytesToAddress(addr)})
		require.NoError(t, err)
		out, err := m.Outputs.Unpack(bz)
		require.NoError(t, err)
		return out[0].(uint64)
	}
	require.Zero(t, until())
	expiry, err := app.PQAuthKeeper.OpenEVMWindowCapped(ctx, addr, pqauthtypes.EVMWindowCapsRequest{MaxTxCount: 1, MaxValue: big.NewInt(10), MaxValuePerTx: pqauthtypes.MaxUint256})
	require.NoError(t, err)
	require.Equal(t, uint64(expiry), until())
	_, err = app.PQAuthKeeper.ConsumeEVMWindowCaps(ctx, addr, nil, false, big.NewInt(0))
	require.NoError(t, err)
	require.Equal(t, uint64(ctx.BlockHeight()), until(), "used-up window reads closed")
}
