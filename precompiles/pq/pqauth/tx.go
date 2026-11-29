package pqauth

import (
	"fmt"

	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/vm"

	pqauthtypes "github.com/cosmos/evm/x/pqauth/types"

	sdk "github.com/cosmos/cosmos-sdk/types"
)

// Register binds an ML-DSA-87 public key to the caller after verifying the
// proof of possession. The secp256k1 public key used in the PoP is recovered
// from the signed Ethereum transaction, never taken from calldata.
func (p Precompile) Register(ctx sdk.Context, evm *vm.EVM, contract *vm.Contract, method *abi.Method, args []interface{}) ([]byte, error) {
	if _, err := p.register(ctx, evm, contract, args); err != nil {
		return nil, err
	}
	return method.Outputs.Pack()
}

// RegisterAndOpenWindow registers the caller and atomically opens an EVM
// window so the account is not left registered with a closed window mid-flow.
func (p Precompile) RegisterAndOpenWindow(ctx sdk.Context, evm *vm.EVM, contract *vm.Contract, method *abi.Method, args []interface{}) ([]byte, error) {
	if _, err := p.register(ctx, evm, contract, args); err != nil {
		return nil, err
	}
	expiry, err := p.openWindow(ctx, evm, contract)
	if err != nil {
		return nil, err
	}
	if err := p.EmitWindowOpenedEvent(ctx, evm.StateDB, contract.Caller(), expiry); err != nil {
		return nil, err
	}
	return method.Outputs.Pack()
}

// Rotate replaces the caller's ML-DSA-87 key. Both the current key and the
// replacement key must sign the rotation payload.
func (p Precompile) Rotate(ctx sdk.Context, evm *vm.EVM, contract *vm.Contract, method *abi.Method, args []interface{}) ([]byte, error) {
	newPub, err := bytesArg(args, 0, "newPubKey")
	if err != nil {
		return nil, err
	}
	oldSig, err := bytesArg(args, 1, "oldSignature")
	if err != nil {
		return nil, err
	}
	newSig, err := bytesArg(args, 2, "newSignature")
	if err != nil {
		return nil, err
	}
	secpPub, _, err := p.signedTxAuth(ctx, evm, contract.Caller())
	if err != nil {
		return nil, err
	}
	addr := bech32Acc(contract.Caller())
	if err := p.ensureEthSecpPubKey(ctx, addr, secpPub); err != nil {
		return nil, err
	}
	_, err = p.pqauthKeeper.RotateMLDSAKey(ctx, &pqauthtypes.MsgRotateMLDSAKey{
		Signer:       addr.String(),
		NewPubKey:    newPub,
		OldSignature: oldSig,
		NewSignature: newSig,
	})
	if err != nil {
		return nil, err
	}
	if err := p.EmitRotatedEvent(ctx, evm.StateDB, contract.Caller(), newPub); err != nil {
		return nil, err
	}
	return method.Outputs.Pack()
}

// OpenEVMWindow verifies an ML-DSA-87 signature over the nonce-bound
// open-window payload, then opens the caller's EVM window.
func (p Precompile) OpenEVMWindow(ctx sdk.Context, evm *vm.EVM, contract *vm.Contract, method *abi.Method, args []interface{}) ([]byte, error) {
	sig, err := bytesArg(args, 0, "signature")
	if err != nil {
		return nil, err
	}
	if err := p.verifyOpenWindowSig(ctx, evm, contract, sig); err != nil {
		return nil, err
	}
	expiry, err := p.openWindow(ctx, evm, contract)
	if err != nil {
		return nil, err
	}
	if err := p.EmitWindowOpenedEvent(ctx, evm.StateDB, contract.Caller(), expiry); err != nil {
		return nil, err
	}
	return method.Outputs.Pack()
}

func (p Precompile) register(ctx sdk.Context, evm *vm.EVM, contract *vm.Contract, args []interface{}) (common.Address, error) {
	pubKey, err := bytesArg(args, 0, "pubKey")
	if err != nil {
		return common.Address{}, err
	}
	pop, err := bytesArg(args, 1, "popSignature")
	if err != nil {
		return common.Address{}, err
	}
	secpPub, _, err := p.signedTxAuth(ctx, evm, contract.Caller())
	if err != nil {
		return common.Address{}, err
	}
	addr := bech32Acc(contract.Caller())
	if err := p.ensureEthSecpPubKey(ctx, addr, secpPub); err != nil {
		return common.Address{}, err
	}
	_, err = p.pqauthKeeper.RegisterMLDSAKey(ctx, &pqauthtypes.MsgRegisterMLDSAKey{
		Signer:       addr.String(),
		PubKey:       pubKey,
		PopSignature: pop,
	})
	if err != nil {
		return common.Address{}, err
	}
	if err := p.EmitRegisteredEvent(ctx, evm.StateDB, contract.Caller(), pubKey); err != nil {
		return common.Address{}, err
	}
	return contract.Caller(), nil
}

func (p Precompile) openWindow(ctx sdk.Context, evm *vm.EVM, contract *vm.Contract) (int64, error) {
	secpPub, _, err := p.signedTxAuth(ctx, evm, contract.Caller())
	if err != nil {
		return 0, err
	}
	addr := bech32Acc(contract.Caller())
	if err := p.ensureEthSecpPubKey(ctx, addr, secpPub); err != nil {
		return 0, err
	}
	res, err := p.pqauthKeeper.OpenEVMWindow(ctx, &pqauthtypes.MsgOpenEVMWindow{
		Signer: addr.String(),
	})
	if err != nil {
		return 0, err
	}
	return res.ExpiryHeight, nil
}

func (p Precompile) verifyOpenWindowSig(ctx sdk.Context, evm *vm.EVM, contract *vm.Contract, signature []byte) error {
	addr := bech32Acc(contract.Caller())
	pub, found := p.pqauthKeeper.GetMLDSAPubKey(ctx, addr)
	if !found {
		return fmt.Errorf("pqauth precompile: account %s has no registered ML-DSA-87 key", addr.String())
	}
	_, nonce, err := p.signedTxAuth(ctx, evm, contract.Caller())
	if err != nil {
		return err
	}
	chainEVM, err := evmChainID(evm)
	if err != nil {
		return err
	}
	payload, err := pqauthtypes.OpenEVMWindowSignBytes(
		addr,
		ctx.ChainID(),
		nonce,
		chainEVM,
		p.Address().Bytes(),
	)
	if err != nil {
		return err
	}
	// Charge the same verify gas the keeper uses for register/rotate.
	ctx.GasMeter().ConsumeGas(250_000, "pqauth precompile verify: mldsa87 openEVMWindow")
	return pqauthtypes.VerifyMLDSA(pub, payload, signature)
}
