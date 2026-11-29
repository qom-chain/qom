package keeper

import (
	"math/big"
	"testing"

	"github.com/stretchr/testify/require"

	evmtypes "github.com/cosmos/evm/x/vm/types"

	sdk "github.com/cosmos/cosmos-sdk/types"
	errortypes "github.com/cosmos/cosmos-sdk/types/errors"
)

func newCappedFake() fakePQAuth {
	return fakePQAuth{
		registered: map[string]bool{}, open: map[string]bool{}, inFlight: map[string]bool{},
		caps: map[string]fakeCaps{}, markers: map[string]int64{},
	}
}

func acc(a interface{ Bytes() []byte }) string { return sdk.AccAddress(a.Bytes()).String() }

// On the last slot of a capped window the window already reads
// closed, but the owner's own executing transaction may still approve /
// transferFrom. Another origin may not.
func TestCheckOwnerEVMWindowInFlightLastSlot(t *testing.T) {
	ctx, k := newAllowanceTestKeeper(t)
	owner, other := addr(0x01), addr(0x02)
	f := newCappedFake()
	f.registered[acc(owner)] = true
	f.inFlight[acc(owner)] = true
	k.SetPQAuthKeeper(f)
	ctx = ctx.WithBlockHeight(50_000)

	require.ErrorIs(t, k.CheckOwnerEVMWindow(ctx, owner), errortypes.ErrUnauthorized) // no origin
	require.ErrorIs(t, k.CheckOwnerEVMWindow(evmtypes.ContextWithEVMOrigin(ctx, other), owner), errortypes.ErrUnauthorized)
	require.NoError(t, k.CheckOwnerEVMWindow(evmtypes.ContextWithEVMOrigin(ctx, owner), owner))

	f.inFlight[acc(owner)] = false
	require.ErrorIs(t, k.CheckOwnerEVMWindow(evmtypes.ContextWithEVMOrigin(ctx, owner), owner), errortypes.ErrUnauthorized)
}

// Third-party spends out of a value-capped owner are refused; the owner's
// own transaction passes (its outflow is metered after execution).
func TestCheckNativeSpendThirdPartyRefused(t *testing.T) {
	ctx, k := newAllowanceTestKeeper(t)
	token := addr(0xd4)
	owner, router, unreg := addr(0x11), addr(0x12), addr(0x13)
	f := newCappedFake()
	f.caps[acc(owner)] = fakeCaps{expiry: 100, remaining: big.NewInt(1000)}
	k.SetPQAuthKeeper(f)

	require.NoError(t, k.CheckNativeSpend(evmtypes.ContextWithEVMOrigin(ctx, owner), token, owner, true))
	require.NoError(t, k.CheckNativeSpend(evmtypes.ContextWithEVMOrigin(ctx, owner), token, owner, false))
	require.ErrorIs(t, k.CheckNativeSpend(evmtypes.ContextWithEVMOrigin(ctx, router), token, owner, true), errortypes.ErrUnauthorized)
	require.ErrorIs(t, k.CheckNativeSpend(ctx, token, owner, true), errortypes.ErrUnauthorized)
	// Unregistered / uncapped owners: unchanged.
	require.NoError(t, k.CheckNativeSpend(evmtypes.ContextWithEVMOrigin(ctx, router), token, unreg, true))
	require.NoError(t, k.CheckNativeSpend(ctx, token, unreg, true))
}

// Approve under a value cap is clamped to the remaining value and
// marks the owner; once that window is over, the allowance is void
// (transferFrom refused, allowance reads void) and the next approve purges it.
func TestPrepareNativeApproveClampAndVoid(t *testing.T) {
	ctx, k := newAllowanceTestKeeper(t)
	token := addr(0xd4)
	addPair(ctx, k, token, "aqomx")
	owner, router, router2 := addr(0x21), addr(0x22), addr(0x23)
	f := newCappedFake()
	f.caps[acc(owner)] = fakeCaps{expiry: 100, remaining: big.NewInt(1000)}
	k.SetPQAuthKeeper(f)

	maxA, err := k.PrepareNativeApprove(ctx, token, owner)
	require.NoError(t, err)
	require.Equal(t, int64(1000), maxA.Int64())
	require.Equal(t, int64(100), f.markers[acc(owner)])
	require.NoError(t, k.SetAllowance(ctx, token, owner, router, maxA))
	require.NoError(t, k.SetAllowance(ctx, token, owner, router2, big.NewInt(5)))
	require.False(t, k.NativeAllowanceVoid(ctx, owner))

	// Window ends (now uncapped / closed): void.
	delete(f.caps, acc(owner))
	require.True(t, k.NativeAllowanceVoid(ctx, owner))
	require.ErrorIs(t, k.CheckNativeSpend(evmtypes.ContextWithEVMOrigin(ctx, router), token, owner, true), errortypes.ErrUnauthorized)
	require.ErrorIs(t, k.CheckNativeSpend(evmtypes.ContextWithEVMOrigin(ctx, owner), token, owner, true), errortypes.ErrUnauthorized)
	// A plain transfer by the owner is not an allowance spend.
	require.NoError(t, k.CheckNativeSpend(evmtypes.ContextWithEVMOrigin(ctx, owner), token, owner, false))

	// A new capped window (other expiry) also voids them.
	f.caps[acc(owner)] = fakeCaps{expiry: 300, remaining: nil}
	require.True(t, k.NativeAllowanceVoid(ctx, owner))

	// The next approve purges every allowance of the owner on this token.
	maxA, err = k.PrepareNativeApprove(ctx, token, owner)
	require.NoError(t, err)
	require.Nil(t, maxA) // per-tx-only cap: no total limit
	require.Equal(t, int64(300), f.markers[acc(owner)])
	for _, sp := range []interface{ Bytes() []byte }{router, router2} {
		v, err := k.GetAllowance(ctx, token, owner, addr(sp.Bytes()[0]))
		require.NoError(t, err)
		require.Zero(t, v.Sign())
	}
	require.False(t, k.NativeAllowanceVoid(ctx, owner))

	// Uncapped approve after a capped one: purge, marker removed, no limit.
	require.NoError(t, k.SetAllowance(ctx, token, owner, router, big.NewInt(7)))
	delete(f.caps, acc(owner))
	maxA, err = k.PrepareNativeApprove(ctx, token, owner)
	require.NoError(t, err)
	require.Nil(t, maxA)
	_, ok := f.markers[acc(owner)]
	require.False(t, ok)
	v, _ := k.GetAllowance(ctx, token, owner, router)
	require.Zero(t, v.Sign())
}

// Unregistered owners: no marker, no clamp, nothing touched.
func TestPrepareNativeApproveUnregisteredUnchanged(t *testing.T) {
	ctx, k := newAllowanceTestKeeper(t)
	token, owner, sp := addr(0xd4), addr(0x31), addr(0x32)
	addPair(ctx, k, token, "aqomx")
	f := newCappedFake()
	k.SetPQAuthKeeper(f)
	require.NoError(t, k.SetAllowance(ctx, token, owner, sp, big.NewInt(9)))
	maxA, err := k.PrepareNativeApprove(ctx, token, owner)
	require.NoError(t, err)
	require.Nil(t, maxA)
	require.Empty(t, f.markers)
	v, _ := k.GetAllowance(ctx, token, owner, sp)
	require.Equal(t, int64(9), v.Int64())
	require.False(t, k.NativeAllowanceVoid(ctx, owner))
}
