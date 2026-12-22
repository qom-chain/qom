package common

import (
	"testing"

	"github.com/stretchr/testify/require"

	pqauthtypes "github.com/cosmos/evm/x/pqauth/types"

	sdk "github.com/cosmos/cosmos-sdk/types"
)

func TestQOMBalanceEventAddressH4(t *testing.T) {
	defer pqauthtypes.SetHardeningV4ActivationHeightForTesting(10)()

	short := sdk.AccAddress(bytesOf(20, 0x11))
	long := sdk.AccAddress(append(bytesOf(12, 0x22), bytesOf(20, 0x11)...))

	below := sdk.Context{}.WithBlockHeight(9)
	got, ok := balanceEventAddress(below, long)
	require.True(t, ok)
	require.Equal(t, long.Bytes()[len(long.Bytes())-20:], got.Bytes())

	at := sdk.Context{}.WithBlockHeight(10)
	_, ok = balanceEventAddress(at, long)
	require.False(t, ok)
	got, ok = balanceEventAddress(at, short)
	require.True(t, ok)
	require.Equal(t, short.Bytes(), got.Bytes())
}

func bytesOf(n int, b byte) []byte {
	out := make([]byte, n)
	for i := range out {
		out[i] = b
	}
	return out
}
