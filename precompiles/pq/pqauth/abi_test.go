package pqauth_test

import (
	"encoding/binary"
	"testing"

	"github.com/ethereum/go-ethereum/crypto"
	"github.com/stretchr/testify/require"

	"github.com/cosmos/evm/precompiles/pq/pqauth"
	pqauthtypes "github.com/cosmos/evm/x/pqauth/types"
	evmtypes "github.com/cosmos/evm/x/vm/types"
)

func TestABISelectorsAndCalldataLengths(t *testing.T) {
	cases := []struct {
		sig    string
		sel    uint32
		length int
		bodies [][]byte
	}{
		{
			"register(bytes,bytes)",
			evmtypes.PQAuthRegisterSelector,
			evmtypes.PQAuthRegisterCalldataLen,
			[][]byte{make([]byte, pqauthtypes.MLDSA87PubKeySize), make([]byte, pqauthtypes.MLDSA87SignatureSize)},
		},
		{
			"registerAndOpenWindow(bytes,bytes)",
			evmtypes.PQAuthRegisterAndOpenSelector,
			evmtypes.PQAuthRegisterAndOpenCalldataLen,
			[][]byte{make([]byte, pqauthtypes.MLDSA87PubKeySize), make([]byte, pqauthtypes.MLDSA87SignatureSize)},
		},
		{
			"rotate(bytes,bytes,bytes)",
			evmtypes.PQAuthRotateSelector,
			evmtypes.PQAuthRotateCalldataLen,
			[][]byte{
				make([]byte, pqauthtypes.MLDSA87PubKeySize),
				make([]byte, pqauthtypes.MLDSA87SignatureSize),
				make([]byte, pqauthtypes.MLDSA87SignatureSize),
			},
		},
		{
			"openEVMWindow(bytes)",
			evmtypes.PQAuthOpenEVMWindowSelector,
			evmtypes.PQAuthOpenEVMWindowCalldataLen,
			[][]byte{make([]byte, pqauthtypes.MLDSA87SignatureSize)},
		},
		{
			"closeEVMWindow(bytes)",
			evmtypes.PQAuthCloseEVMWindowSelector,
			evmtypes.PQAuthCloseEVMWindowCalldataLen,
			[][]byte{make([]byte, pqauthtypes.MLDSA87SignatureSize)},
		},
		{"openEVMWindowCapped(bytes,uint64,uint256,uint256,address[])", evmtypes.PQAuthOpenEVMWindowCappedSelector, 0, nil},
		{"windowCaps(address)", 0xb7c4bf3b, 0, nil},
		{"isRegistered(address)", 0xc3c5a547, 0, nil},
		{"pubkey(address)", 0xbe378a62, 0, nil},
		{"windowOpenUntil(address)", 0x707ba967, 0, nil},
		{"params()", 0xcff0ab96, 0, nil},
	}

	for _, tc := range cases {
		t.Run(tc.sig, func(t *testing.T) {
			sum := crypto.Keccak256([]byte(tc.sig))
			got := binary.BigEndian.Uint32(sum[:4])
			require.Equal(t, tc.sel, got, "selector mismatch for %s", tc.sig)

			method, err := pqauth.ABI.MethodById(sum[:4])
			require.NoError(t, err)
			require.Equal(t, methodName(tc.sig), method.Name)

			if tc.bodies == nil {
				return
			}
			args := make([]interface{}, len(tc.bodies))
			for i, b := range tc.bodies {
				args[i] = b
			}
			packed, err := method.Inputs.Pack(args...)
			require.NoError(t, err)
			require.Equal(t, tc.length, 4+len(packed))
		})
	}
}

func methodName(sig string) string {
	for i, c := range sig {
		if c == '(' {
			return sig[:i]
		}
	}
	return sig
}
