package erc20

import (
	"math/big"

	"github.com/ethereum/go-ethereum/common"

	sdk "github.com/cosmos/cosmos-sdk/types"
)

// revive:disable-next-line exported
type Erc20Keeper interface {
	GetAllowance(ctx sdk.Context, erc20 common.Address, owner common.Address, spender common.Address) (*big.Int, error)
	SetAllowance(ctx sdk.Context, erc20 common.Address, owner common.Address, spender common.Address, value *big.Int) error
	DeleteAllowance(ctx sdk.Context, erc20 common.Address, owner common.Address, spender common.Address) error
	// CheckOwnerEVMWindow rejects approve and transferFrom for an owner with
	// a registered ML-DSA-87 key whose EVM authorisation window is closed.
	CheckOwnerEVMWindow(ctx sdk.Context, owner common.Address) error
	// CheckNativeSpend applies the capped-window rules to native QOMX moved
	// out of owner (third-party spends refused under a value cap; allowances
	// from an earlier capped window void). Amounts are metered after
	// execution by the EVM keeper.
	CheckNativeSpend(ctx sdk.Context, erc20 common.Address, owner common.Address, isTransferFrom bool) error
	// PrepareNativeApprove returns the most the owner may approve on the
	// native ERC-20 right now (nil = no limit) and purges void allowances.
	PrepareNativeApprove(ctx sdk.Context, erc20 common.Address, owner common.Address) (*big.Int, error)
	// NativeAllowanceVoid reports allowances void under the capped-window rules.
	NativeAllowanceVoid(ctx sdk.Context, owner common.Address) bool
}
