package keeper

import (
	"context"

	errorsmod "cosmossdk.io/errors"

	sdk "github.com/cosmos/cosmos-sdk/types"
	sdkerrors "github.com/cosmos/cosmos-sdk/types/errors"

	"github.com/cosmos/evm/x/pqauth/types"
)

// granterIndexedFees is implemented by the production feegrant adapter. From
// the hardening v3 activation height fee allowances are found through the
// feegrant granter index (prefix-bounded).
// Below that height the v1.1.0 lookup is kept unchanged.
type granterIndexedFees interface {
	IterateGranteesByGranter(ctx context.Context, granter sdk.AccAddress, cb func(grantee sdk.AccAddress) (bool, error)) error
	BackfillGranterIndex(ctx context.Context) error
}

func (r feegrantRevoker) IterateGranteesByGranter(ctx context.Context, granter sdk.AccAddress, cb func(grantee sdk.AccAddress) (bool, error)) error {
	return r.k.IterateGranteesByGranter(ctx, granter, cb)
}

func (r feegrantRevoker) BackfillGranterIndex(ctx context.Context) error {
	return r.k.BackfillGranterIndex(ctx)
}

// granterFeeAllowances returns the (granter, grantee) pairs of granter's fee
// allowances through the granter index.
func (k Keeper) granterFeeAllowances(ctx sdk.Context, granter sdk.AccAddress) ([]feeGrantRef, error) {
	idx, ok := k.fees.(granterIndexedFees)
	if !ok {
		return nil, errorsmod.Wrap(sdkerrors.ErrLogic, "feegrant keeper has no granter index")
	}
	var refs []feeGrantRef
	err := idx.IterateGranteesByGranter(ctx, granter, func(grantee sdk.AccAddress) (bool, error) {
		refs = append(refs, feeGrantRef{
			granter: append(sdk.AccAddress(nil), granter...),
			grantee: append(sdk.AccAddress(nil), grantee...),
		})
		return false, nil
	})
	if err != nil {
		return nil, errorsmod.Wrap(err, "read fee allowances by granter")
	}
	return refs, nil
}

// BeginBlock backfills the feegrant granter index once, at the first block
// at or above the hardening v3 activation height. Below it, it does nothing.
func (k Keeper) BeginBlock(ctx sdk.Context) error {
	if !types.HardeningV3Active(ctx.BlockHeight()) {
		return nil
	}
	store := ctx.KVStore(k.storeKey)
	if store.Has(types.GranterIndexBackfilledKey) {
		return nil
	}
	if idx, ok := k.fees.(granterIndexedFees); ok {
		if err := idx.BackfillGranterIndex(ctx); err != nil {
			return err
		}
	}
	store.Set(types.GranterIndexBackfilledKey, []byte{1})
	return nil
}
