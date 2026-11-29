package backend

import (
	"context"
	"fmt"
	"math/big"
	"strings"

	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	ethtypes "github.com/ethereum/go-ethereum/core/types"

	rpctypes "github.com/cosmos/evm/rpc/types"
	erc20types "github.com/cosmos/evm/x/erc20/types"
	pqauthtypes "github.com/cosmos/evm/x/pqauth/types"
	evmtypes "github.com/cosmos/evm/x/vm/types"

	sdk "github.com/cosmos/cosmos-sdk/types"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// Capped-window pre-check for eth_sendRawTransaction.
//
// The EVMWindowDecorator enforces capped windows in the ante handler. The
// app-side EVM mempool only runs the ante handler during asynchronous
// promotion, so without this pre-check a transaction that breaks a cap would
// get a hash and then be silently dropped. This check is node-local and
// read-only. It applies only the caps arithmetic (tx count, cumulative and
// per-tx value, allowed targets, SetCode refusal) to the window state at the
// latest committed height, the same state or an earlier one than the ante
// handler sees, and it fails open on any lookup error. The target rules are
// mirrored too: a delegated (EIP-7702) target is refused when an allowed-target
// list is set, and a static precompile target is refused when a value cap is
// set unless it is listed. The list applies to contract targets only (Safe mode). The ERC-20 token-pair precompiles (the native QOMX ERC-20 0xD494 and IBC/dynamic ones) count as precompiles too: they are
// found through the x/erc20 token-pair query (module-owned pairs), like the ante handler's IsPrecompileAddress.

type pqAuthCapsLookup interface {
	// WindowCaps returns the window state of account. capped=false means the
	// window has no caps.
	WindowCaps(ctx context.Context, account common.Address) (open, capped bool, caps pqauthtypes.EVMWindowCaps, err error)
	// IsStaticPrecompile reports whether addr is an active static precompile.
	IsStaticPrecompile(ctx context.Context, addr common.Address) (bool, error)
	// IsERC20Precompile reports whether addr is a module-owned x/erc20 token pair, i.e. an ERC-20 precompile
	// (native or dynamic). Externally owned ERC-20 contracts are ordinary contracts and are not precompiles.
	IsERC20Precompile(ctx context.Context, addr common.Address) (bool, error)
	// Code returns the code at addr at the latest height.
	Code(ctx context.Context, addr common.Address) ([]byte, error)
}

const windowCapsViewABI = `[{"type":"function","name":"windowCaps","stateMutability":"view","inputs":[{"name":"account","type":"address"}],"outputs":[{"name":"open","type":"bool"},{"name":"capped","type":"bool"},{"name":"expiryHeight","type":"uint64"},{"name":"txRemaining","type":"uint64"},{"name":"valueRemaining","type":"uint256"},{"name":"maxValuePerTx","type":"uint256"},{"name":"allowedTargets","type":"address[]"}]}]`

var windowCapsABI = func() abi.ABI {
	parsed, err := abi.JSON(strings.NewReader(windowCapsViewABI))
	if err != nil {
		panic(err)
	}
	return parsed
}()

// ethCallCapsLookup reads 0x0402 windowCaps with an eth_call at the latest height.
type ethCallCapsLookup struct{ b *Backend }

func (l ethCallCapsLookup) WindowCaps(ctx context.Context, account common.Address) (bool, bool, pqauthtypes.EVMWindowCaps, error) {
	input, err := windowCapsABI.Pack("windowCaps", account)
	if err != nil {
		return false, false, pqauthtypes.EVMWindowCaps{}, err
	}
	to := common.HexToAddress(evmtypes.PQAuthPrecompileAddress)
	data := hexutil.Bytes(input)
	res, err := l.b.DoCall(ctx, evmtypes.TransactionArgs{To: &to, Input: &data}, rpctypes.EthLatestBlockNumber, nil)
	if err != nil {
		return false, false, pqauthtypes.EVMWindowCaps{}, err
	}
	if res == nil || res.Failed() {
		return false, false, pqauthtypes.EVMWindowCaps{}, fmt.Errorf("windowCaps call failed")
	}
	return decodeWindowCaps(res.Ret)
}

func (l ethCallCapsLookup) IsStaticPrecompile(ctx context.Context, addr common.Address) (bool, error) {
	res, err := l.b.QueryClient.Params(ctx, &evmtypes.QueryParamsRequest{})
	if err != nil || res == nil {
		return false, err
	}
	for _, a := range res.Params.ActiveStaticPrecompiles {
		if common.HexToAddress(a) == addr {
			return true, nil
		}
	}
	return false, nil
}

func (l ethCallCapsLookup) IsERC20Precompile(ctx context.Context, addr common.Address) (bool, error) {
	res, err := erc20types.NewQueryClient(l.b.ClientCtx).TokenPair(ctx, &erc20types.QueryTokenPairRequest{Token: addr.Hex()})
	if err != nil {
		if status.Code(err) == codes.NotFound {
			return false, nil
		}
		return false, err
	}
	return res != nil && res.TokenPair.ContractOwner == erc20types.OWNER_MODULE, nil
}

func (l ethCallCapsLookup) Code(ctx context.Context, addr common.Address) ([]byte, error) {
	return l.b.GetCode(ctx, addr, rpctypes.BlockNumberOrHash{BlockNumber: &latestBlock})
}

var latestBlock = rpctypes.EthLatestBlockNumber

func decodeWindowCaps(ret []byte) (bool, bool, pqauthtypes.EVMWindowCaps, error) {
	out, err := windowCapsABI.Unpack("windowCaps", ret)
	if err != nil || len(out) != 7 {
		return false, false, pqauthtypes.EVMWindowCaps{}, fmt.Errorf("windowCaps output: %v", err)
	}
	open, ok1 := out[0].(bool)
	capped, ok2 := out[1].(bool)
	txRem, ok3 := out[3].(uint64)
	valRem, ok4 := out[4].(*big.Int)
	perTx, ok5 := out[5].(*big.Int)
	targets, ok6 := out[6].([]common.Address)
	if !ok1 || !ok2 || !ok3 || !ok4 || !ok5 || !ok6 {
		return false, false, pqauthtypes.EVMWindowCaps{}, fmt.Errorf("windowCaps output types")
	}
	caps := pqauthtypes.EVMWindowCaps{TxRemaining: txRem, ValueRemaining: valRem, MaxValuePerTx: perTx}
	for _, t := range targets {
		caps.AllowedTargets = append(caps.AllowedTargets, [20]byte(t))
	}
	return open, capped, caps, nil
}

func (b *Backend) checkPQAuthWindowCaps(ctx context.Context, from common.Address, tx *ethtypes.Transaction) error {
	// Only registered senders can have a capped window; skip the eth_call
	// for everyone else (one cheap pqauth KV query, fail open).
	registered, err := b.pqAuthLookup().Registered(ctx, sdk.AccAddress(from.Bytes()).String())
	if err != nil || !registered {
		return nil
	}
	lookup := ethCallCapsLookup{b: b}
	// Under a capped window the ante handler verifies 0x0402 management
	// calls before admitting them (they do not consume caps). Mirror that so
	// a bad authorisation is reported here instead of silently dropped.
	if call, ok := evmtypes.DecodeExemptPQAuthPrecompileCall(tx); ok {
		open, capped, _, cerr := lookup.WindowCaps(ctx, from)
		if cerr == nil && open && capped {
			if verr := b.verifyExemptPQAuthCallRPC(ctx, b.pqAuthLookup(), sdk.AccAddress(from.Bytes()), tx, call); verr != nil {
				return fmt.Errorf("pq-auth: capped EVM window for %s: the pqauth precompile call does not carry a valid ML-DSA-87 authorisation: %w", from.Hex(), verr)
			}
		}
		return nil
	}
	return checkPQAuthWindowCapsWith(ctx, lookup, from, tx)
}

func checkPQAuthWindowCapsWith(ctx context.Context, lookup pqAuthCapsLookup, from common.Address, tx *ethtypes.Transaction) error {
	if tx == nil || lookup == nil {
		return nil
	}
	// 0x0402 management calls do not consume caps (ML-DSA verified in ante).
	if _, ok := evmtypes.DecodeExemptPQAuthPrecompileCall(tx); ok {
		return nil
	}
	open, capped, caps, err := lookup.WindowCaps(ctx, from)
	if err != nil || !open || !capped {
		return nil // fail open; closed windows are handled by the window pre-check
	}
	if tx.Type() == ethtypes.SetCodeTxType {
		return fmt.Errorf("pq-auth: capped EVM window for %s refuses EIP-7702 SetCode transactions", from.Hex())
	}
	var to *[20]byte
	contractTarget := true // contract creation
	if tx.To() != nil {
		t := [20]byte(*tx.To())
		to = &t
		// Lookup errors fail open (treated as a plain account; ante decides).
		code, cerr := lookup.Code(ctx, *tx.To())
		hasCode := cerr == nil && len(code) > 0
		if _, delegated := ethtypes.ParseDelegation(code); hasCode && delegated && caps.HasTargets() {
			return fmt.Errorf("pq-auth: capped EVM window for %s: target %s carries an EIP-7702 delegation and is refused while an allowed-contract list is set", from.Hex(), tx.To().Hex())
		}
		pc, perr := lookup.IsStaticPrecompile(ctx, *tx.To())
		pc = perr == nil && pc
		if !pc {
			// Dynamic ERC-20 precompiles are not in the static list; the ante handler refuses them under a value cap too.
			// A lookup error fails open (the ante handler decides).
			if ep, eerr := lookup.IsERC20Precompile(ctx, *tx.To()); eerr == nil && ep {
				pc = true
			}
		}
		if caps.ValueLimited() && pc && !(caps.HasTargets() && caps.TargetAllowed(t)) {
			return fmt.Errorf("pq-auth: capped EVM window for %s: a value cap is set, so a top-level call to precompile %s is refused unless it is in the allowed-contract list", from.Hex(), tx.To().Hex())
		}
		contractTarget = pc || hasCode
	}
	if _, err := caps.ConsumeTx(to, contractTarget, tx.Cost()); err != nil {
		return fmt.Errorf("pq-auth: capped EVM window for %s: %w", from.Hex(), err)
	}
	return nil
}
