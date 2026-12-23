package keeper

import (
	"encoding/binary"

	storetypes "github.com/cosmos/cosmos-sdk/store/v2/types"
	sdk "github.com/cosmos/cosmos-sdk/types"

	"github.com/cosmos/evm/x/pqauth/types"
)

// GetAccountRotationEpoch returns the account's H4 rotation epoch. Missing
// keys are epoch 0.
func (k Keeper) GetAccountRotationEpoch(ctx sdk.Context, addr sdk.AccAddress) uint64 {
	bz := ctx.KVStore(k.storeKey).Get(types.AccountRotationEpochStoreKey(addr))
	if len(bz) != 8 {
		return 0
	}
	return binary.BigEndian.Uint64(bz)
}

func (k Keeper) incrementAccountRotationEpoch(ctx sdk.Context, addr sdk.AccAddress) {
	k.SetAccountRotationEpoch(ctx, addr, k.GetAccountRotationEpoch(ctx, addr)+1)
}

// SetAccountRotationEpoch stores an account rotation epoch. Epoch 0 deletes the key.
func (k Keeper) SetAccountRotationEpoch(ctx sdk.Context, addr sdk.AccAddress, epoch uint64) {
	store := ctx.KVStore(k.storeKey)
	key := types.AccountRotationEpochStoreKey(addr)
	if epoch == 0 {
		store.Delete(key)
		return
	}
	var bz [8]byte
	binary.BigEndian.PutUint64(bz[:], epoch)
	store.Set(key, bz[:])
}

// IterateAccountRotationEpochs walks stored account rotation epochs.
func (k Keeper) IterateAccountRotationEpochs(ctx sdk.Context, cb func(addr sdk.AccAddress, epoch uint64) bool) {
	store := ctx.KVStore(k.storeKey)
	iterator := storetypes.KVStorePrefixIterator(store, []byte{types.KeyPrefixAccountRotationEpoch})
	defer iterator.Close()
	for ; iterator.Valid(); iterator.Next() {
		raw := iterator.Key()
		if len(iterator.Value()) != 8 {
			continue
		}
		addr := sdk.AccAddress(raw[1:])
		if cb(addr, binary.BigEndian.Uint64(iterator.Value())) {
			return
		}
	}
}

// GetValidatorRotationEpoch returns the consensus address rotation epoch.
func (k Keeper) GetValidatorRotationEpoch(ctx sdk.Context, consAddr sdk.ConsAddress) uint64 {
	bz := ctx.KVStore(k.storeKey).Get(types.ValidatorRotationEpochStoreKey(consAddr))
	if len(bz) != 8 {
		return 0
	}
	return binary.BigEndian.Uint64(bz)
}

func (k Keeper) incrementValidatorRotationEpoch(ctx sdk.Context, consAddr sdk.ConsAddress) {
	k.SetValidatorRotationEpoch(ctx, consAddr, k.GetValidatorRotationEpoch(ctx, consAddr)+1)
}

// SetValidatorRotationEpoch stores a validator rotation epoch. Epoch 0 deletes the key.
func (k Keeper) SetValidatorRotationEpoch(ctx sdk.Context, consAddr sdk.ConsAddress, epoch uint64) {
	store := ctx.KVStore(k.storeKey)
	key := types.ValidatorRotationEpochStoreKey(consAddr)
	if epoch == 0 {
		store.Delete(key)
		return
	}
	var bz [8]byte
	binary.BigEndian.PutUint64(bz[:], epoch)
	store.Set(key, bz[:])
}

// IterateValidatorRotationEpochs walks stored validator rotation epochs.
func (k Keeper) IterateValidatorRotationEpochs(ctx sdk.Context, cb func(consAddr sdk.ConsAddress, epoch uint64) bool) {
	store := ctx.KVStore(k.storeKey)
	iterator := storetypes.KVStorePrefixIterator(store, []byte{types.KeyPrefixValidatorRotationEpoch})
	defer iterator.Close()
	for ; iterator.Valid(); iterator.Next() {
		raw := iterator.Key()
		if len(iterator.Value()) != 8 {
			continue
		}
		consAddr := make(sdk.ConsAddress, len(raw)-1)
		copy(consAddr, raw[1:])
		if cb(consAddr, binary.BigEndian.Uint64(iterator.Value())) {
			return
		}
	}
}
