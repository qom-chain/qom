package keeper

import (
	"math/big"

	"github.com/ethereum/go-ethereum/common"

	"github.com/cosmos/evm/x/erc20/types"
	pqauthtypes "github.com/cosmos/evm/x/pqauth/types"
	evmtypes "github.com/cosmos/evm/x/vm/types"

	errorsmod "cosmossdk.io/errors"

	"github.com/cosmos/cosmos-sdk/store/v2/prefix"
	storetypes "github.com/cosmos/cosmos-sdk/store/v2/types"
	sdk "github.com/cosmos/cosmos-sdk/types"
	errortypes "github.com/cosmos/cosmos-sdk/types/errors"
)

// SetPQAuthKeeper attaches the pqauth keeper that gates ERC-20 precompile
// allowances. Call it once during app construction, before the keeper value
// is copied into other keepers or modules.
func (k *Keeper) SetPQAuthKeeper(pq types.PQAuthKeeper) {
	k.pqAuthKeeper = pq
}

// CheckOwnerEVMWindow rejects an ERC-20 precompile allowance operation
// (approve by the owner, or transferFrom out of the owner's balance) when
// the owner has a registered ML-DSA-87 key and its EVM authorisation window
// is closed. Unregistered owners, and chains without x/pqauth, are not
// affected. Below the pqauth hardening v2 activation height it always returns
// nil (32ee354 behaviour).
//
// The transaction that used the last slot of a capped window is
// admitted, but the window reads closed from then on. When the owner is the
// transaction's own sender (tx.origin) and that last transaction is the one
// executing, the gate lets it through (it stays metered by the caps).
func (k Keeper) CheckOwnerEVMWindow(ctx sdk.Context, owner common.Address) error {
	if k.pqAuthKeeper == nil || !pqauthtypes.HardeningV2Active(ctx.BlockHeight()) {
		return nil
	}
	addr := sdk.AccAddress(owner.Bytes())
	if _, registered := k.pqAuthKeeper.GetMLDSAPubKey(ctx, addr); !registered {
		return nil
	}
	if k.pqAuthKeeper.IsEVMWindowOpen(ctx, addr) {
		return nil
	}
	if origin, ok := evmtypes.EVMOriginFromContext(ctx); ok && origin == owner && k.pqAuthKeeper.IsEVMWindowInFlight(ctx, addr) {
		return nil
	}
	return errorsmod.Wrapf(
		errortypes.ErrUnauthorized,
		"EVM authorisation window is closed for ERC-20 owner %s; this account has a registered ML-DSA-87 key, so its allowances cannot be set or spent until it sends MsgOpenEVMWindow",
		owner.Hex(),
	)
}

// CheckNativeSpend applies the capped-window rules to native QOMX moved out
// of owner by the native-coin ERC-20 precompile (transfer or transferFrom).
// The amount itself is metered after execution on the transaction sender's
// balance drop (x/vm post-execution meter). Here:
//   - a value-capped owner's funds can only move in the owner's own
//     transactions: a third-party transferFrom (owner != tx.origin) is
//     refused while the owner's window is value capped;
//   - an allowance granted under an earlier capped window is void.
//
// No-op (unmetered reads only) for owners without a caps record or marker.
func (k Keeper) CheckNativeSpend(ctx sdk.Context, erc20 common.Address, owner common.Address, isTransferFrom bool) error {
	if k.pqAuthKeeper == nil {
		return nil
	}
	addr := sdk.AccAddress(owner.Bytes())
	expiry, _, capped := k.pqAuthKeeper.EVMWindowValueCapState(ctx, addr)
	if isTransferFrom && k.staleCappedAllowance(ctx, addr, expiry, capped) {
		return errorsmod.Wrapf(errortypes.ErrUnauthorized,
			"the allowance on %s from %s was granted inside an earlier value-capped EVM window and is void outside it; the owner must approve again", erc20.Hex(), owner.Hex())
	}
	if !capped {
		return nil
	}
	if origin, ok := evmtypes.EVMOriginFromContext(ctx); !ok || origin != owner {
		return errorsmod.Wrapf(errortypes.ErrUnauthorized,
			"%s has a value-capped EVM window: its native QOMX can only be moved by its own transactions, so a third-party transferFrom is refused", owner.Hex())
	}
	return nil
}

// staleCappedAllowance reports whether the owner approved the native ERC-20
// under a capped window other than the current active value-capped one.
func (k Keeper) staleCappedAllowance(ctx sdk.Context, addr sdk.AccAddress, expiry int64, capped bool) bool {
	marker, ok := k.pqAuthKeeper.GetCappedAllowanceMarker(ctx, addr)
	return ok && (!capped || marker != expiry)
}

// NativeAllowanceVoid reports whether owner's allowances on the native-coin
// ERC-20 are void because they were granted under an earlier capped window
// (allowance() then reads 0).
func (k Keeper) NativeAllowanceVoid(ctx sdk.Context, owner common.Address) bool {
	if k.pqAuthKeeper == nil {
		return false
	}
	addr := sdk.AccAddress(owner.Bytes())
	expiry, _, capped := k.pqAuthKeeper.EVMWindowValueCapState(ctx, addr)
	return k.staleCappedAllowance(ctx, addr, expiry, capped)
}

// PrepareNativeApprove runs before owner approves a spender on the
// native-coin ERC-20 precompile erc20. Void allowances from an
// earlier capped window are deleted first. Inside an active value-capped
// window the owner is marked and the returned maximum is the window's
// remaining value: the precompile clamps the new allowance to it, so an
// allowance never exceeds what the cap still allows, and it is void once
// that window ends. nil means no limit.
func (k Keeper) PrepareNativeApprove(ctx sdk.Context, erc20 common.Address, owner common.Address) (*big.Int, error) {
	if k.pqAuthKeeper == nil {
		return nil, nil
	}
	addr := sdk.AccAddress(owner.Bytes())
	expiry, remaining, capped := k.pqAuthKeeper.EVMWindowValueCapState(ctx, addr)
	if k.staleCappedAllowance(ctx, addr, expiry, capped) {
		if _, err := k.deleteOwnerAllowancesOn(ctx, erc20, owner); err != nil {
			return nil, err
		}
		k.pqAuthKeeper.DeleteCappedAllowanceMarker(ctx, addr)
	}
	if !capped {
		return nil, nil
	}
	if err := k.pqAuthKeeper.SetCappedAllowanceMarker(ctx, addr, expiry); err != nil {
		return nil, err
	}
	return remaining, nil
}

// deleteOwnerAllowancesOn deletes every allowance owner granted on one
// ERC-20 precompile contract (prefix scan erc20||owner in store order).
func (k Keeper) deleteOwnerAllowancesOn(ctx sdk.Context, contract common.Address, owner common.Address) (int, error) {
	store := prefix.NewStore(ctx.KVStore(k.storeKey), types.KeyPrefixAllowance)
	ownerPrefix := append(append([]byte{}, contract.Bytes()...), owner.Bytes()...)
	var keys [][]byte
	iterator := storetypes.KVStorePrefixIterator(store, ownerPrefix)
	for ; iterator.Valid(); iterator.Next() {
		keys = append(keys, append([]byte{}, iterator.Key()...))
	}
	if err := iterator.Close(); err != nil {
		return 0, err
	}
	for _, key := range keys {
		store.Delete(key)
	}
	return len(keys), nil
}

// DeleteOwnerAllowances deletes every ERC-20 precompile allowance owned by
// owner, across all registered token pairs, including disabled pairs. The
// work is bounded: one prefix scan of erc20||owner per token pair, in store
// order. It returns the number of allowances deleted.
func (k Keeper) DeleteOwnerAllowances(ctx sdk.Context, owner common.Address) (int, error) {
	if (owner == common.Address{}) {
		return 0, errorsmod.Wrap(errortypes.ErrInvalidAddress, "owner address is empty")
	}
	var contracts []common.Address
	k.IterateTokenPairs(ctx, func(pair types.TokenPair) bool {
		contracts = append(contracts, pair.GetERC20Contract())
		return false
	})

	store := prefix.NewStore(ctx.KVStore(k.storeKey), types.KeyPrefixAllowance)
	deleted := 0
	for _, contract := range contracts {
		ownerPrefix := append(append([]byte{}, contract.Bytes()...), owner.Bytes()...)
		var keys [][]byte
		iterator := storetypes.KVStorePrefixIterator(store, ownerPrefix)
		for ; iterator.Valid(); iterator.Next() {
			keys = append(keys, append([]byte{}, iterator.Key()...))
		}
		if err := iterator.Close(); err != nil {
			return deleted, err
		}
		for _, key := range keys {
			store.Delete(key)
			deleted++
		}
	}
	return deleted, nil
}
