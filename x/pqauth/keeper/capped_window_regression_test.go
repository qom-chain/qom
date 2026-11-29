package keeper_test

import (
	"math/big"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/cosmos/evm/x/pqauth/types"
)

// Regression test:
// the transaction that uses the last slot keeps the caps record, so its
// native moves (measured after execution) are still metered.
func TestCappedWindow_LastTxNativeMoveMetered(t *testing.T) {
	addr, acc := newEthAccount(t)
	ctx, k := setupKeeper(t, acc)
	ctx = ctx.WithBlockHeight(10)
	require.NoError(t, k.SetParams(ctx, types.Params{EvmWindowDuration: 20}))

	d494 := [20]byte{0xD4, 0x94, 0x96, 0x64}
	_, err := k.OpenEVMWindowCapped(ctx, addr, capsReq(2, 1_000_000, -1, d494))
	require.NoError(t, err)
	huge, _ := new(big.Int).SetString("1000000000000000000000000", 10) // 1M QOMX

	// tx #1: admitted; a native move above the cap is refused.
	_, err = k.ConsumeEVMWindowCaps(ctx, addr, &d494, true, big.NewInt(100))
	require.NoError(t, err)
	require.Error(t, k.ConsumeEVMWindowTxValue(ctx, addr, huge, big.NewInt(100)))

	// tx #2: last slot. The window reads closed for later txs, but the meter
	// is still active for this in-flight tx and refuses the 1M move.
	_, err = k.ConsumeEVMWindowCaps(ctx, addr, &d494, true, big.NewInt(100))
	require.NoError(t, err)
	require.False(t, k.IsEVMWindowOpen(ctx, addr))
	require.True(t, k.EVMWindowValueMeterActive(ctx, addr))
	require.ErrorContains(t, k.ConsumeEVMWindowTxValue(ctx, addr, huge, big.NewInt(100)), "remaining value")
	// A move within the remaining value is fine.
	require.NoError(t, k.ConsumeEVMWindowTxValue(ctx, addr, big.NewInt(999_000), big.NewInt(100)))
	caps, _ := k.GetEVMWindowCaps(ctx, addr)
	require.Equal(t, int64(800), caps.ValueRemaining.Int64())
	// And nothing else is admitted.
	_, err = k.ConsumeEVMWindowCaps(ctx, addr, &d494, true, big.NewInt(0))
	require.Error(t, err)
}

// Regression test: ten
// 100-moves in one tx are metered as one extra of 1,000 against perTx=100.
func TestCappedWindow_PerTxLimitIsPerTransaction(t *testing.T) {
	addr, acc := newEthAccount(t)
	ctx, k := setupKeeper(t, acc)
	ctx = ctx.WithBlockHeight(10)
	require.NoError(t, k.SetParams(ctx, types.Params{EvmWindowDuration: 20}))
	d494 := [20]byte{0xD4, 0x94}
	_, err := k.OpenEVMWindowCapped(ctx, addr, capsReq(5, -1, 100, d494))
	require.NoError(t, err)
	_, err = k.ConsumeEVMWindowCaps(ctx, addr, &d494, true, big.NewInt(100))
	require.NoError(t, err)
	require.ErrorContains(t, k.ConsumeEVMWindowTxValue(ctx, addr, big.NewInt(1_000), big.NewInt(100)), "per-transaction limit")
	require.ErrorContains(t, k.ConsumeEVMWindowTxValue(ctx, addr, big.NewInt(1), big.NewInt(100)), "per-transaction limit")
}

// No lock-out: an exhausted (kept) capped record never
// blocks the owner from opening a new window. An uncapped open clears it,
// and a new capped open replaces it.
func TestCappedWindow_ExhaustedWindowCanBeReopened(t *testing.T) {
	addr, acc := newEthAccount(t)
	ctx, k := setupKeeper(t, acc)
	ctx = ctx.WithBlockHeight(10)
	require.NoError(t, k.SetParams(ctx, types.Params{EvmWindowDuration: 20}))
	_, err := k.OpenEVMWindowCapped(ctx, addr, capsReq(1, 1000, -1))
	require.NoError(t, err)
	_, err = k.ConsumeEVMWindowCaps(ctx, addr, nil, false, big.NewInt(1))
	require.NoError(t, err)
	require.False(t, k.IsEVMWindowOpen(ctx, addr))

	_, err = k.OpenEVMWindow(ctx, &types.MsgOpenEVMWindow{Signer: addr.String()})
	require.NoError(t, err)
	require.True(t, k.IsEVMWindowOpen(ctx, addr))
	require.False(t, k.IsEVMWindowCapped(ctx, addr))
	require.False(t, k.EVMWindowValueMeterActive(ctx, addr))

	_, err = k.OpenEVMWindowCapped(ctx, addr, capsReq(1, 1000, -1))
	require.NoError(t, err)
	_, err = k.ConsumeEVMWindowCaps(ctx, addr, nil, false, big.NewInt(1))
	require.NoError(t, err)
	_, err = k.OpenEVMWindowCapped(ctx, addr, capsReq(2, 5000, -1))
	require.NoError(t, err)
	require.True(t, k.IsEVMWindowOpen(ctx, addr))
	caps, _ := k.GetEVMWindowCaps(ctx, addr)
	require.Equal(t, uint64(2), caps.TxRemaining)
	require.Equal(t, int64(5000), caps.ValueRemaining.Int64())
}
