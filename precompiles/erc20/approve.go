package erc20

import (
	"fmt"
	"math/big"

	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/vm"

	evmtypes "github.com/cosmos/evm/x/vm/types"

	sdkerrors "cosmossdk.io/errors"
	sdkmath "cosmossdk.io/math"

	sdk "github.com/cosmos/cosmos-sdk/types"
)

// Approve sets the given amount as the allowance of the spender address over
// the caller’s tokens. It returns a boolean value indicating whether the
// operation succeeded and emits the Approval event on success.
//
// The Approve method handles 4 cases:
//  1. no allowance, amount negative -> return error
//  2. no allowance, amount positive -> create a new allowance
//  3. allowance exists, amount 0 or negative -> delete allowance
//  4. allowance exists, amount positive -> update allowance
//  5. no allowance, amount 0 -> no-op but still emit Approval event
func (p Precompile) Approve(
	ctx sdk.Context,
	contract *vm.Contract,
	stateDB vm.StateDB,
	method *abi.Method,
	args []interface{},
) ([]byte, error) {
	spender, amount, err := ParseApproveArgs(args)
	if err != nil {
		return nil, err
	}

	owner := contract.Caller()

	// pqauth: an ML-DSA-87 registered owner sets allowances only while its
	// EVM authorisation window is open.
	if err := p.erc20Keeper.CheckOwnerEVMWindow(ctx, owner); err != nil {
		return nil, err
	}

	// pqauth: inside a value-capped window an allowance on the
	// native-coin ERC-20 is clamped to the window's remaining value, and it
	// is void once that window ends. Clamping (instead of refusing) keeps
	// "approve max" front-ends such as Qomswap working: the swap still
	// spends at most what the cap allows.
	if p.tokenPair.Denom == evmtypes.GetEVMCoinDenom() {
		maxAllowance, err := p.erc20Keeper.PrepareNativeApprove(ctx, p.Address(), owner)
		if err != nil {
			return nil, err
		}
		if maxAllowance != nil && amount != nil && amount.Cmp(maxAllowance) > 0 {
			amount = new(big.Int).Set(maxAllowance)
		}
	}

	// TODO: owner should be the owner of the contract
	allowance, err := p.erc20Keeper.GetAllowance(ctx, p.Address(), owner, spender)
	if err != nil {
		return nil, sdkerrors.Wrap(err, fmt.Sprintf(ErrNoAllowanceForToken, p.tokenPair.Denom))
	}

	switch {
	case allowance.Sign() == 0 && amount != nil && amount.Sign() < 0:
		// case 1: no allowance, amount 0 or negative -> error
		err = ErrNegativeAmount
	case allowance.Sign() == 0 && amount != nil && amount.Sign() > 0:
		// case 2: no allowance, amount positive -> create a new allowance
		err = p.setAllowance(ctx, owner, spender, amount)
	case allowance.Sign() > 0 && amount != nil && amount.Sign() <= 0:
		// case 3: allowance exists, amount 0 or negative -> remove from spend limit and delete allowance if no spend limit left
		err = p.erc20Keeper.DeleteAllowance(ctx, p.Address(), owner, spender)
	case allowance.Sign() > 0 && amount != nil && amount.Sign() > 0:
		// case 4: allowance exists, amount positive -> update allowance
		err = p.setAllowance(ctx, owner, spender, amount)
	}

	if err != nil {
		return nil, err
	}

	if err := p.EmitApprovalEvent(ctx, stateDB, owner, spender, amount); err != nil {
		return nil, err
	}

	return method.Outputs.Pack(true)
}

func (p Precompile) setAllowance(
	ctx sdk.Context,
	owner, spender common.Address,
	allowance *big.Int,
) error {
	if allowance.BitLen() > sdkmath.MaxBitLen {
		return fmt.Errorf(ErrIntegerOverflow, allowance)
	}

	return p.erc20Keeper.SetAllowance(ctx, p.Address(), owner, spender, allowance)
}
