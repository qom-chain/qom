package pqauth

import (
	"bytes"
	"context"
	"fmt"
	"math/big"

	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
	ethtypes "github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/core/vm"

	"github.com/cosmos/evm/crypto/ethsecp256k1"
	evmtypes "github.com/cosmos/evm/x/vm/types"

	sdk "github.com/cosmos/cosmos-sdk/types"
)

// AccountKeeper is the subset of the auth keeper used to set a recovered
// ethsecp256k1 public key on an EVM-first account that does not yet have one.
type AccountKeeper interface {
	GetAccount(ctx context.Context, addr sdk.AccAddress) sdk.AccountI
	SetAccount(ctx context.Context, acc sdk.AccountI)
}

// enforceCallPolicy refuses contract callers, DELEGATECALL, EIP-7702
// delegated accounts, non-zero value, and calldata that is not the exact
// ABI encoding of the selected method.
func (p Precompile) enforceCallPolicy(evm *vm.EVM, contract *vm.Contract, method *abi.Method) error {
	if contract.Address() != p.Address() {
		return fmt.Errorf("%s", errInvalidCaller)
	}
	if contract.Caller() != evm.Origin {
		return fmt.Errorf("%s", errInvalidCaller)
	}
	if len(evm.StateDB.GetCode(contract.Caller())) != 0 {
		return fmt.Errorf("%s", errInvalidCaller)
	}
	if value := contract.Value(); value != nil && value.Sign() != 0 {
		return fmt.Errorf("%s", errNonZeroValue)
	}
	want, err := exactCalldataLen(method.Name, contract.Input)
	if err != nil {
		return err
	}
	if len(contract.Input) != want {
		return fmt.Errorf(errExactCalldata, want, len(contract.Input))
	}
	// Strict canonical ABI layout (offsets, length words, zero padding), the
	// same rule the ante exemption uses, so calldata is not malleable and the
	// bytes the ante handler verified are exactly the bytes executed here.
	if !evmtypes.IsCanonicalPQAuthTxCalldata(contract.Input) {
		return fmt.Errorf(errExactCalldata, want, len(contract.Input))
	}
	return nil
}

// exactCalldataLen returns the only accepted input length for a
// state-changing method. View methods are not checked here.
func exactCalldataLen(name string, input []byte) (int, error) {
	switch name {
	case RegisterMethod, RegisterAndOpenWindowMethod:
		return evmtypes.PQAuthRegisterCalldataLen, nil
	case RotateMethod:
		return evmtypes.PQAuthRotateCalldataLen, nil
	case OpenEVMWindowMethod:
		return evmtypes.PQAuthOpenEVMWindowCalldataLen, nil
	case CloseEVMWindowMethod:
		return evmtypes.PQAuthCloseEVMWindowCalldataLen, nil
	case OpenEVMWindowCappedMethod:
		// Variable: 4868 + 32*n for n <= 8 allowed targets. The strict
		// canonical decoder in enforceCallPolicy fixes n from the array
		// length word and rejects any other length.
		n := len(input) - evmtypes.PQAuthOpenEVMWindowCappedBaseLen
		if n < 0 || n%32 != 0 || len(input) > evmtypes.PQAuthOpenEVMWindowCappedMaxLen {
			return evmtypes.PQAuthOpenEVMWindowCappedBaseLen, nil
		}
		return len(input), nil
	case OpenEVMWindowSessionMethod:
		// Variable: 4900 + 32*n for n <= 8 allowed targets.
		n := len(input) - evmtypes.PQAuthOpenEVMWindowSessionBaseLen
		if n < 0 || n%32 != 0 || len(input) > evmtypes.PQAuthOpenEVMWindowSessionMaxLen {
			return evmtypes.PQAuthOpenEVMWindowSessionBaseLen, nil
		}
		return len(input), nil
	default:
		return 0, fmt.Errorf(cmnUnknownMethod, name)
	}
}

const cmnUnknownMethod = "pqauth precompile: unknown method %s"

// signedTxAuth recovers the compressed ethsecp256k1 public key and the
// signed nonce from the Ethereum transaction attached to ctx. The recovered
// sender must equal caller.
func (p Precompile) signedTxAuth(ctx sdk.Context, evm *vm.EVM, caller common.Address) (secpPub []byte, nonce uint64, err error) {
	tx, ok := evmtypes.EthereumTxFromContext(ctx)
	if !ok {
		return nil, 0, fmt.Errorf("%s", errMissingEthereumTx)
	}
	cfg := evm.ChainConfig()
	if cfg == nil {
		cfg = evmtypes.GetEthChainConfig()
	}
	signer := ethtypes.MakeSigner(cfg, big.NewInt(ctx.BlockHeight()), uint64(ctx.BlockTime().Unix())) //#nosec G115
	// Recover the key and require that it derives to the signer's sender
	// address, then require sender == caller.
	secpPub, from, err := evmtypes.RecoverCompressedSenderPubKey(tx, signer)
	if err != nil {
		return nil, 0, err
	}
	if from != caller {
		return nil, 0, fmt.Errorf(errSenderMismatch, from.Hex(), caller.Hex())
	}
	return secpPub, tx.Nonce(), nil
}

// RecoverCompressedEthSecpPubKey recovers the 33-byte compressed
// ethsecp256k1 public key from a signed Ethereum transaction. The key must
// derive to the transaction sender (also for pre-EIP-155 legacy txs).
func RecoverCompressedEthSecpPubKey(tx *ethtypes.Transaction, signer ethtypes.Signer) ([]byte, error) {
	if tx == nil {
		return nil, fmt.Errorf("%s", errMissingEthereumTx)
	}
	pub, _, err := evmtypes.RecoverCompressedSenderPubKey(tx, signer)
	return pub, err
}

// ensureEthSecpPubKey sets the recovered compressed public key on the
// account when it has no key yet (typical of EVM-first accounts). If a key
// is already present it must be ethsecp256k1 and equal to the recovered key.
func (p Precompile) ensureEthSecpPubKey(ctx sdk.Context, addr sdk.AccAddress, compressed []byte) error {
	acc := p.accountKeeper.GetAccount(ctx, addr)
	if acc == nil {
		return fmt.Errorf(errAccountMissing, addr.String())
	}
	existing := acc.GetPubKey()
	if existing == nil {
		if err := acc.SetPubKey(&ethsecp256k1.PubKey{Key: compressed}); err != nil {
			return fmt.Errorf(errSetPubKey, addr.String(), err.Error())
		}
		p.accountKeeper.SetAccount(ctx, acc)
		return nil
	}
	ethpk, ok := existing.(*ethsecp256k1.PubKey)
	if !ok || !bytes.Equal(ethpk.Bytes(), compressed) {
		return fmt.Errorf("%s", errPubKeyMismatch)
	}
	return nil
}

// evmChainID returns the configured EVM chain ID as a uint64.
func evmChainID(evm *vm.EVM) (uint64, error) {
	cfg := evm.ChainConfig()
	if cfg == nil || cfg.ChainID == nil {
		cfg = evmtypes.GetEthChainConfig()
	}
	if cfg == nil || cfg.ChainID == nil {
		return 0, fmt.Errorf("pqauth precompile: EVM chain ID is not configured")
	}
	if !cfg.ChainID.IsUint64() {
		return 0, fmt.Errorf("pqauth precompile: EVM chain ID does not fit in uint64")
	}
	return cfg.ChainID.Uint64(), nil
}

// bech32Acc converts an Ethereum address to the configured bech32 account address.
func bech32Acc(addr common.Address) sdk.AccAddress {
	return sdk.AccAddress(addr.Bytes())
}

// bytesArg extracts a []byte ABI argument.
func bytesArg(args []interface{}, i int, name string) ([]byte, error) {
	if i >= len(args) {
		return nil, fmt.Errorf(errInvalidArg, name)
	}
	b, ok := args[i].([]byte)
	if !ok {
		return nil, fmt.Errorf(errInvalidArg, name)
	}
	return b, nil
}

// addressArg extracts a common.Address ABI argument.
func addressArg(args []interface{}, i int, name string) (common.Address, error) {
	if i >= len(args) {
		return common.Address{}, fmt.Errorf(errInvalidArg, name)
	}
	switch v := args[i].(type) {
	case common.Address:
		return v, nil
	default:
		return common.Address{}, fmt.Errorf(errInvalidArg, name)
	}
}
