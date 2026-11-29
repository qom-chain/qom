package pqauth_test

import (
	"math/big"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/stretchr/testify/require"

	"github.com/cosmos/evm/precompiles/pq/pqauth"
	pqauthtypes "github.com/cosmos/evm/x/pqauth/types"
	evmtypes "github.com/cosmos/evm/x/vm/types"
)

func TestCappedABIShapes(t *testing.T) {
	sig := make([]byte, pqauthtypes.MLDSA87SignatureSize)
	for n := 0; n <= 8; n++ {
		targets := make([]common.Address, n)
		for i := range targets {
			targets[i] = common.BigToAddress(big.NewInt(int64(i + 1)))
		}
		data, err := pqauth.ABI.Pack("openEVMWindowCapped", sig, uint64(3), big.NewInt(1), pqauthtypes.MaxUint256, targets)
		require.NoError(t, err)
		require.Equal(t, evmtypes.PQAuthOpenEVMWindowCappedBaseLen+32*n, len(data))
		require.True(t, evmtypes.IsCanonicalPQAuthTxCalldata(data))
	}
	// Events and view output layout.
	require.Equal(t, crypto.Keccak256Hash([]byte("WindowCapsSet(address,uint64,uint256,uint256,address[])")), pqauth.ABI.Events["WindowCapsSet"].ID)
	require.Equal(t, crypto.Keccak256Hash([]byte("WindowClosed(address,uint64)")), pqauth.ABI.Events["WindowClosed"].ID)
	require.Equal(t, crypto.Keccak256Hash([]byte("WindowOpened(address,uint64)")), pqauth.ABI.Events["WindowOpened"].ID, "unchanged")
	out, err := pqauth.ABI.Methods["windowCaps"].Outputs.Pack(true, true, uint64(9), uint64(2), big.NewInt(5), pqauthtypes.MaxUint256, []common.Address{{1}})
	require.NoError(t, err)
	require.NotEmpty(t, out)
	// windowOpenUntil still returns exactly one uint64.
	require.Len(t, pqauth.ABI.Methods["windowOpenUntil"].Outputs, 1)
	require.Equal(t, "uint64", pqauth.ABI.Methods["windowOpenUntil"].Outputs[0].Type.String())
	// The precompile treats the new writers as transactions and the view as read-only.
	var p pqauth.Precompile
	for name, tx := range map[string]bool{"openEVMWindowCapped": true, "closeEVMWindow": true, "windowCaps": false, "windowOpenUntil": false} {
		m := pqauth.ABI.Methods[name]
		require.Equal(t, tx, p.IsTransaction(&m), name)
	}
}

func TestSessionABIShapes(t *testing.T) {
	sig := make([]byte, pqauthtypes.MLDSA87SignatureSize)
	m := pqauth.ABI.Methods["openEVMWindowSession"]
	require.Equal(t, evmtypes.PQAuthOpenEVMWindowSessionSelector, uint32(m.ID[0])<<24|uint32(m.ID[1])<<16|uint32(m.ID[2])<<8|uint32(m.ID[3]))
	for n := 0; n <= 8; n++ {
		targets := make([]common.Address, n)
		for i := range targets {
			targets[i] = common.BigToAddress(big.NewInt(int64(i + 1)))
		}
		data, err := pqauth.ABI.Pack("openEVMWindowSession", sig, uint64(28800), uint64(100), big.NewInt(1), pqauthtypes.MaxUint256, targets)
		require.NoError(t, err)
		require.Equal(t, evmtypes.PQAuthOpenEVMWindowSessionBaseLen+32*n, len(data))
		require.True(t, evmtypes.IsCanonicalPQAuthTxCalldata(data))
	}
	var p pqauth.Precompile
	require.True(t, p.IsTransaction(&m))
}
