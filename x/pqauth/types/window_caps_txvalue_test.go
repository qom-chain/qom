package types_test

import (
	"math/big"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/cosmos/evm/x/pqauth/types"
)

// Regression test: the per-tx
// limit bounds the whole transaction, not each ERC-20 movement. Ten moves
// of 100 inside one tx are one extra of 1,000, refused at perTx=100.
func TestConsumeTxValuePerTransaction(t *testing.T) {
	c := types.EVMWindowCaps{Expiry: 10, TxRemaining: 3, ValueRemaining: big.NewInt(10_000), MaxValuePerTx: big.NewInt(100)}
	_, err := c.ConsumeTxValue(big.NewInt(1_000), big.NewInt(0))
	require.ErrorContains(t, err, "per-transaction limit")
	_, err = c.ConsumeTxValue(big.NewInt(60), big.NewInt(41))
	require.ErrorContains(t, err, "per-transaction limit")
	out, err := c.ConsumeTxValue(big.NewInt(60), big.NewInt(40))
	require.NoError(t, err)
	require.Equal(t, int64(9_940), out.ValueRemaining.Int64())
	require.Equal(t, int64(10_000), c.ValueRemaining.Int64(), "receiver unchanged")
	_, err = c.ConsumeTxValue(big.NewInt(1), nil)
	require.Error(t, err)
}
