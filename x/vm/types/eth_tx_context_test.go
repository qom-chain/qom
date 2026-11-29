package types_test

import (
	"math/big"
	"testing"

	ethtypes "github.com/ethereum/go-ethereum/core/types"
	"github.com/stretchr/testify/require"

	"github.com/cosmos/evm/x/vm/types"

	storetypes "github.com/cosmos/cosmos-sdk/store/v2/types"
	"github.com/cosmos/cosmos-sdk/testutil"
)

func TestEthereumTxContext(t *testing.T) {
	ctx := testutil.DefaultContext(storetypes.NewKVStoreKey("eth_tx_ctx"), storetypes.NewTransientStoreKey("eth_tx_ctx_transient"))

	_, ok := types.EthereumTxFromContext(ctx)
	require.False(t, ok)

	ctx = types.ContextWithEthereumTx(ctx, nil)
	_, ok = types.EthereumTxFromContext(ctx)
	require.False(t, ok)

	tx := ethtypes.NewTx(&ethtypes.LegacyTx{Nonce: 3, GasPrice: big.NewInt(1), Gas: 21000})
	ctx = types.ContextWithEthereumTx(ctx, tx)
	got, ok := types.EthereumTxFromContext(ctx)
	require.True(t, ok)
	require.Equal(t, uint64(3), got.Nonce())

	// A child context still carries the transaction.
	child, _ := ctx.CacheContext()
	got, ok = types.EthereumTxFromContext(child)
	require.True(t, ok)
	require.Equal(t, uint64(3), got.Nonce())

}
