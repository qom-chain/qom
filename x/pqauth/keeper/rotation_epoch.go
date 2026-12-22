package keeper

import (
	"encoding/binary"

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
	next := k.GetAccountRotationEpoch(ctx, addr) + 1
	var bz [8]byte
	binary.BigEndian.PutUint64(bz[:], next)
	ctx.KVStore(k.storeKey).Set(types.AccountRotationEpochStoreKey(addr), bz[:])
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
	next := k.GetValidatorRotationEpoch(ctx, consAddr) + 1
	var bz [8]byte
	binary.BigEndian.PutUint64(bz[:], next)
	ctx.KVStore(k.storeKey).Set(types.ValidatorRotationEpochStoreKey(consAddr), bz[:])
}
