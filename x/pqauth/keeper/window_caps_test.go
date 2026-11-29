package keeper_test

import (
	"math/big"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/cosmos/evm/crypto/ethsecp256k1"
	pqauth "github.com/cosmos/evm/x/pqauth"
	"github.com/cosmos/evm/x/pqauth/keeper"
	"github.com/cosmos/evm/x/pqauth/types"

	storetypes "github.com/cosmos/cosmos-sdk/store/v2/types"
	"github.com/cosmos/cosmos-sdk/testutil"
	sdk "github.com/cosmos/cosmos-sdk/types"
	authtypes "github.com/cosmos/cosmos-sdk/x/auth/types"
)

func capsReq(maxTx uint64, maxValue, perTx int64, targets ...[20]byte) types.EVMWindowCapsRequest {
	mv, pt := types.MaxUint256, types.MaxUint256
	if maxValue >= 0 {
		mv = big.NewInt(maxValue)
	}
	if perTx >= 0 {
		pt = big.NewInt(perTx)
	}
	return types.EVMWindowCapsRequest{MaxTxCount: maxTx, MaxValue: mv, MaxValuePerTx: pt, AllowedTargets: targets}
}

func newEthAccount(t *testing.T) (sdk.AccAddress, sdk.AccountI) {
	t.Helper()
	ethPriv, err := ethsecp256k1.GenerateKey()
	require.NoError(t, err)
	addr := sdk.AccAddress(ethPriv.PubKey().Address())
	return addr, authtypes.NewBaseAccount(addr, ethPriv.PubKey(), 1, 0)
}

func TestCappedWindowLifecycle(t *testing.T) {
	addr, acc := newEthAccount(t)
	ctx, k := setupKeeper(t, acc)
	ctx = ctx.WithBlockHeight(10)
	require.NoError(t, k.SetParams(ctx, types.Params{EvmWindowDuration: 20}))

	expiry, err := k.OpenEVMWindowCapped(ctx, addr, capsReq(2, 1000, -1))
	require.NoError(t, err)
	require.Equal(t, int64(30), expiry)
	require.True(t, k.IsEVMWindowOpen(ctx, addr))
	require.True(t, k.IsEVMWindowCapped(ctx, addr))
	stored, ok := k.GetEVMWindowExpiry(ctx, addr)
	require.True(t, ok)
	require.Equal(t, expiry, stored)

	to := [20]byte{0xaa}
	found, err := k.ConsumeEVMWindowCaps(ctx, addr, &to, true, big.NewInt(600))
	require.NoError(t, err)
	require.True(t, found)
	caps, _ := k.GetEVMWindowCaps(ctx, addr)
	require.Equal(t, uint64(1), caps.TxRemaining)
	require.Equal(t, int64(400), caps.ValueRemaining.Int64())

	// Over the remaining value: rejected, nothing written.
	_, err = k.ConsumeEVMWindowCaps(ctx, addr, &to, true, big.NewInt(401))
	require.ErrorIs(t, err, types.ErrInvalidEVMWindow)
	caps, _ = k.GetEVMWindowCaps(ctx, addr)
	require.Equal(t, uint64(1), caps.TxRemaining)

	// Last tx exhausts the count: the window reads closed for every later
	// transaction, but the exhausted record is kept so the
	// in-flight last transaction stays metered until it has executed.
	_, err = k.ConsumeEVMWindowCaps(ctx, addr, &to, true, big.NewInt(400))
	require.NoError(t, err)
	require.False(t, k.IsEVMWindowOpen(ctx, addr))
	require.True(t, k.IsEVMWindowCapped(ctx, addr))
	require.True(t, k.IsEVMWindowInFlight(ctx, addr))
	caps, _ = k.GetEVMWindowCaps(ctx, addr)
	require.Zero(t, caps.TxRemaining)
	stored, _ = k.GetEVMWindowExpiry(ctx, addr)
	require.Equal(t, expiry, stored)
	q, err := k.EVMWindow(ctx, &types.QueryEVMWindowRequest{Account: addr.String()})
	require.NoError(t, err)
	require.False(t, q.Open)
	// No further transaction is admitted.
	_, err = k.ConsumeEVMWindowCaps(ctx, addr, &to, true, big.NewInt(0))
	require.ErrorIs(t, err, types.ErrInvalidEVMWindow)
	// Closing an exhausted window keeps it closed (deleting the caps alone
	// would re-open it uncapped).
	closed, err := k.CloseEVMWindow(ctx, addr)
	require.NoError(t, err)
	require.False(t, closed)
	require.False(t, k.IsEVMWindowOpen(ctx, addr))
	require.False(t, k.IsEVMWindowOpen(ctx.WithBlockHeight(11), addr))
	require.False(t, k.IsEVMWindowCapped(ctx, addr))
	require.False(t, k.IsEVMWindowInFlight(ctx, addr))

	// Caps on a closed window cannot be consumed.
	_, err = k.OpenEVMWindowCapped(ctx, addr, capsReq(3, -1, -1))
	require.NoError(t, err)
	late := ctx.WithBlockHeight(30)
	require.False(t, k.IsEVMWindowOpen(late, addr), "expired")
	_, err = k.ConsumeEVMWindowCaps(late, addr, &to, true, big.NewInt(0))
	require.ErrorIs(t, err, types.ErrInvalidEVMWindow)
}

func TestCappedWindowMixedWithUncapped(t *testing.T) {
	addr, acc := newEthAccount(t)
	ctx, k := setupKeeper(t, acc)
	ctx = ctx.WithBlockHeight(10)

	// Uncapped → capped: caps apply.
	_, err := k.OpenEVMWindow(ctx, &types.MsgOpenEVMWindow{Signer: addr.String()})
	require.NoError(t, err)
	require.False(t, k.IsEVMWindowCapped(ctx, addr))
	found, err := k.ConsumeEVMWindowCaps(ctx, addr, nil, true, big.NewInt(1))
	require.NoError(t, err)
	require.False(t, found, "uncapped window has nothing to consume")

	_, err = k.OpenEVMWindowCapped(ctx, addr, capsReq(1, -1, -1))
	require.NoError(t, err)
	require.True(t, k.IsEVMWindowCapped(ctx, addr))

	// Capped → uncapped (MsgOpenEVMWindow / openEVMWindow): caps are cleared,
	// so they never leak into the next window.
	_, err = k.OpenEVMWindow(ctx, &types.MsgOpenEVMWindow{Signer: addr.String()})
	require.NoError(t, err)
	require.False(t, k.IsEVMWindowCapped(ctx, addr))
	require.True(t, k.IsEVMWindowOpen(ctx, addr))

	// Capped → capped: the new caps replace the old ones entirely.
	_, err = k.OpenEVMWindowCapped(ctx, addr, capsReq(5, 10, -1))
	require.NoError(t, err)
	_, err = k.ConsumeEVMWindowCaps(ctx, addr, nil, true, big.NewInt(4))
	require.NoError(t, err)
	_, err = k.OpenEVMWindowCapped(ctx, addr, capsReq(7, 100, 50))
	require.NoError(t, err)
	caps, _ := k.GetEVMWindowCaps(ctx, addr)
	require.Equal(t, uint64(7), caps.TxRemaining)
	require.Equal(t, int64(100), caps.ValueRemaining.Int64())
	require.Equal(t, int64(50), caps.MaxValuePerTx.Int64())

	// Invalid requests leave state unchanged.
	_, err = k.OpenEVMWindowCapped(ctx, addr, capsReq(0, -1, -1))
	require.ErrorIs(t, err, types.ErrInvalidEVMWindow)
	caps, _ = k.GetEVMWindowCaps(ctx, addr)
	require.Equal(t, uint64(7), caps.TxRemaining)
}

func TestCloseEVMWindow(t *testing.T) {
	addr, acc := newEthAccount(t)
	ctx, k := setupKeeper(t, acc)
	ctx = ctx.WithBlockHeight(10)

	closed, err := k.CloseEVMWindow(ctx, addr)
	require.NoError(t, err)
	require.False(t, closed, "nothing to close")

	_, err = k.OpenEVMWindowCapped(ctx, addr, capsReq(5, -1, -1))
	require.NoError(t, err)
	closed, err = k.CloseEVMWindow(ctx, addr)
	require.NoError(t, err)
	require.True(t, closed)
	require.False(t, k.IsEVMWindowOpen(ctx, addr))
	require.False(t, k.IsEVMWindowCapped(ctx, addr))

	_, err = k.OpenEVMWindow(ctx, &types.MsgOpenEVMWindow{Signer: addr.String()})
	require.NoError(t, err)
	closed, err = k.CloseEVMWindow(ctx, addr)
	require.NoError(t, err)
	require.True(t, closed)
	require.False(t, k.IsEVMWindowOpen(ctx, addr))
}

func TestCappedWindowStaleCapsFailClosed(t *testing.T) {
	addr, acc := newEthAccount(t)
	ctx, k, key := setupKeeperWithKey(t, acc)
	ctx = ctx.WithBlockHeight(10)
	_, err := k.OpenEVMWindowCapped(ctx, addr, capsReq(5, -1, -1))
	require.NoError(t, err)
	// Simulate an expiry write that bypassed SetEVMWindowExpiry (not
	// reachable in code): caps no longer match the window → closed.
	bz, err := types.EncodeEVMWindowExpiry(99)
	require.NoError(t, err)
	ctx.KVStore(key).Set(types.EVMWindowStoreKey(addr), bz)
	require.False(t, k.IsEVMWindowOpen(ctx, addr))
	_, err = k.ConsumeEVMWindowCaps(ctx, addr, nil, true, big.NewInt(0))
	require.ErrorIs(t, err, types.ErrInvalidEVMWindow)
}

func TestExportGenesisSkipsCappedWindows(t *testing.T) {
	a1, acc1 := newEthAccount(t)
	a2, acc2 := newEthAccount(t)
	ctx, k := setupKeeper(t, acc1, acc2)
	ctx = ctx.WithBlockHeight(10)
	_, err := k.OpenEVMWindow(ctx, &types.MsgOpenEVMWindow{Signer: a1.String()})
	require.NoError(t, err)
	_, err = k.OpenEVMWindowCapped(ctx, a2, capsReq(5, -1, -1))
	require.NoError(t, err)
	gs := pqauth.ExportGenesis(ctx, k)
	require.Len(t, gs.Windows, 1)
	require.Equal(t, a1.String(), gs.Windows[0].Account)
}

// Uncapped paths must charge exactly the gas they charged before caps
// existed (caps reads/clears use the unmetered store).
func TestUncappedWindowGasUnchanged(t *testing.T) {
	addr, acc := newEthAccount(t)
	ctx, k := setupKeeper(t, acc)
	ctx = ctx.WithBlockHeight(10)
	measure := func(f func(sdk.Context)) uint64 {
		c := ctx.WithGasMeter(storetypes.NewInfiniteGasMeter())
		f(c)
		return c.GasMeter().GasConsumed()
	}
	open := func(c sdk.Context) {
		_, err := k.OpenEVMWindow(c, &types.MsgOpenEVMWindow{Signer: addr.String()})
		require.NoError(t, err)
	}
	isOpen := func(c sdk.Context) { k.IsEVMWindowOpen(c, addr) }
	g1 := measure(open)
	o1 := measure(isOpen)
	// After a capped window existed, the uncapped open costs the same.
	_, err := k.OpenEVMWindowCapped(ctx, addr, capsReq(5, -1, -1))
	require.NoError(t, err)
	g2 := measure(open)
	o2 := measure(isOpen)
	require.Equal(t, g1, g2)
	require.Equal(t, o1, o2)
	// Reference: the pre-caps code charges one Get (expiry read) for
	// IsEVMWindowOpen and Get+Set for open. ReadCostFlat 1000 + per-byte.
	cfg := storetypes.KVGasConfig()
	keyLen := uint64(1 + len(addr))
	wantIsOpen := cfg.ReadCostFlat + cfg.ReadCostPerByte*(keyLen+8)
	require.Equal(t, wantIsOpen, o1, "IsEVMWindowOpen gas equals one metered expiry read")
}

func setupKeeperWithKey(t *testing.T, accs ...sdk.AccountI) (sdk.Context, keeper.Keeper, storetypes.StoreKey) {
	t.Helper()
	key := storetypes.NewKVStoreKey(types.StoreKey)
	ctx := testutil.DefaultContext(key, storetypes.NewTransientStoreKey("transient_caps")).WithChainID(testChainID)
	accounts := make(map[string]sdk.AccountI, len(accs))
	for _, acc := range accs {
		accounts[acc.GetAddress().String()] = acc
	}
	k := keeper.NewKeeper(key, accountKeeperStub{accounts: accounts})
	k.SetDelegationKeepers(nopAuthz{}, nopFees{}, nil)
	k.SetEVMKeepers(memEVM{}, &memERC20{})
	return ctx, k, key
}

func TestSessionWindowUsesRequestedDuration(t *testing.T) {
	addr, acc := newEthAccount(t)
	ctx, k := setupKeeper(t, acc)
	ctx = ctx.WithBlockHeight(10)
	require.NoError(t, k.SetParams(ctx, types.Params{EvmWindowDuration: 20}))
	r := capsReq(100, -1, -1)
	r.Duration = 28800
	expiry, err := k.OpenEVMWindowCapped(ctx, addr, r)
	require.NoError(t, err)
	require.Equal(t, int64(10+28800), expiry)
	require.True(t, k.IsEVMWindowOpen(ctx.WithBlockHeight(28000), addr))
	// close early still works
	closed, err := k.CloseEVMWindow(ctx.WithBlockHeight(11), addr)
	require.NoError(t, err)
	require.True(t, closed)
	require.False(t, k.IsEVMWindowOpen(ctx.WithBlockHeight(12), addr))
	// over the ceiling / no real cap: refused
	r.Duration = types.MaxSessionEVMWindowDuration + 1
	_, err = k.OpenEVMWindowCapped(ctx, addr, r)
	require.Error(t, err)
	r = capsReq(types.UnlimitedTxCount, -1, -1, [20]byte{1})
	r.Duration = 100
	_, err = k.OpenEVMWindowCapped(ctx, addr, r)
	require.Error(t, err)
}

// Post-execution value meter: extra native QOMX moved
// during execution counts against Max QOMX, and the whole transaction
// (cost + extra) against the per-transaction limit.
func TestConsumeEVMWindowTxValue(t *testing.T) {
	addr, acc := newEthAccount(t)
	ctx, k := setupKeeper(t, acc)
	ctx = ctx.WithBlockHeight(10)
	require.NoError(t, k.SetParams(ctx, types.Params{EvmWindowDuration: 20}))

	// No capped window: meter inactive; zero extra is always a no-op.
	require.False(t, k.EVMWindowValueMeterActive(ctx, addr))
	require.NoError(t, k.ConsumeEVMWindowTxValue(ctx, addr, big.NewInt(0), big.NewInt(0)))

	// Value-capped window (1000 total, 700 per tx, 3 tx).
	_, err := k.OpenEVMWindowCapped(ctx, addr, capsReq(3, 1000, 700))
	require.NoError(t, err)
	require.True(t, k.EVMWindowValueMeterActive(ctx, addr))
	exp, rem, ok := k.EVMWindowValueCapState(ctx, addr)
	require.True(t, ok)
	require.Equal(t, int64(30), exp)
	require.Equal(t, int64(1000), rem.Int64())

	require.NoError(t, k.ConsumeEVMWindowTxValue(ctx, addr, big.NewInt(600), big.NewInt(100)))
	caps, _ := k.GetEVMWindowCaps(ctx, addr)
	require.Equal(t, int64(400), caps.ValueRemaining.Int64())
	require.Equal(t, uint64(3), caps.TxRemaining, "metering does not use a transaction slot")

	// Per transaction: cost 301 + extra 400 = 701 > 700 refused.
	require.ErrorContains(t, k.ConsumeEVMWindowTxValue(ctx, addr, big.NewInt(400), big.NewInt(301)), "per-transaction limit")
	// Over the remaining value.
	require.ErrorContains(t, k.ConsumeEVMWindowTxValue(ctx, addr, big.NewInt(401), big.NewInt(0)), "remaining value")
	caps, _ = k.GetEVMWindowCaps(ctx, addr)
	require.Equal(t, int64(400), caps.ValueRemaining.Int64())
	require.NoError(t, k.ConsumeEVMWindowTxValue(ctx, addr, big.NewInt(400), big.NewInt(300)))
	require.ErrorContains(t, k.ConsumeEVMWindowTxValue(ctx, addr, big.NewInt(1), big.NewInt(0)), "remaining value")
	require.ErrorContains(t, k.ConsumeEVMWindowTxValue(ctx, addr, big.NewInt(-1), big.NewInt(0)), "invalid")

	// Window past its expiry, or closed during the tx: extra fails closed.
	require.False(t, k.EVMWindowValueMeterActive(ctx.WithBlockHeight(31), addr))
	require.ErrorContains(t, k.ConsumeEVMWindowTxValue(ctx.WithBlockHeight(31), addr, big.NewInt(1), big.NewInt(0)), "closed or replaced")

	// Tx-only cap (no value limit): meter inactive.
	addr2, acc2 := newEthAccount(t)
	ctx2, k2 := setupKeeper(t, acc2)
	ctx2 = ctx2.WithBlockHeight(10)
	require.NoError(t, k2.SetParams(ctx2, types.Params{EvmWindowDuration: 20}))
	_, err = k2.OpenEVMWindowCapped(ctx2, addr2, capsReq(3, -1, -1))
	require.NoError(t, err)
	require.False(t, k2.EVMWindowValueMeterActive(ctx2, addr2))
	// Per-tx-only cap: active, no total.
	_, err = k2.OpenEVMWindowCapped(ctx2, addr2, capsReq(3, -1, 50))
	require.NoError(t, err)
	_, rem, ok = k2.EVMWindowValueCapState(ctx2, addr2)
	require.True(t, ok)
	require.Nil(t, rem)
	require.ErrorContains(t, k2.ConsumeEVMWindowTxValue(ctx2, addr2, big.NewInt(41), big.NewInt(10)), "per-transaction limit")
	require.NoError(t, k2.ConsumeEVMWindowTxValue(ctx2, addr2, big.NewInt(40), big.NewInt(10)))
}

// Capped-allowance marker round trip.
func TestCappedAllowanceMarker(t *testing.T) {
	addr, acc := newEthAccount(t)
	ctx, k := setupKeeper(t, acc)
	_, ok := k.GetCappedAllowanceMarker(ctx, addr)
	require.False(t, ok)
	require.Error(t, k.SetCappedAllowanceMarker(ctx, addr, 0))
	require.NoError(t, k.SetCappedAllowanceMarker(ctx, addr, 1234))
	m, ok := k.GetCappedAllowanceMarker(ctx, addr)
	require.True(t, ok)
	require.Equal(t, int64(1234), m)
	k.DeleteCappedAllowanceMarker(ctx, addr)
	_, ok = k.GetCappedAllowanceMarker(ctx, addr)
	require.False(t, ok)
}
