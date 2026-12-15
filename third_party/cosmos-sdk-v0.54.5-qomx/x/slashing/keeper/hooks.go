package keeper

import (
	"context"
	"time"

	"github.com/cometbft/cometbft/crypto"

	sdkmath "cosmossdk.io/math"

	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/cosmos/cosmos-sdk/x/slashing/types"
)

var _ types.StakingHooks = Hooks{}

// Hooks is a wrapper struct for slashing keeper
type Hooks struct {
	k Keeper
}

// Hooks returns the slashing hooks
func (k Keeper) Hooks() Hooks {
	return Hooks{k}
}

// AfterValidatorBonded updates the signing info start height or create a new signing info
func (h Hooks) AfterValidatorBonded(ctx context.Context, consAddr sdk.ConsAddress, valAddr sdk.ValAddress) error {
	sdkCtx := sdk.UnwrapSDKContext(ctx)
	signingInfo, err := h.k.GetValidatorSigningInfo(ctx, consAddr)
	if err == nil {
		// QOM hardening v3: a validator whose missed-block counter is already
		// over the downtime limit does not get a fresh grace period by
		// rebonding (otherwise jail/unjail cycling avoids the downtime slash).
		if !(KeepStartHeightWhenOverMissed != nil && KeepStartHeightWhenOverMissed(sdkCtx) && h.k.overMissedLimit(ctx, signingInfo)) {
			signingInfo.StartHeight = sdkCtx.BlockHeight()
		}
	} else {
		signingInfo = types.NewValidatorSigningInfo(
			consAddr,
			sdkCtx.BlockHeight(),
			0,
			time.Unix(0, 0),
			false,
			0,
		)
	}

	return h.k.SetValidatorSigningInfo(ctx, consAddr, signingInfo)
}

// AfterValidatorRemoved deletes the address-pubkey relation when a validator is removed,
func (h Hooks) AfterValidatorRemoved(ctx context.Context, consAddr sdk.ConsAddress, _ sdk.ValAddress) error {
	return h.k.deleteAddrPubkeyRelation(ctx, crypto.Address(consAddr))
}

// AfterValidatorCreated adds the address-pubkey relation when a validator is created.
func (h Hooks) AfterValidatorCreated(ctx context.Context, valAddr sdk.ValAddress) error {
	sdkCtx := sdk.UnwrapSDKContext(ctx)
	validator, err := h.k.sk.Validator(ctx, valAddr)
	if err != nil {
		return err
	}

	consPk, err := validator.ConsPubKey()
	if err != nil {
		return err
	}

	return h.k.AddPubkey(sdkCtx, consPk)
}

func (h Hooks) AfterValidatorBeginUnbonding(_ context.Context, _ sdk.ConsAddress, _ sdk.ValAddress) error {
	return nil
}

func (h Hooks) BeforeValidatorModified(_ context.Context, _ sdk.ValAddress) error {
	return nil
}

func (h Hooks) BeforeDelegationCreated(_ context.Context, _ sdk.AccAddress, _ sdk.ValAddress) error {
	return nil
}

func (h Hooks) BeforeDelegationSharesModified(_ context.Context, _ sdk.AccAddress, _ sdk.ValAddress) error {
	return nil
}

func (h Hooks) BeforeDelegationRemoved(_ context.Context, _ sdk.AccAddress, _ sdk.ValAddress) error {
	return nil
}

func (h Hooks) AfterDelegationModified(_ context.Context, _ sdk.AccAddress, _ sdk.ValAddress) error {
	return nil
}

func (h Hooks) BeforeValidatorSlashed(_ context.Context, _ sdk.ValAddress, _ sdkmath.LegacyDec) error {
	return nil
}

func (h Hooks) AfterUnbondingInitiated(_ context.Context, _ uint64) error {
	return nil
}

// KeepStartHeightWhenOverMissed, when set and true, keeps the signing-info
// start height on rebond while the missed-block counter is over the downtime
// limit. QOM sets it to its hardening v3 activation check.
var KeepStartHeightWhenOverMissed func(ctx sdk.Context) bool

func (k Keeper) overMissedLimit(ctx context.Context, info types.ValidatorSigningInfo) bool {
	window, err := k.SignedBlocksWindow(ctx)
	if err != nil {
		return false
	}
	minSigned, err := k.MinSignedPerWindow(ctx)
	if err != nil {
		return false
	}
	return info.MissedBlocksCounter > window-minSigned
}
