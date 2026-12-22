package evm

import (
	"context"
	"math/big"
	"strings"

	"github.com/ethereum/go-ethereum/common"
	ethtypes "github.com/ethereum/go-ethereum/core/types"

	anteinterfaces "github.com/cosmos/evm/ante/interfaces"
	pqauthtypes "github.com/cosmos/evm/x/pqauth/types"
	evmtypes "github.com/cosmos/evm/x/vm/types"

	errorsmod "cosmossdk.io/errors"

	codectypes "github.com/cosmos/cosmos-sdk/codec/types"
	sdk "github.com/cosmos/cosmos-sdk/types"
	errortypes "github.com/cosmos/cosmos-sdk/types/errors"
)

// accountKeeper is the account lookup used to recognise module accounts.
type accountKeeper interface {
	GetAccount(ctx context.Context, addr sdk.AccAddress) sdk.AccountI
}

// codeKeeper reads EVM account code. The EVM keeper implements it.
type codeKeeper interface {
	GetCodeHash(ctx sdk.Context, addr common.Address) common.Hash
	GetCode(ctx sdk.Context, codeHash common.Hash) []byte
}

// EVMWindowDecorator rejects an Ethereum transaction when its sender, or any
// EIP-7702 SetCode authority it carries, has a registered ML-DSA-87 key and
// the EVM authorisation window is closed.
// Senders without a registered key keep normal ethereum behaviour.
// Module accounts and IBC messages are exempt.
//
// From the hardening v2 activation height (pqauthtypes.HardeningV2Active):
// a registered authority may only sign a SetCode authorisation that clears
// delegation (target 0x0). A non-zero target is rejected even while the
// window is open: delegated code would run as the account on every later
// call, after the window closes, and outside ML-DSA control.
//
// A transaction whose top-level To is a registered account carrying an
// EIP-7702 delegation designator is rejected while that account's window is
// closed. Registration refuses accounts that have code, and registered
// authorities cannot set a delegation, so this state is not reachable for new
// registrations; the check covers direct calls only. A call that reaches such
// an account through another contract is not visible here.
//
// An open window authorises the Ethereum transaction with the account's
// ethsecp256k1 key alone. Bank (0x0804), staking (0x0800), and gov (0x0805)
// precompiles move Cosmos-module state, so a forged secp256k1 signature during
// the window can spend balances, stake, or vote. restrict_cosmos_precompiles
// rejects a top-level call to those three addresses. A call that reaches the
// same precompile through another contract is not visible here. The parameter
// defaults to false so existing contracts keep working.
type EVMWindowDecorator struct {
	ak   accountKeeper
	pq   anteinterfaces.PQAuthKeeper
	code codeKeeper
}

// NewEVMWindowDecorator returns a decorator that runs after ethereum signature
// verification in the EVM ante handler. code reads account code for the
// delegated-recipient check and must not be nil.
func NewEVMWindowDecorator(ak accountKeeper, pq anteinterfaces.PQAuthKeeper, code codeKeeper) EVMWindowDecorator {
	return EVMWindowDecorator{ak: ak, pq: pq, code: code}
}

// AnteHandle checks each Ethereum sender. A registered account may spend only
// while its authorisation window is open.
func (d EVMWindowDecorator) AnteHandle(ctx sdk.Context, tx sdk.Tx, simulate bool, next sdk.AnteHandler) (sdk.Context, error) {
	if d.pq == nil {
		return ctx, errorsmod.Wrap(errortypes.ErrLogic, "EVM authorisation window check: pqauth keeper is nil")
	}
	if d.code == nil {
		return ctx, errorsmod.Wrap(errortypes.ErrLogic, "EVM authorisation window check: EVM code keeper is nil")
	}

	for _, msg := range tx.GetMsgs() {
		if isIBCMessage(msg) {
			continue
		}
		ethMsg, ok := msg.(*evmtypes.MsgEthereumTx)
		if !ok {
			continue
		}

		sender := ethMsg.GetFrom()
		if sender.Empty() {
			return ctx, errorsmod.Wrap(errortypes.ErrInvalidRequest, "Ethereum transaction has an empty sender, so the EVM authorisation window cannot be checked")
		}
		if err := d.checkSender(ctx, sender, ethMsg); err != nil {
			return ctx, err
		}
		// EIP-7702: every SetCode authority follows the same window rule as
		// the sender.
		if err := d.checkSetCodeAuthorities(ctx, ethMsg); err != nil {
			return ctx, err
		}
		if pqauthtypes.HardeningV2Active(ctx.BlockHeight()) {
			if err := d.checkDelegatedRecipient(ctx, ethMsg); err != nil {
				return ctx, err
			}
		}
	}

	return next(ctx, tx, simulate)
}

// checkSender applies the window rule to the Ethereum transaction sender.
func (d EVMWindowDecorator) checkSender(ctx sdk.Context, sender sdk.AccAddress, ethMsg *evmtypes.MsgEthereumTx) error {
	if d.exemptAccount(ctx, sender) {
		return nil
	}
	if _, registered := d.pq.GetMLDSAPubKey(ctx, sender); !registered {
		return nil
	}
	if d.pq.IsEVMWindowOpen(ctx, sender) {
		if d.pq.RestrictCosmosPrecompiles(ctx) && targetsRestrictedPrecompile(ethMsg) {
			return errorsmod.Wrapf(
				errortypes.ErrUnauthorized,
				"EVM authorisation window is open for %s, but restrict_cosmos_precompiles rejects a top-level bank, staking, or gov precompile call from an ML-DSA-registered account",
				sender,
			)
		}
		return d.applyWindowCaps(ctx, sender, ethMsg)
	}
	// Narrow exemption: a registered account with a closed window may still
	// call 0x0402 openEVMWindow or rotate with strictly canonical calldata,
	// zero value, and a top-level To of the pqauth precompile, once the
	// precompile is active. The ML-DSA authorisation is verified HERE, before
	// the transaction is admitted, so the secp256k1 key alone can neither get
	// a closed-window transaction into a block nor spend the balance on fees
	// or advance the account nonce. The precompile repeats the same checks.
	if call, ok := evmtypes.DecodeExemptPQAuthPrecompileCall(ethMsg.AsTransaction()); ok && d.pqAuthPrecompileActive(ctx) {
		if err := d.verifyExemptCall(ctx, sender, ethMsg, call); err != nil {
			return errorsmod.Wrapf(
				errortypes.ErrUnauthorized,
				"EVM authorisation window is closed for %s and the pqauth precompile call does not carry a valid ML-DSA-87 authorisation: %s",
				sender, err.Error(),
			)
		}
		return nil
	}
	return errorsmod.Wrapf(
		errortypes.ErrUnauthorized,
		"EVM authorisation window is closed for %s; this account has a registered ML-DSA-87 key, so send MsgOpenEVMWindow or call the pqauth precompile openEVMWindow/rotate before an Ethereum transaction",
		sender,
	)
}

// checkSetCodeAuthorities applies the pqauth rules to every recoverable
// EIP-7702 authority in a SetCode (type 0x04) transaction. A registered
// authority may only clear delegation (target 0x0), and only while its window
// is open. An authorisation whose signature cannot be recovered is skipped:
// the EVM never applies it.
func (d EVMWindowDecorator) checkSetCodeAuthorities(ctx sdk.Context, ethMsg *evmtypes.MsgEthereumTx) error {
	ethTx := ethMsg.AsTransaction()
	if ethTx == nil {
		return nil
	}
	if n := len(ethTx.SetCodeAuthorizations()); n > evmtypes.MaxSetCodeAuthorizations &&
		(ctx.IsCheckTx() || ctx.IsReCheckTx() || pqauthtypes.HardeningV3Active(ctx.BlockHeight())) {
		return errorsmod.Wrapf(errortypes.ErrInvalidRequest, "EIP-7702 SetCode transaction has %d authorizations, permitted %d", n, evmtypes.MaxSetCodeAuthorizations)
	}
	for _, auth := range ethTx.SetCodeAuthorizations() {
		authority, err := auth.Authority()
		if err != nil {
			continue
		}
		addr := sdk.AccAddress(authority.Bytes())
		if d.exemptAccount(ctx, addr) {
			continue
		}
		if _, registered := d.pq.GetMLDSAPubKey(ctx, addr); !registered {
			continue
		}
		if auth.Address != (common.Address{}) && pqauthtypes.HardeningV2Active(ctx.BlockHeight()) {
			return errorsmod.Wrapf(
				errortypes.ErrUnauthorized,
				"account %s has a registered ML-DSA-87 key, so its EIP-7702 SetCode authorisation may only clear delegation (target 0x0000000000000000000000000000000000000000), not delegate to %s",
				addr, auth.Address.Hex(),
			)
		}
		if d.pq.IsEVMWindowOpen(ctx, addr) {
			if ck, ok := d.pq.(PQAuthCapsKeeper); ok && ck.IsEVMWindowCapped(ctx, addr) {
				return errorsmod.Wrapf(
					errortypes.ErrUnauthorized,
					"account %s has a capped EVM authorisation window, so it may not sign an EIP-7702 SetCode authorisation (open an uncapped window to clear delegation)",
					addr,
				)
			}
			continue
		}
		return errorsmod.Wrapf(
			errortypes.ErrUnauthorized,
			"EVM authorisation window is closed for %s; this account has a registered ML-DSA-87 key, so send MsgOpenEVMWindow before signing an EIP-7702 SetCode authorisation",
			addr,
		)
	}
	return nil
}

// checkDelegatedRecipient rejects a transaction whose top-level To is a
// registered account with an EIP-7702 delegation designator while that
// account's window is closed. The pqauth lookup runs first, so an
// unregistered recipient costs one read and no code lookup.
func (d EVMWindowDecorator) checkDelegatedRecipient(ctx sdk.Context, ethMsg *evmtypes.MsgEthereumTx) error {
	ethTx := ethMsg.AsTransaction()
	if ethTx == nil || ethTx.To() == nil {
		return nil
	}
	to := *ethTx.To()
	addr := sdk.AccAddress(to.Bytes())
	if _, registered := d.pq.GetMLDSAPubKey(ctx, addr); !registered {
		return nil
	}
	if d.pq.IsEVMWindowOpen(ctx, addr) {
		return nil
	}
	if d.exemptAccount(ctx, addr) {
		return nil
	}
	codeHash := d.code.GetCodeHash(ctx, to)
	if codeHash == (common.Hash{}) || evmtypes.IsEmptyCodeHash(codeHash.Bytes()) {
		return nil
	}
	if _, delegated := ethtypes.ParseDelegation(d.code.GetCode(ctx, codeHash)); !delegated {
		return nil
	}
	return errorsmod.Wrapf(
		errortypes.ErrUnauthorized,
		"EVM authorisation window is closed for %s; this account has a registered ML-DSA-87 key and an EIP-7702 delegation, so its delegated code cannot be called until the owner sends MsgOpenEVMWindow",
		addr,
	)
}

func (d EVMWindowDecorator) exemptAccount(ctx sdk.Context, sender sdk.AccAddress) bool {
	if d.ak == nil {
		return false
	}
	_, ok := d.ak.GetAccount(ctx, sender).(sdk.ModuleAccountI)
	return ok
}

// isIBCMessage reports whether msg is an IBC protocol message.
// Those messages are not subject to the EVM authorisation window.
func isIBCMessage(msg sdk.Msg) bool {
	return strings.HasPrefix(codectypes.MsgTypeURL(msg), "/ibc.")
}

// targetsRestrictedPrecompile reports whether the Ethereum transaction's
// top-level To address is the bank, staking, or gov precompile. A nil
// transaction or a contract-creation transaction has no such target.
func targetsRestrictedPrecompile(msg *evmtypes.MsgEthereumTx) bool {
	tx := msg.AsTransaction()
	if tx == nil {
		return false
	}
	return isRestrictedPrecompile(tx.To())
}

func isRestrictedPrecompile(to *common.Address) bool {
	if to == nil {
		return false
	}
	switch *to {
	case common.HexToAddress(evmtypes.BankPrecompileAddress),
		common.HexToAddress(evmtypes.StakingPrecompileAddress),
		common.HexToAddress(evmtypes.GovPrecompileAddress):
		return true
	default:
		return false
	}
}

// evmParamsKeeper is implemented by the EVM keeper. It is used to check that
// the pqauth precompile is active before the closed-window exemption applies.
type evmParamsKeeper interface {
	GetParams(ctx sdk.Context) evmtypes.Params
}

// pqAuthPrecompileActive reports whether 0x0402 is in the active static
// precompiles. If the code keeper cannot report params, the exemption is off
// (fail closed): the account keeps the pre-upgrade behaviour.
func (d EVMWindowDecorator) pqAuthPrecompileActive(ctx sdk.Context) bool {
	pk, ok := d.code.(evmParamsKeeper)
	if !ok {
		return false
	}
	want := common.HexToAddress(evmtypes.PQAuthPrecompileAddress)
	for _, a := range pk.GetParams(ctx).ActiveStaticPrecompiles {
		if common.HexToAddress(a) == want {
			return true
		}
	}
	return false
}

// verifyExemptCall checks the ML-DSA-87 signature(s) carried by an exempt
// 0x0402 call against the registered key, the signed tx nonce, and both chain
// IDs, using the same payloads as the precompile.
func (d EVMWindowDecorator) verifyExemptCall(ctx sdk.Context, sender sdk.AccAddress, ethMsg *evmtypes.MsgEthereumTx, call *evmtypes.PQAuthExemptCall) error {
	ethTx := ethMsg.AsTransaction()
	if ethTx == nil {
		return errorsmod.Wrap(errortypes.ErrInvalidRequest, "missing Ethereum transaction")
	}
	pub, found := d.pq.GetMLDSAPubKey(ctx, sender)
	if !found {
		return errorsmod.Wrap(errortypes.ErrUnauthorized, "sender has no registered ML-DSA-87 key")
	}
	cfg := evmtypes.GetEthChainConfig()
	if cfg == nil || cfg.ChainID == nil || !cfg.ChainID.IsUint64() {
		return errorsmod.Wrap(errortypes.ErrLogic, "EVM chain ID is not configured")
	}
	var secpPub []byte
	if err := d.checkExemptFeeBound(ctx, ethTx); err != nil {
		return err
	}
	if call.Selector == evmtypes.PQAuthRotateSelector {
		if err := d.checkExemptRotateTarget(ctx, sender, call.NewPubKey); err != nil {
			return err
		}
		if d.ak == nil {
			return errorsmod.Wrap(errortypes.ErrLogic, "account keeper is nil")
		}
		acc := d.ak.GetAccount(ctx, sender)
		if acc == nil || acc.GetPubKey() == nil {
			return errorsmod.Wrap(errortypes.ErrUnauthorized, "sender has no public key")
		}
		secpPub = acc.GetPubKey().Bytes()
	}
	return evmtypes.VerifyExemptPQAuthCallAt(call, sender.Bytes(), ctx.ChainID(), ethTx.Nonce(), cfg.ChainID.Uint64(), pub, secpPub, ctx.BlockHeight(), d.pq.GetAccountRotationEpoch(ctx, sender))
}

// PQAuthCapsKeeper is the capped-window part of the x/pqauth keeper. The
// production keeper implements it (asserted in evmd/app.go). A keeper that
// does not implement it has no capped windows.
type PQAuthCapsKeeper interface {
	IsEVMWindowCapped(ctx sdk.Context, addr sdk.AccAddress) bool
	GetEVMWindowCaps(ctx sdk.Context, addr sdk.AccAddress) (pqauthtypes.EVMWindowCaps, bool)
	ConsumeEVMWindowCaps(ctx sdk.Context, addr sdk.AccAddress, to *[20]byte, contractTarget bool, cost *big.Int) (bool, error)
}

// PrecompileAddressChecker is implemented by the EVM keeper. It reports
// whether an address is an active static or a registered ERC-20 precompile.
type PrecompileAddressChecker interface {
	IsPrecompileAddress(ctx sdk.Context, address common.Address) bool
}

// applyWindowCaps enforces and consumes the caps of an open, capped window
// for one Ethereum transaction from sender. Uncapped windows return nil
// (unchanged behaviour).
//
// Rules for a capped window, all fail closed:
//   - A 0x0402 management call (openEVMWindow, openEVMWindowCapped,
//     closeEVMWindow, rotate) with strictly canonical calldata does not
//     consume caps, so the owner can always reopen, close, or rotate. It
//     must carry a valid ML-DSA-87 authorisation, verified here, so the
//     secp256k1 key alone cannot use this path to burn fees.
//   - EIP-7702 SetCode transactions are refused.
//   - With an allowed-target list: contract creation is refused, the
//     top-level To must be in the list, and a To that carries an EIP-7702
//     delegation designator is refused even if listed.
//   - With a value cap: a top-level call to any precompile (static or ERC-20)
//     is refused, because precompiles such as bank, staking, distribution,
//     ICS-20 and ERC-20 move native funds without tx.value.
//   - Each admitted transaction consumes one from the tx count and tx.Cost()
//     (value + gas limit x max fee per gas) from the value caps.
func (d EVMWindowDecorator) applyWindowCaps(ctx sdk.Context, sender sdk.AccAddress, ethMsg *evmtypes.MsgEthereumTx) error {
	ck, ok := d.pq.(PQAuthCapsKeeper)
	if !ok || !ck.IsEVMWindowCapped(ctx, sender) {
		return nil
	}
	ethTx := ethMsg.AsTransaction()
	if ethTx == nil {
		return errorsmod.Wrap(errortypes.ErrInvalidRequest, "missing Ethereum transaction")
	}
	capErr := func(format string, args ...interface{}) error {
		return errorsmod.Wrapf(errortypes.ErrUnauthorized, "capped EVM authorisation window for %s: "+format, append([]interface{}{sender}, args...)...)
	}
	if call, ok := evmtypes.DecodeExemptPQAuthPrecompileCall(ethTx); ok && d.pqAuthPrecompileActive(ctx) {
		if err := d.verifyExemptCall(ctx, sender, ethMsg, call); err != nil {
			return capErr("the pqauth precompile call does not carry a valid ML-DSA-87 authorisation: %s", err.Error())
		}
		return nil
	}
	caps, capped := ck.GetEVMWindowCaps(ctx, sender)
	if !capped {
		return nil
	}
	if ethTx.Type() == ethtypes.SetCodeTxType || len(ethTx.SetCodeAuthorizations()) > 0 {
		return capErr("EIP-7702 SetCode transactions are refused")
	}
	var to *[20]byte
	contractTarget := true // contract creation, or a target that runs code
	if ethTx.To() != nil {
		t := [20]byte(*ethTx.To())
		to = &t
		if caps.HasTargets() && d.isDelegatedAccount(ctx, *ethTx.To()) {
			return capErr("target %s carries an EIP-7702 delegation and is refused while an allowed-contract list is set", ethTx.To().Hex())
		}
		isPrecompile := d.isPrecompileAddress(ctx, *ethTx.To())
		// A precompile can move native funds without tx.value, so under a
		// value cap it is only reachable when the owner listed it explicitly.
		if caps.ValueLimited() && isPrecompile && !(caps.HasTargets() && caps.TargetAllowed(t)) {
			return capErr("a value cap is set, so a top-level call to precompile %s is refused unless it is in the allowed-contract list (precompiles can move native funds without tx.value)", ethTx.To().Hex())
		}
		contractTarget = isPrecompile || d.hasCode(ctx, *ethTx.To())
	}
	if _, err := ck.ConsumeEVMWindowCaps(ctx, sender, to, contractTarget, ethTx.Cost()); err != nil {
		return capErr("%s", err.Error())
	}
	return nil
}

// hasCode reports whether addr has any code (contract or EIP-7702 delegation).
func (d EVMWindowDecorator) hasCode(ctx sdk.Context, addr common.Address) bool {
	codeHash := d.code.GetCodeHash(ctx, addr)
	return codeHash != (common.Hash{}) && !evmtypes.IsEmptyCodeHash(codeHash.Bytes())
}

// isDelegatedAccount reports whether addr has an EIP-7702 delegation designator.
func (d EVMWindowDecorator) isDelegatedAccount(ctx sdk.Context, addr common.Address) bool {
	codeHash := d.code.GetCodeHash(ctx, addr)
	if codeHash == (common.Hash{}) || evmtypes.IsEmptyCodeHash(codeHash.Bytes()) {
		return false
	}
	_, delegated := ethtypes.ParseDelegation(d.code.GetCode(ctx, codeHash))
	return delegated
}

// isPrecompileAddress reports whether addr is a precompile. Without the EVM
// keeper's checker it falls back to the active static list.
func (d EVMWindowDecorator) isPrecompileAddress(ctx sdk.Context, addr common.Address) bool {
	if pc, ok := d.code.(PrecompileAddressChecker); ok {
		return pc.IsPrecompileAddress(ctx, addr)
	}
	pk, ok := d.code.(evmParamsKeeper)
	if !ok {
		return true // unknown: fail closed
	}
	for _, a := range pk.GetParams(ctx).ActiveStaticPrecompiles {
		if common.HexToAddress(a) == addr {
			return true
		}
	}
	return false
}
