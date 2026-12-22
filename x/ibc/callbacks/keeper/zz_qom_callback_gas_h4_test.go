package keeper

import (
	"errors"
	"testing"

	storetypes "github.com/cosmos/cosmos-sdk/store/v2/types"
	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/stretchr/testify/require"

	pqauthtypes "github.com/cosmos/evm/x/pqauth/types"
	evmtypes "github.com/cosmos/evm/x/vm/types"
	"github.com/ethereum/go-ethereum/core/vm"
)

func TestQOMFailedCallbackGasChargedAtH4(t *testing.T) {
	restore := pqauthtypes.SetHardeningV4ActivationHeightForTesting(20)
	defer restore()

	newCtx := func(height int64) sdk.Context {
		return sdk.Context{}.
			WithBlockHeight(height).
			WithGasMeter(storetypes.NewGasMeter(1000))
	}

	// Below H4 a failed out-of-gas callback leaves the meter unchanged.
	ctx := newCtx(19)
	cached := ctx.WithGasMeter(storetypes.NewInfiniteGasMeter())
	consumeFailedCallGas(ctx, cached, 0, &evmtypes.MsgEthereumTxResponse{VmError: vm.ErrOutOfGas.Error(), GasUsed: 1000}, errors.New("out of gas"), "callback")
	require.False(t, ctx.GasMeter().IsPastLimit())
	require.Equal(t, uint64(0), ctx.GasMeter().GasConsumed())

	// At H4 the same failure pushes the callback meter past its limit.
	// The SDK gas meter panics once consumption passes the limit; IBC-Go
	// recovers that panic and treats the callback as out of gas.
	ctx = newCtx(20)
	cached = ctx.WithGasMeter(storetypes.NewInfiniteGasMeter())
	require.Panics(t, func() {
		consumeFailedCallGas(ctx, cached, 0, &evmtypes.MsgEthereumTxResponse{VmError: vm.ErrOutOfGas.Error(), GasUsed: 1000}, errors.New("out of gas"), "callback")
	})
	require.True(t, ctx.GasMeter().IsPastLimit())

	// A non-gas failure charges the gas the call actually used.
	ctx = newCtx(20)
	cached = ctx.WithGasMeter(storetypes.NewInfiniteGasMeter())
	consumeFailedCallGas(ctx, cached, 0, &evmtypes.MsgEthereumTxResponse{VmError: "execution reverted", GasUsed: 40}, errors.New("execution reverted"), "callback")
	require.Equal(t, uint64(40), ctx.GasMeter().GasConsumed())
	require.False(t, ctx.GasMeter().IsPastLimit())
}
