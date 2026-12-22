package bech32_test

import (
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/stretchr/testify/require"

	cmn "github.com/cosmos/evm/precompiles/common"
	"github.com/cosmos/evm/precompiles/bech32"
)

func TestQOM0400CanonicalABIAccepted(t *testing.T) {
	method, ok := bech32.ABI.Methods["bech32ToHex"]
	require.True(t, ok)
	packed, err := method.Inputs.Pack("qom1qqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqnrql8a")
	require.NoError(t, err)
	require.NoError(t, cmn.CheckABIInputSize(method.Inputs, packed))
	args, err := method.Inputs.Unpack(packed)
	require.NoError(t, err)
	require.Equal(t, "qom1qqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqnrql8a", args[0])

	hexMethod, ok := bech32.ABI.Methods["hexToBech32"]
	require.True(t, ok)
	packed, err = hexMethod.Inputs.Pack(common.HexToAddress("0x0000000000000000000000000000000000000001"), "qom")
	require.NoError(t, err)
	require.NoError(t, cmn.CheckABIInputSize(hexMethod.Inputs, packed))
}
