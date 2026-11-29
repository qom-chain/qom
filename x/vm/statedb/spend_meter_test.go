package statedb_test

import (
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/tracing"
	"github.com/holiman/uint256"
	"github.com/stretchr/testify/require"

	"github.com/cosmos/evm/x/vm/statedb"
	"github.com/cosmos/evm/x/vm/types/mocks"

	sdk "github.com/cosmos/cosmos-sdk/types"
)

// The pqauth spend meter counts gross debits of one address, ignores credits
// and other addresses, and is reverted with the journal.
func TestSpendMeter(t *testing.T) {
	db := statedb.New(sdk.Context{}.WithEventManager(sdk.NewEventManager()), mocks.NewEVMKeeper(), statedb.NewEmptyTxConfig())
	me, other := common.Address{0x01}, common.Address{0x02}
	db.AddBalance(me, uint256.NewInt(1000), tracing.BalanceChangeUnspecified)
	db.AddBalance(other, uint256.NewInt(1000), tracing.BalanceChangeUnspecified)

	require.Zero(t, db.SpendMeterTotal().Sign(), "off")
	db.SubBalance(me, uint256.NewInt(5), tracing.BalanceChangeUnspecified)
	require.Zero(t, db.SpendMeterTotal().Sign(), "debits before start are not counted")

	db.StartSpendMeter(me)
	db.SubBalance(me, uint256.NewInt(100), tracing.BalanceChangeTransfer)
	db.AddBalance(me, uint256.NewInt(100), tracing.BalanceChangeUnspecified) // receiving does not offset
	db.SubBalance(other, uint256.NewInt(7), tracing.BalanceChangeUnspecified)
	db.SubBalance(me, uint256.NewInt(0), tracing.BalanceChangeUnspecified)
	require.Equal(t, int64(100), db.SpendMeterTotal().Int64())

	snap := db.Snapshot()
	db.SubBalance(me, uint256.NewInt(50), tracing.BalanceChangeUnspecified)
	require.Equal(t, int64(150), db.SpendMeterTotal().Int64())
	db.RevertToSnapshot(snap) // reverted inner call: not counted
	require.Equal(t, int64(100), db.SpendMeterTotal().Int64())
	require.Equal(t, uint64(995), db.GetBalance(me).Uint64())
}
