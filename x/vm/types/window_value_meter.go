package types

import (
	"math/big"

	sdk "github.com/cosmos/cosmos-sdk/types"
)

// EVMWindowValueMeter is implemented by the pqauth keeper. After an Ethereum
// transaction executes, the EVM keeper measures how much native coin the
// sender's balance dropped beyond tx.value (precompile moves: native ERC-20,
// staking delegate, gov deposit, distribution funding, ICS-20, ...) and
// meters it against the sender's value-capped EVM window.
// Both methods only read unmetered state for senders without a
// value-capped window, so nothing changes for unregistered accounts.
type EVMWindowValueMeter interface {
	EVMWindowValueMeterActive(ctx sdk.Context, addr sdk.AccAddress) bool
	ConsumeEVMWindowTxValue(ctx sdk.Context, addr sdk.AccAddress, extra, txCost *big.Int) error
}
