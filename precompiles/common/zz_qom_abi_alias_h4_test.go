package common

import (
	"testing"

	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/vm"
	"github.com/stretchr/testify/require"

	pqauthtypes "github.com/cosmos/evm/x/pqauth/types"
)

func aliasedStringArray(t *testing.T, n int, payload []byte) (abi.Arguments, []byte) {
	t.Helper()
	strT, err := abi.NewType("string", "", nil)
	require.NoError(t, err)
	arrT, err := abi.NewType("string[]", "", nil)
	require.NoError(t, err)
	args := abi.Arguments{{Type: arrT}, {Type: strT}}
	_ = args

	// Canonical layout we then alias: one dynamic array whose every element
	// offset points at the same string tail.
	// head: offset of array (32)
	// array: length, then n offsets
	// string: length + padded payload
	padded := len(payload)
	if rem := padded % 32; rem != 0 {
		padded += 32 - rem
	}
	arrayHead := 32
	stringAt := 32 + 32 + n*32
	input := make([]byte, stringAt+32+padded)
	putWord(input, 0, arrayHead)
	putWord(input, arrayHead, n)
	// Every element offset is relative to the start of the element heads,
	// which begin immediately after the length word.
	elemHeads := arrayHead + 32
	rel := stringAt - elemHeads
	for i := 0; i < n; i++ {
		putWord(input, elemHeads+i*32, rel)
	}
	putWord(input, stringAt, len(payload))
	copy(input[stringAt+32:], payload)
	return abi.Arguments{{Type: arrT}}, input
}

func putWord(dst []byte, pos, v int) {
	dst[pos+31] = byte(v)
	if v > 255 {
		dst[pos+30] = byte(v >> 8)
	}
}

func TestQOMABIAliasRejected(t *testing.T) {
	args, input := aliasedStringArray(t, 8, []byte("0123456789abcdef0123456789abcdef"))
	require.Error(t, CheckABIInputSize(args, input))

	// A canonical encoding of the same strings is accepted.
	packed, err := args.Pack([]string{"aa", "bb"})
	require.NoError(t, err)
	require.NoError(t, CheckABIInputSize(args, packed))
}

func TestQOMSetupABIAliasGate(t *testing.T) {
	restore := pqauthtypes.SetHardeningV4ActivationHeightForTesting(10)
	defer restore()

	strArr, err := abi.NewType("string[]", "", nil)
	require.NoError(t, err)
	method := abi.NewMethod("fund", "fund", abi.Function, "nonpayable", false, false,
		abi.Arguments{{Name: "coins", Type: strArr}}, nil)
	parsed := abi.ABI{Methods: map[string]abi.Method{"fund": method}}

	_, aliased := aliasedStringArray(t, 8, []byte("0123456789abcdef0123456789abcdef"))
	input := append(method.ID, aliased...)
	contract := vm.NewContract(common.Address{}, common.Address{}, nil, 0, nil)
	contract.Input = input

	isTx := func(*abi.Method) bool { return true }

	// Below H4 a transaction still unpacks the aliased input.
	_, args, err := SetupABI(parsed, contract, false, isTx, 9)
	require.NoError(t, err)
	require.Len(t, args, 1)

	// At H4 the same transaction input is rejected before unpacking.
	_, _, err = SetupABI(parsed, contract, false, isTx, 10)
	require.Error(t, err)

	// STATICCALL is read-only and still executes in FinalizeBlock, so the
	// alias check stays off until H4. Use a non-transaction method so the
	// read-only write-protection check does not mask the alias gate.
	isView := func(*abi.Method) bool { return false }
	_, args, err = SetupABI(parsed, contract, true, isView, 9)
	require.NoError(t, err)
	require.Len(t, args, 1)
	_, _, err = SetupABI(parsed, contract, true, isView, 10)
	require.Error(t, err)
}
