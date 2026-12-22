package statedb

import (
	"testing"

	ethtypes "github.com/ethereum/go-ethereum/core/types"
	"github.com/stretchr/testify/require"

	pqauthtypes "github.com/cosmos/evm/x/pqauth/types"
	"github.com/cosmos/evm/x/vm/types"
)

func TestQOMLogCapAtH4(t *testing.T) {
	defer pqauthtypes.SetHardeningV4ActivationHeightForTesting(10)()

	db, _ := newCounterTestDB(9)
	for i := 0; i < types.MaxLogsPerTx+1; i++ {
		db.AddLog(&ethtypes.Log{Data: []byte{1}})
	}
	require.Len(t, db.Logs(), types.MaxLogsPerTx+1)
	require.NoError(t, db.LogLimitError())

	db, _ = newCounterTestDB(10)
	for i := 0; i < types.MaxLogsPerTx; i++ {
		db.AddLog(&ethtypes.Log{Data: []byte{1}})
	}
	require.NoError(t, db.LogLimitError())
	db.AddLog(&ethtypes.Log{Data: []byte{1}})
	require.Error(t, db.LogLimitError())
	require.Len(t, db.Logs(), types.MaxLogsPerTx)

	db, _ = newCounterTestDB(10)
	db.AddLog(&ethtypes.Log{Data: make([]byte, types.MaxLogDataBytesPerTx)})
	require.NoError(t, db.LogLimitError())
	db.AddLog(&ethtypes.Log{Data: []byte{1}})
	require.Error(t, db.LogLimitError())
}
