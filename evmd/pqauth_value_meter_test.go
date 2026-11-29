package evmd

import (
	"math/big"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core"
	"github.com/stretchr/testify/require"

	cmtproto "github.com/cometbft/cometbft/proto/tendermint/types"

	"github.com/cosmos/evm/crypto/ethsecp256k1"
	cmn "github.com/cosmos/evm/precompiles/common"
	distprecompile "github.com/cosmos/evm/precompiles/distribution"
	stakingprecompile "github.com/cosmos/evm/precompiles/staking"
	testconstants "github.com/cosmos/evm/testutil/constants"
	pqauthtypes "github.com/cosmos/evm/x/pqauth/types"
	"github.com/cosmos/evm/x/vm/statedb"
	evmtypes "github.com/cosmos/evm/x/vm/types"

	sdkmath "cosmossdk.io/math"

	storetypes "github.com/cosmos/cosmos-sdk/store/v2/types"
	sdk "github.com/cosmos/cosmos-sdk/types"
	minttypes "github.com/cosmos/cosmos-sdk/x/mint/types"
)

// End-to-end in the app: native QOMX moved by a
// precompile (distribution fundCommunityPool here; the meter is the same for
// 0xD494, staking delegate, gov deposit and ICS-20) is metered after
// execution against the sender's capped window, including on the last slot,
// and an overspend reverts the execution. Accounts without caps are not
// affected.
func TestCappedWindowPostExecutionValueMeter(t *testing.T) {
	t.Cleanup(func() { evmtypes.NewEVMConfigurator().ResetTestConfig() })
	t.Cleanup(pqauthtypes.SetHardeningV2ActivationHeightForTesting(0))
	chain := testconstants.ExampleChainID
	app := Setup(t, chain.ChainID, chain.EVMChainID)
	ctx := app.NewContextLegacy(false, cmtproto.Header{ChainID: chain.ChainID, Height: 10})
	denom := evmtypes.GetEVMCoinDenom()

	newFunded := func() (sdk.AccAddress, common.Address) {
		priv, err := ethsecp256k1.GenerateKey()
		require.NoError(t, err)
		addr := sdk.AccAddress(priv.PubKey().Address())
		acc := app.AccountKeeper.NewAccountWithAddress(ctx, addr)
		require.NoError(t, acc.SetPubKey(priv.PubKey()))
		app.AccountKeeper.SetAccount(ctx, acc)
		coins := sdk.NewCoins(sdk.NewCoin(denom, sdkmath.NewInt(1_000_000_000)))
		require.NoError(t, app.BankKeeper.MintCoins(ctx, minttypes.ModuleName, coins))
		require.NoError(t, app.BankKeeper.SendCoinsFromModuleToAccount(ctx, minttypes.ModuleName, addr, coins))
		return addr, common.BytesToAddress(addr)
	}
	dist := common.HexToAddress(evmtypes.DistributionPrecompileAddress)
	nonces := map[common.Address]uint64{}
	call := func(from, to common.Address, data []byte) *evmtypes.MsgEthereumTxResponse {
		msg := core.Message{
			From: from, To: &to, Nonce: nonces[from], Value: big.NewInt(0), GasLimit: 500_000,
			GasPrice: big.NewInt(0), GasFeeCap: big.NewInt(0), GasTipCap: big.NewInt(0), Data: data,
			SkipNonceChecks: true,
		}
		nonces[from]++
		// Fresh gas meter per message, as each DeliverTx has.
		txCtx := ctx.WithGasMeter(storetypes.NewInfiniteGasMeter())
		db := statedb.New(txCtx, app.EVMKeeper, statedb.NewEmptyTxConfig())
		res, err := app.EVMKeeper.ApplyMessage(txCtx, db, msg, nil, true, false, false)
		require.NoError(t, err)
		return res
	}
	fund := func(from common.Address, amount int64) *evmtypes.MsgEthereumTxResponse {
		data, err := distprecompile.ABI.Pack(distprecompile.FundCommunityPoolMethod, from, []cmn.Coin{{Denom: denom, Amount: big.NewInt(amount)}})
		require.NoError(t, err)
		return call(from, dist, data)
	}
	bal := func(a sdk.AccAddress) int64 { return app.BankKeeper.GetBalance(ctx, a, denom).Amount.Int64() }

	// Control: no capped window, big move works.
	freeAddr, free := newFunded()
	res := fund(free, 5_000_000)
	require.False(t, res.Failed(), res.VmError)
	require.Equal(t, int64(995_000_000), bal(freeAddr))

	// Capped: 3 tx, Max QOMX 1000, per tx 700.
	addr, owner := newFunded()
	_, err := app.PQAuthKeeper.OpenEVMWindowCapped(ctx, addr, pqauthtypes.EVMWindowCapsRequest{
		MaxTxCount: 3, MaxValue: big.NewInt(1000), MaxValuePerTx: big.NewInt(700),
	})
	require.NoError(t, err)

	res = fund(owner, 600)
	require.False(t, res.Failed(), res.VmError)
	caps, _ := app.PQAuthKeeper.GetEVMWindowCaps(ctx, addr)
	require.Equal(t, int64(400), caps.ValueRemaining.Int64())
	require.Equal(t, int64(999_999_400), bal(addr))

	// Over the remaining value: reverted, nothing moved, nothing consumed.
	res = fund(owner, 401)
	require.True(t, res.Failed())
	require.Contains(t, res.VmError, "value cap exceeded")
	require.Equal(t, int64(999_999_400), bal(addr))
	caps, _ = app.PQAuthKeeper.GetEVMWindowCaps(ctx, addr)
	require.Equal(t, int64(400), caps.ValueRemaining.Int64())

	// Last slot: the window reads closed, the in-flight tx is metered.
	for caps.TxRemaining > 0 {
		_, err = app.PQAuthKeeper.ConsumeEVMWindowCaps(ctx, addr, nil, false, big.NewInt(0))
		require.NoError(t, err)
		caps, _ = app.PQAuthKeeper.GetEVMWindowCaps(ctx, addr)
	}
	require.False(t, app.PQAuthKeeper.IsEVMWindowOpen(ctx, addr))
	res = fund(owner, 1_000_000)
	require.True(t, res.Failed(), "last-slot drain must be refused")
	require.Equal(t, int64(999_999_400), bal(addr))
	res = fund(owner, 400)
	require.False(t, res.Failed(), res.VmError)
	require.Equal(t, int64(999_999_000), bal(addr))
	caps, _ = app.PQAuthKeeper.GetEVMWindowCaps(ctx, addr)
	require.Zero(t, caps.ValueRemaining.Sign())

	// Per tx: per-tx-only window, 700 > 500 refused.
	addr2, owner2 := newFunded()
	_, err = app.PQAuthKeeper.OpenEVMWindowCapped(ctx, addr2, pqauthtypes.EVMWindowCapsRequest{
		MaxTxCount: 5, MaxValue: pqauthtypes.MaxUint256, MaxValuePerTx: big.NewInt(500),
	})
	require.NoError(t, err)
	require.True(t, fund(owner2, 501).Failed())
	require.False(t, fund(owner2, 500).Failed())
	r3 := fund(owner2, 500)
	require.False(t, r3.Failed(), "per tx, not per window: %s", r3.VmError)

	// Staking delegate is metered the same way.
	addr3, owner3 := newFunded()
	_, err = app.PQAuthKeeper.OpenEVMWindowCapped(ctx, addr3, pqauthtypes.EVMWindowCapsRequest{
		MaxTxCount: 5, MaxValue: big.NewInt(1000), MaxValuePerTx: pqauthtypes.MaxUint256,
	})
	require.NoError(t, err)
	vals, err := app.StakingKeeper.GetAllValidators(ctx)
	require.NoError(t, err)
	require.NotEmpty(t, vals)
	stakingAddr := common.HexToAddress(evmtypes.StakingPrecompileAddress)
	delegate := func(amount int64) *evmtypes.MsgEthereumTxResponse {
		data, err := stakingprecompile.ABI.Pack(stakingprecompile.DelegateMethod, owner3, vals[0].OperatorAddress, big.NewInt(amount))
		require.NoError(t, err)
		return call(owner3, stakingAddr, data)
	}
	// Mainnet bonds the EVM coin (aqomx); the test app bonds "stake".
	sp, err := app.StakingKeeper.GetParams(ctx)
	require.NoError(t, err)
	sp.BondDenom = denom
	require.NoError(t, app.StakingKeeper.SetParams(ctx, sp))
	res = delegate(1001)
	require.True(t, res.Failed())
	require.Contains(t, res.VmError, "value cap exceeded")
	require.Equal(t, int64(1_000_000_000), bal(addr3))
	res = delegate(1000)
	require.False(t, res.Failed(), res.VmError)
	require.Equal(t, int64(999_999_000), bal(addr3))
}
