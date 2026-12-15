package keeper

import (
	errorsmod "cosmossdk.io/errors"

	sdk "github.com/cosmos/cosmos-sdk/types"

	"github.com/cosmos/evm/x/pqauth/types"
)

// IsAccountMLDSAKeyUsed reports whether pubKey was ever registered for addr
// at or after the hardening v3 activation height (or is the current key).
func (k Keeper) IsAccountMLDSAKeyUsed(ctx sdk.Context, addr sdk.AccAddress, pubKey []byte) bool {
	if cur, ok := k.GetMLDSAPubKey(ctx, addr); ok && string(cur) == string(pubKey) {
		return true
	}
	return ctx.KVStore(k.storeKey).Has(types.UsedAccountMLDSAKeyStoreKey(addr, pubKey))
}

func (k Keeper) markAccountMLDSAKeyUsed(ctx sdk.Context, addr sdk.AccAddress, pubKey []byte) {
	ctx.KVStore(k.storeKey).Set(types.UsedAccountMLDSAKeyStoreKey(addr, pubKey), []byte{1})
}

// IsValidatorMLDSAKeyUsed reports whether pubKey was ever bound to consAddr at
// or after the hardening v3 activation height (or is the current key).
func (k Keeper) IsValidatorMLDSAKeyUsed(ctx sdk.Context, consAddr sdk.ConsAddress, pubKey []byte) bool {
	if cur, ok := k.GetValidatorMLDSAPubKey(ctx, consAddr); ok && string(cur) == string(pubKey) {
		return true
	}
	return ctx.KVStore(k.storeKey).Has(types.UsedValidatorMLDSAKeyStoreKey(consAddr, pubKey))
}

func (k Keeper) markValidatorMLDSAKeyUsed(ctx sdk.Context, consAddr sdk.ConsAddress, pubKey []byte) {
	ctx.KVStore(k.storeKey).Set(types.UsedValidatorMLDSAKeyStoreKey(consAddr, pubKey), []byte{1})
}

// checkAccountRotationTarget refuses a rotation to a key the account used
// before (hardening v3).
func (k Keeper) checkAccountRotationTarget(ctx sdk.Context, addr sdk.AccAddress, newPub []byte) error {
	if !types.HardeningV3Active(ctx.BlockHeight()) {
		return nil
	}
	if k.IsAccountMLDSAKeyUsed(ctx, addr, newPub) {
		return errorsmod.Wrapf(types.ErrMLDSAKeyReused, "account %s", addr)
	}
	return nil
}
