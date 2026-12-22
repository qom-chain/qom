package pqauth_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/cosmos/evm/precompiles/common"
	"github.com/cosmos/evm/precompiles/pq/pqauth"
	pqauthtypes "github.com/cosmos/evm/x/pqauth/types"
)

func TestQOM0402CanonicalABIAccepted(t *testing.T) {
	method, ok := pqauth.ABI.Methods["register"]
	require.True(t, ok)
	packed, err := method.Inputs.Pack(make([]byte, pqauthtypes.MLDSA87PubKeySize), make([]byte, pqauthtypes.MLDSA87SignatureSize))
	require.NoError(t, err)
	require.NoError(t, common.CheckABIInputSize(method.Inputs, packed))

	// Standard ABI encoders (ethers, viem, web3) emit this canonical layout.
	args, err := method.Inputs.Unpack(packed)
	require.NoError(t, err)
	require.Len(t, args, 2)
}
