package bech32

import (
	"bytes"
	"fmt"

	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/vm"

	_ "embed"

	cmn "github.com/cosmos/evm/precompiles/common"
	pqauthtypes "github.com/cosmos/evm/x/pqauth/types"
	evmtypes "github.com/cosmos/evm/x/vm/types"
)

var _ vm.PrecompiledContract = &Precompile{}

var (
	// Embed abi json file to the executable binary. Needed when importing as dependency.
	//
	//go:embed abi.json
	f   []byte
	ABI abi.ABI
)

func init() {
	var err error
	ABI, err = abi.JSON(bytes.NewReader(f))
	if err != nil {
		panic(err)
	}
}

// Precompile defines the precompiled contract for Bech32 encoding.
type Precompile struct {
	abi.ABI
	baseGas uint64
}

// NewPrecompile creates a new bech32 Precompile instance as a
// PrecompiledContract interface.
func NewPrecompile(baseGas uint64) (*Precompile, error) {
	if baseGas == 0 {
		return nil, fmt.Errorf("baseGas cannot be zero")
	}

	return &Precompile{
		ABI:     ABI,
		baseGas: baseGas,
	}, nil
}

func (Precompile) Name() string {
	return "bech32"
}

// Address defines the address of the bech32 precompiled contract.
func (Precompile) Address() common.Address {
	return common.HexToAddress(evmtypes.Bech32PrecompileAddress)
}

const (
	// MaxInputLength is the largest calldata accepted from the hardening v3
	// activation height: selector + 3 words + a 1,024-byte padded string.
	MaxInputLength = 4 + 3*32 + 1024
	// MaxHRPLength is the bech32 limit on the human-readable part.
	MaxHRPLength = 83
)

func hardeningV3Active(evm *vm.EVM) bool {
	return evm != nil && evm.Context.BlockNumber != nil &&
		evm.Context.BlockNumber.IsInt64() &&
		pqauthtypes.HardeningV3Active(evm.Context.BlockNumber.Int64())
}

// RequiredGas calculates the contract gas use.
func (p Precompile) RequiredGas(_ []byte) uint64 {
	return p.baseGas
}

// Run executes the precompiled contract bech32 methods defined in the ABI.
func (p Precompile) Run(evm *vm.EVM, contract *vm.Contract, _ bool) (bz []byte, err error) {
	// NOTE: This check avoid panicking when trying to decode the method ID
	if len(contract.Input) < 4 {
		return nil, vm.ErrExecutionReverted
	}

	// QOM hardening v3: bound the input length before any work is done on it.
	// A valid call is at most
	// 4 + 3x32 bytes of head plus one padded string of <= 1,024 bytes
	// (bech32ToHex already caps the address at 1,023 characters; a bech32 HRP
	// is at most 83 characters).
	if hardeningV3Active(evm) {
		if len(contract.Input) > MaxInputLength {
			return nil, fmt.Errorf("bech32 precompile input is %d bytes, maximum %d", len(contract.Input), MaxInputLength)
		}
	}

	methodID := contract.Input[:4]
	// NOTE: this function iterates over the method map and returns
	// the method with the given ID
	method, err := p.MethodById(methodID)
	if err != nil {
		return nil, err
	}

	argsBz := contract.Input[4:]
	if evm != nil && evm.Context.BlockNumber != nil && pqauthtypes.HardeningV4Active(evm.Context.BlockNumber.Int64()) {
		if err := cmn.CheckABIInputSize(method.Inputs, argsBz); err != nil {
			return nil, err
		}
	}
	args, err := method.Inputs.Unpack(argsBz)
	if err != nil {
		return nil, err
	}

	switch method.Name {
	case HexToBech32Method:
		if hardeningV3Active(evm) {
			if prefix, _ := args[1].(string); len(prefix) > MaxHRPLength {
				return nil, fmt.Errorf("bech32 human readable prefix is %d bytes, maximum %d", len(prefix), MaxHRPLength)
			}
		}
		bz, err = p.HexToBech32(method, args)
	case Bech32ToHexMethod:
		checkLength := evm != nil && evm.Context.BlockNumber != nil &&
			evm.Context.BlockNumber.IsInt64() &&
			pqauthtypes.UpstreamFixesActive(evm.Context.BlockNumber.Int64())
		bz, err = p.bech32ToHex(method, args, checkLength)
	}

	if err != nil {
		return nil, err
	}

	return bz, nil
}
