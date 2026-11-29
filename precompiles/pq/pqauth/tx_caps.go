package pqauth

import (
	"fmt"
	"math/big"

	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/vm"

	pqauthtypes "github.com/cosmos/evm/x/pqauth/types"
	evmtypes "github.com/cosmos/evm/x/vm/types"

	sdk "github.com/cosmos/cosmos-sdk/types"
)

// OpenEVMWindowCapped verifies an ML-DSA-87 signature over the nonce-bound
// capped open-window payload (which includes every cap), then opens the
// caller's window with those caps. It replaces any current window.
func (p Precompile) OpenEVMWindowCapped(ctx sdk.Context, evm *vm.EVM, contract *vm.Contract, method *abi.Method, args []interface{}) ([]byte, error) {
	// Take the caps from the strictly canonical calldata (the exact bytes the
	// ante handler verified), and cross-check them against the ABI-decoded
	// arguments.
	sig, req := evmtypes.DecodeOpenEVMWindowCappedCalldata(contract.Input)
	if sig == nil || req == nil {
		return nil, fmt.Errorf(errExactCalldata, evmtypes.PQAuthOpenEVMWindowCappedBaseLen, len(contract.Input))
	}
	if err := crossCheckCappedArgs(args, sig, req); err != nil {
		return nil, err
	}
	return p.openCapped(ctx, evm, contract, method, sig, req)
}

// OpenEVMWindowSession is OpenEVMWindowCapped with a caller-chosen window
// length (blocks, 1..MaxSessionEVMWindowDuration) that is part of the signed
// payload (domain OpenEVMWindowSessionDomain). A session must carry a real
// tx-count or total-value cap.
func (p Precompile) OpenEVMWindowSession(ctx sdk.Context, evm *vm.EVM, contract *vm.Contract, method *abi.Method, args []interface{}) ([]byte, error) {
	sig, req := evmtypes.DecodeOpenEVMWindowSessionCalldata(contract.Input)
	if sig == nil || req == nil || req.Duration == 0 {
		return nil, fmt.Errorf(errExactCalldata, evmtypes.PQAuthOpenEVMWindowSessionBaseLen, len(contract.Input))
	}
	if len(args) != 6 {
		return nil, fmt.Errorf(errInvalidArg, "openEVMWindowSession")
	}
	if d, ok := args[1].(uint64); !ok || d != req.Duration {
		return nil, fmt.Errorf(errInvalidArg, "duration")
	}
	if err := crossCheckCappedArgs(append([]interface{}{args[0]}, args[2:]...), sig, req); err != nil {
		return nil, err
	}
	return p.openCapped(ctx, evm, contract, method, sig, req)
}

func (p Precompile) openCapped(ctx sdk.Context, evm *vm.EVM, contract *vm.Contract, method *abi.Method, sig []byte, req *pqauthtypes.EVMWindowCapsRequest) ([]byte, error) {
	if err := req.Validate(); err != nil {
		return nil, err
	}
	addr := bech32Acc(contract.Caller())
	pub, found := p.pqauthKeeper.GetMLDSAPubKey(ctx, addr)
	if !found {
		return nil, fmt.Errorf("pqauth precompile: account %s has no registered ML-DSA-87 key", addr.String())
	}
	secpPub, nonce, err := p.signedTxAuth(ctx, evm, contract.Caller())
	if err != nil {
		return nil, err
	}
	chainEVM, err := evmChainID(evm)
	if err != nil {
		return nil, err
	}
	payload, err := pqauthtypes.OpenEVMWindowCappedSignBytes(addr, ctx.ChainID(), nonce, chainEVM, p.Address().Bytes(), *req)
	if err != nil {
		return nil, err
	}
	ctx.GasMeter().ConsumeGas(250_000, "pqauth precompile verify: mldsa87 "+method.Name)
	if err := pqauthtypes.VerifyMLDSA(pub, payload, sig); err != nil {
		return nil, err
	}
	if err := p.ensureEthSecpPubKey(ctx, addr, secpPub); err != nil {
		return nil, err
	}
	expiry, err := p.pqauthKeeper.OpenEVMWindowCapped(ctx, addr, *req)
	if err != nil {
		return nil, err
	}
	if err := p.EmitWindowOpenedEvent(ctx, evm.StateDB, contract.Caller(), expiry); err != nil {
		return nil, err
	}
	if err := p.EmitWindowCapsSetEvent(ctx, evm.StateDB, contract.Caller(), *req); err != nil {
		return nil, err
	}
	return method.Outputs.Pack()
}

// CloseEVMWindow verifies an ML-DSA-87 signature over the nonce-bound
// close-window payload, then closes the caller's window at the current
// height and deletes any caps. Closing an already-closed window succeeds and
// changes nothing (no event).
func (p Precompile) CloseEVMWindow(ctx sdk.Context, evm *vm.EVM, contract *vm.Contract, method *abi.Method, args []interface{}) ([]byte, error) {
	sig, err := bytesArg(args, 0, "signature")
	if err != nil {
		return nil, err
	}
	addr := bech32Acc(contract.Caller())
	pub, found := p.pqauthKeeper.GetMLDSAPubKey(ctx, addr)
	if !found {
		return nil, fmt.Errorf("pqauth precompile: account %s has no registered ML-DSA-87 key", addr.String())
	}
	_, nonce, err := p.signedTxAuth(ctx, evm, contract.Caller())
	if err != nil {
		return nil, err
	}
	chainEVM, err := evmChainID(evm)
	if err != nil {
		return nil, err
	}
	payload, err := pqauthtypes.CloseEVMWindowSignBytes(addr, ctx.ChainID(), nonce, chainEVM, p.Address().Bytes())
	if err != nil {
		return nil, err
	}
	ctx.GasMeter().ConsumeGas(250_000, "pqauth precompile verify: mldsa87 closeEVMWindow")
	if err := pqauthtypes.VerifyMLDSA(pub, payload, sig); err != nil {
		return nil, err
	}
	closed, err := p.pqauthKeeper.CloseEVMWindow(ctx, addr)
	if err != nil {
		return nil, err
	}
	if closed {
		if err := p.EmitWindowClosedEvent(ctx, evm.StateDB, contract.Caller()); err != nil {
			return nil, err
		}
	}
	return method.Outputs.Pack()
}

// WindowCaps returns the window state and remaining caps for account.
// For an uncapped window: capped=false, txRemaining=type(uint64).max,
// valueRemaining=maxValuePerTx=type(uint256).max, no targets.
func (p Precompile) WindowCaps(ctx sdk.Context, method *abi.Method, args []interface{}) ([]byte, error) {
	account, err := addressArg(args, 0, "account")
	if err != nil {
		return nil, err
	}
	addr := bech32Acc(account)
	open := p.pqauthKeeper.IsEVMWindowOpen(ctx, addr)
	var expiry uint64
	if e, found := p.pqauthKeeper.GetEVMWindowExpiry(ctx, addr); found && e > 0 {
		expiry = uint64(e)
	}
	caps, capped := p.pqauthKeeper.GetEVMWindowCaps(ctx, addr)
	if !capped {
		return method.Outputs.Pack(open, false, expiry, pqauthtypes.UnlimitedTxCount, pqauthtypes.MaxUint256, pqauthtypes.MaxUint256, []common.Address{})
	}
	targets := make([]common.Address, len(caps.AllowedTargets))
	for i, t := range caps.AllowedTargets {
		targets[i] = common.Address(t)
	}
	return method.Outputs.Pack(open, true, expiry, caps.TxRemaining, caps.ValueRemaining, caps.MaxValuePerTx, targets)
}

func crossCheckCappedArgs(args []interface{}, sig []byte, req *pqauthtypes.EVMWindowCapsRequest) error {
	if len(args) != 5 {
		return fmt.Errorf(errInvalidArg, "openEVMWindowCapped")
	}
	s, err := bytesArg(args, 0, "signature")
	if err != nil || string(s) != string(sig) {
		return fmt.Errorf(errInvalidArg, "signature")
	}
	maxTx, ok := args[1].(uint64)
	if !ok || maxTx != req.MaxTxCount {
		return fmt.Errorf(errInvalidArg, "maxTxCount")
	}
	mv, ok := args[2].(*big.Int)
	if !ok || mv.Cmp(req.MaxValue) != 0 {
		return fmt.Errorf(errInvalidArg, "maxValue")
	}
	pt, ok := args[3].(*big.Int)
	if !ok || pt.Cmp(req.MaxValuePerTx) != 0 {
		return fmt.Errorf(errInvalidArg, "maxValuePerTx")
	}
	ts, ok := args[4].([]common.Address)
	if !ok || len(ts) != len(req.AllowedTargets) {
		return fmt.Errorf(errInvalidArg, "allowedTargets")
	}
	for i := range ts {
		if [20]byte(ts[i]) != req.AllowedTargets[i] {
			return fmt.Errorf(errInvalidArg, "allowedTargets")
		}
	}
	return nil
}
