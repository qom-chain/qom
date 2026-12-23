package keeper

import (
	"context"
	"encoding/hex"

	"github.com/cosmos/evm/x/pqauth/types"

	errorsmod "cosmossdk.io/errors"

	sdk "github.com/cosmos/cosmos-sdk/types"
	sdkerrors "github.com/cosmos/cosmos-sdk/types/errors"
)

var _ types.RotationQueryServer = Keeper{}

// RotationEpoch returns the account's current ML-DSA rotation epoch.
func (k Keeper) RotationEpoch(goCtx context.Context, req *types.QueryRotationEpochRequest) (*types.QueryRotationEpochResponse, error) {
	if req == nil {
		return nil, errorsmod.Wrap(sdkerrors.ErrInvalidRequest, "empty request")
	}
	ctx := sdk.UnwrapSDKContext(goCtx)
	addr, err := sdk.AccAddressFromBech32(req.Account)
	if err != nil {
		return nil, errorsmod.Wrap(err, "invalid account address")
	}
	return &types.QueryRotationEpochResponse{Epoch: k.GetAccountRotationEpoch(ctx, addr)}, nil
}

// ValidatorRotationEpoch returns the validator's current ML-DSA rotation epoch.
func (k Keeper) ValidatorRotationEpoch(goCtx context.Context, req *types.QueryValidatorRotationEpochRequest) (*types.QueryValidatorRotationEpochResponse, error) {
	if req == nil {
		return nil, errorsmod.Wrap(sdkerrors.ErrInvalidRequest, "empty request")
	}
	if len(req.ConsensusAddress) != types.ConsensusAddressSize {
		// Accept hex from REST callers that pass the path segment through.
		if decoded, err := hex.DecodeString(string(req.ConsensusAddress)); err == nil {
			req.ConsensusAddress = decoded
		}
	}
	if len(req.ConsensusAddress) != types.ConsensusAddressSize {
		return nil, errorsmod.Wrap(sdkerrors.ErrInvalidRequest, "invalid consensus address")
	}
	ctx := sdk.UnwrapSDKContext(goCtx)
	return &types.QueryValidatorRotationEpochResponse{
		Epoch: k.GetValidatorRotationEpoch(ctx, sdk.ConsAddress(req.ConsensusAddress)),
	}, nil
}
