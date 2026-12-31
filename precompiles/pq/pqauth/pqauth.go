package pqauth

import (
	"bytes"
	"fmt"

	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/vm"

	_ "embed"

	cmn "github.com/cosmos/evm/precompiles/common"
	pqauthkeeper "github.com/cosmos/evm/x/pqauth/keeper"
	evmtypes "github.com/cosmos/evm/x/vm/types"

	storetypes "github.com/cosmos/cosmos-sdk/store/v2/types"
	sdk "github.com/cosmos/cosmos-sdk/types"
)

var _ vm.PrecompiledContract = &Precompile{}

var (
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

// Precompile is the pqauth stateful precompile at 0x0402.
// It is a thin wrapper around the x/pqauth keeper.
type Precompile struct {
	cmn.Precompile
	abi.ABI
	pqauthKeeper  *pqauthkeeper.Keeper
	accountKeeper AccountKeeper
}

// NewPrecompile returns the pqauth precompile. pqauthKeeper and
// accountKeeper must be non-nil.
func NewPrecompile(pqauthKeeper *pqauthkeeper.Keeper, accountKeeper AccountKeeper) *Precompile {
	if pqauthKeeper == nil {
		panic("pqauth precompile: pqauth keeper is nil")
	}
	if accountKeeper == nil {
		panic("pqauth precompile: account keeper is nil")
	}
	return &Precompile{
		Precompile: cmn.Precompile{
			KvGasConfig:          storetypes.KVGasConfig(),
			TransientKVGasConfig: storetypes.TransientGasConfig(),
			ContractAddress:      common.HexToAddress(evmtypes.PQAuthPrecompileAddress),
		},
		ABI:           ABI,
		pqauthKeeper:  pqauthKeeper,
		accountKeeper: accountKeeper,
	}
}

func (p Precompile) Name() string { return "pqauth" }

func (p Precompile) Address() common.Address {
	return p.ContractAddress
}

// RequiredGas returns the base precompile gas. ML-DSA-87 verification gas
// (250,000 per signature) is consumed during execution by the keeper or by
// the openEVMWindow path, so it is not double-charged here.
func (p Precompile) RequiredGas(input []byte) uint64 {
	if len(input) < 4 {
		return 0
	}
	method, err := p.MethodById(input[:4])
	if err != nil {
		return 0
	}
	return p.Precompile.RequiredGas(input, p.IsTransaction(method))
}

func (p Precompile) Run(evm *vm.EVM, contract *vm.Contract, readonly bool) ([]byte, error) {
	return p.RunNativeAction(evm, contract, func(ctx sdk.Context) ([]byte, error) {
		return p.Execute(ctx, evm, contract, readonly)
	})
}

// Execute dispatches an ABI method. State-changing methods enforce the
// closed-set caller, value, and exact-calldata rules before calling the keeper.
func (p Precompile) Execute(ctx sdk.Context, evm *vm.EVM, contract *vm.Contract, readOnly bool) ([]byte, error) {
	method, args, err := cmn.SetupABI(p.ABI, contract, readOnly, p.IsTransaction, ctx.BlockHeight())
	if err != nil {
		return nil, err
	}
	if !p.IsTransaction(method) {
		var cleanup func()
		ctx, cleanup = cmn.QueryContext(ctx)
		defer cleanup()
	}

	if p.IsTransaction(method) {
		if err := p.enforceCallPolicy(evm, contract, method); err != nil {
			return nil, err
		}
	}

	var bz []byte
	switch method.Name {
	case RegisterMethod:
		bz, err = p.Register(ctx, evm, contract, method, args)
	case RegisterAndOpenWindowMethod:
		bz, err = p.RegisterAndOpenWindow(ctx, evm, contract, method, args)
	case RotateMethod:
		bz, err = p.Rotate(ctx, evm, contract, method, args)
	case OpenEVMWindowMethod:
		bz, err = p.OpenEVMWindow(ctx, evm, contract, method, args)
	case IsRegisteredMethod:
		bz, err = p.IsRegistered(ctx, method, args)
	case PubkeyMethod:
		bz, err = p.Pubkey(ctx, method, args)
	case WindowOpenUntilMethod:
		bz, err = p.WindowOpenUntil(ctx, method, args)
	case ParamsMethod:
		bz, err = p.Params(ctx, method, args)
	case OpenEVMWindowCappedMethod:
		bz, err = p.OpenEVMWindowCapped(ctx, evm, contract, method, args)
	case OpenEVMWindowSessionMethod:
		bz, err = p.OpenEVMWindowSession(ctx, evm, contract, method, args)
	case CloseEVMWindowMethod:
		bz, err = p.CloseEVMWindow(ctx, evm, contract, method, args)
	case WindowCapsMethod:
		bz, err = p.WindowCaps(ctx, method, args)
	default:
		return nil, fmt.Errorf(cmn.ErrUnknownMethod, method.Name)
	}
	return bz, err
}

// IsTransaction reports whether the method writes state.
func (Precompile) IsTransaction(method *abi.Method) bool {
	if method == nil {
		return false
	}
	switch method.Name {
	case RegisterMethod, RegisterAndOpenWindowMethod, RotateMethod, OpenEVMWindowMethod,
		OpenEVMWindowCappedMethod, OpenEVMWindowSessionMethod, CloseEVMWindowMethod:
		return true
	default:
		return false
	}
}
