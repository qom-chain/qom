package backend

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"math/big"

	ethtypes "github.com/ethereum/go-ethereum/core/types"

	evmante "github.com/cosmos/evm/ante/evm"
	pqauthtypes "github.com/cosmos/evm/x/pqauth/types"
	evmtypes "github.com/cosmos/evm/x/vm/types"

	sdk "github.com/cosmos/cosmos-sdk/types"
)

// QOM hardening v3 (node-local, RPC layer only): the v3 ante rules on an
// exempt (closed-window) 0x0402 call, checkExemptFeeBound and
// checkExemptRotateTarget in ante/evm/window_v3.go, were not mirrored in the
// eth_sendRawTransaction pre-check. Because the app-side EVM mempool runs the
// ante handler only during asynchronous promotion, such a transaction got a
// tx hash from the RPC and was then silently dropped (found with the Quantum
// Vault rotate flow: rotating back to a previously used key with the window
// closed timed out instead of returning ErrMLDSAKeyReused). This mirrors both
// rules. It never rejects a transaction the ante handler would accept: it is
// off until the next block is at or above the v3 height, it allows one block
// of base-fee growth (12.5%) on the fee-cap bound, and every lookup failure
// fails open.

var errNoStoreQuery = errors.New("store query unavailable")

// pqAuthUsedKeyLookup is the optional used-key part of pqAuthLookup.
type pqAuthUsedKeyLookup interface {
	AccountMLDSAKeyUsed(ctx context.Context, addr []byte, pubKey []byte) (bool, error)
}

// AccountMLDSAKeyUsed reads the v3 used-key marker from committed state.
func (l grpcPQAuthLookup) AccountMLDSAKeyUsed(_ context.Context, addr []byte, pubKey []byte) (bool, error) {
	if l.clientCtx == nil {
		return false, errNoStoreQuery
	}
	v, _, err := l.clientCtx.QueryStore(pqauthtypes.UsedAccountMLDSAKeyStoreKey(addr, pubKey), pqauthtypes.StoreKey)
	if err != nil {
		return false, err
	}
	return len(v) > 0, nil
}

// hardeningV3ActiveForNextBlock mirrors hardeningV2ActiveForNextBlock.
func (b *Backend) hardeningV3ActiveForNextBlock(ctx context.Context) bool {
	if pqauthtypes.HardeningV3ActivationHeight() == pqauthtypes.HardeningV2Disabled {
		return false
	}
	if b.QueryClient == nil || b.QueryClient.QueryClient == nil {
		return false
	}
	latest, err := b.BlockNumber(ctx)
	if err != nil {
		return false
	}
	return pqauthtypes.HardeningV3Active(int64(latest) + 1) //#nosec G115 -- block height fits int64
}

// checkExemptPQAuthV3RPC applies the v3 exempt-call rules.
func (b *Backend) checkExemptPQAuthV3RPC(ctx context.Context, lookup pqAuthLookup, sender sdk.AccAddress, tx *ethtypes.Transaction, call *evmtypes.PQAuthExemptCall) error {
	if !b.hardeningV3ActiveForNextBlock(ctx) {
		return nil
	}
	var baseFee *big.Int
	if res, err := b.QueryClient.QueryClient.BaseFee(ctx, &evmtypes.QueryBaseFeeRequest{}); err == nil && res != nil && res.BaseFee != nil && res.BaseFee.IsPositive() {
		baseFee = res.BaseFee.BigInt()
	}
	return exemptPQAuthV3Rules(ctx, lookup, sender, tx, call, baseFee)
}

// exemptPQAuthV3Rules is the pure rule set of checkExemptPQAuthV3RPC, for an
// active v3 height. baseFee nil (unknown) skips the fee-cap bound (fail open).
func exemptPQAuthV3Rules(ctx context.Context, lookup pqAuthLookup, sender sdk.AccAddress, tx *ethtypes.Transaction, call *evmtypes.PQAuthExemptCall, baseFee *big.Int) error {
	if tx.Gas() > evmante.MaxExemptPQAuthGas {
		return fmt.Errorf("pqauth management call gas limit %d exceeds %d (the ML-DSA authorisation does not sign the fee)", tx.Gas(), evmante.MaxExemptPQAuthGas)
	}
	if baseFee != nil && baseFee.Sign() > 0 {
		limit := new(big.Int).Mul(baseFee, big.NewInt(evmante.MaxExemptPQAuthFeeCapMultiplier))
		limit.Mul(limit, big.NewInt(9))
		limit.Quo(limit, big.NewInt(8)) // one block of base-fee growth: never stricter than the ante handler
		if tx.GasFeeCap().Cmp(limit) > 0 {
			return fmt.Errorf("pqauth management call fee cap %s exceeds %d x base fee (%s)", tx.GasFeeCap(), evmante.MaxExemptPQAuthFeeCapMultiplier, baseFee)
		}
	}
	if call.Selector != evmtypes.PQAuthRotateSelector {
		return nil
	}
	if cur, err := lookup.PubKey(ctx, sender.String()); err == nil && len(cur) > 0 && bytes.Equal(cur, call.NewPubKey) {
		return fmt.Errorf("%w: account %s", pqauthtypes.ErrMLDSAKeyReused, sender)
	}
	if ul, ok := lookup.(pqAuthUsedKeyLookup); ok {
		if used, err := ul.AccountMLDSAKeyUsed(ctx, sender.Bytes(), call.NewPubKey); err == nil && used {
			return fmt.Errorf("%w: account %s", pqauthtypes.ErrMLDSAKeyReused, sender)
		}
	}
	return nil
}
